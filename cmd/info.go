/*
Copyright © 2023 Massimo Triassi <contact@triassi.ca>
*/
package cmd

import (
	"strconv"
	"strings"
	"time"

	"github.com/m-triassi/wowforge-cli/internal/state"
	"github.com/m-triassi/wowforge-cli/internal/ui"
	"github.com/m-triassi/wowforge-cli/pkg/curseforge"
	"github.com/spf13/cobra"
)

var infoJSON bool

var infoCmd = &cobra.Command{
	Use:   "info <id|slug>",
	Short: "Show details about an addon",
	Long: `Shows an addon's name, page, summary, authors, downloads, last update, supported flavors,
and whether it is installed.

Needs a CurseForge API key (wowforge-cli set --api-key <key>).`,
	Example: `  wowforge-cli info 61284
  wowforge-cli info details`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		addons, err := state.Load()
		if err != nil {
			return err
		}

		var mod curseforge.Mod
		if isSlug(args[0]) {
			mod, err = newCoreClient().ModBySlug(cmd.Context(), args[0])
		} else {
			var id int
			if id, err = parseID(args[0]); err != nil {
				return err
			}
			mod, err = newCoreClient().GetMod(cmd.Context(), id)
		}
		if err != nil {
			return keyError(`"info"`, err)
		}

		entry, installed := addons[mod.ID]
		if infoJSON {
			out := struct {
				modJSON
				InstalledVersion string `json:"installed_version"`
				Pinned           bool   `json:"pinned"`
			}{modJSON: newModJSON(mod, addons)}
			if installed {
				out.InstalledVersion = installedVersion(entry)
				out.Pinned = entry.Pinned
			}
			return printJSON(cmd.OutOrStdout(), out)
		}

		p := ui.New(cmd.OutOrStdout(), cmd.ErrOrStderr())
		p.Bold("%s (%d)", mod.Name, mod.ID)
		p.Line("%s", mod.Links.WebsiteURL)
		if mod.Summary != "" {
			p.Line("%s", mod.Summary)
		}
		p.Line("Authors:   %s", strings.Join(authorNames(mod), ", "))
		p.Line("Downloads: %s", thousands(mod.DownloadCount))
		p.Line("Updated:   %s", mod.DateModified.Format(time.DateOnly))
		p.Line("Flavors:   %s", strings.Join(mod.FlavorNames(), ", "))
		if installed {
			p.Line("Installed: %s (pinned: %s)", installedVersion(entry), yesNo(entry.Pinned))
		} else {
			p.Line("Installed: no")
		}
		return nil
	},
}

// thousands formats n with comma separators: 412,338,120.
func thousands(n int64) string {
	digits := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, d := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(d)
	}
	return b.String()
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func init() {
	infoCmd.Flags().BoolVar(&infoJSON, "json", false, "print the details as JSON")
	rootCmd.AddCommand(infoCmd)
}
