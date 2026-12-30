package system_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/ublue-os/uupd/drv/generic"
	"github.com/ublue-os/uupd/drv/system"
	appLogging "github.com/ublue-os/uupd/pkg/logging"
)

func InitBaseConfig() system.SystemUpdater {
	var initConfiguration = generic.UpdaterInitConfiguration{
		DryRun:      true,
		Ci:          false,
		Verbose:     false,
		Environment: nil,
		Logger:      appLogging.NewMuteLogger(),
	}
	driv, _ := system.SystemUpdater{}.New(initConfiguration)
	return driv
}

func TestProperSteps(t *testing.T) {
	systemUpdater := InitBaseConfig()
	systemUpdater.Config.Enabled = false

	if systemUpdater.Steps() != 0 {
		t.Fatalf("Expected no steps when module is disabled")
	}

	systemUpdater.Config.Enabled = true
	if systemUpdater.Steps() == 0 {
		t.Fatalf("Expected steps to be added")
	}
}

func TestUpdateDryRunDoesNotExecuteBootc(t *testing.T) {
	systemUpdater := InitBaseConfig()
	// Executing this fake updater would fail. A dry run must not execute it.
	systemUpdater.BinaryPath = writeFakeBinary(t, "unexpected execution", 77)
	output, err := systemUpdater.Update(nil)
	if err != nil {
		t.Fatalf("Dry run executed bootc: %v", err)
	}
	if output == nil || len(*output) != 0 {
		t.Fatalf("Dry run should return empty command output, got %v", output)
	}
}

func writeFakeBinary(t *testing.T, output string, code int) string {
	t.Helper()
	f, err := os.CreateTemp("", "fake-binary-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(f.Name()) })

	script := "#!/bin/sh\n"
	if output != "" {
		script += fmt.Sprintf("cat <<'EOF'\n%s\nEOF\n", output)
	}
	script += fmt.Sprintf("exit %d\n", code)

	if _, err := f.WriteString(script); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(f.Name(), 0755); err != nil {
		t.Fatal(err)
	}
	return f.Name()
}

func TestCheckDryRun(t *testing.T) {
	updater := InitBaseConfig()
	updateAvailable, err := updater.Check()
	if err != nil {
		t.Fatalf("Expected no error in dry-run, got: %v", err)
	}
	if !updateAvailable {
		t.Fatalf("Expected update to be available in dry-run mode")
	}
}

func TestCheckNoUpdates(t *testing.T) {
	binary := writeFakeBinary(t, "No changes in: docker://localhost/test", 0)
	updater := InitBaseConfig()
	updater.Config.DryRun = false
	updater.BinaryPath = binary

	updateAvailable, err := updater.Check()
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}
	if updateAvailable {
		t.Fatalf("Expected no updates, got updateAvailable=true")
	}
}

func TestCheckUpdatesAvailable(t *testing.T) {
	binary := writeFakeBinary(t, "Update available for: docker://localhost/test", 0)
	updater := InitBaseConfig()
	updater.Config.DryRun = false
	updater.BinaryPath = binary

	updateAvailable, err := updater.Check()
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}
	if !updateAvailable {
		t.Fatalf("Expected updates to be available")
	}
}

func TestCheckErrorReturnsTrue(t *testing.T) {
	binary := writeFakeBinary(t, "", 1)
	updater := InitBaseConfig()
	updater.Config.DryRun = false
	updater.BinaryPath = binary

	updateAvailable, err := updater.Check()
	if err == nil {
		t.Fatalf("Expected error when bootc command fails")
	}
	if !updateAvailable {
		t.Fatalf("Expected updateAvailable=true on error (safe default)")
	}
}

func TestStagedID(t *testing.T) {
	tests := []struct {
		name   string
		status string
		want   string
	}{
		{"staged", `{"status":{"staged":{"incompatible":false,"image":{"timestamp":null,"imageDigest":"sha256:new"}},"booted":{"incompatible":false,"image":{"imageDigest":"sha256:old"}}}}`, "sha256:new"},
		{"not staged", `{"status":{"staged":null,"booted":{"incompatible":false,"image":{"imageDigest":"sha256:old"}}}}`, ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			updater := InitBaseConfig()
			updater.Config.DryRun = false
			updater.BinaryPath = writeFakeBinary(t, test.status, 0)

			id, err := updater.StagedID()
			if err != nil {
				t.Fatalf("Expected no error, got: %v", err)
			}
			if id != test.want {
				t.Fatalf("Expected staged ID %q, got %q", test.want, id)
			}

			staged, err := updater.Staged()
			if err != nil {
				t.Fatalf("Expected no error, got: %v", err)
			}
			if staged != (test.want != "") {
				t.Fatalf("Staged() = %v does not match staged ID %q", staged, id)
			}
		})
	}
}

func TestStagedIDError(t *testing.T) {
	updater := InitBaseConfig()
	updater.Config.DryRun = false
	updater.BinaryPath = writeFakeBinary(t, "", 1)

	if _, err := updater.StagedID(); err == nil {
		t.Fatal("Expected error when the status command fails")
	}
	if staged, err := updater.Staged(); err == nil || staged {
		t.Fatalf("Expected an error and staged=false, got staged=%v err=%v", staged, err)
	}
}

func TestStagedIDDryRun(t *testing.T) {
	updater := InitBaseConfig()
	// Executing this fake binary would fail. A dry run must not execute it.
	updater.BinaryPath = writeFakeBinary(t, "unexpected execution", 77)

	if id, err := updater.StagedID(); err != nil || id != "" {
		t.Fatalf("Expected no staged ID in dry-run, got %q, %v", id, err)
	}
}

func TestCheckNoChangesInStagedImage(t *testing.T) {
	binary := writeFakeBinary(t, "No changes in staged image: docker://localhost/test", 0)
	updater := InitBaseConfig()
	updater.Config.DryRun = false
	updater.BinaryPath = binary

	updateAvailable, err := updater.Check()
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}
	if updateAvailable {
		t.Fatalf("Expected no updates, got updateAvailable=true")
	}
}

func writeFailingStderrBinary(t *testing.T, message string) string {
	t.Helper()
	f, err := os.CreateTemp("", "fake-binary-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(f.Name()) })

	script := fmt.Sprintf("#!/bin/sh\ncat >&2 <<'EOF'\n%s\nEOF\nexit 1\n", message)
	if _, err := f.WriteString(script); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(f.Name(), 0755); err != nil {
		t.Fatal(err)
	}
	return f.Name()
}

func TestUpdateSameFsVerityDigestIsNoOp(t *testing.T) {
	updater := InitBaseConfig()
	updater.Config.DryRun = false
	updater.BinaryPath = writeFailingStderrBinary(t, "error: Upgrading composefs: Performing Upgrade Operation: Target image has the same fs-verity digest as the existing Some(Staged) deployment.")

	output, err := updater.Update(nil)
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}
	if output == nil || len(*output) != 1 || (*output)[0].Failure {
		t.Fatalf("Expected a single non-failing output, got %v", output)
	}
}

func TestUpdateSameFsVerityDigestBootedIsNoOp(t *testing.T) {
	updater := InitBaseConfig()
	updater.Config.DryRun = false
	updater.BinaryPath = writeFailingStderrBinary(t, "error: Upgrading composefs: Performing Upgrade Operation: Target image has the same fs-verity digest as the existing Some(Booted) deployment.")

	output, err := updater.Update(nil)
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}
	if output == nil || len(*output) != 1 || (*output)[0].Failure {
		t.Fatalf("Expected a single non-failing output, got %v", output)
	}
}

func TestUpdateSameFsVerityDigestRollbackIsReported(t *testing.T) {
	for _, deployment := range []string{"Some(Rollback)", "None"} {
		t.Run(deployment, func(t *testing.T) {
			updater := InitBaseConfig()
			updater.Config.DryRun = false
			updater.BinaryPath = writeFailingStderrBinary(t, "error: Target image has the same fs-verity digest as the existing "+deployment+" deployment.")

			output, err := updater.Update(nil)
			if err == nil {
				t.Fatal("Expected error for non staged or booted deployment")
			}
			if output == nil || len(*output) != 1 || !(*output)[0].Failure {
				t.Fatalf("Expected a single failing output, got %v", output)
			}
		})
	}
}

func TestUpdateOtherFailureIsReported(t *testing.T) {
	updater := InitBaseConfig()
	updater.Config.DryRun = false
	updater.BinaryPath = writeFailingStderrBinary(t, "error: something else broke")

	output, err := updater.Update(nil)
	if err == nil {
		t.Fatal("Expected error for unrelated bootc failure")
	}
	if output == nil || len(*output) != 1 || !(*output)[0].Failure {
		t.Fatalf("Expected a single failing output, got %v", output)
	}
}
