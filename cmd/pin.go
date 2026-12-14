/*
Copyright © 2023 Massimo Triassi <contact@triassi.ca>
*/
package cmd

import (
	"github.com/m-triassi/wowforge-cli/internal/state"
	"github.com/m-triassi/wowforge-cli/internal/ui"
	"github.com/spf13/cobra"
)

var pinCmd = &cobra.Command{
	Use:   "pin <id>...",
	Short: "Hold addons at their installed version",
	Long: `Pinned addons are left out of "upgrade" with no arguments. Naming a pinned addon, as in
"upgrade <id>", still upgrades it.`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return setPinned(cmd, args, true)
	},
}

var unpinCmd = &cobra.Command{
	Use:   "unpin <id>...",
	Short: "Let pinned addons upgrade again",
	Args:  cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return setPinned(cmd, args, false)
	},
}

func setPinned(cmd *cobra.Command, args []string, pinned bool) error {
	ids, err := parseIDs(args)
	if err != nil {
		return err
	}
	addons, err := state.Load()
	if err != nil {
		return err
	}
	p := ui.New(cmd.OutOrStdout(), cmd.ErrOrStderr())

	verb, done := "Pinned", "pinned"
	if !pinned {
		verb, done = "Unpinned", "not pinned"
	}

	failed := 0
	changed := false
	for _, id := range ids {
		entry, ok := addons[id]
		if !ok {
			p.Error("addon %d is not installed", id)
			failed++
			continue
		}
		if entry.Pinned == pinned {
			p.Warn("%s is already %s", errorLabel(id, entry), done)
			continue
		}
		entry.Pinned = pinned
		addons[id] = entry
		changed = true
		p.Line("%s %s", verb, errorLabel(id, entry))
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
}

func init() {
	rootCmd.AddCommand(pinCmd)
	rootCmd.AddCommand(unpinCmd)
}
