/*
Copyright © 2023 Massimo Triassi <contact@triassi.ca>
*/
package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/m-triassi/wowforge-cli/internal/state"
	"github.com/m-triassi/wowforge-cli/internal/ui"
	"github.com/m-triassi/wowforge-cli/pkg/curseforge"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Check your setup for problems",
	Long: `Checks the config file, the AddOns folder, the flavor, the API key, and the tracked addons,
and suggests a fix for each problem found. It changes nothing.

Exits with code 1 if any check is an error.`,
	Args: cobra.NoArgs,
	// Run even when the config file cannot be parsed, so that is reported
	// as a check instead of stopping the command.
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error { return nil },
	RunE: func(cmd *cobra.Command, args []string) error {
		d := &doctor{p: ui.New(cmd.OutOrStdout(), cmd.ErrOrStderr()), cmd: cmd}

		addons := d.checkConfig()
		if configErr == nil {
			installPath := d.checkInstall()
			d.checkFlavor(installPath)
			d.checkAPIKey()
			d.checkAddons(addons, installPath)
		} else {
			// Every other setting comes from the file that failed to parse,
			// so checking them would only report misleading problems.
			d.info("other checks skipped until the config file can be read")
		}

		switch {
		case d.errors > 0 || d.warnings > 0:
			d.p.Line("Your setup has %s and %s.", ui.Plural(d.warnings, "warning"), ui.Plural(d.errors, "error"))
		default:
			d.p.Line("Your setup is ready.")
		}
		if d.errors > 0 {
			return errReported
		}
		return nil
	},
}

// doctor prints check results and counts problems.
type doctor struct {
	p                *ui.Printer
	cmd              *cobra.Command
	warnings, errors int
}

func (d *doctor) ok(format string, a ...any)   { d.p.Status(ui.LevelOK, format, a...) }
func (d *doctor) info(format string, a ...any) { d.p.Status(ui.LevelInfo, format, a...) }

func (d *doctor) warn(fix, format string, a ...any) {
	d.warnings++
	d.p.Status(ui.LevelWarn, format, a...)
	d.fix(fix)
}

func (d *doctor) fail(fix, format string, a ...any) {
	d.errors++
	d.p.Status(ui.LevelError, format, a...)
	d.fix(fix)
}

func (d *doctor) fix(fix string) {
	if fix != "" {
		d.p.Line("       Fix: %s", fix)
	}
}

// checkConfig is check 1: the config file exists and parses, and its schema
// is 2. It returns the tracked addons, or nil when they cannot be read.
func (d *doctor) checkConfig() map[int]state.Addon {
	d.p.Header("Config")
	path := viper.ConfigFileUsed()
	if configErr != nil {
		d.fail("fix the JSON by hand, or move the file away and run wowforge-cli set again", "%s: %v", path, configErr)
		return nil
	}
	if _, err := os.Stat(path); err != nil {
		d.fail(`run wowforge-cli set --install "<path to Interface/AddOns>"`, "config file %s does not exist", path)
		return nil
	}
	switch schema := viper.GetInt("schema"); {
	case schema == state.SchemaVersion:
		d.ok("%s (schema %d)", path, schema)
	case schema > state.SchemaVersion:
		d.fail("upgrade wowforge-cli", "%s uses schema %d, which this version cannot read", path, schema)
		return nil
	case !viper.IsSet("addons"):
		// Written by "set" before any addon was installed: nothing to convert.
		d.ok("%s (no addons saved yet)", path)
	default:
		d.warn("run any command that saves addons (install, upgrade, pin) to convert it",
			"%s uses an older format (schema %d)", path, schema)
	}

	addons, err := state.Load()
	if err != nil {
		d.fail("fix the \"addons\" entry in the config file by hand", "could not read tracked addons: %v", err)
		return nil
	}
	return addons
}

// checkInstall is check 2: install is set, is a writable directory, and
// ends in Interface/AddOns. It returns the path when it is usable.
func (d *doctor) checkInstall() string {
	d.p.Header("AddOns folder")
	path := viper.GetString("install")
	setFix := `run wowforge-cli set --install "<path to Interface/AddOns>"`
	if path == "" {
		d.fail(setFix, "the install path is not set")
		return ""
	}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		d.fail(setFix, "%s does not exist", path)
		return ""
	case err != nil:
		d.fail(setFix, "%s cannot be read: %v", path, err)
		return ""
	case !info.IsDir():
		d.fail(setFix, "%s is not a folder", path)
		return ""
	}

	probe, err := os.CreateTemp(path, ".wowforge-doctor-*")
	if err != nil {
		d.fail("make the folder writable for your user", "%s is not writable: %v", path, err)
		return ""
	}
	probe.Close()
	os.Remove(probe.Name())
	d.ok("%s is a writable folder", path)

	if !strings.HasSuffix(strings.ToLower(filepath.ToSlash(filepath.Clean(path))), "interface/addons") {
		d.warn(setFix, "%s does not end in Interface/AddOns, so the game may not load addons from it", path)
	}
	return path
}

// checkFlavor is check 3: flavor is known and fits the install path. Only
// clear mismatches are reported: a _retail_ path with another flavor, a
// _forever_ path with another flavor, a _classic_era_ path with a flavor
// other than classic, or a classic path with retail.
func (d *doctor) checkFlavor(installPath string) {
	d.p.Header("Flavor")
	flavor := viper.GetString("flavor")
	setFix := fmt.Sprintf("run wowforge-cli set --flavor <%s>", strings.ReplaceAll(flavorChoices(), ", ", "|"))
	switch {
	case flavor == "":
		d.warn(setFix, "no flavor is set, so files for any flavor can be installed")
		return
	case curseforge.Flavors[flavor] == 0:
		d.fail(setFix, "%q is not a known flavor", flavor)
		return
	}
	d.ok("%s", flavor)

	path := strings.ToLower(filepath.ToSlash(installPath))
	switch {
	case strings.Contains(path, "/_retail_/") && flavor != "retail":
		d.warn("run wowforge-cli set --flavor retail", "the install path is a retail folder (_retail_) but the flavor is %s", flavor)
	case strings.Contains(path, "/_forever_/") && flavor != "forever":
		d.warn("run wowforge-cli set --flavor forever", "the install path is a WoW Forever folder (_forever_) but the flavor is %s", flavor)
	case strings.Contains(path, "/_classic_era_/") && flavor != "classic":
		d.warn("run wowforge-cli set --flavor classic", "the install path is a Classic Era folder (_classic_era_) but the flavor is %s", flavor)
	case (strings.Contains(path, "/_classic_") || strings.Contains(path, "/_anniversary_/")) && flavor == "retail":
		d.warn(setFix, "the install path is a classic folder but the flavor is retail")
	}
}

// checkAPIKey is check 4: whether a key is set (info only), and if so, one
// Core API call to confirm it works.
func (d *doctor) checkAPIKey() {
	d.p.Header("CurseForge API key")
	if viper.GetString("api-key") == "" {
		d.info("no API key is set; search, info, list --refresh, and installing by slug are unavailable")
		d.fix("get a key at https://console.curseforge.com, then run wowforge-cli set --api-key <key>")
		return
	}
	_, err := newCoreClient().GetMod(d.cmd.Context(), 61284)
	switch {
	case errors.Is(err, curseforge.ErrInvalidAPIKey):
		d.fail("create a new key at https://console.curseforge.com, then run wowforge-cli set --api-key <key>", "CurseForge rejected the API key")
	case err != nil:
		d.warn("check your network connection and try again", "could not check the API key: %v", err)
	default:
		d.ok("CurseForge accepted the API key")
	}
}

// checkAddons covers checks 5 to 8: missing folders, folders no tracked
// addon owns, shared folders, and entries without a recorded version.
func (d *doctor) checkAddons(addons map[int]state.Addon, installPath string) {
	d.p.Header("Tracked addons")
	if addons == nil {
		d.info("skipped because the tracked addons could not be read")
		return
	}
	if len(addons) == 0 {
		d.ok("no addons are tracked")
		return
	}
	ids := state.SortedIDs(addons)

	// 5. Recorded folders missing on disk.
	if installPath != "" {
		missingAny := false
		for _, id := range ids {
			var missing []string
			for _, folder := range addons[id].Folders {
				if _, err := os.Stat(filepath.Join(installPath, folder)); err != nil {
					missing = append(missing, folder)
				}
			}
			if len(missing) > 0 {
				missingAny = true
				d.warn(fmt.Sprintf("run wowforge-cli reinstall %d", id), "%s is missing %s: %s",
					errorLabel(id, addons[id]), ui.Plural(len(missing), "folder"), strings.Join(missing, ", "))
			}
		}
		if !missingAny {
			d.ok("every recorded folder is present (%s)", ui.Plural(len(addons), "addon"))
		}
	}

	// 6. Folders no tracked addon owns, other than Blizzard's own.
	if installPath != "" {
		owned := map[string]bool{}
		for _, a := range addons {
			for _, folder := range a.Folders {
				owned[folder] = true
			}
		}
		entries, err := os.ReadDir(installPath)
		if err != nil {
			d.warn("", "could not list %s: %v", installPath, err)
		} else {
			var untracked []string
			for _, e := range entries {
				name := e.Name()
				if e.IsDir() && !owned[name] && !strings.HasPrefix(name, "Blizzard_") && !strings.HasPrefix(name, ".") {
					untracked = append(untracked, name)
				}
			}
			if len(untracked) > 0 {
				d.warn("install them with wowforge-cli install <id> so they are tracked, or delete them",
					"%s in the AddOns folder %s not tracked: %s", ui.Plural(len(untracked), "folder"), isAre(len(untracked)), strings.Join(untracked, ", "))
			} else {
				d.ok("every folder in the AddOns folder is tracked")
			}
		}
	}

	// 7. Folders shared by more than one tracked addon.
	shared := map[string][]string{}
	for _, id := range ids {
		for _, folder := range addons[id].Folders {
			shared[folder] = append(shared[folder], addons[id].Label(id))
		}
	}
	var sharedFolders []string
	for folder, users := range shared {
		if len(users) > 1 {
			sharedFolders = append(sharedFolders, folder)
		}
	}
	sort.Strings(sharedFolders)
	for _, folder := range sharedFolders {
		d.info("%s is shared by %s; it is kept until the last of them is uninstalled", folder, strings.Join(shared[folder], ", "))
	}

	// 8. Entries tracked before versions were recorded.
	var legacy []string
	for _, id := range ids {
		if addons[id].FileID == 0 {
			legacy = append(legacy, errorLabel(id, addons[id]))
		}
	}
	if len(legacy) > 0 {
		d.warn("run wowforge-cli upgrade to record their versions", "%s %s no recorded version: %s",
			ui.Plural(len(legacy), "addon"), hasHave(len(legacy)), strings.Join(legacy, ", "))
	} else {
		d.ok("every addon has a recorded version")
	}
}

func isAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

func hasHave(n int) string {
	if n == 1 {
		return "has"
	}
	return "have"
}

func init() {
	rootCmd.AddCommand(doctorCmd)
}
