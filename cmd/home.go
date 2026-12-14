/*
Copyright © 2023 Massimo Triassi <contact@triassi.ca>
*/
package cmd

import (
	"fmt"
	"os/exec"
	"runtime"

	"github.com/m-triassi/wowforge-cli/internal/state"
	"github.com/m-triassi/wowforge-cli/internal/ui"
	"github.com/spf13/cobra"
)

var homeCmd = &cobra.Command{
	Use:   "home <id|slug>",
	Short: "Open an addon's CurseForge page",
	Long: `Opens the addon's CurseForge page in your default browser and prints its URL, so it also
works over SSH. No API key is needed for an ID, or for the slug of an installed addon; any
other slug is looked up with your API key.`,
	Example: `  wowforge-cli home 61284
  wowforge-cli home details`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		addons, err := state.Load()
		if err != nil {
			return err
		}
		url, err := homeURL(cmd, args[0], addons)
		if err != nil {
			return err
		}

		p := ui.New(cmd.OutOrStdout(), cmd.ErrOrStderr())
		p.Line("%s", url)
		if err := openURL(url); err != nil {
			p.Warn("could not open a browser: %v", err)
		}
		return nil
	},
}

// homeURL works out an addon's page without the API when it can.
func homeURL(cmd *cobra.Command, arg string, addons map[int]state.Addon) (string, error) {
	if !isSlug(arg) {
		id, err := parseID(arg)
		if err != nil {
			return "", err
		}
		if entry, ok := addons[id]; ok && entry.Slug != "" {
			return addonURL(entry.Slug), nil
		}
		return projectURL(id), nil
	}
	for _, entry := range addons {
		if entry.Slug == arg {
			return addonURL(arg), nil
		}
	}
	mod, err := newCoreClient().ModBySlug(cmd.Context(), arg)
	if err != nil {
		return "", keyError(fmt.Sprintf(`"home" for a slug that is not installed (%q)`, arg), err)
	}
	if mod.Links.WebsiteURL != "" {
		return mod.Links.WebsiteURL, nil
	}
	return addonURL(mod.Slug), nil
}

// openURL opens url in the default browser. It is a variable so tests can
// replace it.
var openURL = func(url string) error {
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	return exec.Command(opener, url).Start()
}

func init() {
	rootCmd.AddCommand(homeCmd)
}
