// Package state reads and writes the tracked-addon records kept in the
// wowforge-cli config file (schema 2), migrating older shapes on load.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"

	"github.com/spf13/viper"
)

// SchemaVersion is the config schema this package writes.
const SchemaVersion = 2

// Name sources, from weakest to strongest.
const (
	SourceFolder = "folder"
	SourceTOC    = "toc"
	SourceAPI    = "api"
)

// Addon is one tracked addon. Keys are snake_case because viper lowercases
// every key it reads, so camelCase would not round-trip.
type Addon struct {
	Name       string   `mapstructure:"name"        json:"name"`
	NameSource string   `mapstructure:"name_source" json:"name_source"`
	Slug       string   `mapstructure:"slug"        json:"slug"`
	FileID     int      `mapstructure:"file_id"     json:"file_id"`
	FileName   string   `mapstructure:"file_name"   json:"file_name"`
	Version    string   `mapstructure:"version"     json:"version"`
	FileDate   string   `mapstructure:"file_date"   json:"file_date"`
	Folders    []string `mapstructure:"folders"     json:"folders"`
	Pinned     bool     `mapstructure:"pinned"      json:"pinned"`
}

func sourceRank(source string) int {
	switch source {
	case SourceAPI:
		return 3
	case SourceTOC:
		return 2
	case SourceFolder:
		return 1
	}
	return 0
}

// SetName stores name unless the current name came from an equal or stronger
// source (api > toc > folder). An empty current name is always replaced. It
// reports whether the name changed.
func (a *Addon) SetName(name, source string) bool {
	if name == "" {
		return false
	}
	if a.Name != "" && sourceRank(source) <= sourceRank(a.NameSource) {
		return false
	}
	a.Name, a.NameSource = name, source
	return true
}

// RefreshName stores a name re-resolved from files just installed. Unlike
// SetName it also replaces a name from an equal source, so an install
// corrects an earlier guess (or picks up a renamed TOC title); only a
// stronger source is kept. It reports whether the name changed.
func (a *Addon) RefreshName(name, source string) bool {
	if name == "" || sourceRank(source) < sourceRank(a.NameSource) {
		return false
	}
	changed := a.Name != name || a.NameSource != source
	a.Name, a.NameSource = name, source
	return changed
}

// Label is the name to show in messages: the stored name followed by the ID,
// or "addon <id>" when no name is known.
func (a Addon) Label(id int) string {
	if a.Name == "" {
		return fmt.Sprintf("addon %d", id)
	}
	return fmt.Sprintf("%s %d", a.Name, id)
}

// Load reads the tracked addons from viper. Older config shapes are migrated
// in memory; the migrated form is written on the next Save.
func Load() (map[int]Addon, error) {
	schema := viper.GetInt("schema")
	if schema > SchemaVersion {
		return nil, fmt.Errorf("config schema %d is newer than this version of wowforge-cli supports (%d); upgrade wowforge-cli", schema, SchemaVersion)
	}
	if schema == SchemaVersion {
		raw := map[string]Addon{}
		if err := viper.UnmarshalKey("addons", &raw); err != nil {
			return nil, fmt.Errorf("could not read addons from config: %w", err)
		}
		addons := make(map[int]Addon, len(raw))
		for key, addon := range raw {
			id, err := parseID(key)
			if err != nil {
				return nil, err
			}
			addons[id] = addon
		}
		return addons, nil
	}

	addons, err := migrate(viper.Get("addons"))
	if err != nil {
		return nil, err
	}
	Backfill(addons, viper.GetString("install"))
	return addons, nil
}

// migrate converts the pre-schema-2 shapes: a list of IDs, a map of ID to
// name, or a map of ID to installed folder names (v1.5.0).
func migrate(raw interface{}) (map[int]Addon, error) {
	addons := map[int]Addon{}
	switch v := raw.(type) {
	case nil:
	case []interface{}:
		for _, item := range v {
			id, err := toID(item)
			if err != nil {
				return nil, err
			}
			addons[id] = Addon{}
		}
	case map[string]interface{}:
		for key, val := range v {
			id, err := parseID(key)
			if err != nil {
				return nil, err
			}
			switch val := val.(type) {
			case nil:
				addons[id] = Addon{}
			case string:
				a := Addon{}
				a.SetName(val, SourceFolder)
				addons[id] = a
			case []interface{}:
				folders := make([]string, 0, len(val))
				for _, f := range val {
					folders = append(folders, fmt.Sprint(f))
				}
				addons[id] = Addon{Folders: folders}
			default:
				return nil, fmt.Errorf("unrecognized config entry for addon %d", id)
			}
		}
	default:
		return nil, errors.New(`unrecognized "addons" value in config`)
	}
	return addons, nil
}

// Backfill sets a name from the TOC files on disk (or the primary folder
// name) for every addon that has folders but no name. It reports whether any
// name changed.
func Backfill(addons map[int]Addon, installPath string) bool {
	changed := false
	for id, a := range addons {
		if a.Name != "" || len(a.Folders) == 0 {
			continue
		}
		if a.SetName(ResolveName(installPath, a.Folders, a.FileName)) {
			addons[id] = a
			changed = true
		}
	}
	return changed
}

// Save writes the addons and the schema version to the config file viper is
// using. The "addons" value is replaced as a whole, so removed addons do not
// survive from the previously loaded file.
func Save(addons map[int]Addon) error {
	path := viper.ConfigFileUsed()
	if path == "" {
		return errors.New("no config file path is set")
	}

	byKey := make(map[string]Addon, len(addons))
	for id, a := range addons {
		if a.Folders == nil {
			a.Folders = []string{}
		}
		byKey[strconv.Itoa(id)] = a
	}
	// Round-trip through JSON so the in-memory value has the same shape as
	// one read from the file.
	encoded, err := json.Marshal(byKey)
	if err != nil {
		return fmt.Errorf("could not encode addons: %w", err)
	}
	var generic map[string]interface{}
	if err := json.Unmarshal(encoded, &generic); err != nil {
		return fmt.Errorf("could not encode addons: %w", err)
	}

	settings := viper.AllSettings()
	settings["schema"] = SchemaVersion
	settings["addons"] = generic
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode config: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("could not write config file %s: %w", path, err)
	}
	if err := viper.ReadInConfig(); err != nil {
		return fmt.Errorf("could not reload config file %s: %w", path, err)
	}
	return nil
}

// SortedIDs returns the addon IDs in ascending order, so every command
// processes addons in the same order on every run.
func SortedIDs(addons map[int]Addon) []int {
	ids := make([]int, 0, len(addons))
	for id := range addons {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// Owners returns the sorted IDs of the addons that list folder.
func Owners(addons map[int]Addon, folder string) []int {
	var owners []int
	for _, id := range SortedIDs(addons) {
		if slices.Contains(addons[id].Folders, folder) {
			owners = append(owners, id)
		}
	}
	return owners
}

func parseID(key string) (int, error) {
	id, err := strconv.Atoi(key)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid addon ID %q in config", key)
	}
	return id, nil
}

func toID(v interface{}) (int, error) {
	switch n := v.(type) {
	case float64:
		if n != math.Trunc(n) {
			return 0, fmt.Errorf("invalid addon ID %v in config", n)
		}
		return parseID(strconv.Itoa(int(n)))
	case int:
		return parseID(strconv.Itoa(n))
	case int64:
		return parseID(strconv.FormatInt(n, 10))
	case string:
		return parseID(n)
	}
	return 0, fmt.Errorf("invalid addon ID %v in config", v)
}
