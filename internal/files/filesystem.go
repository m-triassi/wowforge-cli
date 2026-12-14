package filesystem

import (
	"fmt"
	"os"
	"path/filepath"
)

// AddonPath joins an addon folder name onto the AddOns folder. The name must
// be a single path element, so a hand-edited config cannot point a delete
// outside the AddOns folder.
func AddonPath(installPath, folder string) (string, error) {
	if folder == "" || folder == "." || folder == ".." || folder != filepath.Base(folder) {
		return "", fmt.Errorf("refusing to use folder name %q: it is not a single folder name", folder)
	}
	return filepath.Join(installPath, folder), nil
}

// Delete removes a file or folder and everything inside it. A missing path
// is not an error.
func Delete(path string) error {
	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("could not delete %s: %w", path, err)
	}
	return nil
}
