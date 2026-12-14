package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/spf13/viper"
)

// loadConfig points viper at a temp config file with the given contents.
func loadConfig(t *testing.T, contents string) string {
	t.Helper()
	viper.Reset()
	t.Cleanup(viper.Reset)
	path := filepath.Join(t.TempDir(), ".wowforge-cli.json")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatalf("failed to write config: %v", err)
	}
	viper.SetConfigFile(path)
	if err := viper.ReadInConfig(); err != nil {
		t.Fatalf("failed to read config: %v", err)
	}
	return path
}

func writeTOC(t *testing.T, installPath, folder, file, contents string) {
	t.Helper()
	dir := filepath.Join(installPath, folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("failed to create %s: %v", dir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte(contents), 0o644); err != nil {
		t.Fatalf("failed to write TOC: %v", err)
	}
}

func TestLoad_MigratesIDList(t *testing.T) {
	loadConfig(t, `{"addons": [61284, 3358]}`)

	addons, err := Load()
	if err != nil {
		t.Fatalf("Load returned an error: %v", err)
	}
	if got := SortedIDs(addons); !slices.Equal(got, []int{3358, 61284}) {
		t.Fatalf("IDs = %v, want [3358 61284]", got)
	}
	if a := addons[61284]; a.Name != "" || len(a.Folders) != 0 || a.FileID != 0 {
		t.Errorf("migrated entry = %+v, want only the ID", a)
	}
}

func TestLoad_MigratesIDToName(t *testing.T) {
	loadConfig(t, `{"addons": {"61284": "Details"}}`)

	addons, err := Load()
	if err != nil {
		t.Fatalf("Load returned an error: %v", err)
	}
	a := addons[61284]
	if a.Name != "Details" || a.NameSource != SourceFolder {
		t.Errorf("migrated entry = %+v, want name Details from folder", a)
	}
}

func TestLoad_MigratesFolderLists(t *testing.T) {
	install := t.TempDir()
	writeTOC(t, install, "Details", "Details.toc", "## Title: |cffffaa00Details!|r Damage Meter\n")
	loadConfig(t, `{"install": "`+install+`", "addons": {
		"61284": ["Details", "Details_DataStorage"],
		"3358": ["DBM-Core"]
	}}`)

	addons, err := Load()
	if err != nil {
		t.Fatalf("Load returned an error: %v", err)
	}
	details := addons[61284]
	if !slices.Equal(details.Folders, []string{"Details", "Details_DataStorage"}) {
		t.Errorf("folders = %v", details.Folders)
	}
	if details.Name != "Details! Damage Meter" || details.NameSource != SourceTOC {
		t.Errorf("Details name = %q (%s), want TOC title", details.Name, details.NameSource)
	}
	// No TOC on disk: falls back to the folder name.
	if dbm := addons[3358]; dbm.Name != "DBM-Core" || dbm.NameSource != SourceFolder {
		t.Errorf("DBM name = %q (%s), want folder name", dbm.Name, dbm.NameSource)
	}
}

func TestLoad_RejectsNewerSchema(t *testing.T) {
	loadConfig(t, `{"schema": 3, "addons": {}}`)
	if _, err := Load(); err == nil {
		t.Fatal("Load accepted a newer schema")
	}
}

func TestLoad_RejectsInvalidID(t *testing.T) {
	loadConfig(t, `{"addons": {"abc": ["Foo"]}}`)
	if _, err := Load(); err == nil {
		t.Fatal("Load accepted a non-numeric addon ID")
	}
}

func TestSave_WritesSchema2AndRoundTrips(t *testing.T) {
	path := loadConfig(t, `{"install": "/wow/Interface/AddOns", "flavor": "retail", "addons": {
		"61284": ["Details"],
		"3358": ["DBM-Core"]
	}}`)

	addons, err := Load()
	if err != nil {
		t.Fatalf("Load returned an error: %v", err)
	}
	delete(addons, 3358)
	a := addons[61284]
	a.FileID = 9801507
	a.Version = "Details.20261124.15450.172"
	a.Pinned = true
	addons[61284] = a

	if err := Save(addons); err != nil {
		t.Fatalf("Save returned an error: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read saved config: %v", err)
	}
	var saved map[string]interface{}
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatalf("saved config is not JSON: %v", err)
	}
	if saved["schema"] != float64(2) {
		t.Errorf("schema = %v, want 2", saved["schema"])
	}
	if saved["flavor"] != "retail" || saved["install"] != "/wow/Interface/AddOns" {
		t.Errorf("other settings were not preserved: %v", saved)
	}
	entry := saved["addons"].(map[string]interface{})["61284"].(map[string]interface{})
	if entry["file_id"] != float64(9801507) {
		t.Errorf("file_id not saved with snake_case key: %v", entry)
	}

	// Reload from disk in a fresh viper.
	loadConfig(t, string(data))
	reloaded, err := Load()
	if err != nil {
		t.Fatalf("Load after Save returned an error: %v", err)
	}
	if _, ok := reloaded[3358]; ok {
		t.Error("removed addon survived Save")
	}
	got := reloaded[61284]
	if got.FileID != 9801507 || got.Version != "Details.20261124.15450.172" || !got.Pinned ||
		!slices.Equal(got.Folders, []string{"Details"}) || got.Name != "Details" {
		t.Errorf("reloaded entry = %+v", got)
	}
}

func TestSetName_PrefersStrongerSources(t *testing.T) {
	a := Addon{}
	if !a.SetName("Details", SourceFolder) {
		t.Fatal("empty name was not set")
	}
	if !a.SetName("Details! Damage Meter", SourceTOC) {
		t.Fatal("toc name did not replace folder name")
	}
	if a.SetName("Details", SourceFolder) {
		t.Fatal("folder name replaced toc name")
	}
	if !a.SetName("Details! Damage Meter (API)", SourceAPI) {
		t.Fatal("api name did not replace toc name")
	}
	if a.SetName("Other", SourceTOC) || a.Name != "Details! Damage Meter (API)" {
		t.Fatalf("toc name replaced api name: %+v", a)
	}
}

func TestRefreshName_CorrectsEqualOrWeakerSources(t *testing.T) {
	// A migration backfill guessed the wrong folder's title.
	a := Addon{Name: "<DBM Core> Status Bar Timers", NameSource: SourceTOC}
	if !a.RefreshName("<DBM Core> Main Core", SourceTOC) || a.Name != "<DBM Core> Main Core" {
		t.Fatalf("toc name was not corrected: %+v", a)
	}
	if !a.RefreshName("Main Core API", SourceAPI) {
		t.Fatal("api name did not replace toc name")
	}
	if a.RefreshName("<DBM Core> Main Core", SourceTOC) || a.Name != "Main Core API" {
		t.Fatalf("toc name replaced api name: %+v", a)
	}
	if a.RefreshName("", SourceAPI) {
		t.Fatal("empty name was stored")
	}
}

func TestOwners(t *testing.T) {
	addons := map[int]Addon{
		65387: {Folders: []string{"WeakAuras", "Ace3"}},
		3358:  {Folders: []string{"DBM-Core", "Ace3"}},
		61284: {Folders: []string{"Details"}},
	}
	if got := Owners(addons, "Ace3"); !slices.Equal(got, []int{3358, 65387}) {
		t.Errorf("Owners(Ace3) = %v, want [3358 65387]", got)
	}
	if got := Owners(addons, "Missing"); len(got) != 0 {
		t.Errorf("Owners(Missing) = %v, want none", got)
	}
}
