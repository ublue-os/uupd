package cmd

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

func TestEvaluatePause(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour

	tests := []struct {
		name       string
		state      pauseState
		exists     bool
		configDays int
		wantPaused bool
		wantChange bool
		wantDays   int
	}{
		{"no pause", pauseState{}, false, 0, false, false, 0},
		{"config arms pause", pauseState{}, false, 3, true, true, 3},
		{"config pause active", pauseState{Started: now.Add(-2 * day), Days: 3}, true, 3, true, false, 3},
		{"config pause expired", pauseState{Started: now.Add(-3 * day), Days: 3}, true, 3, false, false, 3},
		{"config pause changed", pauseState{Started: now.Add(-3 * day), Days: 3}, true, 7, true, true, 7},
		{"cli pause active", pauseState{Started: now.Add(-2 * day), Days: 5, Until: now.Add(3 * day)}, true, 5, true, false, 5},
		{"cli pause expired", pauseState{Started: now.Add(-6 * day), Days: 5, Until: now.Add(-day)}, true, 5, false, false, 5},
		{"cli pause expired with new config", pauseState{Started: now.Add(-6 * day), Days: 5, Until: now.Add(-day)}, true, 2, true, true, 2},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			paused, next, changed := evaluatePause(now, test.state, test.exists, test.configDays)
			if paused != test.wantPaused || changed != test.wantChange {
				t.Fatalf("got paused=%v changed=%v, want paused=%v changed=%v", paused, changed, test.wantPaused, test.wantChange)
			}
			if test.wantChange && next.Days != test.wantDays {
				t.Fatalf("got days=%d, want %d", next.Days, test.wantDays)
			}
		})
	}
}

func testPauseCommand(args ...string) *cobra.Command {
	command := &cobra.Command{}
	command.Flags().Int("days", 0, "")
	_ = command.ParseFlags(args)
	return command
}

func TestPauseAndUnpauseState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pause.json")
	t.Setenv("UUPD_PAUSE_STATE_PATH", path)

	if err := Pause(testPauseCommand("--days", "2"), nil); err != nil {
		t.Fatalf("pause failed: %v", err)
	}
	if !automaticPause(time.Now(), 0) {
		t.Fatal("expected automatic updates to stay paused")
	}

	if err := Unpause(nil, nil); err != nil {
		t.Fatalf("unpause failed: %v", err)
	}
	if automaticPause(time.Now(), 0) {
		t.Fatal("expected automatic updates to resume after unpause")
	}

	if err := Pause(testPauseCommand("--days", "0"), nil); err != nil {
		t.Fatalf("pause with zero days failed: %v", err)
	}
	if automaticPause(time.Now(), 0) {
		t.Fatal("expected zero days to clear the pause")
	}
}

func TestAutomaticPauseFromConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pause.json")
	t.Setenv("UUPD_PAUSE_STATE_PATH", path)

	if !automaticPause(time.Now(), 3) {
		t.Fatal("expected config pause-days to pause automatic updates")
	}
	if !automaticPause(time.Now(), 3) {
		t.Fatal("expected config pause to remain active on subsequent runs")
	}

	state, exists, err := loadPauseState(path)
	if err != nil || !exists {
		t.Fatalf("expected pause state file, got exists=%v err=%v", exists, err)
	}

	expired := state.Started.Add(4 * 24 * time.Hour)
	paused, _, changed := evaluatePause(expired, state, exists, 3)
	if paused || changed {
		t.Fatal("expected config pause to expire without re-arming")
	}
}
