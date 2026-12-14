package curseforge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"
)

// The official CurseForge Core API (https://docs.curseforge.com/rest-api/).
// Unlike the website API in curseforge.go, every call needs an API key from
// the CurseForge for Studios console (https://console.curseforge.com).

const defaultCoreAPIHost = "https://api.curseforge.com"

const (
	// MaxPageSize is the largest page the search endpoint returns.
	MaxPageSize = 50
	// DefaultSearchLimit is the number of results a search returns when no
	// limit is given.
	DefaultSearchLimit = 20

	// sortPopularity is ModsSearchSortField 2. The docs list the enum only as
	// numbers 1 to 12; a response recorded on 2026-11-30 with sortField=2 was
	// ordered by gamePopularityRank.
	sortPopularity = 2
)

var (
	// ErrNoAPIKey is returned, before any request is made, when the client
	// has no API key.
	ErrNoAPIKey = errors.New("a CurseForge API key is required")
	// ErrInvalidAPIKey is returned when the Core API rejects the key. A
	// missing or invalid key returns HTTP 403 with an empty body (observed
	// 2026-11-30; the docs do not say).
	ErrInvalidAPIKey = errors.New("the CurseForge API key was rejected (HTTP 401 or 403); check it in the CurseForge console")
	// ErrNotFound is returned when no addon matches an ID or slug.
	ErrNotFound = errors.New("addon not found on CurseForge")
)

// CoreClient calls the official CurseForge Core API.
type CoreClient struct {
	// APIHost is the base URL of the Core API. Tests point it at an
	// httptest.Server.
	APIHost string
	APIKey  string
	gameId  int
	Client  *http.Client
}

// NewCoreClient returns a Core API client for World of Warcraft that
// authenticates with apiKey. An empty key is allowed; every call then
// returns ErrNoAPIKey.
func NewCoreClient(apiKey string) *CoreClient {
	return &CoreClient{
		APIHost: defaultCoreAPIHost,
		APIKey:  apiKey,
		gameId:  gameId,
		Client:  &http.Client{Timeout: 30 * time.Second},
	}
}

// Mod is the subset of the Core API's Mod object that wowforge-cli uses.
type Mod struct {
	ID                 int         `json:"id"`
	Name               string      `json:"name"`
	Slug               string      `json:"slug"`
	Summary            string      `json:"summary"`
	DownloadCount      int64       `json:"downloadCount"`
	DateModified       time.Time   `json:"dateModified"`
	Links              ModLinks    `json:"links"`
	Authors            []ModAuthor `json:"authors"`
	LatestFilesIndexes []FileIndex `json:"latestFilesIndexes"`
}

// ModLinks holds a mod's external links.
type ModLinks struct {
	WebsiteURL string `json:"websiteUrl"`
	SourceURL  string `json:"sourceUrl"`
}

// ModAuthor is one author of a mod.
type ModAuthor struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// FileIndex describes one of a mod's latest files for one game version.
type FileIndex struct {
	GameVersion string `json:"gameVersion"`
	FileID      int    `json:"fileId"`
	Filename    string `json:"filename"`
	// ReleaseType is 1 for release, 2 for beta, 3 for alpha.
	ReleaseType int `json:"releaseType"`
	// GameVersionTypeID is nullable in the API; null decodes to 0.
	GameVersionTypeID int `json:"gameVersionTypeId"`
}

// FlavorNames returns the names (keys of Flavors) of the flavors the mod has
// files for, ordered by game version type ID, which puts retail first.
// Type IDs not in Flavors are left out.
func (m Mod) FlavorNames() []string {
	byType := make(map[int]string, len(Flavors))
	for name, typeID := range Flavors {
		byType[typeID] = name
	}
	var typeIDs []int
	for _, index := range m.LatestFilesIndexes {
		if _, known := byType[index.GameVersionTypeID]; known && !slices.Contains(typeIDs, index.GameVersionTypeID) {
			typeIDs = append(typeIDs, index.GameVersionTypeID)
		}
	}
	slices.Sort(typeIDs)
	names := make([]string, len(typeIDs))
	for i, typeID := range typeIDs {
		names[i] = byType[typeID]
	}
	return names
}

// SearchOptions controls SearchMods.
type SearchOptions struct {
	// Term is matched against mod names and authors.
	Term string
	// Flavor limits results to mods with files for that flavor (a key of
	// Flavors). Empty or "any" disables the filter.
	Flavor string
	// Limit is the number of results, 1 to MaxPageSize. Zero or less means
	// DefaultSearchLimit; more than MaxPageSize is capped.
	Limit int
}

// SearchResult is one page of search results.
type SearchResult struct {
	Mods []Mod
	// Total is the number of matches across all pages.
	Total int
}

type pagination struct {
	Index       int `json:"index"`
	PageSize    int `json:"pageSize"`
	ResultCount int `json:"resultCount"`
	TotalCount  int `json:"totalCount"`
}

// SearchMods searches World of Warcraft addons by popularity, most popular
// first.
func (c *CoreClient) SearchMods(ctx context.Context, opts SearchOptions) (SearchResult, error) {
	limit := opts.Limit
	if limit <= 0 {
		limit = DefaultSearchLimit
	}
	limit = min(limit, MaxPageSize)

	query := url.Values{}
	query.Set("gameId", strconv.Itoa(c.gameId))
	query.Set("searchFilter", opts.Term)
	if opts.Flavor != "" && opts.Flavor != "any" {
		typeID, ok := Flavors[opts.Flavor]
		if !ok {
			return SearchResult{}, fmt.Errorf("unknown flavor %q", opts.Flavor)
		}
		query.Set("gameVersionTypeId", strconv.Itoa(typeID))
	}
	query.Set("sortField", strconv.Itoa(sortPopularity))
	query.Set("sortOrder", "desc")
	query.Set("pageSize", strconv.Itoa(limit))
	query.Set("index", "0")

	var resp struct {
		Data       []Mod      `json:"data"`
		Pagination pagination `json:"pagination"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/mods/search?"+query.Encode(), nil, &resp); err != nil {
		return SearchResult{}, fmt.Errorf("could not search CurseForge for %q: %w", opts.Term, err)
	}
	return SearchResult{Mods: resp.Data, Total: resp.Pagination.TotalCount}, nil
}

// ModBySlug returns the addon whose slug is exactly slug (the last part of
// its CurseForge URL, such as "details").
func (c *CoreClient) ModBySlug(ctx context.Context, slug string) (Mod, error) {
	query := url.Values{}
	query.Set("gameId", strconv.Itoa(c.gameId))
	query.Set("slug", slug)

	var resp struct {
		Data []Mod `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/mods/search?"+query.Encode(), nil, &resp); err != nil {
		return Mod{}, fmt.Errorf("could not look up addon %q: %w", slug, err)
	}
	// Without a classId the slug filter is not guaranteed unique, so match
	// it exactly.
	for _, mod := range resp.Data {
		if mod.Slug == slug {
			return mod, nil
		}
	}
	return Mod{}, fmt.Errorf("%w: no addon has the slug %q", ErrNotFound, slug)
}

// GetMod returns one addon by ID.
func (c *CoreClient) GetMod(ctx context.Context, id int) (Mod, error) {
	var resp struct {
		Data Mod `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/mods/%d", id), nil, &resp); err != nil {
		return Mod{}, fmt.Errorf("could not get addon %d: %w", id, err)
	}
	return resp.Data, nil
}

// GetMods returns several addons in one request. Unknown IDs are left out of
// the result, so it may be shorter than ids. No request is made for an empty
// list.
func (c *CoreClient) GetMods(ctx context.Context, ids []int) ([]Mod, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	body := struct {
		ModIDs []int `json:"modIds"`
	}{ModIDs: ids}

	var resp struct {
		Data []Mod `json:"data"`
	}
	if err := c.do(ctx, http.MethodPost, "/v1/mods", body, &resp); err != nil {
		return nil, fmt.Errorf("could not get %d addons: %w", len(ids), err)
	}
	return resp.Data, nil
}

// do sends one request and decodes a 200 response into out.
func (c *CoreClient) do(ctx context.Context, method, path string, body, out any) error {
	if c.APIKey == "" {
		return ErrNoAPIKey
	}

	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("could not encode request: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.APIHost+path, reader)
	if err != nil {
		return fmt.Errorf("could not build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-api-key", c.APIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.Client.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach the CurseForge API: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrInvalidAPIKey
	case http.StatusNotFound:
		return ErrNotFound
	default:
		return fmt.Errorf("the CurseForge API returned %s", resp.Status)
	}

	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("could not decode the CurseForge API response: %w", err)
	}
	return nil
}
