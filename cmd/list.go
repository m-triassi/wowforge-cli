/*
Copyright © 2023 Massimo Triassi <contact@triassi.ca>
*/
package cmd

import (
	"fmt"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/m-triassi/wowforge-cli/internal/state"
	"github.com/m-triassi/wowforge-cli/internal/ui"
	"github.com/m-triassi/wowforge-cli/pkg/curseforge"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var (
	listJSON    bool
	listRefresh bool
)

// unknownName is shown for addons tracked before folders were recorded.
const unknownName = "(unknown, run upgrade)"

var listCmd = &cobra.Command{
	Use:     "list",
	Aliases: []string{"ls"},
	Short:   "List installed addons",
	Long: `Lists tracked addons with their ID, name, installed version, and whether they are pinned,
sorted by name. It works offline: names come from the addons' TOC files.

With --refresh and an API key set, CurseForge's own addon names are fetched in one request
and saved.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		addons, err := state.Load()
		if err != nil {
			return err
		}
		p := ui.New(cmd.OutOrStdout(), cmd.ErrOrStderr())

		if listRefresh && viper.GetString("api-key") == "" {
			return keyError(`"list --refresh"`, curseforge.ErrNoAPIKey)
		}

		changed := state.Backfill(addons, viper.GetString("install"))
		if listRefresh && len(addons) > 0 {
			mods, err := newCoreClient().GetMods(cmd.Context(), state.SortedIDs(addons))
			if err != nil {
				return keyError(`"list --refresh"`, err)
			}
			for _, mod := range mods {
				entry, ok := addons[mod.ID]
				if !ok {
					continue
				}
				if entry.RefreshName(mod.Name, state.SourceAPI) {
					changed = true
				}
				if mod.Slug != "" && entry.Slug != mod.Slug {
					entry.Slug = mod.Slug
					changed = true
				}
				addons[mod.ID] = entry
			}
		}
		if changed {
			if err := state.Save(addons); err != nil {
				return err
			}
		}

		if listJSON {
			rows := []addonJSON{}
			for _, id := range state.SortedIDs(addons) {
				rows = append(rows, addonJSON{ID: id, Addon: addons[id]})
			}
			return printJSON(cmd.OutOrStdout(), rows)
		}

		if len(addons) == 0 {
			p.Line("No addons installed. Try \"wowforge-cli search <term>\".")
			return nil
		}

		ids := state.SortedIDs(addons)
		sort.SliceStable(ids, func(i, j int) bool {
			return strings.ToLower(listName(addons[ids[i]])) < strings.ToLower(listName(addons[ids[j]]))
		})
		w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
		fmt.Fprintln(w, "ID\tNAME\tVERSION\tPINNED")
		for _, id := range ids {
			entry := addons[id]
			pinned := ""
			if entry.Pinned {
				pinned = "yes"
			}
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\n", id, listName(entry), installedVersion(entry), pinned)
		}
		return w.Flush()
	},
}

// listName is the name shown by list.
func listName(a state.Addon) string {
	if a.Name == "" {
		return unknownName
	}
	return a.Name
}

func init() {
	listCmd.Flags().BoolVar(&listJSON, "json", false, "print the addons as JSON")
	listCmd.Flags().BoolVar(&listRefresh, "refresh", false, "fetch CurseForge's addon names (needs an API key)")
	rootCmd.AddCommand(listCmd)
}
