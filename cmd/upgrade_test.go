package cmd

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/m-triassi/wowforge-cli/pkg/curseforge"
)

// fakeAddon is one addon served by fakeCurseForge.
type fakeAddon struct {
	fileID  int
	version string
	folder  string
	title   string
	status  int // non-zero: the files endpoint returns this status
	// downloadStatus, when non-zero, is returned by the download endpoint.
	downloadStatus int
	// extra lists more top-level folders in the zip, each with a TOC.
	extra []string
}

// fakeCurseForge serves the files and download endpoints for the given
// addons, points newClient at it, and records which downloads were made.
func fakeCurseForge(t *testing.T, addons map[int]fakeAddon) *[]string {
	t.Helper()
	var mu sync.Mutex
	downloads := []string{}

	mux := http.NewServeMux()
	for id, a := range addons {
		mux.HandleFunc(fmt.Sprintf("/mods/%d/files", id), func(w http.ResponseWriter, r *http.Request) {
			if a.status != 0 {
				http.Error(w, "unavailable", a.status)
				return
			}
			fmt.Fprintf(w, `{"data":[{"id":%d,"fileName":"%s-%s.zip","displayName":"%s","gameVersionTypeIds":[517],"dateCreated":"2026-11-24T22:56:50Z"}]}`,
				a.fileID, a.folder, a.version, a.version)
		})
		mux.HandleFunc(fmt.Sprintf("/mods/%d/files/%d/download", id, a.fileID), func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			downloads = append(downloads, r.URL.Path)
			mu.Unlock()
			if a.downloadStatus != 0 {
				http.Error(w, "unavailable", a.downloadStatus)
				return
			}
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			f, _ := zw.Create(a.folder + "/" + a.folder + ".toc")
			fmt.Fprintf(f, "## Title: %s\n", a.title)
			for _, extra := range a.extra {
				f, _ := zw.Create(extra + "/" + extra + ".toc")
				fmt.Fprintf(f, "## Title: %s\n## Dependencies: %s\n", extra, a.folder)
			}
			zw.Close()
			w.Write(buf.Bytes())
		})
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	downloadDir := t.TempDir()
	original := newClient
	newClient = func() *curseforge.Client {
		client := curseforge.NewClient()
		client.APIHost = server.URL
		client.DownloadPath = downloadDir
		return client
	}
	t.Cleanup(func() { newClient = original })
	return &downloads
}

func writeConfig(t *testing.T, contents string) (config, install string) {
	t.Helper()
	tmp := t.TempDir()
	install = filepath.Join(tmp, "AddOns")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	config = filepath.Join(tmp, "config.json")
	contents = strings.ReplaceAll(contents, "INSTALL", install)
	if err := os.WriteFile(config, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return config, install
}

func savedAddons(t *testing.T, config string) map[string]map[string]any {
	t.Helper()
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Addons map[string]map[string]any `json:"addons"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	return saved.Addons
}

func TestAdd_PrintsBrewStyleOutput(t *testing.T) {
	fakeCurseForge(t, map[int]fakeAddon{
		7: {fileID: 70, version: "1.2.3", folder: "Bagnon", title: "|cff00ff00Bagnon|r"},
	})
	config, install := writeConfig(t, `{"schema": 2, "install": "INSTALL", "flavor": "retail", "addons": {}}`)

	out, err := runCommand(t, config, "add", "7")
	if err != nil {
		t.Fatalf("add returned an error: %v\n%s", err, out)
	}
	// Not a terminal: the finished row is one line, and no escape codes.
	want := "==> Fetching 1 download\n" +
		"\u2714\uFE0E Bagnon-1.2.3.zip\n" +
		"==> Installing Bagnon 1.2.3\n" +
		filepath.Join(install, "Bagnon") + ": 1 folder, 29B\n"
	if out != want {
		t.Errorf("output = %q, want %q", out, want)
	}
	if _, err := os.Stat(filepath.Join(install, "Bagnon", "Bagnon.toc")); err != nil {
		t.Errorf("addon was not unpacked: %v", err)
	}
	if got := savedAddons(t, config)["7"]["file_id"]; got != float64(70) {
		t.Errorf("saved file_id = %v, want 70", got)
	}
}

func TestUpdate_PlansSkipsAndSummarizes(t *testing.T) {
	downloads := fakeCurseForge(t, map[int]fakeAddon{
		1: {fileID: 10, version: "1.0", folder: "Current", title: "Current Addon"},
		2: {fileID: 20, version: "2.0", folder: "Stale", title: "Stale Addon"},
		3: {fileID: 30, version: "3.0", folder: "Legacy", title: "Legacy Addon"},
	})
	config, install := writeConfig(t, `{"schema": 2, "install": "INSTALL", "flavor": "retail", "addons": {
		"1": {"name": "Current Addon", "file_id": 10, "version": "1.0", "folders": ["Current"]},
		"2": {"name": "Stale Addon", "file_id": 19, "version": "1.9", "folders": ["Stale"]},
		"3": {"folders": []}
	}}`)

	out, err := runCommand(t, config, "update")
	if err != nil {
		t.Fatalf("update returned an error: %v\n%s", err, out)
	}

	want := `==> Checking 3 addons for updates
==> Upgrading 2 outdated addons:
Stale Addon 1.9 -> 2.0
addon 3 unknown -> 3.0
==> Fetching 2 downloads
` + "\u2714\uFE0E" + ` Stale-2.0.zip
` + "\u2714\uFE0E" + ` Legacy-3.0.zip
==> Installing Stale Addon 2.0
` + filepath.Join(install, "Stale") + `: 1 folder, 22B
==> Installing Legacy Addon 3.0
` + filepath.Join(install, "Legacy") + `: 1 folder, 23B
Upgraded 2, up to date 1, pinned 0, failed 0
`
	if out != want {
		t.Errorf("output =\n%s\nwant\n%s", out, want)
	}
	for _, path := range *downloads {
		if strings.HasPrefix(path, "/mods/1/") {
			t.Errorf("up-to-date addon 1 was downloaded")
		}
	}
	saved := savedAddons(t, config)
	if saved["3"]["file_id"] != float64(30) || saved["3"]["name"] != "Legacy Addon" {
		t.Errorf("legacy entry not filled in: %v", saved["3"])
	}
}

func TestUpdate_AllUpToDate(t *testing.T) {
	downloads := fakeCurseForge(t, map[int]fakeAddon{
		1: {fileID: 10, version: "1.0", folder: "Current", title: "Current Addon"},
	})
	config, _ := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {
		"1": {"name": "Current Addon", "file_id": 10, "folders": ["Current"]}
	}}`)

	out, err := runCommand(t, config, "update")
	if err != nil {
		t.Fatalf("update returned an error: %v\n%s", err, out)
	}
	if out != "==> Checking 1 addon for updates\n1 addon is up to date.\n" {
		t.Errorf("output = %q", out)
	}
	if len(*downloads) != 0 {
		t.Errorf("downloads = %v, want none", *downloads)
	}
}

func TestUpdate_ContinuesPastFailures(t *testing.T) {
	fakeCurseForge(t, map[int]fakeAddon{
		1: {status: http.StatusInternalServerError},
		2: {fileID: 20, version: "2.0", folder: "Stale", title: "Stale Addon"},
	})
	config, _ := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {
		"1": {"name": "Broken", "file_id": 5, "folders": ["Broken"]},
		"2": {"name": "Stale Addon", "file_id": 19, "version": "1.9", "folders": ["Stale"]}
	}}`)

	out, err := runCommand(t, config, "update")
	if err == nil {
		t.Fatal("update returned no error when an addon failed")
	}
	if !strings.Contains(out, "Error: Broken (1): ") {
		t.Errorf("output does not report the failed addon:\n%s", out)
	}
	if !strings.Contains(out, "==> Installing Stale Addon 2.0\n") {
		t.Errorf("the other addon was not upgraded:\n%s", out)
	}
	if !strings.HasSuffix(out, "Upgraded 1, up to date 0, pinned 0, failed 1\n") {
		t.Errorf("summary missing or wrong:\n%s", out)
	}
}

func TestUpdate_FailedDownloadIsSkipped(t *testing.T) {
	fakeCurseForge(t, map[int]fakeAddon{
		1: {fileID: 10, version: "1.0", folder: "Gone", title: "Gone Addon", downloadStatus: http.StatusServiceUnavailable},
		2: {fileID: 20, version: "2.0", folder: "Stale", title: "Stale Addon"},
	})
	config, install := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {
		"1": {"name": "Gone Addon", "file_id": 9, "version": "0.9", "folders": ["Gone"]},
		"2": {"name": "Stale Addon", "file_id": 19, "version": "1.9", "folders": ["Stale"]}
	}}`)

	out, err := runCommand(t, config, "update")
	if err == nil {
		t.Fatal("update returned no error when a download failed")
	}
	wantFetch := "==> Fetching 2 downloads\n" +
		"\u2718 Gone-1.0.zip\n" +
		"Error: Gone Addon (1): could not download Gone-1.0.zip: CurseForge returned 503 Service Unavailable\n" +
		"\u2714\uFE0E Stale-2.0.zip\n"
	if !strings.Contains(out, wantFetch) {
		t.Errorf("fetch phase output =\n%s\nwant it to contain\n%s", out, wantFetch)
	}
	if strings.Contains(out, "Installing Gone Addon") {
		t.Errorf("failed download was installed:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(install, "Gone")); !os.IsNotExist(err) {
		t.Error("failed download left files in AddOns")
	}
	if !strings.HasSuffix(out, "Upgraded 1, up to date 0, pinned 0, failed 1\n") {
		t.Errorf("summary missing or wrong:\n%s", out)
	}
	if got := savedAddons(t, config)["1"]["file_id"]; got != float64(9) {
		t.Errorf("failed addon's saved file_id = %v, want it unchanged at 9", got)
	}
}
