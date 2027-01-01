package cmd

import (
	"fmt"
	"log/slog"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"runtime/debug"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/ublue-os/uupd/pkg/config"
	appLogging "github.com/ublue-os/uupd/pkg/logging"
	"golang.org/x/term"
)

func assertRoot(cmd *cobra.Command, args []string) {
	currentUser, err := user.Current()

	if err != nil {
		slog.Error("Error fetching current user", slog.Any("error", err))
		os.Exit(1)
	}
	if currentUser.Uid != "0" {
		slog.Error("uupd needs to be invoked as root.")
		os.Exit(1)
	}
}

var (
	version = "dev"

	rootCmd = &cobra.Command{
		Use:           "uupd",
		Short:         "uupd (Universal Update) is the successor to ublue-update, built for bootc",
		Version:       versionWithRevision(version, buildRevision()),
		PreRun:        assertRoot,
		RunE:          Update,
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	waitCmd = &cobra.Command{
		Use:           "wait",
		Short:         "Waits for ostree sysroot to unlock",
		PreRun:        assertRoot,
		RunE:          Wait,
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	configDumpCmd = &cobra.Command{
		Use:           "config-dump",
		Short:         "Dumps current config",
		RunE:          ConfigDump,
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	updateCheckCmd = &cobra.Command{
		Use:           "update-check",
		Short:         "Check for updates to the booted image, returns exit code 77 if update is not available",
		PreRun:        assertRoot,
		RunE:          UpdateCheck,
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	hardwareCheckCmd = &cobra.Command{
		Use:           "hw-check",
		Short:         "Run hardware checks",
		PreRun:        assertRoot,
		RunE:          HwCheck,
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	imageOutdatedCmd = &cobra.Command{
		Use:           "is-img-outdated",
		Short:         "Checks if the current booted image is over 1 month old, returns exit code 77 if true.",
		PreRun:        assertRoot,
		RunE:          ImageOutdated,
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	pauseCmd = &cobra.Command{
		Use:           "pause",
		Short:         "Pause automatic updates for a number of days while keeping outdated notices",
		PreRun:        assertRoot,
		RunE:          Pause,
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	unpauseCmd = &cobra.Command{
		Use:           "unpause",
		Short:         "Resume automatic updates",
		PreRun:        assertRoot,
		RunE:          Unpause,
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	fLogFile    string
	fLogLevel   string
	fNoLogging  bool
	fLogJson    bool
	fConfigPath string
)

func buildRevision() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" {
			return setting.Value
		}
	}
	return ""
}

func versionWithRevision(version, revision string) string {
	if version != "dev" || revision == "" {
		return version
	}
	if len(revision) > 7 {
		revision = revision[:7]
	}
	return version + "-" + revision
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		slog.Error(fmt.Sprintf("%v", err))
		os.Exit(1)
	}
}

func initLogging() error {
	logWriter := os.Stdout
	if fLogFile != "-" {
		abs, err := filepath.Abs(path.Clean(fLogFile))
		if err != nil {
			return err
		}
		logWriter, err = os.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0755)
		if err != nil {
			return err
		}
	}

	logLevel, err := appLogging.StrToLogLevel(fLogLevel)
	if err != nil {
		return err
	}

	main_app_logger := slog.New(appLogging.SetupAppLogger(logWriter, logLevel, fLogFile != "-" || fLogJson))

	if fNoLogging {
		slog.SetDefault(appLogging.NewMuteLogger())
	} else {
		slog.SetDefault(main_app_logger)
	}
	return nil
}

func init() {
	cobra.OnInitialize(
		func() {
			if err := initLogging(); err != nil {
				fmt.Fprintf(os.Stderr, "failed to init logging: %v\n", err)
				os.Exit(1)
			}
			if err := config.InitConfig(fConfigPath); err != nil {
				slog.Error("failed to init config", slog.Any("error", err))
				os.Exit(1)
			}
		},
	)
	rootCmd.AddCommand(waitCmd)
	rootCmd.AddCommand(updateCheckCmd)
	rootCmd.AddCommand(hardwareCheckCmd)
	rootCmd.AddCommand(imageOutdatedCmd)
	rootCmd.AddCommand(configDumpCmd)
	rootCmd.AddCommand(pauseCmd)
	rootCmd.AddCommand(unpauseCmd)

	pauseCmd.Flags().Int("days", 0, "Number of days to pause automatic updates (0 resumes)")

	// config flags
	rootCmd.Flags().Bool("disable-module-system", false, "Disable the System module")
	rootCmd.Flags().Bool("disable-module-flatpak", false, "Disable the Flatpak module")
	rootCmd.Flags().Bool("disable-module-distrobox", false, "Disable the Distrobox update module")
	rootCmd.Flags().Bool("disable-module-brew", false, "Disable the Brew update module")
	rootCmd.Flags().Bool("disable-module-fwupd", true, "Disable the fwupd firmware update module")
	rootCmd.Flags().Bool("hw-check", false, "Enable hardware checks before updates (useful for running auto updates)")

	_ = viper.BindPFlag("modules.flatpak.disable", rootCmd.Flags().Lookup("disable-module-flatpak"))
	_ = viper.BindPFlag("modules.brew.disable", rootCmd.Flags().Lookup("disable-module-brew"))
	_ = viper.BindPFlag("modules.system.disable", rootCmd.Flags().Lookup("disable-module-system"))
	_ = viper.BindPFlag("modules.distrobox.disable", rootCmd.Flags().Lookup("disable-module-distrobox"))
	_ = viper.BindPFlag("modules.fwupd.disable", rootCmd.Flags().Lookup("disable-module-fwupd"))
	_ = viper.BindPFlag("checks.hardware.enable", rootCmd.Flags().Lookup("hw-check"))

	rootCmd.PersistentFlags().BoolVar(&fLogJson, "json", false, "Print logs as json")
	rootCmd.PersistentFlags().StringVar(&fLogFile, "log-file", "-", "File where user-facing logs will be written to")
	rootCmd.PersistentFlags().StringVar(&fLogLevel, "log-level", "info", "Log level for user-facing logs")
	rootCmd.PersistentFlags().BoolVar(&fNoLogging, "quiet", false, "Make logs quiet")

	// misc
	rootCmd.PersistentFlags().StringVar(&fConfigPath, "config", config.DEFAULT_PATH, "Config file path")
	rootCmd.Flags().BoolP("force", "f", false, "Force system update without update checks")
	rootCmd.Flags().BoolP("dry-run", "n", false, "Do a dry run")
	rootCmd.Flags().BoolP("verbose", "v", false, "Display command outputs after run")
	rootCmd.Flags().Bool("ci", false, "Makes some modifications to behavior if is running in CI")
	isTerminal := term.IsTerminal(int(os.Stdout.Fd()))
	rootCmd.Flags().Bool("disable-progress", !isTerminal, "Disable the GUI progress indicator, automatically disabled when loglevel is debug or in JSON")
	rootCmd.Flags().Bool("apply", false, "Reboot if there's an update to the image")
	rootCmd.Flags().Bool("automatic", false, "Honor the configured automatic update pause")
}
