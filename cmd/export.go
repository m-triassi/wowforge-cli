/*
Copyright © 2023 Massimo Triassi <contact@triassi.ca>
*/
package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/m-triassi/wowforge-cli/internal/state"
	"github.com/m-triassi/wowforge-cli/internal/ui"
	"github.com/spf13/cobra"
)

// exportEntry is one addon in an export file.
type exportEntry struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Pinned bool   `json:"pinned"`
}

var exportCmd = &cobra.Command{
	Use:   "export [file]",
	Short: "Save the list of tracked addons to a file",
	Long: `Writes the tracked addons as a JSON list of {"id", "name", "pinned"} to the file, or to
standard output when no file is given. Use "import" to install the same addons on another
machine or in another game flavor.`,
	Example: `  wowforge-cli export addons.json
  wowforge-cli export > addons.json`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		addons, err := state.Load()
		if err != nil {
			return err
		}
		entries := []exportEntry{}
		for _, id := range state.SortedIDs(addons) {
			entries = append(entries, exportEntry{ID: id, Name: addons[id].Name, Pinned: addons[id].Pinned})
		}

		if len(args) == 0 {
			return printJSON(cmd.OutOrStdout(), entries)
		}
		var buf bytes.Buffer
		if err := printJSON(&buf, entries); err != nil {
			return err
		}
		if err := os.WriteFile(args[0], buf.Bytes(), 0o644); err != nil {
			return fmt.Errorf("could not write %s: %w", args[0], err)
		}
		ui.New(cmd.OutOrStdout(), cmd.ErrOrStderr()).Line("Exported %s to %s.", ui.Plural(len(entries), "addon"), args[0])
		return nil
	},
}

var importCmd = &cobra.Command{
	Use:   "import <file>",
	Short: "Install the addons listed in an export file",
	Long: `Installs every addon in a file written by "export" that is not already tracked, and pins
the ones marked "pinned". Addons that are already tracked are left as they are. One failing
addon does not stop the others; a summary is printed at the end.`,
	Example: `  wowforge-cli import addons.json`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		entries, err := readExport(args[0])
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

		if len(entries) == 0 {
			p.Line("No addons are listed in %s.", args[0])
			return nil
		}

		var wanted []exportEntry
		alreadyInstalled := 0
		for _, e := range entries {
			if _, tracked := addons[e.ID]; tracked {
				alreadyInstalled++
				continue
			}
			wanted = append(wanted, e)
		}
		if len(wanted) == 0 {
			p.Line("Nothing to import: all %s in %s %s already installed.", ui.Plural(len(entries), "addon"), args[0], isAre(len(entries)))
			return nil
		}

		p.Header("Installing %d %s:", len(wanted), pluralWord(len(wanted), "addon"))
		for _, e := range wanted {
			name := e.Name
			if name == "" {
				name = fmt.Sprintf("addon %d", e.ID)
			}
			p.Line("%d %s", e.ID, name)
		}

		client := newClient()
		names := map[int]exportEntry{}
		var plan []download
		failed, skipped := 0, 0
		for _, e := range wanted {
			names[e.ID] = e
			file, err := latestFile(client, e.ID)
			switch {
			case errors.Is(err, errNoCompatibleFile):
				p.Warn("addon %d has no file for the configured flavor, skipping", e.ID)
				skipped++
			case err != nil:
				p.Error("addon %d: %v", e.ID, err)
				failed++
			default:
				plan = append(plan, download{id: e.ID, file: file})
			}
		}

		installed := 0
		if len(plan) > 0 {
			label := func(id int) string { return fmt.Sprintf("addon %d", id) }
			fetched, fetchFailed, err := fetchAll(cmd.Context(), p, client, plan, label)
			if err != nil {
				return err
			}
			failed += fetchFailed

			var ids []int
			for _, d := range fetched {
				entry, err := installDownloaded(p, client, dest, addons, d.id, d.file, state.Addon{Pinned: names[d.id].Pinned})
				if err != nil {
					p.Error("addon %d: %v", d.id, err)
					failed++
					continue
				}
				addons[d.id] = entry
				ids = append(ids, d.id)
				installed++
				if err := state.Save(addons); err != nil {
					return err
				}
			}
			if refreshAPINames(cmd.Context(), p, addons, ids) {
				if err := state.Save(addons); err != nil {
					return err
				}
			}
		}

		summary := fmt.Sprintf("Installed %d, already installed %d, failed %d", installed, alreadyInstalled, failed)
		if skipped > 0 {
			summary += fmt.Sprintf(", skipped %d", skipped)
		}
		p.Line("%s", summary)
		if failed > 0 {
			return errReported
		}
		return nil
	},
}

// readExport reads and validates an export file, dropping duplicate IDs.
func readExport(path string) ([]exportEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("could not read %s: %w", path, err)
	}
	var entries []exportEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("%s is not an export file (a JSON list of {\"id\", \"name\", \"pinned\"}): %w", path, err)
	}
	var unique []exportEntry
	seen := map[int]bool{}
	for i, e := range entries {
		if e.ID <= 0 {
			return nil, fmt.Errorf("%s: entry %d has no valid \"id\"", path, i+1)
		}
		if !seen[e.ID] {
			seen[e.ID] = true
			unique = append(unique, e)
		}
	}
	return unique, nil
}

func init() {
	rootCmd.AddCommand(exportCmd)
	rootCmd.AddCommand(importCmd)
}
