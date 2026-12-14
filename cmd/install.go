/*
Copyright © 2023 Massimo Triassi <contact@triassi.ca>
*/
package cmd

import (
	"fmt"

	"github.com/m-triassi/wowforge-cli/internal/state"
	"github.com/m-triassi/wowforge-cli/internal/ui"
	"github.com/m-triassi/wowforge-cli/pkg/curseforge"
	"github.com/spf13/cobra"
)

var installCmd = &cobra.Command{
	Use:     "install <id|slug>...",
	Aliases: []string{"add"},
	Short:   "Install and track one or more addons",
	Long: `Downloads the newest file of each addon that is compatible with your flavor, unpacks it
into your AddOns folder, and tracks it for upgrades.

An addon is named by its CurseForge project ID (under "Project ID" in the "About Project"
section of the addon's page) or by its slug, the last part of the page URL
(https://www.curseforge.com/wow/addons/<slug>). Installing by slug needs a CurseForge API key.

Addons that are already installed are skipped; use "upgrade" or "reinstall" for those.`,
	Example: `  wowforge-cli install 61284
  wowforge-cli install details deadly-boss-mods`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		dest, err := installDir()
		if err != nil {
			return err
		}
		addons, err := state.Load()
		if err != nil {
			return err
		}
		ctx := cmd.Context()
		p := ui.New(cmd.OutOrStdout(), cmd.ErrOrStderr())

		// Resolve every argument first, so a typo installs nothing.
		var ids []int
		apiNames := map[int]curseforge.Mod{}
		for _, arg := range args {
			id, mod, err := resolveAddonArg(cmd, arg, fmt.Sprintf("installing by slug (%q)", arg))
			if err != nil {
				return err
			}
			if mod != nil {
				apiNames[id] = *mod
			}
			if !containsInt(ids, id) {
				ids = append(ids, id)
			}
		}

		client := newClient()
		var plan []download
		failed := 0
		for _, id := range ids {
			if entry, tracked := addons[id]; tracked {
				p.Warn("%s is already installed. Use \"upgrade\" or \"reinstall\".", errorLabel(id, entry))
				continue
			}
			file, err := latestFile(client, id)
			if err != nil {
				p.Error("%s: %v", errorLabel(id, addons[id]), err)
				failed++
				continue
			}
			plan = append(plan, download{id: id, file: file})
		}

		if len(plan) > 0 {
			label := func(id int) string { return errorLabel(id, addons[id]) }
			fetched, fetchFailed, err := fetchAll(ctx, p, client, plan, label)
			if err != nil {
				return err
			}
			failed += fetchFailed

			var installed []int
			for _, d := range fetched {
				entry := state.Addon{}
				if mod, ok := apiNames[d.id]; ok {
					entry.SetName(mod.Name, state.SourceAPI)
					entry.Slug = mod.Slug
				}
				entry, err := installDownloaded(p, client, dest, addons, d.id, d.file, entry)
				if err != nil {
					p.Error("%s: %v", errorLabel(d.id, entry), err)
					failed++
					continue
				}
				addons[d.id] = entry
				installed = append(installed, d.id)
				if err := state.Save(addons); err != nil {
					return err
				}
			}
			if refreshAPINames(ctx, p, addons, installed) {
				if err := state.Save(addons); err != nil {
					return err
				}
			}
		}

		if failed > 0 {
			return errReported
		}
		return nil
	},
}

// resolveAddonArg turns an install or info argument into an addon ID. A
// slug is looked up with the Core API (which needs a key) and its Mod is
// returned; what names the action in the missing-key message.
func resolveAddonArg(cmd *cobra.Command, arg, what string) (int, *curseforge.Mod, error) {
	if !isSlug(arg) {
		id, err := parseID(arg)
		return id, nil, err
	}
	mod, err := newCoreClient().ModBySlug(cmd.Context(), arg)
	if err != nil {
		return 0, nil, keyError(what, err)
	}
	return mod.ID, &mod, nil
}

func init() {
	rootCmd.AddCommand(installCmd)
}
