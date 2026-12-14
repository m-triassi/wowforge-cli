/*
Copyright © 2023 Massimo Triassi <contact@triassi.ca>
*/
package cmd

import (
	"github.com/m-triassi/wowforge-cli/internal/state"
	"github.com/m-triassi/wowforge-cli/internal/ui"
	"github.com/spf13/cobra"
)

var uninstallKeepFiles bool

var uninstallCmd = &cobra.Command{
	Use:     "uninstall <id>...",
	Aliases: []string{"remove", "rm"},
	Short:   "Uninstall one or more addons and stop tracking them",
	Long: `Deletes each addon's folders from your AddOns folder and stops tracking it. Folders that
another tracked addon also installed (shared libraries such as Ace3) are kept.

With --keep-files, the addon is no longer tracked but its folders are left in place.`,
	Example: `  wowforge-cli uninstall 61284
  wowforge-cli rm 61284 3358 --keep-files`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ids, err := parseIDs(args)
		if err != nil {
			return err
		}
		addons, err := state.Load()
		if err != nil {
			return err
		}
		p := ui.New(cmd.OutOrStdout(), cmd.ErrOrStderr())

		failed := 0
		changed := false
		for _, id := range ids {
			entry, ok := addons[id]
			if !ok {
				p.Error("addon %d is not installed", id)
				failed++
				continue
			}

			switch {
			case uninstallKeepFiles:
				delete(addons, id)
				p.Line("Stopped tracking %s; its folders were left in place.", errorLabel(id, entry))
			case len(entry.Folders) == 0:
				delete(addons, id)
				p.Warn("no folders are recorded for %s, so nothing was deleted. Delete its folders from your AddOns folder by hand.", errorLabel(id, entry))
			default:
				installPath, err := installDir()
				if err != nil {
					return err
				}
				delete(addons, id)
				remove, kept := splitShared(addons, id, entry.Folders)
				p.Header("Uninstalling %s (%s)", displayName(id, entry), ui.Plural(len(remove), "folder"))
				if err := deleteFolders(installPath, remove); err != nil {
					addons[id] = entry
					p.Error("%s: %v", errorLabel(id, entry), err)
					failed++
					continue
				}
				printKept(p, kept)
			}
			changed = true
		}

		if changed {
			if err := state.Save(addons); err != nil {
				return err
			}
		}
		if failed > 0 {
			return errReported
		}
		return nil
	},
}

func init() {
	uninstallCmd.Flags().BoolVar(&uninstallKeepFiles, "keep-files", false, "stop tracking without deleting any folders")
	rootCmd.AddCommand(uninstallCmd)
}
