package config

import (
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/spf13/viper"
	"github.com/ublue-os/uupd/pkg/session"
)

const defaultNotificationUrgency = "normal"

var warningLogger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))

type Config struct {
	Notifications struct {
		Urgency string `mapstructure:"urgency"`
	} `mapstructure:"notifications"`

	Updates struct {
		PauseDays int `mapstructure:"pause-days"`
	} `mapstructure:"updates"`

	Modules struct {
		Flatpak struct {
			Disable    bool   `mapstructure:"disable"`
			BinaryPath string `mapstructure:"binary-path"`
		} `mapstructure:"flatpak"`

		Brew struct {
			Disable    bool   `mapstructure:"disable"`
			Prefix     string `mapstructure:"prefix"`
			Repository string `mapstructure:"repository"`
			Cellar     string `mapstructure:"cellar"`
			Path       string `mapstructure:"path"`
		} `mapstructure:"brew"`

		System struct {
			Disable                   bool   `mapstructure:"disable"`
			RpmOstreeBinary           string `mapstructure:"rpm-ostree-binary"`
			BootcBinary               string `mapstructure:"bootc-binary"`
			SkopeoBinary              string `mapstructure:"skopeo-binary"`
			NotifyStaged              bool   `mapstructure:"notify-staged"`
			NotifyStagedIntervalHours int    `mapstructure:"notify-staged-interval-hours"`
		} `mapstructure:"system"`

		Distrobox struct {
			Disable    bool   `mapstructure:"disable"`
			BinaryPath string `mapstructure:"binary-path"`
		} `mapstructure:"distrobox"`

		Fwupd struct {
			Disable    bool   `mapstructure:"disable"`
			BinaryPath string `mapstructure:"binary-path"`
		} `mapstructure:"fwupd"`
	} `mapstructure:"modules"`

	Checks struct {
		Hardware struct {
			Enable            bool   `mapstructure:"enable"`
			BatteryMinPercent int    `mapstructure:"bat-min-percent"`
			NetMaxBytes       uint64 `mapstructure:"net-max-bytes"`
			MemMaxPercent     int    `mapstructure:"mem-max-percent"`
			CpuMaxPercent     int    `mapstructure:"cpu-max-percent"`
		} `mapstructure:"hardware"`
	} `mapstructure:"checks"`
}

const DEFAULT_PATH string = "/etc/uupd/config.json"
const USR_PATH string = "/usr/lib/uupd/config.json"

var conf Config

func defaults() {
	d := viper.SetDefault
	e := viper.BindEnv

	d("notifications.urgency", defaultNotificationUrgency)
	d("updates.pause-days", 0)

	_ = e("notifications.urgency", "UUPD_NOTIFICATION_URGENCY")
	_ = e("updates.pause-days", "UUPD_PAUSE_UPDATES_DAYS")

	d("modules.flatpak.disable", false)
	d("modules.flatpak.binary-path", "/usr/bin/flatpak")

	d("modules.brew.disable", false)

	d("modules.system.disable", false)
	d("modules.system.rpm-ostree-binary", "/usr/bin/rpm-ostree")
	d("modules.system.bootc-binary", "/usr/bin/bootc")
	d("modules.system.skopeo-binary", "/usr/bin/skopeo")
	d("modules.system.notify-staged", false)
	d("modules.system.notify-staged-interval-hours", 6)

	d("modules.distrobox.disable", false)
	d("modules.distrobox.binary-path", "/usr/bin/distrobox")

	// The fwupd module is opt-in: disabled by default, like the other modules
	// it is enabled by setting "disable": false.
	d("modules.fwupd.disable", true)
	d("modules.fwupd.binary-path", "/usr/bin/fwupdmgr")

	// checks
	d("checks.hardware.enable", true)
	d("checks.hardware.bat-min-percent", 20)
	d("checks.hardware.net-max-bytes", 700000)
	d("checks.hardware.mem-max-percent", 90)
	d("checks.hardware.cpu-max-percent", 50)

	_ = e("checks.hardware.bat-min-percent", "UUPD_BATTERY_MIN_PERCENT")
	_ = e("checks.hardware.net-max-bytes", "UUPD_NETWORK_MAX_BYTES")
	_ = e("checks.hardware.mem-max-percent", "UUPD_MEMORY_MAX_PERCENT")
	_ = e("checks.hardware.cpu-max-percent", "UUPD_CPU_MAX_LOAD_PERCENT")

	_ = e("modules.system.bootc-binary", "UUPD_BOOTC_BINARY")
	_ = e("modules.system.rpm-ostree-binary", "UUPD_RPMOSTREE_BINARY")
	_ = e("modules.system.skopeo-binary", "UUPD_SKOPEO_BINARY")
	_ = e("modules.system.notify-staged", "UUPD_NOTIFY_STAGED")
	_ = e("modules.system.notify-staged-interval-hours", "UUPD_NOTIFY_STAGED_INTERVAL_HOURS")
	_ = e("modules.flatpak.binary-path", "UUPD_FLATPAK_BINARY")
	_ = e("modules.distrobox.binary-path", "UUPD_DISTROBOX_BINARY")
	_ = e("modules.fwupd.binary-path", "UUPD_FWUPD_BINARY")

	var (
		HomebrewDefaultPrefix string = "/home/linuxbrew/.linuxbrew"

		HomebrewDefaultRepository string = fmt.Sprintf("%s/Homebrew", HomebrewDefaultPrefix)
		HomebrewDefaultCellar     string = fmt.Sprintf("%s/Cellar", HomebrewDefaultPrefix)
		HomebrewDefaultPath       string = fmt.Sprintf("%s/bin/brew", HomebrewDefaultPrefix)
	)

	d("modules.brew.prefix", HomebrewDefaultPrefix)
	d("modules.brew.repository", HomebrewDefaultRepository)
	d("modules.brew.cellar", HomebrewDefaultCellar)
	d("modules.brew.path", HomebrewDefaultPath)

	_ = e("modules.brew.prefix", "HOMEBREW_PREFIX")
	_ = e("modules.brew.repository", "HOMEBREW_REPOSITORY")
	_ = e("modules.brew.cellar", "HOMEBREW_CELLAR")
	_ = e("modules.brew.path", "HOMEBREW_PATH")
}

func ValidUrgency(urgency string) bool {
	switch urgency {
	case "low", "normal", "critical":
		return true
	default:
		return false
	}
}

func notifyConfigWarning(message string) {
	warningLogger.Warn(message)
	if os.Geteuid() != 0 {
		return
	}
	users, err := session.ListUsers()
	if err != nil {
		warningLogger.Warn("Failed listing users for config warning notification", slog.Any("error", err))
		return
	}
	_ = session.Notify(users, "uupd Configuration Warning", message, defaultNotificationUrgency)
}

func validateUrgency() {
	urgency := conf.Notifications.Urgency
	if ValidUrgency(urgency) {
		return
	}
	conf.Notifications.Urgency = defaultNotificationUrgency
	notifyConfigWarning(fmt.Sprintf("Invalid notification urgency %q in uupd config; falling back to \"normal\".", urgency))
}

func fallbackToDefaults(err error) {
	notifyConfigWarning(fmt.Sprintf("Failed loading uupd config, falling back to defaults: %v", err))
	viper.SetConfigType("json")
	_ = viper.ReadConfig(strings.NewReader("{}"))
	conf = Config{}
}

func InitConfig(p string) error {
	readConfig := false

	// If user explicitly provided a config path (not the default), use it first
	// Otherwise fall back to /etc -> /usr -> default
	if p != DEFAULT_PATH {
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("Bad config file path: %s", p)
		}
		viper.SetConfigFile(p)
		readConfig = true
	} else {
		// Default path: check /etc first, then /usr. A missing config file is
		// not an error; built-in defaults and environment variables are used.
		for _, path := range []string{DEFAULT_PATH, USR_PATH} {
			if _, err := os.Stat(path); err == nil {
				viper.SetConfigFile(path)
				readConfig = true
				break
			}
		}
	}

	defaults()

	if readConfig {
		if err := viper.ReadInConfig(); err != nil {
			fallbackToDefaults(err)
		}
	}

	if err := viper.UnmarshalExact(&conf); err != nil {
		fallbackToDefaults(err)
		if err := viper.UnmarshalExact(&conf); err != nil {
			return fmt.Errorf("Failed to unmarshal config: %v", err)
		}
	}
	validateUrgency()

	return nil
}

func Get() *Config {
	return &conf
}
