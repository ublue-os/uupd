package cmd

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/ublue-os/uupd/pkg/config"
)

func ConfigDump(cmd *cobra.Command, args []string) error {
	settings := viper.AllSettings()
	if notifications, ok := settings["notifications"].(map[string]any); ok {
		notifications["urgency"] = config.Get().Notifications.Urgency
	}
	ret, err := json.MarshalIndent(settings, "", "    ")
	if err != nil {
		return err
	}
	fmt.Printf("%s\n", ret)
	return nil
}
