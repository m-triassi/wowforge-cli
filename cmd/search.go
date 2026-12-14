/*
Copyright © 2023 Massimo Triassi <contact@triassi.ca>
*/
package cmd

import (
	"fmt"
	"math"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/m-triassi/wowforge-cli/internal/state"
	"github.com/m-triassi/wowforge-cli/internal/ui"
	"github.com/m-triassi/wowforge-cli/pkg/curseforge"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var (
	searchFlavor string
	searchLimit  int
	searchJSON   bool
)

var searchCmd = &cobra.Command{
	Use:   "search <term>",
	Short: "Search CurseForge for addons",
	Long: `Searches CurseForge for addons whose name or author matches the term, most popular first.
Results are limited to your configured flavor; use --flavor to pick another, or
--flavor any to search every flavor.

Needs a CurseForge API key (wowforge-cli set --api-key <key>).`,
	Example: `  wowforge-cli search details
  wowforge-cli search "boss mods" --flavor classic --limit 5`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		term := strings.Join(args, " ")
		if searchLimit < 1 || searchLimit > curseforge.MaxPageSize {
			return fmt.Errorf("--limit must be between 1 and %d, got %d", curseforge.MaxPageSize, searchLimit)
		}
		flavor := viper.GetString("flavor")
		if cmd.Flags().Changed("flavor") {
			flavor = searchFlavor
		}
		if flavor == "" {
			flavor = "any"
		}
		if _, ok := curseforge.Flavors[flavor]; !ok && flavor != "any" {
			return fmt.Errorf("invalid flavor %q, choose one of: %s, any", flavor, flavorChoices())
		}

		addons, err := state.Load()
		if err != nil {
			return err
		}
		result, err := newCoreClient().SearchMods(cmd.Context(), curseforge.SearchOptions{Term: term, Flavor: flavor, Limit: searchLimit})
		if err != nil {
			return keyError(`"search"`, err)
		}

		if searchJSON {
			rows := make([]modJSON, len(result.Mods))
			for i, mod := range result.Mods {
				rows[i] = newModJSON(mod, addons)
			}
			return printJSON(cmd.OutOrStdout(), rows)
		}

		p := ui.New(cmd.OutOrStdout(), cmd.ErrOrStderr())
		if len(result.Mods) == 0 {
			p.Line("No addons match %q for flavor %s.", term, flavor)
			return nil
		}
		w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
		fmt.Fprintln(w, "ID\tNAME\tDOWNLOADS\tUPDATED\tINSTALLED")
		for _, mod := range result.Mods {
			installed := ""
			if _, ok := addons[mod.ID]; ok {
				installed = ui.CheckMark
			}
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\n", mod.ID, mod.Name, compactCount(mod.DownloadCount), mod.DateModified.Format(time.DateOnly), installed)
		}
		return w.Flush()
	},
}

// modJSON is the --json shape for a CurseForge addon in search and info.
type modJSON struct {
	ID            int       `json:"id"`
	Name          string    `json:"name"`
	Slug          string    `json:"slug"`
	Summary       string    `json:"summary"`
	WebsiteURL    string    `json:"website_url"`
	Authors       []string  `json:"authors"`
	DownloadCount int64     `json:"download_count"`
	DateModified  time.Time `json:"date_modified"`
	Flavors       []string  `json:"flavors"`
	Installed     bool      `json:"installed"`
}

func newModJSON(mod curseforge.Mod, addons map[int]state.Addon) modJSON {
	_, installed := addons[mod.ID]
	flavors := mod.FlavorNames()
	if flavors == nil {
		flavors = []string{}
	}
	return modJSON{
		ID: mod.ID, Name: mod.Name, Slug: mod.Slug, Summary: mod.Summary,
		WebsiteURL: mod.Links.WebsiteURL, Authors: authorNames(mod),
		DownloadCount: mod.DownloadCount, DateModified: mod.DateModified,
		Flavors: flavors, Installed: installed,
	}
}

func authorNames(mod curseforge.Mod) []string {
	names := make([]string, len(mod.Authors))
	for i, a := range mod.Authors {
		names[i] = a.Name
	}
	return names
}

// compactCount formats a download count in compact form: 950, 12.4K, 378.6M,
// 1.2B. A trailing ".0" is dropped.
func compactCount(n int64) string {
	value := float64(n)
	unit := ""
	for _, next := range []string{"K", "M", "B"} {
		if math.Round(value*10)/10 < 1000 {
			break
		}
		value /= 1000
		unit = next
	}
	if unit == "" {
		return fmt.Sprintf("%d", n)
	}
	text := fmt.Sprintf("%.1f", value)
	return strings.TrimSuffix(text, ".0") + unit
}

func init() {
	searchCmd.Flags().StringVar(&searchFlavor, "flavor", "", `flavor to search, or "any" (default: the configured flavor)`)
	searchCmd.Flags().IntVar(&searchLimit, "limit", curseforge.DefaultSearchLimit, fmt.Sprintf("number of results, 1 to %d", curseforge.MaxPageSize))
	searchCmd.Flags().BoolVar(&searchJSON, "json", false, "print the results as JSON")
	rootCmd.AddCommand(searchCmd)
}
