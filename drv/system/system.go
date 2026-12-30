package system

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"strings"
	"time"

	. "github.com/ublue-os/uupd/drv/generic"
	"github.com/ublue-os/uupd/drv/rpmostree"
	appConfig "github.com/ublue-os/uupd/pkg/config"
	appLogging "github.com/ublue-os/uupd/pkg/logging"
	"github.com/ublue-os/uupd/pkg/percent"
)

var sameDigestMessages = []string{
	"Target image has the same fs-verity digest as the existing Some(Staged) deployment",
	"Target image has the same fs-verity digest as the existing Some(Booted) deployment",
}

var noChangeMarkers = []string{"No changes in:", "No changes in staged image:"}

type bootcStatus struct {
	Status struct {
		Booted struct {
			Incompatible bool `json:"incompatible"`
			Image        struct {
				Timestamp string `json:"timestamp"`
			} `json:"image"`
		} `json:"booted"`
		Staged struct {
			Incompatible bool `json:"incompatible"`
			Image        struct {
				Timestamp string `json:"timestamp"`
				Digest    string `json:"imageDigest"`
			} `json:"image"`
		}
	} `json:"status"`
}

// Workaround interface to decouple individual drivers
// (TODO: Remove this whenever rpm-ostree driver gets deprecated)
type SystemUpdateDriver interface {
	Steps() int
	Outdated() (bool, error)
	Check() (bool, error)
	Staged() (bool, error)
	// StagedID identifies the staged deployment, it is empty if there is none
	StagedID() (string, error)
	Update(tracker *percent.Incrementer) (*[]CommandOutput, error)
}

type SystemUpdater struct {
	Config     DriverConfiguration
	BinaryPath string
}

// Bootc Progress
type StageInfo struct {
	Text   string
	Start  int
	Length int
}

var PROGRESS_STAGES = map[string]StageInfo{
	"pulling":   {"Downloading", 0, 80},
	"importing": {"Importing", 80, 10},
	"staging":   {"Deploying", 90, 10},
	"unknown":   {"Loading", 100, 0},
}

type BootcProgress struct {
	Type        string `json:"type"`
	Description string `json:"description"`
	Task        string `json:"task"`
	Steps       int    `json:"steps"`
	StepsTotal  int    `json:"stepsTotal"`
	Bytes       int    `json:"bytes"`
	BytesTotal  int    `json:"bytesTotal"`
}

func (up SystemUpdater) Outdated() (bool, error) {
	if up.Config.DryRun {
		return false, nil
	}

	cmd := exec.Command(up.BinaryPath, "status", "--format=json")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false, err
	}

	var status bootcStatus
	err = json.Unmarshal(out, &status)
	if err != nil {
		return false, err
	}

	timestamp, err := time.Parse(time.RFC3339Nano, status.Status.Booted.Image.Timestamp)
	if err != nil {
		return false, nil
	}
	oneMonthAgo := time.Now().AddDate(0, -1, 0).UTC()

	return timestamp.UTC().Before(oneMonthAgo), nil
}

func (up SystemUpdater) Update(tracker *percent.Incrementer) (*[]CommandOutput, error) {
	var finalOutput = []CommandOutput{}
	if up.Config.DryRun {
		return &finalOutput, nil
	}
	var cmd *exec.Cmd
	binaryPath := up.BinaryPath

	cli := []string{binaryPath, "upgrade", "--quiet", "--progress-fd", "3"}

	up.Config.Logger.Debug("Executing update", slog.Any("cli", cli))

	cmd = exec.Command(cli[0], cli[1:]...)

	r, w, err := os.Pipe()
	if err != nil {
		return &finalOutput, err
	}

	var outb, errb bytes.Buffer
	cmd.Stdout = &outb
	cmd.Stderr = &errb
	cmd.ExtraFiles = []*os.File{w}

	err = cmd.Start()
	if err != nil {
		return &finalOutput, err
	}

	scanner := bufio.NewScanner(r)
	go bootcScan(scanner, tracker, up.Config.Logger, slog.LevelDebug)
	err = cmd.Wait()

	if err != nil && containsAny(errb.String(), sameDigestMessages) {
		up.Config.Logger.Debug("Target image matches the existing deployment, nothing to update", slog.String("output", errb.String()))
		err = nil
	}

	tmpout := CommandOutput{}.New(errb.Bytes(), err)
	tmpout.Failure = err != nil
	tmpout.Context = "System Update"
	finalOutput = append(finalOutput, *tmpout)
	return &finalOutput, err
}

func bootcScan(scanner *bufio.Scanner, tracker *percent.Incrementer, logger *slog.Logger, level slog.Level) {
	outputLevel := appLogging.CommandOutputLevel(logger, level)
	for scanner.Scan() {
		raw := scanner.Text()
		var progress BootcProgress

		err := json.Unmarshal(scanner.Bytes(), &progress)

		if err != nil {
			// Non-progress output is rare; always keep it.
			logger.Log(context.TODO(), outputLevel, "Command output",
				slog.String("status", "running"),
				slog.String("output", raw),
			)
			continue
		}
		stageInfo, exists := PROGRESS_STAGES[progress.Task]

		if !exists {
			stageInfo = PROGRESS_STAGES["unknown"]
		}

		var value float64
		switch progress.Type {
		case "ProgressSteps":
			curr := progress.Steps
			total := progress.StepsTotal
			value = float64(stageInfo.Start) + math.Min(float64(stageInfo.Length), float64(curr)/float64(total+1)*float64(stageInfo.Length))
		case "ProgressBytes":
			curr := progress.Bytes
			total := progress.BytesTotal
			value = float64(stageInfo.Start) + math.Min(float64(stageInfo.Length), float64(curr)/float64(total)*float64(stageInfo.Length))
		default:
			continue
		}

		tracker.SectionPercent(value)
		// Keep the raw payload in sync with the throttled status record.
		if tracker.ReportStatusChange("System", stageInfo.Text) {
			logger.Log(context.TODO(), outputLevel, "Command output",
				slog.String("status", "running"),
				slog.String("output", raw),
			)
		}
	}
}
func (up SystemUpdater) Steps() int {
	if up.Config.Enabled {
		return 1
	}
	return 0
}

func (up SystemUpdater) New(config UpdaterInitConfiguration) (SystemUpdater, error) {
	conf := appConfig.Get().Modules.System
	up.Config = DriverConfiguration{
		Title:       "System",
		Description: "Bootc",
		Enabled:     !config.Ci,
		DryRun:      config.DryRun,
		Environment: config.Environment,
	}
	up.Config.Logger = config.Logger.With(slog.String("module", strings.ToLower(up.Config.Title)))
	up.BinaryPath = conf.BootcBinary

	return up, nil
}

func (up SystemUpdater) Check() (bool, error) {
	if up.Config.DryRun {
		return true, nil
	}

	cmd := exec.Command(up.BinaryPath, "upgrade", "--check")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return true, err
	}

	updateNecessary := !containsAny(string(out), noChangeMarkers)
	up.Config.Logger.Debug("Executed update check", slog.String("output", string(out)), slog.Bool("update", updateNecessary))
	return updateNecessary, nil
}

func containsAny(text string, substrings []string) bool {
	for _, substring := range substrings {
		if strings.Contains(text, substring) {
			return true
		}
	}
	return false
}

func (up SystemUpdater) Staged() (bool, error) {
	id, err := up.StagedID()
	if err != nil {
		return false, err
	}

	staged := id != ""
	up.Config.Logger.Debug("Executed staged deployment check", slog.Bool("staged", staged))
	return staged, nil
}

func (up SystemUpdater) StagedID() (string, error) {
	if up.Config.DryRun {
		return "", nil
	}

	cmd := exec.Command(up.BinaryPath, "status", "--format=json")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", err
	}

	var status bootcStatus
	err = json.Unmarshal(out, &status)
	if err != nil {
		return "", err
	}

	return status.Status.Staged.Image.Digest, nil
}

func BootcCompatible(binaryPath string) bool {
	cmd := exec.Command(binaryPath, "status", "--format=json")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false
	}
	var status bootcStatus
	err = json.Unmarshal(out, &status)
	if err != nil {
		return false
	}
	return !(status.Status.Booted.Incompatible || status.Status.Staged.Incompatible)
}

func InitializeSystemDriver(initConfiguration UpdaterInitConfiguration) (SystemUpdateDriver, DriverConfiguration, bool, error) {

	rpmOstreeUpdater, _ := rpmostree.RpmOstreeUpdater{}.New(initConfiguration)

	systemUpdater, err := SystemUpdater{}.New(initConfiguration)

	isBootc := BootcCompatible(systemUpdater.BinaryPath)

	if !isBootc {
		slog.Debug("Using rpm-ostree fallback as system driver")
	}

	// The system driver to be applied needs to have the correct "enabled" value since it will NOT update from here onwards.
	systemUpdater.Config.Enabled = systemUpdater.Config.Enabled && isBootc

	rpmOstreeUpdater.Config.Enabled = rpmOstreeUpdater.Config.Enabled && !isBootc

	// var finalConfig DriverConfiguration
	var mainSystemDriver SystemUpdateDriver
	if isBootc {
		mainSystemDriver = systemUpdater
		return mainSystemDriver, systemUpdater.Config, isBootc, err
	}
	mainSystemDriver = rpmOstreeUpdater
	return mainSystemDriver, rpmOstreeUpdater.Config, isBootc, err
}
