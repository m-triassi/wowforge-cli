/*
Copyright © 2023 Massimo Triassi <contact@triassi.ca>
*/
package cmd

import (
	"errors"
	"fmt"

	"github.com/m-triassi/wowforge-cli/internal/state"
	"github.com/m-triassi/wowforge-cli/internal/ui"
	"github.com/spf13/cobra"
)

var upgradeDryRun bool

var upgradeCmd = &cobra.Command{
	Use:     "upgrade [id...]",
	Aliases: []string{"update"},
	Short:   "Upgrade outdated addons",
	Long: `Checks tracked addons for a newer file compatible with your flavor, lists what will change,
then downloads and installs only the addons that are out of date.

With no arguments, every tracked addon except pinned ones is upgraded. Naming an addon
upgrades it even when it is pinned. With --dry-run, nothing changes; the output is the same
as "outdated".`,
	Example: `  wowforge-cli upgrade
  wowforge-cli upgrade 61284
  wowforge-cli upgrade --dry-run`,
	RunE: func(cmd *cobra.Command, args []string) error {
		named, err := parseIDs(args)
		if err != nil {
			return err
		}
		addons, err := state.Load()
		if err != nil {
			return err
		}
		for _, id := range named {
			if _, ok := addons[id]; !ok {
				return fmt.Errorf("addon %d is not installed", id)
			}
		}

		p := ui.New(cmd.OutOrStdout(), cmd.ErrOrStderr())
		if len(addons) == 0 {
			p.Line("No addons are tracked. Install one with \"wowforge-cli install <id|slug>\".")
			return nil
		}
		ids := named
		if len(ids) == 0 {
			ids = state.SortedIDs(addons)
		}

		client := newClient()
		if upgradeDryRun {
			return printOutdated(cmd, p, checkAddons(client, addons, ids), false)
		}

		dest, err := installDir()
		if err != nil {
			return err
		}

		// Pass 1: check. Checking makes one request per addon, so say so
		// before the pause.
		p.Header("Checking %s for updates", ui.Plural(len(ids), "addon"))
		var plan []download
		var pinned []checkResult
		upToDate, skipped, failed := 0, 0, 0
		for _, r := range checkAddons(client, addons, ids) {
			switch {
			case errors.Is(r.err, errNoCompatibleFile):
				p.Warn("%s has no file for the configured flavor, skipping", errorLabel(r.id, r.entry))
				skipped++
			case r.err != nil:
				p.Error("%s: %v", errorLabel(r.id, r.entry), r.err)
				failed++
			case !r.outdated():
				upToDate++
				if len(named) > 0 {
					p.Warn("%s %s is already up to date", displayName(r.id, r.entry), installedVersion(r.entry))
				}
			case r.entry.Pinned && len(named) == 0:
				pinned = append(pinned, r)
			default:
				plan = append(plan, download{id: r.id, file: r.file})
			}
		}

		// Pass 2: show the plan and the pinned addons left out.
		if len(plan) > 0 {
			p.Header("Upgrading %d outdated %s:", len(plan), pluralWord(len(plan), "addon"))
			for _, d := range plan {
				entry := addons[d.id]
				p.Line("%s %s -> %s", displayName(d.id, entry), installedVersion(entry), versionOf(d.file))
			}
		}
		if len(pinned) > 0 {
			p.Warn("not upgrading %d pinned %s:", len(pinned), pluralWord(len(pinned), "addon"))
			for _, r := range pinned {
				p.Line("%s %s", displayName(r.id, r.entry), installedVersion(r.entry))
			}
		}

		if len(plan) == 0 && failed == 0 && skipped == 0 {
			if len(named) == 0 {
				p.Line("%s", upToDateMessage(upToDate))
			}
			return nil
		}

		// Pass 3: fetch every download, then install what arrived.
		upgraded := 0
		if len(plan) > 0 {
			label := func(id int) string { return errorLabel(id, addons[id]) }
			fetched, fetchFailed, err := fetchAll(cmd.Context(), p, client, plan, label)
			if err != nil {
				return err
			}
			failed += fetchFailed

			var installed []int
			for _, d := range fetched {
				entry, err := installDownloaded(p, client, dest, addons, d.id, d.file, addons[d.id])
				if err != nil {
					p.Error("%s: %v", errorLabel(d.id, addons[d.id]), err)
					failed++
					continue
				}
				addons[d.id] = entry
				installed = append(installed, d.id)
				upgraded++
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

		summary := fmt.Sprintf("Upgraded %d, up to date %d, pinned %d, failed %d", upgraded, upToDate, len(pinned), failed)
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

func init() {
	upgradeCmd.Flags().BoolVar(&upgradeDryRun, "dry-run", false, "show what would be upgraded without changing anything")
	rootCmd.AddCommand(upgradeCmd)
}
