package curseforge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The fixtures in testdata/ were recorded from https://api.curseforge.com on
// 2026-11-30, then trimmed: latestFiles and screenshots were removed, and
// latestFilesIndexes keeps one entry per game version type. Every remaining
// field is as recorded. The API returned an empty body for 403 (invalid or
// missing key) and 404 (unknown mod), so those cases need no fixture.

const testAPIKey = "test-key"

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("could not read fixture %s: %v", name, err)
	}
	return data
}

// coreTestClient returns a client pointed at a server running handler. The
// handler fails the test if a request arrives without the API key.
func coreTestClient(t *testing.T, handler http.HandlerFunc) *CoreClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("x-api-key"); got != testAPIKey {
			t.Errorf("x-api-key header = %q, want %q", got, testAPIKey)
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	client := NewCoreClient(testAPIKey)
	client.APIHost = server.URL
	return client
}

func TestCoreClient_SearchMods(t *testing.T) {
	client := coreTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/mods/search" {
			t.Errorf("request = %s %s, want GET /v1/mods/search", r.Method, r.URL.Path)
		}
		want := map[string]string{
			"gameId": "1", "searchFilter": "details", "gameVersionTypeId": "517",
			"sortField": "2", "sortOrder": "desc", "pageSize": "20", "index": "0",
		}
		for key, value := range want {
			if got := r.URL.Query().Get(key); got != value {
				t.Errorf("query %s = %q, want %q", key, got, value)
			}
		}
		w.Write(fixture(t, "search_details.json"))
	})

	result, err := client.SearchMods(context.Background(), SearchOptions{Term: "details", Flavor: "retail"})
	if err != nil {
		t.Fatalf("SearchMods returned an error: %v", err)
	}
	if result.Total != 103 || len(result.Mods) != 3 {
		t.Fatalf("got %d mods of %d, want 3 of 103", len(result.Mods), result.Total)
	}

	details := result.Mods[0]
	if details.ID != 61284 || details.Name != "Details! Damage Meter" || details.Slug != "details" {
		t.Errorf("first mod = %d %q %q", details.ID, details.Name, details.Slug)
	}
	if details.DownloadCount != 378643044 {
		t.Errorf("DownloadCount = %d, want 378643044", details.DownloadCount)
	}
	if want := time.Date(2026, 11, 25, 21, 15, 47, 237000000, time.UTC); !details.DateModified.Equal(want) {
		t.Errorf("DateModified = %v, want %v", details.DateModified, want)
	}
	if details.Links.WebsiteURL != "https://www.curseforge.com/wow/addons/details" {
		t.Errorf("WebsiteURL = %q", details.Links.WebsiteURL)
	}
	if len(details.Authors) != 1 || details.Authors[0].Name != "Terciob" {
		t.Errorf("Authors = %+v", details.Authors)
	}
}

func TestCoreClient_SearchMods_Options(t *testing.T) {
	tests := []struct {
		name         string
		opts         SearchOptions
		wantPageSize string
		wantTypeID   string // empty: the parameter must be absent
	}{
		{name: "any flavor drops the filter", opts: SearchOptions{Term: "x", Flavor: "any"}, wantPageSize: "20"},
		{name: "empty flavor drops the filter", opts: SearchOptions{Term: "x"}, wantPageSize: "20"},
		{name: "classic flavor", opts: SearchOptions{Term: "x", Flavor: "classic"}, wantPageSize: "20", wantTypeID: "67408"},
		{name: "limit is capped at 50", opts: SearchOptions{Term: "x", Limit: 100}, wantPageSize: "50"},
		{name: "explicit limit", opts: SearchOptions{Term: "x", Limit: 5}, wantPageSize: "5"},
		{name: "negative limit uses the default", opts: SearchOptions{Term: "x", Limit: -1}, wantPageSize: "20"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := coreTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				query := r.URL.Query()
				if got := query.Get("pageSize"); got != tt.wantPageSize {
					t.Errorf("pageSize = %q, want %q", got, tt.wantPageSize)
				}
				if got, present := query.Get("gameVersionTypeId"), query.Has("gameVersionTypeId"); got != tt.wantTypeID || present != (tt.wantTypeID != "") {
					t.Errorf("gameVersionTypeId = %q (present %v), want %q", got, present, tt.wantTypeID)
				}
				w.Write(fixture(t, "search_empty.json"))
			})
			result, err := client.SearchMods(context.Background(), tt.opts)
			if err != nil {
				t.Fatalf("SearchMods returned an error: %v", err)
			}
			if len(result.Mods) != 0 || result.Total != 0 {
				t.Errorf("result = %+v, want no matches", result)
			}
		})
	}
}

func TestCoreClient_SearchMods_UnknownFlavor(t *testing.T) {
	client := coreTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("a request was made for an unknown flavor")
	})
	if _, err := client.SearchMods(context.Background(), SearchOptions{Term: "x", Flavor: "wotlk"}); err == nil {
		t.Fatal("SearchMods accepted an unknown flavor")
	}
}

func TestCoreClient_ModBySlug(t *testing.T) {
	client := coreTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("gameId") != "1" {
			t.Errorf("gameId = %q, want 1", query.Get("gameId"))
		}
		switch query.Get("slug") {
		case "details":
			w.Write(fixture(t, "slug_details.json"))
		default:
			w.Write(fixture(t, "search_empty.json"))
		}
	})

	mod, err := client.ModBySlug(context.Background(), "details")
	if err != nil {
		t.Fatalf("ModBySlug returned an error: %v", err)
	}
	if mod.ID != 61284 {
		t.Errorf("ModBySlug(details) = %d, want 61284", mod.ID)
	}

	if _, err := client.ModBySlug(context.Background(), "no-such-addon"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown slug error = %v, want ErrNotFound", err)
	}
}

func TestCoreClient_ModBySlug_RequiresExactMatch(t *testing.T) {
	// A result whose slug only resembles the request must not be returned.
	client := coreTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write(fixture(t, "search_details.json"))
	})
	_, err := client.ModBySlug(context.Background(), "details-advanced")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}

func TestCoreClient_GetMod(t *testing.T) {
	client := coreTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/mods/61284":
			w.Write(fixture(t, "mod_61284.json"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	mod, err := client.GetMod(context.Background(), 61284)
	if err != nil {
		t.Fatalf("GetMod returned an error: %v", err)
	}
	if mod.Name != "Details! Damage Meter" || mod.Summary == "" {
		t.Errorf("mod = %q, summary %q", mod.Name, mod.Summary)
	}
	// The fixture also lists type IDs 73713 and 81212, which are not in
	// Flavors and must be left out.
	want := []string{"retail", "classic", "tbc", "cata", "mop", "forever"}
	if got := mod.FlavorNames(); !slices.Equal(got, want) {
		t.Errorf("FlavorNames = %v, want %v", got, want)
	}

	_, err = client.GetMod(context.Background(), 999999999)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown ID error = %v, want ErrNotFound", err)
	}
	if err != nil && !strings.Contains(err.Error(), "999999999") {
		t.Errorf("error %q does not name the ID", err)
	}
}

func TestCoreClient_GetMods(t *testing.T) {
	client := coreTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/mods" {
			t.Errorf("request = %s %s, want POST /v1/mods", r.Method, r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type = %q", ct)
		}
		body, _ := io.ReadAll(r.Body)
		var got struct {
			ModIDs []int `json:"modIds"`
		}
		if err := json.Unmarshal(body, &got); err != nil || !slices.Equal(got.ModIDs, []int{61284, 3358}) {
			t.Errorf("body = %s, want modIds [61284 3358]", body)
		}
		w.Write(fixture(t, "mods_61284_3358.json"))
	})

	mods, err := client.GetMods(context.Background(), []int{61284, 3358})
	if err != nil {
		t.Fatalf("GetMods returned an error: %v", err)
	}
	if len(mods) != 2 || mods[0].ID != 61284 || mods[1].Name != "DBM - Deadly Boss Mods (DBM-Core)" {
		t.Errorf("mods = %+v", mods)
	}
}

func TestCoreClient_GetMods_EmptyMakesNoRequest(t *testing.T) {
	client := coreTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("a request was made for an empty ID list")
	})
	mods, err := client.GetMods(context.Background(), nil)
	if err != nil || mods != nil {
		t.Errorf("GetMods(nil) = %v, %v; want nil, nil", mods, err)
	}
}

func TestCoreClient_NoAPIKey(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer server.Close()
	client := NewCoreClient("")
	client.APIHost = server.URL

	ctx := context.Background()
	calls := map[string]func() error{
		"SearchMods": func() error { _, err := client.SearchMods(ctx, SearchOptions{Term: "x"}); return err },
		"ModBySlug":  func() error { _, err := client.ModBySlug(ctx, "details"); return err },
		"GetMod":     func() error { _, err := client.GetMod(ctx, 1); return err },
		"GetMods":    func() error { _, err := client.GetMods(ctx, []int{1}); return err },
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, ErrNoAPIKey) {
			t.Errorf("%s error = %v, want ErrNoAPIKey", name, err)
		}
	}
	if called {
		t.Error("a request was sent without an API key")
	}
}

func TestCoreClient_Errors(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		wantIs  error
		want    string
	}{
		{
			// The live API answers an invalid or missing key with an empty 403.
			name:    "rejected key (403)",
			handler: func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) },
			wantIs:  ErrInvalidAPIKey,
		},
		{
			name:    "unauthorized (401)",
			handler: func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) },
			wantIs:  ErrInvalidAPIKey,
		},
		{
			name:    "server error",
			handler: func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
			want:    "500",
		},
		{
			name:    "bad request",
			handler: func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadRequest) },
			want:    "400",
		},
		{
			name:    "invalid JSON",
			handler: func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>maintenance</html>")) },
			want:    "decode",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := coreTestClient(t, tt.handler)
			_, err := client.GetMod(context.Background(), 61284)
			if err == nil {
				t.Fatal("GetMod returned no error")
			}
			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Errorf("error = %v, want %v", err, tt.wantIs)
			}
			if tt.want != "" && !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not mention %q", err, tt.want)
			}
			if errors.Is(err, ErrNotFound) {
				t.Errorf("error %v is reported as not found", err)
			}
		})
	}
}

func TestCoreClient_NetworkError(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	host := server.URL
	server.Close()

	client := NewCoreClient(testAPIKey)
	client.APIHost = host
	if _, err := client.GetMod(context.Background(), 1); err == nil {
		t.Fatal("GetMod returned no error for an unreachable host")
	}
}
