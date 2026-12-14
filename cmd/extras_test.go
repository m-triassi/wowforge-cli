package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/m-triassi/wowforge-cli/pkg/curseforge"
)

// Tests for doctor, cleanup, export, and import (spec sections 6.12 to
// 6.14).

// retailConfig writes a config whose install path ends in
// _retail_/Interface/AddOns, as a real one does.
func retailConfig(t *testing.T, addons string, extra string) (config, install string) {
	t.Helper()
	tmp := t.TempDir()
	install = filepath.Join(tmp, "World of Warcraft", "_retail_", "Interface", "AddOns")
	mkdirs(t, install)
	config = filepath.Join(tmp, "config.json")
	contents := `{"schema": 2, "install": "` + install + `", "flavor": "retail"` + extra + `, "addons": ` + addons + `}`
	if err := os.WriteFile(config, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return config, install
}

func TestDoctor_HealthySetup(t *testing.T) {
	config, install := retailConfig(t, `{
		"61284": {"name": "Details! Damage Meter", "file_id": 9, "folders": ["Details", "Ace3"]},
		"65387": {"name": "WeakAuras", "file_id": 8, "folders": ["WeakAuras", "Ace3"]}
	}`, "")
	mkdirs(t, install, "Details", "Ace3", "WeakAuras", "Blizzard_Console")

	out, err := runCommand(t, config, "doctor")
	if err != nil {
		t.Fatalf("doctor returned an error: %v\n%s", err, out)
	}
	for _, want := range []string{
		"==> Config\nok     " + config + " (schema 2)\n",
		"ok     " + install + " is a writable folder\n",
		"==> Flavor\nok     retail\n",
		"info   no API key is set",
		"ok     every recorded folder is present (2 addons)\n",
		"ok     every folder in the AddOns folder is tracked\n", // Blizzard_ folders are ignored
		"info   Ace3 is shared by Details! Damage Meter 61284, WeakAuras 65387",
		"ok     every addon has a recorded version\n",
		"Your setup is ready.\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output does not contain %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "warn") || strings.Contains(out, "error") {
		t.Errorf("healthy setup reported problems:\n%s", out)
	}
}

func TestDoctor_FindsProblems(t *testing.T) {
	config, install := retailConfig(t, `{
		"1": {"name": "One", "file_id": 1, "folders": ["One", "One_Gone"]},
		"2": {"folders": ["Two"]}
	}`, "")
	mkdirs(t, install, "One", "Two", "ManualAddon")
	// The flavor does not match the _retail_ folder.
	data, _ := os.ReadFile(config)
	os.WriteFile(config, []byte(strings.Replace(string(data), `"flavor": "retail"`, `"flavor": "classic"`, 1)), 0o600)

	out, err := runCommand(t, config, "doctor")
	if err != nil {
		t.Fatalf("warnings alone should not fail doctor: %v\n%s", err, out)
	}
	for _, want := range []string{
		"warn   the install path is a retail folder (_retail_) but the flavor is classic\n       Fix: run wowforge-cli set --flavor retail\n",
		"warn   One (1) is missing 1 folder: One_Gone\n       Fix: run wowforge-cli reinstall 1\n",
		"warn   1 folder in the AddOns folder is not tracked: ManualAddon\n",
		"warn   1 addon has no recorded version: addon 2\n       Fix: run wowforge-cli upgrade to record their versions\n",
		"Your setup has 4 warnings and 0 errors.\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output does not contain %q:\n%s", want, out)
		}
	}
}

func TestDoctor_FlavorAndPath(t *testing.T) {
	tests := []struct {
		folder, flavor string
		warn           string // empty: no flavor warning expected
	}{
		{"_retail_", "retail", ""},
		{"_retail_", "mop", "the install path is a retail folder (_retail_) but the flavor is mop"},
		{"_forever_", "forever", ""},
		{"_forever_", "retail", "the install path is a WoW Forever folder (_forever_) but the flavor is retail"},
		{"_classic_era_", "classic", ""},
		{"_classic_era_", "tbc", "the install path is a Classic Era folder (_classic_era_) but the flavor is tbc"},
		{"_classic_", "retail", "the install path is a classic folder but the flavor is retail"},
		{"_classic_", "mop", ""},
	}
	for _, tt := range tests {
		t.Run(tt.folder+" "+tt.flavor, func(t *testing.T) {
			tmp := t.TempDir()
			install := filepath.Join(tmp, tt.folder, "Interface", "AddOns")
			mkdirs(t, install)
			config := filepath.Join(tmp, "config.json")
			os.WriteFile(config, []byte(`{"schema": 2, "install": "`+install+`", "flavor": "`+tt.flavor+`", "addons": {}}`), 0o600)

			out, _ := runCommand(t, config, "doctor")
			flavorSection := out[strings.Index(out, "==> Flavor"):strings.Index(out, "==> CurseForge API key")]
			if tt.warn == "" && strings.Contains(flavorSection, "warn") {
				t.Errorf("unexpected flavor warning:\n%s", flavorSection)
			}
			if tt.warn != "" && !strings.Contains(flavorSection, "warn   "+tt.warn) {
				t.Errorf("flavor section =\n%s\nwant warning %q", flavorSection, tt.warn)
			}
		})
	}
}

func TestDoctor_FreshConfigIsNotLegacy(t *testing.T) {
	tmp := t.TempDir()
	install := filepath.Join(tmp, "_retail_", "Interface", "AddOns")
	mkdirs(t, install)
	config := filepath.Join(tmp, "config.json")
	// What "set" writes before anything is installed: no schema, no addons.
	os.WriteFile(config, []byte(`{"install": "`+install+`", "flavor": "retail"}`), 0o600)

	out, err := runCommand(t, config, "doctor")
	if err != nil || !strings.Contains(out, "ok     "+config+" (no addons saved yet)\n") || !strings.Contains(out, "Your setup is ready.") {
		t.Errorf("doctor on a fresh config = %v\n%s", err, out)
	}
}

func TestDoctor_Errors(t *testing.T) {
	t.Run("missing install path", func(t *testing.T) {
		config, _ := writeConfig(t, `{"schema": 2, "install": "/nowhere/Interface/AddOns", "flavor": "retail", "addons": {}}`)
		out, err := runCommand(t, config, "doctor")
		if err == nil {
			t.Error("doctor returned no error for a missing install path")
		}
		if !strings.Contains(out, "error  /nowhere/Interface/AddOns does not exist\n") || !strings.Contains(out, "1 error.") {
			t.Errorf("doctor output:\n%s", out)
		}
	})

	t.Run("unparsable config", func(t *testing.T) {
		config, _ := writeConfig(t, `{"schema": 2, "install": `)
		out, err := runCommand(t, config, "doctor")
		if err == nil {
			t.Error("doctor returned no error for a broken config")
		}
		if !strings.Contains(out, "error  "+config+": could not read config file") {
			t.Errorf("doctor did not report the parse error itself:\n%s", out)
		}
		if strings.Contains(out, "install path is not set") || !strings.Contains(out, "info   other checks skipped") {
			t.Errorf("doctor ran checks that depend on the broken file:\n%s", out)
		}
	})

	t.Run("rejected API key", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}))
		defer server.Close()
		original := newCoreClient
		newCoreClient = func() *curseforge.CoreClient {
			client := original()
			client.APIHost = server.URL
			return client
		}
		defer func() { newCoreClient = original }()

		config, _ := retailConfig(t, `{}`, `, "api-key": "bad"`)
		out, err := runCommand(t, config, "doctor")
		if err == nil || !strings.Contains(out, "error  CurseForge rejected the API key\n") {
			t.Errorf("doctor = %v\n%s", err, out)
		}
	})

	t.Run("working API key", func(t *testing.T) {
		fakeCore(t)
		config, _ := retailConfig(t, `{}`, `, "api-key": "test-key"`)
		out, err := runCommand(t, config, "doctor")
		if err != nil || !strings.Contains(out, "ok     CurseForge accepted the API key\n") {
			t.Errorf("doctor = %v\n%s", err, out)
		}
	})
}

func TestCleanup(t *testing.T) {
	downloads := filepath.Join(t.TempDir(), "dl")
	config, _ := writeConfig(t, `{"schema": 2, "download-dir": "`+downloads+`", "addons": {}}`)

	out, err := runCommand(t, config, "cleanup")
	if err != nil || out != "Nothing to clean up in "+filepath.Join(downloads, "wowforge-cli")+".\n" {
		t.Errorf("cleanup with no folder = %q, %v", out, err)
	}

	dir := filepath.Join(downloads, "wowforge-cli")
	mkdirs(t, dir)
	os.WriteFile(filepath.Join(dir, "Left-1.0.zip"), make([]byte, 1500), 0o644)
	os.WriteFile(filepath.Join(dir, "Other.zip"), make([]byte, 500), 0o644)

	out, err = runCommand(t, config, "cleanup")
	if err != nil {
		t.Fatalf("cleanup returned an error: %v", err)
	}
	want := "Removing: " + filepath.Join(dir, "Left-1.0.zip") + "... (1.5KB)\n" +
		"Removing: " + filepath.Join(dir, "Other.zip") + "... (500B)\n" +
		"This operation freed approximately 2KB of disk space.\n"
	if out != want {
		t.Errorf("cleanup =\n%s\nwant\n%s", out, want)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("cleanup left %d entries", len(entries))
	}
}

func TestExportAndImport(t *testing.T) {
	config, _ := writeConfig(t, `{"schema": 2, "addons": {
		"3358": {"name": "<DBM Core> Main Core", "file_id": 1, "folders": ["DBM-Core"], "pinned": true},
		"61284": {"name": "Details! Damage Meter", "file_id": 2, "folders": ["Details"]}
	}}`)

	out, err := runCommand(t, config, "export")
	if err != nil {
		t.Fatalf("export returned an error: %v", err)
	}
	want := `[
  {
    "id": 3358,
    "name": "<DBM Core> Main Core",
    "pinned": true
  },
  {
    "id": 61284,
    "name": "Details! Damage Meter",
    "pinned": false
  }
]
`
	if out != want {
		t.Errorf("export =\n%s\nwant\n%s", out, want)
	}

	file := filepath.Join(t.TempDir(), "addons.json")
	out, err = runCommand(t, config, "export", file)
	if err != nil || out != "Exported 2 addons to "+file+".\n" {
		t.Errorf("export to file = %q, %v", out, err)
	}
	if data, _ := os.ReadFile(file); string(data) != want {
		t.Errorf("export file =\n%s", data)
	}
}

func TestImport(t *testing.T) {
	fakeCurseForge(t, map[int]fakeAddon{
		7: {fileID: 70, version: "1.0", folder: "Bagnon", title: "Bagnon"},
		8: {status: http.StatusInternalServerError},
	})
	config, install := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {
		"61284": {"name": "Details! Damage Meter", "file_id": 2, "folders": ["Details"]}
	}}`)
	file := filepath.Join(t.TempDir(), "addons.json")
	os.WriteFile(file, []byte(`[
		{"id": 61284, "name": "Details! Damage Meter", "pinned": true},
		{"id": 7, "name": "Bagnon", "pinned": true},
		{"id": 8},
		{"id": 7}
	]`), 0o644)

	out, err := runCommand(t, config, "import", file)
	if err == nil {
		t.Error("import returned no error when an addon failed")
	}
	for _, want := range []string{
		"==> Installing 2 addons:\n7 Bagnon\n8 addon 8\n",
		"Error: addon 8: could not fetch files for addon 8",
		"==> Installing Bagnon 1.0\n",
		"Installed 1, already installed 1, failed 1\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("import output does not contain %q:\n%s", want, out)
		}
	}
	if !exists(filepath.Join(install, "Bagnon")) {
		t.Error("Bagnon was not installed")
	}
	saved := savedAddons(t, config)
	if saved["7"]["pinned"] != true {
		t.Error("import did not apply pinned")
	}
	if saved["61284"]["pinned"] != false {
		t.Error("import changed an addon that was already tracked")
	}
}

func TestImport_BadFiles(t *testing.T) {
	config, _ := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {}}`)
	dir := t.TempDir()
	cases := map[string]string{
		"not-json.json": "nope",
		"bad-id.json":   `[{"id": 0}]`,
	}
	for name, contents := range cases {
		path := filepath.Join(dir, name)
		os.WriteFile(path, []byte(contents), 0o644)
		if _, err := runCommand(t, config, "import", path); err == nil {
			t.Errorf("import %s returned no error", name)
		}
	}
	empty := filepath.Join(dir, "empty.json")
	os.WriteFile(empty, []byte(`[]`), 0o644)
	if out, err := runCommand(t, config, "import", empty); err != nil || out != "No addons are listed in "+empty+".\n" {
		t.Errorf("import of an empty list = %q, %v", out, err)
	}
	if _, err := runCommand(t, config, "import", filepath.Join(dir, "missing.json")); err == nil {
		t.Error("import of a missing file returned no error")
	}
}
