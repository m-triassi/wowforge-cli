/*
Copyright © 2023 Massimo Triassi <contact@triassi.ca>
*/
package cmd

import (
	"io"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Show the current settings",
	Long: `Prints the current settings as JSON. The API key is masked to its last 4 characters.
Change settings with "wowforge-cli set".`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return printSettings(cmd.OutOrStdout())
	},
}

// printSettings writes the settings "set" can change, with the API key
// masked. Tracked addons are left out; "list" shows those.
func printSettings(w io.Writer) error {
	return printJSON(w, map[string]string{
		"install":      viper.GetString("install"),
		"flavor":       viper.GetString("flavor"),
		"download-dir": viper.GetString("download-dir"),
		"api-key":      maskKey(viper.GetString("api-key")),
	})
}

// maskKey keeps only the last 4 characters of an API key. The mask has a
// fixed length so it does not reveal the key's length.
func maskKey(key string) string {
	if key == "" {
		return ""
	}
	if len(key) <= 4 {
		return "****"
	}
	return "****" + key[len(key)-4:]
}

func init() {
	rootCmd.AddCommand(configCmd)
}
