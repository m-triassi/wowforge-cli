/*
Copyright © 2023 Massimo Triassi <contact@triassi.ca>
*/
package cmd

import (
	"errors"
	"fmt"
	"text/tabwriter"

	"github.com/m-triassi/wowforge-cli/internal/state"
	"github.com/m-triassi/wowforge-cli/internal/ui"
	"github.com/spf13/cobra"
)

var outdatedJSON bool

var outdatedCmd = &cobra.Command{
	Use:   "outdated",
	Short: "List addons with a newer compatible file",
	Long: `Checks every tracked addon for a newer file compatible with your flavor and lists the
ones that are out of date. Pinned addons are listed with "(pinned)". Addons tracked before
versions were recorded show "unknown" as the installed version.

Nothing is downloaded or changed. No API key is needed.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		addons, err := state.Load()
		if err != nil {
			return err
		}
		p := ui.New(cmd.OutOrStdout(), cmd.ErrOrStderr())
		if len(addons) == 0 && !outdatedJSON {
			p.Line("No addons installed. Try \"wowforge-cli search <term>\".")
			return nil
		}
		results := checkAddons(newClient(), addons, state.SortedIDs(addons))
		return printOutdated(cmd, p, results, outdatedJSON)
	},
}

// outdatedEntry is the --json shape for one outdated addon: the saved entry,
// its ID, and the newest compatible file.
type outdatedEntry struct {
	ID int `json:"id"`
	state.Addon
	LatestFileID   int    `json:"latest_file_id"`
	LatestVersion  string `json:"latest_version"`
	LatestFileName string `json:"latest_file_name"`
}

// printOutdated prints the outdated table (or JSON) for checked addons.
// Problems print as warnings or errors; any failed check makes it return
// errReported so the exit code is 1. "upgrade --dry-run" uses it too.
func printOutdated(cmd *cobra.Command, p *ui.Printer, results []checkResult, asJSON bool) error {
	failed := 0
	rows := []outdatedEntry{}
	for _, r := range results {
		switch {
		case errors.Is(r.err, errNoCompatibleFile):
			p.Warn("%s has no file for the configured flavor", errorLabel(r.id, r.entry))
		case r.err != nil:
			p.Error("%s: %v", errorLabel(r.id, r.entry), r.err)
			failed++
		case r.outdated():
			rows = append(rows, outdatedEntry{
				ID: r.id, Addon: r.entry,
				LatestFileID: r.file.Id, LatestVersion: versionOf(r.file), LatestFileName: r.file.Filename,
			})
		}
	}

	switch {
	case asJSON:
		if err := printJSON(cmd.OutOrStdout(), rows); err != nil {
			return err
		}
	case len(rows) == 0 && failed == 0:
		p.Line("%s", upToDateMessage(len(results)))
	case len(rows) > 0:
		w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
		fmt.Fprintln(w, "ID\tNAME\tINSTALLED\tLATEST")
		for _, row := range rows {
			latest := row.LatestVersion
			if row.Pinned {
				latest += " (pinned)"
			}
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\n", row.ID, displayName(row.ID, row.Addon), installedVersion(row.Addon), latest)
		}
		if err := w.Flush(); err != nil {
			return err
		}
	}

	if failed > 0 {
		return errReported
	}
	return nil
}

func init() {
	outdatedCmd.Flags().BoolVar(&outdatedJSON, "json", false, "print the outdated addons as JSON")
	rootCmd.AddCommand(outdatedCmd)
}
