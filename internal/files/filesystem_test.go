package filesystem

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAddonPath(t *testing.T) {
	root := filepath.Join("wow", "Interface", "AddOns")
	if got, err := AddonPath(root, "Details"); err != nil || got != filepath.Join(root, "Details") {
		t.Errorf("AddonPath(Details) = %q, %v", got, err)
	}
	// Folder names are kept exactly, including case (upstream issue #22).
	if got, err := AddonPath(root, "OmniCD"); err != nil || got != filepath.Join(root, "OmniCD") {
		t.Errorf("AddonPath(OmniCD) = %q, %v", got, err)
	}

	for _, bad := range []string{"", ".", "..", "../Escape", "Nested/Folder", "/abs"} {
		if _, err := AddonPath(root, bad); err == nil {
			t.Errorf("AddonPath accepted %q", bad)
		}
	}
}

func TestDelete(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "Addon")
	if err := os.MkdirAll(filepath.Join(target, "Libs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "Libs", "Lib.lua"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Delete(target); err != nil {
		t.Fatalf("Delete returned an error: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Error("Delete left the folder in place")
	}
	// Deleting something already gone is not an error.
	if err := Delete(target); err != nil {
		t.Errorf("Delete of a missing path returned %v", err)
	}
}
