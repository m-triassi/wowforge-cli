package curseforge

import (
	"archive/zip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testFile struct {
	name    string
	content string
}

func buildTestZip(t *testing.T, destPath string, testFiles []testFile, withDirEntries bool) {
	t.Helper()

	zf, err := os.Create(destPath)
	if err != nil {
		t.Fatalf("failed to create zip file: %v", err)
	}
	defer zf.Close()

	zw := zip.NewWriter(zf)

	if withDirEntries {
		seen := map[string]bool{}
		for _, file := range testFiles {
			dir := filepath.Dir(file.name)
			for dir != "." && dir != "/" && !seen[dir] {
				seen[dir] = true
				hdr := &zip.FileHeader{Name: dir + "/"}
				hdr.SetMode(os.ModeDir | 0o755)
				if _, err := zw.CreateHeader(hdr); err != nil {
					t.Fatalf("failed to write dir entry %q: %v", dir, err)
				}
				dir = filepath.Dir(dir)
			}
		}
	}

	for _, file := range testFiles {
		w, err := zw.Create(file.name)
		if err != nil {
			t.Fatalf("failed to create zip entry %q: %v", file.name, err)
		}
		if _, err := w.Write([]byte(file.content)); err != nil {
			t.Fatalf("failed to write zip entry %q: %v", file.name, err)
		}
	}

	if err := zw.Close(); err != nil {
		t.Fatalf("failed to close zip writer: %v", err)
	}
}

func TestClient_InstallAddon(t *testing.T) {
	testFiles := []testFile{
		{name: "MyAddon/MyAddon.toc", content: "toc-content"},
		{name: "MyAddon/Libs/Lib.lua", content: "lib-content"},
	}

	tests := []struct {
		name           string
		withDirEntries bool
	}{
		{name: "flat zip without directory entries", withDirEntries: false},
		{name: "zip with directory entries", withDirEntries: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			zipPath := filepath.Join(tmpDir, "addon.zip")
			buildTestZip(t, zipPath, testFiles, tt.withDirEntries)

			destDir := filepath.Join(tmpDir, "dest")
			if err := os.MkdirAll(destDir, 0o755); err != nil {
				t.Fatalf("failed to create dest dir: %v", err)
			}

			client := NewClient()
			file := File{Location: zipPath}

			folders, err := client.InstallAddon(file, destDir)
			if err != nil {
				t.Fatalf("InstallAddon returned an error: %v", err)
			}
			if len(folders) != 1 || folders[0] != "MyAddon" {
				t.Errorf("InstallAddon folders = %v, want [MyAddon]", folders)
			}

			for _, file := range testFiles {
				installedPath := filepath.Join(destDir, file.name)
				got, err := os.ReadFile(installedPath)
				if err != nil {
					t.Fatalf("expected file %q to exist: %v", installedPath, err)
				}
				if string(got) != file.content {
					t.Errorf("file %q content = %q, want %q", installedPath, got, file.content)
				}
			}
		})
	}
}

func TestClient_InstallAddon_RejectsZipSlip(t *testing.T) {
	tests := []struct {
		name  string
		entry string
	}{
		{name: "parent directory", entry: "../evil.txt"},
		{name: "nested parent directory", entry: "MyAddon/../../evil.txt"},
		{name: "absolute path", entry: "/tmp/evil.txt"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			zipPath := filepath.Join(tmpDir, "addon.zip")
			// The safe entry comes first: nothing may be written when any
			// entry is unsafe.
			buildTestZip(t, zipPath, []testFile{
				{name: "MyAddon/MyAddon.toc", content: "toc-content"},
				{name: tt.entry, content: "evil"},
			}, false)

			destDir := filepath.Join(tmpDir, "Interface", "AddOns")
			if err := os.MkdirAll(destDir, 0o755); err != nil {
				t.Fatalf("failed to create dest dir: %v", err)
			}

			_, err := NewClient().InstallAddon(File{Location: zipPath}, destDir)
			if err == nil {
				t.Fatalf("InstallAddon accepted unsafe entry %q", tt.entry)
			}
			if _, err := os.Stat(filepath.Join(tmpDir, "Interface", "evil.txt")); !os.IsNotExist(err) {
				t.Errorf("unsafe entry was written outside the install folder")
			}
			if _, err := os.Stat(filepath.Join(tmpDir, "evil.txt")); !os.IsNotExist(err) {
				t.Errorf("unsafe entry was written outside the install folder")
			}
			if _, err := os.Stat(filepath.Join(destDir, "MyAddon")); !os.IsNotExist(err) {
				t.Errorf("safe entries were written before the archive was rejected")
			}
		})
	}
}

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := NewClient()
	client.APIHost = server.URL
	client.DownloadPath = filepath.Join(t.TempDir(), "wowforge-cli")
	return client
}

func TestClient_GetFiles(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mods/61284/files" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":9801507,"fileName":"Details.zip","displayName":"Details.20261124.15450.172","fileLength":7226339,"gameVersionTypeIds":[517],"dateCreated":"2026-11-24T22:56:50.793Z"}]}`))
	})

	files, err := client.GetFiles(61284)
	if err != nil {
		t.Fatalf("GetFiles returned an error: %v", err)
	}
	if len(files.Data) != 1 {
		t.Fatalf("got %d files, want 1", len(files.Data))
	}
	got := files.Data[0]
	if got.Id != 9801507 || got.DisplayName != "Details.20261124.15450.172" || got.FileLength != 7226339 {
		t.Errorf("decoded file = %+v", got)
	}
}

func TestClient_GetFiles_Errors(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		want    string
	}{
		{
			name:    "not found",
			handler: func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
			want:    "not found",
		},
		{
			name: "server error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "boom", http.StatusInternalServerError)
			},
			want: "500",
		},
		{
			name: "forbidden",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "nope", http.StatusForbidden)
			},
			want: "403",
		},
		{
			name: "invalid JSON",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte("<html>not json</html>"))
			},
			want: "decode",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := testClient(t, tt.handler).GetFiles(1)
			if err == nil {
				t.Fatal("GetFiles returned no error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not mention %q", err, tt.want)
			}
		})
	}
}

func TestClient_GetFiles_NetworkError(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	host := server.URL
	server.Close()

	client := NewClient()
	client.APIHost = host
	if _, err := client.GetFiles(1); err == nil {
		t.Fatal("GetFiles returned no error for an unreachable host")
	}
}

func TestClient_DownloadFile(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mods/1/files/2/download" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.Write([]byte("zip-bytes"))
	})

	file, err := client.DownloadFile(1, File{Id: 2, Filename: "../Addon.zip"})
	if err != nil {
		t.Fatalf("DownloadFile returned an error: %v", err)
	}
	if want := filepath.Join(client.DownloadPath, "Addon.zip"); file.Location != want {
		t.Errorf("Location = %q, want %q", file.Location, want)
	}
	got, err := os.ReadFile(file.Location)
	if err != nil || string(got) != "zip-bytes" {
		t.Errorf("downloaded content = %q, %v", got, err)
	}
}

func TestClient_DownloadFile_ErrorStatus(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "error page", http.StatusInternalServerError)
	})

	if _, err := client.DownloadFile(1, File{Id: 2, Filename: "Addon.zip"}); err == nil {
		t.Fatal("DownloadFile returned no error for a 500 response")
	}
	if _, err := os.Stat(filepath.Join(client.DownloadPath, "Addon.zip")); !os.IsNotExist(err) {
		t.Error("an error response was saved as the zip")
	}
}

func TestClient_Download_ReportsProgress(t *testing.T) {
	body := strings.Repeat("x", 100_000)
	tests := []struct {
		name          string
		contentLength bool
		fileLength    int64
		wantTotal     int64
	}{
		{name: "total from Content-Length", contentLength: true, fileLength: 5, wantTotal: 100_000},
		{name: "total from fileLength", fileLength: 100_000, wantTotal: 100_000},
		{name: "total unknown", wantTotal: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				if tt.contentLength {
					w.Header().Set("Content-Length", "100000")
				} else {
					// Flushing before writing forces chunked encoding, so
					// no Content-Length is sent.
					w.(http.Flusher).Flush()
				}
				w.Write([]byte(body))
			})

			var lastDone, lastTotal int64
			calls := 0
			_, err := client.Download(context.Background(), 1, File{Id: 2, Filename: "Addon.zip", FileLength: tt.fileLength},
				func(done, total int64) {
					calls++
					lastDone, lastTotal = done, total
				})
			if err != nil {
				t.Fatalf("Download returned an error: %v", err)
			}
			if calls < 2 {
				t.Errorf("progress called %d times, want an initial call and at least one update", calls)
			}
			if lastDone != int64(len(body)) || lastTotal != tt.wantTotal {
				t.Errorf("last progress = %d/%d, want %d/%d", lastDone, lastTotal, len(body), tt.wantTotal)
			}
		})
	}
}

func TestClient_Download_CancelRemovesPartialFile(t *testing.T) {
	release := make(chan struct{})
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "200000")
		w.Write([]byte(strings.Repeat("x", 1000)))
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer close(release)

	ctx, cancel := context.WithCancel(context.Background())
	_, err := client.Download(ctx, 1, File{Id: 2, Filename: "Addon.zip"}, func(done, total int64) {
		if done > 0 {
			cancel()
		}
	})
	if err == nil {
		t.Fatal("Download returned no error after cancellation")
	}
	if _, err := os.Stat(filepath.Join(client.DownloadPath, "Addon.zip")); !os.IsNotExist(err) {
		t.Error("cancelled download left a partial file")
	}
}
