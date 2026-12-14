/*
Copyright © 2023 Massimo Triassi <contact@triassi.ca>
*/
package cmd

import (
	"github.com/m-triassi/wowforge-cli/internal/state"
	"github.com/m-triassi/wowforge-cli/internal/ui"
	"github.com/spf13/cobra"
)

var reinstallCmd = &cobra.Command{
	Use:   "reinstall <id>...",
	Short: "Uninstall and install addons again from their newest file",
	Long: `Downloads the newest compatible file of each addon, deletes its folders (keeping folders
another tracked addon uses), and installs the new file. Pinned addons stay pinned.

The download happens first, so an addon whose download fails is left as it was.`,
	Example: `  wowforge-cli reinstall 61284`,
	Args:    cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ids, err := parseIDs(args)
		if err != nil {
			return err
		}
		dest, err := installDir()
		if err != nil {
			return err
		}
		addons, err := state.Load()
		if err != nil {
			return err
		}
		p := ui.New(cmd.OutOrStdout(), cmd.ErrOrStderr())

		client := newClient()
		var plan []download
		failed := 0
		for _, id := range ids {
			entry, ok := addons[id]
			if !ok {
				p.Error("addon %d is not installed", id)
				failed++
				continue
			}
			file, err := latestFile(client, id)
			if err != nil {
				p.Error("%s: %v", errorLabel(id, entry), err)
				failed++
				continue
			}
			plan = append(plan, download{id: id, file: file})
		}

		if len(plan) > 0 {
			label := func(id int) string { return errorLabel(id, addons[id]) }
			fetched, fetchFailed, err := fetchAll(cmd.Context(), p, client, plan, label)
			if err != nil {
				return err
			}
			failed += fetchFailed

			var installed []int
			for _, d := range fetched {
				entry := addons[d.id]
				remove, kept := splitShared(addons, d.id, entry.Folders)
				p.Header("Uninstalling %s (%s)", displayName(d.id, entry), ui.Plural(len(remove), "folder"))
				if err := deleteFolders(dest, remove); err != nil {
					p.Error("%s: %v", errorLabel(d.id, entry), err)
					failed++
					continue
				}
				printKept(p, kept)

				updated, err := installDownloaded(p, client, dest, addons, d.id, d.file, entry)
				if err != nil {
					p.Error("%s: %v", errorLabel(d.id, entry), err)
					failed++
					// Its folders are gone; mark it so "upgrade" installs it again.
					entry.FileID = 0
					addons[d.id] = entry
				} else {
					addons[d.id] = updated
					installed = append(installed, d.id)
				}
				if err := state.Save(addons); err != nil {
					return err
				}
			}
			if refreshAPINames(cmd.Context(), p, addons, installed) {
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

func init() {
	rootCmd.AddCommand(reinstallCmd)
}
