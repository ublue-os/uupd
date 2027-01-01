package cmd

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/ublue-os/uupd/checks"
	"github.com/ublue-os/uupd/drv/brew"
	"github.com/ublue-os/uupd/drv/distrobox"
	"github.com/ublue-os/uupd/drv/firmware"
	"github.com/ublue-os/uupd/drv/flatpak"
	drv "github.com/ublue-os/uupd/drv/generic"
	"github.com/ublue-os/uupd/drv/system"

	"github.com/ublue-os/uupd/pkg/config"
	"github.com/ublue-os/uupd/pkg/filelock"
	"github.com/ublue-os/uupd/pkg/percent"
	"github.com/ublue-os/uupd/pkg/session"
)

const stagedNotifyStatePath = "/run/uupd-notify-staged"

func stagedNotificationDue(now time.Time, path string, intervalHours int) bool {
	if intervalHours <= 0 {
		return true
	}

	contents, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	last, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(contents)))
	if err != nil {
		return true
	}
	return !now.Before(last.Add(time.Duration(intervalHours) * time.Hour))
}

func recordStagedNotification(now time.Time, path string) {
	if err := os.WriteFile(path, []byte(now.Format(time.RFC3339Nano)), 0600); err != nil {
		slog.Warn("Failed recording staged notification time", slog.Any("error", err))
	}
}

func runModule(
	title string,
	tracker *percent.Incrementer,
	outputs *[]drv.CommandOutput,
	update func(*percent.Incrementer) (*[]drv.CommandOutput, error),
) error {
	module := strings.ToLower(title)

	out, err := update(tracker)
	for i := range *out {
		(*out)[i].Module = module
	}
	*outputs = append(*outputs, *out...)

	exitCode := 0
	for _, output := range *out {
		if output.ExitCode != 0 {
			exitCode = output.ExitCode
			break
		}
	}
	if err != nil && exitCode == 0 {
		exitCode = 1
	}

	if !tracker.ProgressEnabled {
		message := fmt.Sprintf("%s module has completed.", title)
		log := slog.Info
		if exitCode != 0 {
			message = fmt.Sprintf("%s module has failed.", title)
			log = slog.Error
		}
		log(message,
			slog.String("module", module),
			slog.String("status", "finished"),
			slog.Int("exit_code", exitCode),
			slog.String("output", message),
		)
	}

	tracker.IncrementSection(err)
	return err
}

func manualUpdates(outputs []drv.CommandOutput) []string {
	var packages []string
	for _, output := range outputs {
		packages = append(packages, output.NeedsManualUpdate...)
	}
	return packages
}

func logModuleFailure(output drv.CommandOutput) {
	slog.Error("module_fail",
		slog.String("module", output.Module),
		slog.String("context", output.Context),
		slog.String("status", "failed"),
		slog.Int("exit_code", output.ExitCode),
		slog.String("output", output.Stdout),
		slog.String("cli", strings.Join(output.Cli, " ")),
	)
}

func planSystemModule(
	driverEnabled bool,
	moduleDisabled bool,
	driver system.SystemUpdateDriver,
	force bool,
) (run bool, updateAvailable bool) {
	run = driverEnabled && !moduleDisabled
	if !run {
		return run, false
	}

	if force {
		return run, true
	}

	updateAvailable, err := driver.Check()
	if err != nil {
		slog.Warn("Failed checking for system updates, running the system update anyway", slog.Any("error", err))
		return run, true
	}

	return run, updateAvailable
}

// newlyStaged reports whether the staged deployment is a different one than stagedBefore.
// Deployments staged before this run (manual upgrades, rebases, layering) don't count.
func newlyStaged(driver system.SystemUpdateDriver, stagedBefore string) bool {
	staged, err := driver.StagedID()
	if err != nil {
		slog.Warn("Failed checking for staged deployment after update", slog.Any("error", err))
		return false
	}
	return staged != "" && staged != stagedBefore
}

func Update(cmd *cobra.Command, args []string) error {
	conf := config.Get()
	modules := conf.Modules

	lockfile, err := filelock.OpenLockfile(filelock.GetDefaultLockfile())
	if err != nil {
		slog.Error("Failed creating and opening lockfile", slog.Any("error", err))
		return err
	}
	defer func(lockfile *os.File) {
		err := filelock.ReleaseLock(lockfile)
		if err != nil {
			slog.Error("Failed releasing lock", slog.Any("error", err))
		}
	}(lockfile)

	if err := filelock.AcquireLock(lockfile, filelock.TimeoutConfig{Tries: 5}); err != nil {
		slog.Info("An update is already in progress. Please wait for it to complete.")
		return nil
	}

	automatic, err := cmd.Flags().GetBool("automatic")
	if err != nil {
		slog.Error("Failed to get automatic flag", "error", err)
		return err
	}
	paused := false
	if automatic || os.Getenv("UUPD_AUTOMATIC") == "1" {
		paused = automaticPause(time.Now(), conf.Updates.PauseDays)
		if paused {
			slog.Info("Automatic updates are paused, skipping update modules")
		}
	}

	releaseSuspendInhibit, err := session.InhibitSuspend()
	if releaseSuspendInhibit != nil {
		defer releaseSuspendInhibit()
	}
	if err != nil {
		slog.Warn("Failed to inhibit suspend during update", slog.Any("error", err))
	}

	hwCheck := conf.Checks.Hardware.Enable
	dryRun, err := cmd.Flags().GetBool("dry-run")
	if err != nil {
		slog.Error("Failed to get dry-run flag", "error", err)
		return err
	}
	verboseRun, err := cmd.Flags().GetBool("verbose")
	if err != nil {
		slog.Error("Failed to get verbose flag", "error", err)
		return err
	}
	jsonLog := fLogJson
	logLevel := fLogLevel
	// We DONT want to display the progress bar when we have JSON logs or when are logs are cluttered/debug (prints out command output)
	disableProgress := jsonLog || (logLevel != "info")
	applySystem, err := cmd.Flags().GetBool("apply")
	if err != nil {
		slog.Error("Failed to get apply flag", "error", err)
		return err
	}
	force, err := cmd.Flags().GetBool("force")
	if err != nil {
		slog.Error("Failed to get force flag", "error", err)
		return err
	}
	ciFlag, err := cmd.Flags().GetBool("ci")
	if err != nil {
		slog.Error("Failed to get ci flag", "error", err)
		return err
	}

	disableModuleSystem := modules.System.Disable || paused
	disableModuleFlatpak := modules.Flatpak.Disable || paused
	disableModuleBrew := modules.Brew.Disable || paused
	disableModuleDistrobox := modules.Distrobox.Disable || paused

	if hwCheck && !paused {
		// Avoid failing on wake from suspend before DNS/network is ready.
		if !force {
			slog.Info("Waiting for network connectivity")
			if err := checks.WaitForNetwork(); err != nil {
				slog.Warn("Network is not ready, continuing with updates anyway", slog.Any("error", err))
			}
		}
		err := checks.RunHwChecks()
		if err != nil {
			if errors.Is(err, checks.ErrMeteredNetwork) {
				slog.Info("Skipping updates, network is metered")
				return nil
			}
			slog.Error("Hardware checks failed", "error", err)
			return err
		}
		slog.Info("Hardware checks passed")
	}

	users, err := session.ListUsers()
	if err != nil {
		slog.Error("Failed to list users", "users", users)
		return err
	}

	initConfiguration := drv.UpdaterInitConfiguration{}.New()
	_, ciEnv := os.LookupEnv("CI")
	initConfiguration.Ci = ciFlag || ciEnv
	initConfiguration.DryRun = dryRun
	initConfiguration.Verbose = verboseRun

	brewUpdater, err := brew.BrewUpdater{}.New(*initConfiguration)
	if err != nil {
		brewUpdater.Config.Enabled = false
		slog.Debug("Brew driver failed to initialize", slog.Any("error", err))
	}
	brewUpdater.Config.Enabled = brewUpdater.Config.Enabled && !disableModuleBrew

	flatpakUpdater, err := flatpak.FlatpakUpdater{}.New(*initConfiguration)
	if err != nil {
		flatpakUpdater.Config.Enabled = false
		slog.Debug("Flatpak driver failed to initialize", slog.Any("error", err))
	}
	flatpakUpdater.Config.Enabled = flatpakUpdater.Config.Enabled && !disableModuleFlatpak
	flatpakUpdater.SetUsers(users)

	distroboxUpdater, err := distrobox.DistroboxUpdater{}.New(*initConfiguration)
	if err != nil {
		distroboxUpdater.Config.Enabled = false
		slog.Debug("Distrobox driver failed to initialize", slog.Any("error", err))
	}
	distroboxUpdater.Config.Enabled = distroboxUpdater.Config.Enabled && !disableModuleDistrobox
	distroboxUpdater.SetUsers(users)

	firmwareUpdater, err := firmware.FirmwareUpdater{}.New(*initConfiguration)
	if err != nil {
		firmwareUpdater.Config.Enabled = false
		slog.Debug("Firmware driver failed to initialize", slog.Any("error", err))
	}
	firmwareUpdater.SetUsers(users)
	firmwareUpdater.Config.Enabled = firmwareUpdater.Config.Enabled && !paused

	mainSystemDriver, mainSystemDriverConfig, _, _ := system.InitializeSystemDriver(*initConfiguration)

	systemDriverEnabled := mainSystemDriverConfig.Enabled
	systemModuleEnabled, systemUpdateAvailable := planSystemModule(
		systemDriverEnabled,
		disableModuleSystem,
		mainSystemDriver,
		force,
	)
	mainSystemDriverConfig.Enabled = systemModuleEnabled

	slog.Debug("System Updater module status",
		slog.Bool("enabled", systemModuleEnabled),
		slog.Bool("disabled_by_config", disableModuleSystem),
		slog.Bool("driver_enabled", systemDriverEnabled),
		slog.Bool("update_available", systemUpdateAvailable),
	)
	if systemModuleEnabled && !force && !systemUpdateAvailable {
		slog.Debug("System update check reported no updates, running the system update to verify",
			slog.String("module", "system"),
		)
	}

	totalSteps := brewUpdater.Steps() + flatpakUpdater.Steps() + distroboxUpdater.Steps() + firmwareUpdater.Steps()
	if mainSystemDriverConfig.Enabled {
		totalSteps += mainSystemDriver.Steps()
	}

	tracker := percent.NewIncrementer(!disableProgress, totalSteps)
	if !disableProgress {
		percent.ResetOscProgress()
		go tracker.ProgressWriter.Render()
	}

	var outputs = []drv.CommandOutput{}

	systemOutdated, err := mainSystemDriver.Outdated()
	if err != nil {
		slog.Error("Failed checking if system is out of date")
	}
	if systemOutdated {
		const OUTDATED_WARNING = "There hasn't been an update in over a month. Consider rebooting or running updates manually"
		err := session.Notify(users, "System Warning", OUTDATED_WARNING, conf.Notifications.Urgency)
		if err != nil {
			slog.Error("Failed showing warning notification")
		}
		slog.Warn(OUTDATED_WARNING)
	}

	// No need to ask for a reboot if we are going to reboot anyway
	notifyStaged := modules.System.NotifyStaged && mainSystemDriverConfig.Enabled && !applySystem
	stagedBefore := ""
	if notifyStaged {
		stagedBefore, err = mainSystemDriver.StagedID()
		if err != nil {
			slog.Warn("Failed checking for staged deployment before update, not sending a notification", slog.Any("error", err))
			notifyStaged = false
		}
	}

	if mainSystemDriverConfig.Enabled {
		slog.Debug(fmt.Sprintf("%s module", mainSystemDriverConfig.Title), slog.String("module", strings.ToLower(mainSystemDriverConfig.Title)), slog.Any("module_configuration", mainSystemDriverConfig))
		tracker.ReportStatusChange(mainSystemDriverConfig.Title, mainSystemDriverConfig.Description)
		_ = runModule(mainSystemDriverConfig.Title, &tracker, &outputs, mainSystemDriver.Update)
	}

	if brewUpdater.Config.Enabled {
		slog.Debug(fmt.Sprintf("%s module", brewUpdater.Config.Title), slog.String("module", strings.ToLower(brewUpdater.Config.Title)), slog.Any("module_configuration", brewUpdater.Config))
		tracker.ReportStatusChange(brewUpdater.Config.Title, brewUpdater.Config.Description)
		_ = runModule(brewUpdater.Config.Title, &tracker, &outputs, brewUpdater.Update)
	}

	if flatpakUpdater.Config.Enabled {
		slog.Debug(fmt.Sprintf("%s module", flatpakUpdater.Config.Title), slog.String("module", strings.ToLower(flatpakUpdater.Config.Title)), slog.Any("module_configuration", flatpakUpdater.Config))
		_ = runModule(flatpakUpdater.Config.Title, &tracker, &outputs, flatpakUpdater.Update)
	}

	if distroboxUpdater.Config.Enabled {
		slog.Debug(fmt.Sprintf("%s module", distroboxUpdater.Config.Title), slog.String("module", strings.ToLower(distroboxUpdater.Config.Title)), slog.Any("module_configuration", distroboxUpdater.Config))
		_ = runModule(distroboxUpdater.Config.Title, &tracker, &outputs, distroboxUpdater.Update)
	}

	if firmwareUpdater.Config.Enabled {
		slog.Debug(fmt.Sprintf("%s module", firmwareUpdater.Config.Title), slog.String("module", strings.ToLower(firmwareUpdater.Config.Title)), slog.Any("module_configuration", firmwareUpdater.Config))
		_ = runModule(firmwareUpdater.Config.Title, &tracker, &outputs, firmwareUpdater.Update)
	}

	if !disableProgress {
		tracker.ProgressWriter.Stop()
		time.Sleep(time.Millisecond * 100)
		percent.ResetOscProgress()
	}
	if verboseRun {
		slog.Info("Verbose run requested")

		for _, output := range outputs {
			slog.Info(output.Context,
				slog.String("module", output.Module),
				slog.String("context", output.Context),
				slog.String("status", "finished"),
				slog.Int("exit_code", output.ExitCode),
				slog.String("output", output.Stdout),
				slog.String("cli", strings.Join(output.Cli, " ")),
			)
		}
	}

	if manual := manualUpdates(outputs); len(manual) > 0 {
		message := fmt.Sprintf("Casks need sudo and were skipped. Run in a terminal: brew upgrade --cask %s", strings.Join(manual, " "))
		slog.Warn("Some updates need manual action", slog.Any("packages", manual), slog.String("hint", message))
		_ = session.Notify(users, "Some Updates Need Manual Action", message, "normal")
	}

	// Sent after all modules are done, so that nobody reboots in the middle of an update
	if notifyStaged && newlyStaged(mainSystemDriver, stagedBefore) && stagedNotificationDue(time.Now(), stagedNotifyStatePath, modules.System.NotifyStagedIntervalHours) {
		// Users may have logged in while the update was running
		if currentUsers, err := session.ListUsers(); err != nil {
			slog.Warn("Failed to list users for the staged update notification", slog.Any("error", err))
		} else {
			users = currentUsers
		}
		_ = session.Notify(users, "System Update Ready", "Restart your computer whenever it suits you to start using the new version.", "normal")
		if len(users) > 0 {
			recordStagedNotification(time.Now(), stagedNotifyStatePath)
		}
	}

	var failures = []drv.CommandOutput{}
	var contexts = []string{}
	for _, output := range outputs {
		if output.Failure {
			failures = append(failures, output)
			contexts = append(contexts, output.Context)
		}
	}

	if len(failures) > 0 {
		slog.Warn("Exited with failed updates.")

		for _, output := range failures {
			logModuleFailure(output)
		}
		_ = session.Notify(users, "Some System Updates Failed", fmt.Sprintf("Systems Failed: %s", strings.Join(contexts, ", ")), conf.Notifications.Urgency)

		slog.Error("Updates finished with errors!")
		return fmt.Errorf("%d update module(s) failed: %s", len(failures), strings.Join(contexts, ", "))
	}

	slog.Info("Updates Completed Successfully")

	if applySystem && mainSystemDriverConfig.Enabled {
		staged, err := mainSystemDriver.Staged()
		if err != nil {
			slog.Warn("Failed checking for staged deployment after update", slog.Any("error", err))
		} else if staged {
			slog.Info("Applying System Update")
			cmd := exec.Command("/usr/bin/systemctl", "reboot")
			err := cmd.Run()
			if err != nil {
				slog.Error("Failed rebooting machine for updates", slog.Any("error", err))
				return err
			}
		} else {
			slog.Info("No staged deployment found, skipping reboot")
		}
	}
	return nil
}
