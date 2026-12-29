package cmd

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestConfigDumpErrorsGoToStderr(t *testing.T) {
	// Logging and config initialization exit the process on failure.
	if os.Getenv("UUPD_TEST_CONFIG_DUMP") == "1" {
		rootCmd.SetArgs(append([]string{"config-dump"}, flag.Args()...))
		Execute()
		return
	}

	config := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(config, []byte(`{"modules":{"distrobox":{"isable":true}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		level string
		want  string
	}{
		{"info", "failed to init config"},
		{"invalid", "failed to init logging"},
	} {
		t.Run(tc.level, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestConfigDumpErrorsGoToStderr$", "--", "--config", config, "--log-level", tc.level)
			cmd.Env = append(os.Environ(), "UUPD_TEST_CONFIG_DUMP=1")
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			stdout, err := cmd.Output()
			if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
				t.Fatalf("expected exit status 1, got %v", err)
			}
			if len(stdout) != 0 || !bytes.Contains(stderr.Bytes(), []byte(tc.want)) {
				t.Fatalf("stdout = %q, stderr = %q, want %q on stderr only", stdout, stderr.String(), tc.want)
			}
		})
	}
}
