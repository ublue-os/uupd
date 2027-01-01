package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
	"github.com/ublue-os/uupd/pkg/config"
)

const defaultPauseStatePath = "/var/lib/uupd/pause.json"

type pauseState struct {
	Started time.Time `json:"started"`
	Days    int       `json:"days"`
	Until   time.Time `json:"until,omitempty"`
}

func pauseStatePath() string {
	if path := os.Getenv("UUPD_PAUSE_STATE_PATH"); path != "" {
		return path
	}
	return defaultPauseStatePath
}

func loadPauseState(path string) (pauseState, bool, error) {
	contents, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return pauseState{}, false, nil
	}
	if err != nil {
		return pauseState{}, false, err
	}
	var state pauseState
	if err := json.Unmarshal(contents, &state); err != nil {
		return pauseState{}, false, err
	}
	return state, true, nil
}

func savePauseState(path string, state pauseState) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	contents, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return os.WriteFile(path, contents, 0600)
}

func clearPauseState(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func evaluatePause(now time.Time, state pauseState, exists bool, configDays int) (bool, pauseState, bool) {
	if !state.Until.IsZero() {
		if now.Before(state.Until) {
			return true, state, false
		}
		if configDays > 0 && configDays != state.Days {
			return true, pauseState{Started: now, Days: configDays}, true
		}
		return false, state, false
	}
	if !exists {
		if configDays > 0 {
			return true, pauseState{Started: now, Days: configDays}, true
		}
		return false, state, false
	}
	if configDays > 0 && configDays != state.Days {
		return true, pauseState{Started: now, Days: configDays}, true
	}
	return now.Before(state.Started.Add(time.Duration(state.Days) * 24 * time.Hour)), state, false
}

func automaticPause(now time.Time, configDays int) bool {
	path := pauseStatePath()
	state, exists, err := loadPauseState(path)
	if err != nil {
		slog.Warn("Failed reading update pause state, continuing with updates", slog.Any("error", err))
		state, exists = pauseState{}, false
	}

	paused, next, changed := evaluatePause(now, state, exists, configDays)
	if changed {
		if err := savePauseState(path, next); err != nil {
			slog.Warn("Failed saving update pause state", slog.Any("error", err))
		}
	}
	return paused
}

func Pause(cmd *cobra.Command, args []string) error {
	days, err := cmd.Flags().GetInt("days")
	if err != nil {
		return err
	}
	if !cmd.Flags().Changed("days") {
		days = config.Get().Updates.PauseDays
		if days == 0 {
			days = 1
		}
	}

	path := pauseStatePath()
	if days <= 0 {
		if err := clearPauseState(path); err != nil {
			return err
		}
		slog.Info("Automatic updates are no longer paused")
		return nil
	}

	now := time.Now()
	state := pauseState{
		Started: now,
		Days:    days,
		Until:   now.Add(time.Duration(days) * 24 * time.Hour),
	}
	if err := savePauseState(path, state); err != nil {
		return err
	}
	slog.Info(fmt.Sprintf("Automatic updates paused for %d days", days), slog.String("until", state.Until.Format(time.RFC3339)))
	return nil
}

func Unpause(cmd *cobra.Command, args []string) error {
	if err := clearPauseState(pauseStatePath()); err != nil {
		return err
	}
	slog.Info("Automatic updates are no longer paused")
	return nil
}
