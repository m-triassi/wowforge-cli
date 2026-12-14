package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Tests for the keyless brew-style commands (spec sections 6.1 to 6.5, 6.9
// to 6.11). Helpers live in upgrade_test.go and uninstall_test.go.

// mkdirs creates root and the named folders inside it.
func mkdirs(t *testing.T, root string, folders ...string) {
	t.Helper()
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, folder := range folders {
		if err := os.MkdirAll(filepath.Join(root, folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestInstall_SeveralAddonsAndAlreadyInstalled(t *testing.T) {
	fakeCurseForge(t, map[int]fakeAddon{
		7: {fileID: 70, version: "1.2.3", folder: "Bagnon", title: "Bagnon"},
		8: {fileID: 80, version: "4.0", folder: "Plater", title: "Plater"},
	})
	config, install := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {
		"8": {"name": "Plater", "file_id": 80, "version": "4.0", "folders": ["Plater"]}
	}}`)

	out, err := runCommand(t, config, "install", "7", "8")
	if err != nil {
		t.Fatalf("install returned an error: %v\n%s", err, out)
	}
	if !strings.Contains(out, `Warning: Plater (8) is already installed. Use "upgrade" or "reinstall".`) {
		t.Errorf("no already-installed warning:\n%s", out)
	}
	if !strings.Contains(out, "==> Fetching 1 download\n") || !strings.Contains(out, "==> Installing Bagnon 1.2.3\n") {
		t.Errorf("Bagnon was not installed:\n%s", out)
	}
	if !exists(filepath.Join(install, "Bagnon", "Bagnon.toc")) {
		t.Error("Bagnon was not unpacked")
	}
}

func TestInstall_WarnsAboutSharedFolders(t *testing.T) {
	fakeCurseForge(t, map[int]fakeAddon{
		7: {fileID: 70, version: "1.0", folder: "Bagnon", title: "Bagnon", extra: []string{"Ace3"}},
	})
	config, _ := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {
		"65387": {"name": "WeakAuras", "file_id": 1, "folders": ["WeakAuras", "Ace3"]}
	}}`)

	out, err := runCommand(t, config, "install", "7")
	if err != nil {
		t.Fatalf("install returned an error: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Warning: folder Ace3 is also used by WeakAuras 65387\n") {
		t.Errorf("no shared-folder warning:\n%s", out)
	}
}

func TestInstall_NoCompatibleFile(t *testing.T) {
	fakeCurseForge(t, map[int]fakeAddon{
		7: {fileID: 70, version: "1.0", folder: "Bagnon", title: "Bagnon"},
	})
	// The fake only serves retail (517) files.
	config, _ := writeConfig(t, `{"schema": 2, "install": "INSTALL", "flavor": "classic", "addons": {}}`)

	out, err := runCommand(t, config, "install", "7")
	if err == nil {
		t.Fatal("install returned no error")
	}
	if !strings.Contains(out, `Error: addon 7: no compatible file for addon 7 and flavor "classic"`) {
		t.Errorf("error does not name the addon and flavor:\n%s", out)
	}
}

func TestUninstall_SeveralKeepFilesAndLegacy(t *testing.T) {
	config, install := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {
		"1": {"name": "One", "folders": ["One", "Ace3"]},
		"2": {"name": "Two", "folders": ["Two", "Ace3"]},
		"3": {"name": "Three", "folders": ["Three"]},
		"4": {"folders": []}
	}}`)
	mkdirs(t, install, "One", "Two", "Three", "Ace3")

	// Removing both users of Ace3 in one command deletes it with the second.
	out, err := runCommand(t, config, "uninstall", "1", "2", "4")
	if err != nil {
		t.Fatalf("uninstall returned an error: %v\n%s", err, out)
	}
	want := "==> Uninstalling One (1 folder)\nKept Ace3 (also used by Two 2)\n==> Uninstalling Two (2 folders)\n"
	if !strings.Contains(out, want) {
		t.Errorf("output =\n%s\nwant it to contain\n%s", out, want)
	}
	if !strings.Contains(out, "Warning: no folders are recorded for addon 4, so nothing was deleted.") {
		t.Errorf("no legacy warning:\n%s", out)
	}
	for _, folder := range []string{"One", "Two", "Ace3"} {
		if exists(filepath.Join(install, folder)) {
			t.Errorf("%s was not deleted", folder)
		}
	}
	saved := savedAddons(t, config)
	if len(saved) != 1 || saved["3"] == nil {
		t.Errorf("saved addons = %v, want only 3", saved)
	}

	out, err = runCommand(t, config, "rm", "3", "--keep-files")
	if err != nil {
		t.Fatalf("rm --keep-files returned an error: %v\n%s", err, out)
	}
	if !exists(filepath.Join(install, "Three")) {
		t.Error("--keep-files deleted the folder")
	}
	if len(savedAddons(t, config)) != 0 {
		t.Error("--keep-files kept tracking the addon")
	}
}

func TestUpgrade_PinnedAddons(t *testing.T) {
	fakeCurseForge(t, map[int]fakeAddon{
		1: {fileID: 11, version: "1.1", folder: "Pinned", title: "Pinned Addon"},
		2: {fileID: 22, version: "2.2", folder: "Free", title: "Free Addon"},
	})
	config, _ := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {
		"1": {"name": "Pinned Addon", "file_id": 10, "version": "1.0", "folders": ["Pinned"], "pinned": true},
		"2": {"name": "Free Addon", "file_id": 21, "version": "2.1", "folders": ["Free"]}
	}}`)

	out, err := runCommand(t, config, "upgrade")
	if err != nil {
		t.Fatalf("upgrade returned an error: %v\n%s", err, out)
	}
	want := "==> Upgrading 1 outdated addon:\nFree Addon 2.1 -> 2.2\nWarning: not upgrading 1 pinned addon:\nPinned Addon 1.0\n"
	if !strings.Contains(out, want) {
		t.Errorf("output =\n%s\nwant it to contain\n%s", out, want)
	}
	if !strings.HasSuffix(out, "Upgraded 1, up to date 0, pinned 1, failed 0\n") {
		t.Errorf("summary wrong:\n%s", out)
	}

	// Naming the pinned addon upgrades it; naming an up-to-date one warns.
	out, err = runCommand(t, config, "upgrade", "1", "2")
	if err != nil {
		t.Fatalf("upgrade 1 2 returned an error: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Warning: Free Addon 2.2 is already up to date\n") {
		t.Errorf("no up-to-date warning for a named addon:\n%s", out)
	}
	if !strings.Contains(out, "Pinned Addon 1.0 -> 1.1\n") || !strings.HasSuffix(out, "Upgraded 1, up to date 1, pinned 0, failed 0\n") {
		t.Errorf("named pinned addon was not upgraded:\n%s", out)
	}
	if saved := savedAddons(t, config)["1"]; saved["file_id"] != float64(11) || saved["pinned"] != true {
		t.Errorf("pinned addon after upgrade = %v, want file 11 and still pinned", saved)
	}
}

func TestUpgrade_RemovesDroppedFolders(t *testing.T) {
	fakeCurseForge(t, map[int]fakeAddon{
		1: {fileID: 11, version: "2.0", folder: "Core", title: "Core Addon"},
	})
	config, install := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {
		"1": {"name": "Core Addon", "file_id": 10, "version": "1.0", "folders": ["Core", "Core_Old", "LibShared"]},
		"2": {"name": "Other", "file_id": 5, "folders": ["Other", "LibShared"]}
	}}`)
	mkdirs(t, install, "Core", "Core_Old", "LibShared", "Other")

	out, err := runCommand(t, config, "upgrade", "1")
	if err != nil {
		t.Fatalf("upgrade returned an error: %v\n%s", err, out)
	}
	if exists(filepath.Join(install, "Core_Old")) {
		t.Error("folder dropped by the new version was not deleted")
	}
	if !exists(filepath.Join(install, "LibShared")) {
		t.Error("dropped folder shared with another addon was deleted")
	}
	if !strings.Contains(out, "Removed Core_Old (not in the new version)\nKept LibShared (also used by Other 2)\n") {
		t.Errorf("output does not report the removed and kept folders:\n%s", out)
	}
}

func TestUpgrade_DryRunChangesNothing(t *testing.T) {
	downloads := fakeCurseForge(t, map[int]fakeAddon{
		1: {fileID: 11, version: "1.1", folder: "One", title: "One"},
	})
	config, _ := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {
		"1": {"name": "One", "file_id": 10, "version": "1.0", "folders": ["One"]}
	}}`)
	before, _ := os.ReadFile(config)

	out, err := runCommand(t, config, "upgrade", "--dry-run")
	if err != nil {
		t.Fatalf("upgrade --dry-run returned an error: %v\n%s", err, out)
	}
	if !strings.Contains(out, "ID   NAME   INSTALLED   LATEST\n1    One    1.0         1.1\n") {
		t.Errorf("dry run does not print the outdated table:\n%s", out)
	}
	if len(*downloads) != 0 {
		t.Errorf("dry run downloaded %v", *downloads)
	}
	if after, _ := os.ReadFile(config); string(after) != string(before) {
		t.Error("dry run changed the config")
	}
}

func TestUpgrade_UntrackedNamedAddon(t *testing.T) {
	config, _ := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {"1": {"name": "One"}}}`)
	if _, err := runCommand(t, config, "upgrade", "99"); err == nil || !strings.Contains(err.Error(), "addon 99 is not installed") {
		t.Errorf("error = %v, want addon 99 is not installed", err)
	}
}

func TestReinstall_KeepsPinnedAndSharedFolders(t *testing.T) {
	downloads := fakeCurseForge(t, map[int]fakeAddon{
		1: {fileID: 10, version: "1.0", folder: "One", title: "One Addon", extra: []string{"Ace3"}},
	})
	config, install := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {
		"1": {"name": "One Addon", "file_id": 10, "version": "1.0", "folders": ["One", "Ace3"], "pinned": true},
		"2": {"name": "Two", "file_id": 3, "folders": ["Two", "Ace3"]}
	}}`)
	mkdirs(t, install, "One", "Ace3", "Two")

	out, err := runCommand(t, config, "reinstall", "1")
	if err != nil {
		t.Fatalf("reinstall returned an error: %v\n%s", err, out)
	}
	if len(*downloads) != 1 {
		t.Errorf("reinstall made %d downloads, want 1 even though the addon is up to date", len(*downloads))
	}
	want := "==> Uninstalling One Addon (1 folder)\nKept Ace3 (also used by Two 2)\n==> Installing One Addon 1.0\n"
	if !strings.Contains(out, want) {
		t.Errorf("output =\n%s\nwant it to contain\n%s", out, want)
	}
	if strings.Contains(out, "Warning: folder Ace3") {
		t.Errorf("reinstall warned about a folder the addon already owned:\n%s", out)
	}
	if savedAddons(t, config)["1"]["pinned"] != true {
		t.Error("reinstall dropped the pin")
	}
}

func TestOutdated_TableAndJSON(t *testing.T) {
	fakeCurseForge(t, map[int]fakeAddon{
		1: {fileID: 11, version: "1.1", folder: "One", title: "One"},
		2: {fileID: 20, version: "2.0", folder: "Two", title: "Two"},
		3: {fileID: 30, version: "3.0", folder: "Three", title: "Three"},
	})
	config, _ := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {
		"1": {"name": "One", "file_id": 10, "version": "1.0", "folders": ["One"], "pinned": true},
		"2": {"name": "Two", "file_id": 20, "version": "2.0", "folders": ["Two"]},
		"3": {"name": "Three", "folders": ["Three"]}
	}}`)

	out, err := runCommand(t, config, "outdated")
	if err != nil {
		t.Fatalf("outdated returned an error: %v\n%s", err, out)
	}
	want := "ID   NAME    INSTALLED   LATEST\n" +
		"1    One     1.0         1.1 (pinned)\n" +
		"3    Three   unknown     3.0\n"
	if out != want {
		t.Errorf("outdated =\n%s\nwant\n%s", out, want)
	}

	out, err = runCommand(t, config, "outdated", "--json")
	if err != nil {
		t.Fatalf("outdated --json returned an error: %v", err)
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("outdated --json is not JSON: %v\n%s", err, out)
	}
	if len(rows) != 2 || rows[0]["id"] != float64(1) || rows[0]["latest_version"] != "1.1" || rows[0]["pinned"] != true {
		t.Errorf("outdated --json = %v", rows)
	}
}

func TestOutdated_AllUpToDate(t *testing.T) {
	fakeCurseForge(t, map[int]fakeAddon{2: {fileID: 20, version: "2.0", folder: "Two", title: "Two"}})
	config, _ := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {"2": {"name": "Two", "file_id": 20, "folders": ["Two"]}}}`)
	out, err := runCommand(t, config, "outdated")
	if err != nil || out != "1 addon is up to date.\n" {
		t.Errorf("outdated = %q, %v", out, err)
	}
}

func TestList_TableJSONAndEmpty(t *testing.T) {
	config, install := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {
		"61284": {"name": "Details! Damage Meter", "file_id": 1, "version": "Details.20261124.15450.172", "folders": ["Details"]},
		"3358": {"name": "deadly Boss Mods", "file_id": 2, "version": "12.1.20", "folders": ["DBM-Core"], "pinned": true},
		"9": {"folders": ["Bagnon"]},
		"5": {"folders": []}
	}}`)
	writeTOCFile(t, install, "Bagnon", "## Title: Bagnon\n")

	out, err := runCommand(t, config, "ls")
	if err != nil {
		t.Fatalf("list returned an error: %v\n%s", err, out)
	}
	// Sorted by name ignoring case; the "(" of the unknown name sorts first.
	want := "ID      NAME                     VERSION                      PINNED\n" +
		"5       (unknown, run upgrade)   unknown                      \n" +
		"9       Bagnon                   unknown                      \n" +
		"3358    deadly Boss Mods         12.1.20                      yes\n" +
		"61284   Details! Damage Meter    Details.20261124.15450.172   \n"
	if out != want {
		t.Errorf("list =\n%q\nwant\n%q", out, want)
	}
	if savedAddons(t, config)["9"]["name"] != "Bagnon" {
		t.Error("the offline name backfill was not saved")
	}

	out, err = runCommand(t, config, "list", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("list --json is not JSON: %v\n%s", err, out)
	}
	if len(rows) != 4 || rows[0]["id"] != float64(5) || rows[3]["id"] != float64(61284) || rows[2]["pinned"] != true {
		t.Errorf("list --json = %v, want 4 entries in ID order", rows)
	}

	empty, _ := writeConfig(t, `{"schema": 2, "addons": {}}`)
	out, _ = runCommand(t, empty, "list")
	if out != "No addons installed. Try \"wowforge-cli search <term>\".\n" {
		t.Errorf("empty list = %q", out)
	}
}

func writeTOCFile(t *testing.T, install, folder, contents string) {
	t.Helper()
	mkdirs(t, install, folder)
	if err := os.WriteFile(filepath.Join(install, folder, folder+".toc"), []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPinAndUnpin(t *testing.T) {
	config, _ := writeConfig(t, `{"schema": 2, "addons": {"1": {"name": "One"}, "2": {"name": "Two", "pinned": true}}}`)

	out, err := runCommand(t, config, "pin", "1", "2", "3")
	if err == nil {
		t.Error("pin of an untracked addon returned no error")
	}
	for _, want := range []string{"Pinned One (1)\n", "Warning: Two (2) is already pinned\n", "Error: addon 3 is not installed\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("pin output does not contain %q:\n%s", want, out)
		}
	}
	if savedAddons(t, config)["1"]["pinned"] != true {
		t.Error("addon 1 was not pinned")
	}

	out, err = runCommand(t, config, "unpin", "2")
	if err != nil || out != "Unpinned Two (2)\n" {
		t.Errorf("unpin = %q, %v", out, err)
	}
	if savedAddons(t, config)["2"]["pinned"] != false {
		t.Error("addon 2 was not unpinned")
	}
}

func TestConfigMasksAPIKey(t *testing.T) {
	config, install := writeConfig(t, `{"schema": 2, "install": "INSTALL", "flavor": "retail", "api-key": "abcdefgh1234", "addons": {"1": {"name": "One"}}}`)

	for _, args := range [][]string{{"config"}, {"set", "--flavor", "retail"}} {
		out, err := runCommand(t, config, args...)
		if err != nil {
			t.Fatalf("%v returned an error: %v", args, err)
		}
		var settings map[string]string
		if err := json.Unmarshal([]byte(out), &settings); err != nil {
			t.Fatalf("%v output is not JSON: %v\n%s", args, err, out)
		}
		if settings["api-key"] != "****1234" || settings["install"] != install || settings["flavor"] != "retail" {
			t.Errorf("%v settings = %v", args, settings)
		}
		if strings.Contains(out, "abcdefgh") || strings.Contains(out, "addons") {
			t.Errorf("%v printed the raw key or the addon list:\n%s", args, out)
		}
	}
}

func TestMaskKey(t *testing.T) {
	for key, want := range map[string]string{"": "", "abc": "****", "abcd": "****", "abcdefgh1234": "****1234"} {
		if got := maskKey(key); got != want {
			t.Errorf("maskKey(%q) = %q, want %q", key, got, want)
		}
	}
}
