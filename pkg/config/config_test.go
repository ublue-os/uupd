package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ublue-os/uupd/pkg/config"
)

func TestEnvVars(t *testing.T) {

	t.Setenv("UUPD_BATTERY_MIN_PERCENT", "100")
	t.Setenv("UUPD_CPU_MAX_LOAD_PERCENT", "100")
	t.Setenv("UUPD_NETWORK_MAX_BYTES", "100")
	t.Setenv("UUPD_MEMORY_MAX_PERCENT", "100")

	err := config.InitConfig(config.DEFAULT_PATH)
	if err != nil {
		t.Fatalf("unable to init config: %v", err)
	}

	conf := config.Get()
	if conf.Checks.Hardware.BatteryMinPercent != 100 {
		t.Fatalf("environment variable precedence failed: %s, current: %d", "UUPD_BATTERY_MIN_PERCENT", conf.Checks.Hardware.BatteryMinPercent)
	}
	if conf.Checks.Hardware.CpuMaxPercent != 100 {
		t.Fatalf("environment variable precedence failed: %s, current: %d", "UUPD_CPU_MAX_LOAD_PERCENT", conf.Checks.Hardware.CpuMaxPercent)
	}
	if conf.Checks.Hardware.NetMaxBytes != 100 {
		t.Fatalf("environment variable precedence failed: %s, current: %d", "UUPD_NETWORK_MAX_BYTES", conf.Checks.Hardware.NetMaxBytes)
	}
	if conf.Checks.Hardware.MemMaxPercent != 100 {
		t.Fatalf("environment variable precedence failed: %s, current: %d", "UUPD_MEMORY_MAX_PERCENT", conf.Checks.Hardware.MemMaxPercent)
	}
}

func TestFwupdDefaultsAndEnv(t *testing.T) {
	err := config.InitConfig(config.DEFAULT_PATH)
	if err != nil {
		t.Fatalf("unable to init config: %v", err)
	}
	conf := config.Get()
	if !conf.Modules.Fwupd.Disable {
		t.Fatal("fwupd module must be disabled by default")
	}
	if conf.Modules.Fwupd.BinaryPath != "/usr/bin/fwupdmgr" {
		t.Fatalf("unexpected default fwupdmgr binary: %q", conf.Modules.Fwupd.BinaryPath)
	}

	t.Setenv("UUPD_FWUPD_BINARY", "/usr/bin/fwupdmgr-test")
	if err := config.InitConfig(config.DEFAULT_PATH); err != nil {
		t.Fatalf("unable to init config: %v", err)
	}
	conf = config.Get()
	if conf.Modules.Fwupd.BinaryPath != "/usr/bin/fwupdmgr-test" {
		t.Fatalf("environment variable precedence failed for fwupdmgr binary: %q", conf.Modules.Fwupd.BinaryPath)
	}
}

func TestConfigLocation(t *testing.T) {
	newConfig := `{
			"modules": {
				"flatpak": {
					"disable": true
				}
			}
		}
	`

	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "config.json")
	if err := os.WriteFile(path, []byte(newConfig), 0644); err != nil {
		t.Fatalf("unable to write file: %s, %v", path, err)
	}

	if err := config.InitConfig(path); err != nil {
		t.Fatalf("unable to init config: %v", err)
	}

	conf := config.Get()
	if conf.Modules.Flatpak.Disable != true {
		t.Fatal("Unable to override config path!")
	}

	// defaults?
	if conf.Checks.Hardware.BatteryMinPercent != 20 {
		t.Fatalf("BatteryMinPercent is not 20: %d", conf.Checks.Hardware.BatteryMinPercent)
	}
}

func TestConfigInvalidConfig(t *testing.T) {
	newConfig := `{
			"modules" {
				"flatpak": {
					disable: true
				}
			}
			asdkfadshf
		}
	`

	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "config.json")
	if err := os.WriteFile(path, []byte(newConfig), 0644); err != nil {
		t.Fatalf("unable to write file: %s, %v", path, err)
	}

	if err := config.InitConfig(path); err != nil {
		t.Fatalf("malformed config should fall back to defaults: %v", err)
	}
	if config.Get().Modules.Flatpak.Disable {
		t.Fatal("malformed config did not fall back to defaults")
	}
	if config.Get().Notifications.Urgency != "normal" {
		t.Fatal("malformed config did not fall back to normal urgency")
	}
}

func TestConfigUnknownKeysFallsBackToDefaults(t *testing.T) {
	path := writeTestConfig(t, `{"bogus": true, "notifications": {"urgency": "critical"}}`)
	if err := config.InitConfig(path); err != nil {
		t.Fatalf("unknown keys should fall back to defaults: %v", err)
	}
	if config.Get().Notifications.Urgency != "normal" {
		t.Fatalf("unknown keys did not fall back to default urgency, got %q", config.Get().Notifications.Urgency)
	}
}

func TestConfigInvalidConfigPath(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "bogus.json")

	if err := config.InitConfig(path); err == nil {
		t.Fatalf("bad config file path went through")
	}
}

func TestNotifyStagedDefaultAndEnv(t *testing.T) {
	if err := config.InitConfig(config.DEFAULT_PATH); err != nil {
		t.Fatalf("unable to init config: %v", err)
	}
	if config.Get().Modules.System.NotifyStaged {
		t.Fatal("staged update notification must be disabled by default")
	}

	t.Setenv("UUPD_NOTIFY_STAGED", "true")
	if err := config.InitConfig(config.DEFAULT_PATH); err != nil {
		t.Fatalf("unable to init config: %v", err)
	}
	if !config.Get().Modules.System.NotifyStaged {
		t.Fatal("UUPD_NOTIFY_STAGED did not enable the staged update notification")
	}
}

func TestNotifyStagedIntervalDefaultAndEnv(t *testing.T) {
	if err := config.InitConfig(config.DEFAULT_PATH); err != nil {
		t.Fatalf("unable to init config: %v", err)
	}
	if config.Get().Modules.System.NotifyStagedIntervalHours != 6 {
		t.Fatal("staged update notification interval must default to six hours")
	}

	t.Setenv("UUPD_NOTIFY_STAGED_INTERVAL_HOURS", "12")
	if err := config.InitConfig(config.DEFAULT_PATH); err != nil {
		t.Fatalf("unable to init config: %v", err)
	}
	if config.Get().Modules.System.NotifyStagedIntervalHours != 12 {
		t.Fatal("UUPD_NOTIFY_STAGED_INTERVAL_HOURS did not change the interval")
	}
}

func writeTestConfig(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
		t.Fatalf("unable to write test config: %v", err)
	}
	return path
}

func TestNotificationUrgencyDefaultAndEnv(t *testing.T) {
	path := writeTestConfig(t, `{}`)
	if err := config.InitConfig(path); err != nil {
		t.Fatalf("unable to init config: %v", err)
	}
	if config.Get().Notifications.Urgency != "normal" {
		t.Fatalf("expected normal default urgency, got %q", config.Get().Notifications.Urgency)
	}

	t.Setenv("UUPD_NOTIFICATION_URGENCY", "low")
	if err := config.InitConfig(path); err != nil {
		t.Fatalf("unable to init config: %v", err)
	}
	if config.Get().Notifications.Urgency != "low" {
		t.Fatalf("UUPD_NOTIFICATION_URGENCY did not override urgency: %q", config.Get().Notifications.Urgency)
	}
}

func TestNotificationUrgencyInvalidFallsBackToNormal(t *testing.T) {
	path := writeTestConfig(t, `{"notifications": {"urgency": "urgent"}}`)
	if err := config.InitConfig(path); err != nil {
		t.Fatalf("invalid urgency must not fail config load: %v", err)
	}
	if config.Get().Notifications.Urgency != "normal" {
		t.Fatalf("expected fallback to normal, got %q", config.Get().Notifications.Urgency)
	}
}

func TestPauseDaysDefaultAndEnv(t *testing.T) {
	path := writeTestConfig(t, `{}`)
	if err := config.InitConfig(path); err != nil {
		t.Fatalf("unable to init config: %v", err)
	}
	if config.Get().Updates.PauseDays != 0 {
		t.Fatalf("expected pause days to default to 0, got %d", config.Get().Updates.PauseDays)
	}

	t.Setenv("UUPD_PAUSE_UPDATES_DAYS", "5")
	if err := config.InitConfig(path); err != nil {
		t.Fatalf("unable to init config: %v", err)
	}
	if config.Get().Updates.PauseDays != 5 {
		t.Fatalf("UUPD_PAUSE_UPDATES_DAYS did not override pause days: %d", config.Get().Updates.PauseDays)
	}

	t.Setenv("UUPD_PAUSE_UPDATES_DAYS", "")
	path = writeTestConfig(t, `{"updates": {"pause-days": 3}}`)
	if err := config.InitConfig(path); err != nil {
		t.Fatalf("unable to init config: %v", err)
	}
	if config.Get().Updates.PauseDays != 3 {
		t.Fatalf("config file did not set pause days: %d", config.Get().Updates.PauseDays)
	}
}
