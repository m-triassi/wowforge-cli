/*
Copyright © 2023 Massimo Triassi <contact@triassi.ca>
*/
package cmd

import (
	"fmt"
	"sort"
	"strings"

	"github.com/m-triassi/wowforge-cli/pkg/curseforge"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// setCmd represents the set command
var setCmd = &cobra.Command{
	Use:   "set",
	Short: "Set configuration values for the operation of the tool.",
	Long: `Set required values for the operation of the tool. This include setting things like installation path
of World of Warcraft, or your CurseForge API key (where required).

Note, when specifying things like install directories, if the path would contain a space, be sure to either encapsulate
the path in quotations or escape all spaces, like so:

  wowforge-cli set --install "/path to/my/install location"
  wowforge-cli set --install /path\ to/my/install\ location
`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// initConfig names the default config file when none exists yet, and
		// WriteConfig creates it.
		if err := viper.WriteConfig(); err != nil {
			return fmt.Errorf("could not write settings to %s: %w", viper.ConfigFileUsed(), err)
		}

		return printSettings(cmd.OutOrStdout())
	},
	Args: cobra.NoArgs,
	PreRunE: func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed("flavor") {
			if _, ok := curseforge.Flavors[Flavor]; !ok {
				return fmt.Errorf("invalid flavor %q, choose one of: %s", Flavor, flavorChoices())
			}
		}
		return nil
	},
}

var Install string
var ApiKey string
var DownloadDir string
var Flavor string

// flavorChoices returns the valid flavor names as a sorted, comma-separated list.
func flavorChoices() string {
	choices := make([]string, 0, len(curseforge.Flavors))
	for name := range curseforge.Flavors {
		choices = append(choices, name)
	}
	sort.Strings(choices)
	return strings.Join(choices, ", ")
}

func init() {
	rootCmd.AddCommand(setCmd)

	apiUsage := "API key from your CurseForge Studio account. This is required for some endpoints to function correctly"
	installUsage := "Path to your target installation of World of Warcraft"
	downloadUsage := "Folder for downloaded addons; zips go in a wowforge-cli subfolder (default: the system temp folder)"

	setCmd.Flags().StringVar(&ApiKey, "api-key", "", apiUsage)
	setCmd.Flags().StringVar(&DownloadDir, "download-dir", "", downloadUsage)
	setCmd.Flags().StringVar(&Install, "install", "", installUsage)

	flavorUsage := fmt.Sprintf("Target WoW flavor, one of: %s", flavorChoices())
	setCmd.Flags().StringVar(&Flavor, "flavor", "", flavorUsage)

	if flavorErr := viper.BindPFlag("flavor", setCmd.Flags().Lookup("flavor")); flavorErr != nil {
		fmt.Println(flavorErr)
	}

	if apiErr := viper.BindPFlag("api-key", setCmd.Flags().Lookup("api-key")); apiErr != nil {
		fmt.Println(apiErr)
	}

	if downloadErr := viper.BindPFlag("download-dir", setCmd.Flags().Lookup("download-dir")); downloadErr != nil {
		fmt.Println(downloadErr)
	}

	if installErr := viper.BindPFlag("install", setCmd.Flags().Lookup("install")); installErr != nil {
		fmt.Println(installErr)
	}

}
