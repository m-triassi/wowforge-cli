package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/m-triassi/wowforge-cli/pkg/curseforge"
)

// Tests for the commands that use the official CurseForge API (spec sections
// 6.1 slugs, 6.5 --refresh, 6.6 to 6.8). The fake serves the responses
// recorded for the curseforge package.

const coreKeyConfig = `"api-key": "test-key"`

func coreFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "pkg", "curseforge", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// fakeCore points newCoreClient at a fake Core API and returns the request
// paths with their queries. It uses the configured key, so a config without
// one gets curseforge.ErrNoAPIKey without any request.
func fakeCore(t *testing.T) *[]string {
	t.Helper()
	var mu sync.Mutex
	requests := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		mu.Unlock()
		query := r.URL.Query()
		switch {
		case r.URL.Path == "/v1/mods/search" && query.Get("slug") == "details":
			w.Write(coreFixture(t, "slug_details.json"))
		case r.URL.Path == "/v1/mods/search" && query.Get("searchFilter") == "details":
			w.Write(coreFixture(t, "search_details.json"))
		case r.URL.Path == "/v1/mods/search":
			w.Write(coreFixture(t, "search_empty.json"))
		case r.URL.Path == "/v1/mods/61284":
			w.Write(coreFixture(t, "mod_61284.json"))
		case r.URL.Path == "/v1/mods" && r.Method == http.MethodPost:
			w.Write(coreFixture(t, "mods_61284_3358.json"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	original := newCoreClient
	newCoreClient = func() *curseforge.CoreClient {
		client := original()
		client.APIHost = server.URL
		return client
	}
	t.Cleanup(func() { newCoreClient = original })
	return &requests
}

func TestSearch_Table(t *testing.T) {
	requests := fakeCore(t)
	config, _ := writeConfig(t, `{"schema": 2, "flavor": "retail", `+coreKeyConfig+`, "addons": {"61284": {"name": "Details! Damage Meter"}}}`)

	out, err := runCommand(t, config, "search", "details")
	if err != nil {
		t.Fatalf("search returned an error: %v\n%s", err, out)
	}
	want := "ID       NAME                                    DOWNLOADS   UPDATED      INSTALLED\n" +
		"61284    Details! Damage Meter                   378.6M      2026-11-25   \u2714\uFE0E\n" +
		"75162    Advanced Death Logs (Details! Plugin)   2.7M        2025-12-10   \n" +
		"465000   Details! Damage Meter (burning crusade) 2.7M        2026-07-09   \n"
	// The third name is longer than the second; compare per row instead of
	// relying on exact padding.
	for _, row := range []string{"61284", "378.6M", "2026-11-25", "\u2714\uFE0E", "75162", "2.7M", "465000"} {
		if !strings.Contains(out, row) {
			t.Errorf("search output does not contain %q:\n%s", row, out)
		}
	}
	if lines := strings.Split(strings.TrimSpace(out), "\n"); len(lines) != 4 || !strings.HasPrefix(lines[0], "ID") {
		t.Errorf("search output =\n%s\nwant a header and 3 rows like\n%s", out, want)
	}
	if len(*requests) != 1 || !strings.Contains((*requests)[0], "gameVersionTypeId=517") {
		t.Errorf("requests = %v, want one search filtered to retail", *requests)
	}
}

func TestSearch_Options(t *testing.T) {
	requests := fakeCore(t)
	config, _ := writeConfig(t, `{"schema": 2, "flavor": "retail", `+coreKeyConfig+`, "addons": {}}`)

	out, err := runCommand(t, config, "search", "nothing", "here", "--flavor", "any", "--limit", "5")
	if err != nil {
		t.Fatalf("search returned an error: %v", err)
	}
	if out != "No addons match \"nothing here\" for flavor any.\n" {
		t.Errorf("no-results output = %q", out)
	}
	if got := (*requests)[0]; strings.Contains(got, "gameVersionTypeId") || !strings.Contains(got, "pageSize=5") || !strings.Contains(got, "searchFilter=nothing+here") {
		t.Errorf("request = %s, want no flavor filter, pageSize 5, and the joined term", got)
	}

	if _, err := runCommand(t, config, "search", "x", "--limit", "51"); err == nil || !strings.Contains(err.Error(), "--limit must be between 1 and 50") {
		t.Errorf("--limit 51 error = %v", err)
	}
	if _, err := runCommand(t, config, "search", "x", "--flavor", "wotlk"); err == nil || !strings.Contains(err.Error(), `invalid flavor "wotlk"`) {
		t.Errorf("--flavor wotlk error = %v", err)
	}
}

func TestSearch_JSON(t *testing.T) {
	fakeCore(t)
	config, _ := writeConfig(t, `{"schema": 2, `+coreKeyConfig+`, "addons": {"61284": {}}}`)

	out, err := runCommand(t, config, "search", "details", "--json")
	if err != nil {
		t.Fatalf("search --json returned an error: %v", err)
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("search --json is not JSON: %v\n%s", err, out)
	}
	first := rows[0]
	if len(rows) != 3 || first["id"] != float64(61284) || first["installed"] != true || first["slug"] != "details" ||
		first["website_url"] != "https://www.curseforge.com/wow/addons/details" || rows[1]["installed"] != false {
		t.Errorf("search --json = %v", rows)
	}
}

func TestKeyedCommands_WithoutKey(t *testing.T) {
	requests := fakeCore(t)
	config, _ := writeConfig(t, `{"schema": 2, "install": "INSTALL", "addons": {}}`)

	tests := []struct {
		args []string
		want string
	}{
		{[]string{"search", "details"}, `"search" needs a CurseForge API key.`},
		{[]string{"info", "61284"}, `"info" needs a CurseForge API key.`},
		{[]string{"install", "details"}, `installing by slug ("details") needs a CurseForge API key.`},
		{[]string{"list", "--refresh"}, `"list --refresh" needs a CurseForge API key.`},
		{[]string{"home", "details"}, `needs a CurseForge API key.`},
	}
	for _, tt := range tests {
		_, err := runCommand(t, config, tt.args...)
		if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), "wowforge-cli set --api-key <key>") {
			t.Errorf("%v error = %v, want %q and how to set a key", tt.args, err, tt.want)
		}
	}
	if len(*requests) != 0 {
		t.Errorf("requests were sent without a key: %v", *requests)
	}
}

func TestInfo(t *testing.T) {
	fakeCore(t)
	config, _ := writeConfig(t, `{"schema": 2, `+coreKeyConfig+`, "addons": {
		"61284": {"name": "Details! Damage Meter", "file_id": 9, "version": "Details.20261124.15450.172"}
	}}`)

	want := "Details! Damage Meter (61284)\n" +
		"https://www.curseforge.com/wow/addons/details\n" +
		"Complete combat analysis, gathering damage, healing, and other importante stuff.\n" +
		"Authors:   Terciob\n" +
		"Downloads: 378,643,044\n" +
		"Updated:   2026-11-25\n" +
		"Flavors:   retail, classic, tbc, cata, mop, forever\n" +
		"Installed: Details.20261124.15450.172 (pinned: no)\n"
	for _, arg := range []string{"61284", "details"} {
		out, err := runCommand(t, config, "info", arg)
		if err != nil {
			t.Fatalf("info %s returned an error: %v", arg, err)
		}
		if out != want {
			t.Errorf("info %s =\n%s\nwant\n%s", arg, out, want)
		}
	}

	out, err := runCommand(t, config, "info", "61284", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var info map[string]any
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		t.Fatalf("info --json is not JSON: %v\n%s", err, out)
	}
	if info["installed"] != true || info["installed_version"] != "Details.20261124.15450.172" || info["download_count"] != float64(378643044) {
		t.Errorf("info --json = %v", info)
	}

	notInstalled, _ := writeConfig(t, `{"schema": 2, `+coreKeyConfig+`, "addons": {}}`)
	out, _ = runCommand(t, notInstalled, "info", "61284")
	if !strings.HasSuffix(out, "Installed: no\n") {
		t.Errorf("info for an addon that is not installed:\n%s", out)
	}
}

func TestHome(t *testing.T) {
	requests := fakeCore(t)
	var opened []string
	original := openURL
	openURL = func(url string) error {
		opened = append(opened, url)
		return nil
	}
	t.Cleanup(func() { openURL = original })

	config, _ := writeConfig(t, `{"schema": 2, `+coreKeyConfig+`, "addons": {"61284": {"slug": "details"}, "3358": {}}}`)
	tests := []struct {
		arg  string
		want string
	}{
		{"61284", "https://www.curseforge.com/wow/addons/details"},   // tracked, slug stored
		{"details", "https://www.curseforge.com/wow/addons/details"}, // stored slug, no API call
		{"3358", "https://www.curseforge.com/projects/3358"},         // tracked, no slug
		{"999", "https://www.curseforge.com/projects/999"},           // not tracked
	}
	for _, tt := range tests {
		out, err := runCommand(t, config, "home", tt.arg)
		if err != nil || out != tt.want+"\n" {
			t.Errorf("home %s = %q, %v; want %s", tt.arg, out, err, tt.want)
		}
	}
	if len(*requests) != 0 {
		t.Errorf("home made API requests for IDs or stored slugs: %v", *requests)
	}
	if len(opened) != len(tests) || opened[2] != "https://www.curseforge.com/projects/3358" {
		t.Errorf("opened = %v", opened)
	}

	// A slug that is not installed is looked up.
	untracked, _ := writeConfig(t, `{"schema": 2, `+coreKeyConfig+`, "addons": {}}`)
	if out, err := runCommand(t, untracked, "home", "details"); err != nil || out != "https://www.curseforge.com/wow/addons/details\n" {
		t.Errorf("home details (not installed) = %q, %v", out, err)
	}
}

func TestInstall_BySlugStoresAPINameAndSlug(t *testing.T) {
	fakeCore(t)
	fakeCurseForge(t, map[int]fakeAddon{
		61284: {fileID: 90, version: "Details.20261124.15450.172", folder: "Details", title: "Details TOC Title"},
	})
	config, _ := writeConfig(t, `{"schema": 2, "install": "INSTALL", `+coreKeyConfig+`, "addons": {}}`)

	out, err := runCommand(t, config, "install", "details")
	if err != nil {
		t.Fatalf("install details returned an error: %v\n%s", err, out)
	}
	if !strings.Contains(out, "==> Installing Details! Damage Meter Details.20261124.15450.172\n") {
		t.Errorf("install did not use the API name:\n%s", out)
	}
	saved := savedAddons(t, config)["61284"]
	if saved["name"] != "Details! Damage Meter" || saved["name_source"] != "api" || saved["slug"] != "details" {
		t.Errorf("saved entry = %v, want the API name and slug", saved)
	}
}

func TestUpgrade_RefreshesAPINamesWhenKeySet(t *testing.T) {
	requests := fakeCore(t)
	fakeCurseForge(t, map[int]fakeAddon{
		3358: {fileID: 26, version: "12.1.26", folder: "DBM-Core", title: "<DBM Core> Main Core"},
	})
	config, _ := writeConfig(t, `{"schema": 2, "install": "INSTALL", `+coreKeyConfig+`, "addons": {
		"3358": {"name": "<DBM Core> Main Core", "name_source": "toc", "file_id": 25, "version": "12.1.25", "folders": ["DBM-Core"]}
	}}`)

	if out, err := runCommand(t, config, "upgrade"); err != nil {
		t.Fatalf("upgrade returned an error: %v\n%s", err, out)
	}
	saved := savedAddons(t, config)["3358"]
	if saved["name"] != "DBM - Deadly Boss Mods (DBM-Core)" || saved["name_source"] != "api" || saved["slug"] != "deadly-boss-mods" {
		t.Errorf("saved entry = %v, want the API name and slug", saved)
	}
	if len(*requests) != 1 || !strings.HasPrefix((*requests)[0], "POST /v1/mods") {
		t.Errorf("requests = %v, want one batch name request", *requests)
	}
}

func TestList_Refresh(t *testing.T) {
	fakeCore(t)
	config, _ := writeConfig(t, `{"schema": 2, `+coreKeyConfig+`, "addons": {
		"61284": {"name": "Details", "name_source": "folder", "folders": ["Details"]},
		"3358": {"name": "<DBM Core> Main Core", "name_source": "toc", "folders": ["DBM-Core"]}
	}}`)

	out, err := runCommand(t, config, "list", "--refresh")
	if err != nil {
		t.Fatalf("list --refresh returned an error: %v\n%s", err, out)
	}
	if !strings.Contains(out, "DBM - Deadly Boss Mods (DBM-Core)") || !strings.Contains(out, "Details! Damage Meter") {
		t.Errorf("list --refresh did not show API names:\n%s", out)
	}
	if saved := savedAddons(t, config)["61284"]; saved["name_source"] != "api" || saved["slug"] != "details" {
		t.Errorf("saved entry = %v", saved)
	}
}
