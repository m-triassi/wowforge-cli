package cmd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/m-triassi/wowforge-cli/internal/files"
	"github.com/m-triassi/wowforge-cli/internal/state"
	"github.com/m-triassi/wowforge-cli/internal/ui"
	"github.com/m-triassi/wowforge-cli/pkg/curseforge"
	"github.com/spf13/viper"
)

// The shared steps of install, upgrade, and reinstall: check CurseForge for
// the newest file, fetch every download, then install each one (section 6.0
// of the spec).

// errNoCompatibleFile marks an addon with no file for the configured flavor.
var errNoCompatibleFile = errors.New("no compatible file")

// latestFile returns the newest file of addon id that is compatible with
// the configured flavor.
func latestFile(client *curseforge.Client, id int) (curseforge.File, error) {
	files, err := client.GetFiles(id)
	if err != nil {
		return curseforge.File{}, fmt.Errorf("could not fetch files for addon %d: %w", id, err)
	}
	flavor := viper.GetString("flavor")
	file := client.NegotiateFile(files, flavor)
	if file.Id == 0 {
		return curseforge.File{}, fmt.Errorf("%w for addon %d and flavor %q", errNoCompatibleFile, id, flavor)
	}
	return file, nil
}

// checkResult compares one tracked addon with CurseForge.
type checkResult struct {
	id    int
	entry state.Addon
	// file is the newest compatible file; zero when err is set.
	file curseforge.File
	err  error
}

// outdated reports whether a newer compatible file exists. Entries saved
// before file IDs were tracked (file_id 0) are always outdated.
func (r checkResult) outdated() bool {
	return r.err == nil && r.entry.FileID != r.file.Id
}

// checkAddons finds the newest compatible file for each ID, in order.
func checkAddons(client *curseforge.Client, addons map[int]state.Addon, ids []int) []checkResult {
	results := make([]checkResult, len(ids))
	for i, id := range ids {
		file, err := latestFile(client, id)
		results[i] = checkResult{id: id, entry: addons[id], file: file, err: err}
	}
	return results
}

// download is one addon file to fetch; after fetching, file.Location is set.
type download struct {
	id   int
	file curseforge.File
}

// fetchAll is the fetch phase: it downloads each file in turn with a
// progress row. A failed download prints "Error: <label>: <reason>" right
// after its row, is counted in failed, and the rest continue. If ctx is
// cancelled, every zip fetched so far is deleted and the context error is
// returned.
func fetchAll(ctx context.Context, p *ui.Printer, client *curseforge.Client, downloads []download, label func(id int) string) (fetched []download, failed int, err error) {
	p.Header("Fetching %s", ui.Plural(len(downloads), "download"))

	nameWidth := 0
	for _, d := range downloads {
		nameWidth = max(nameWidth, utf8.RuneCountInString(d.file.Filename))
	}

	for _, d := range downloads {
		row := p.StartProgress(d.file.Filename, nameWidth)
		got, err := client.Download(ctx, d.id, d.file, row.Update)
		if err != nil {
			row.Fail()
			if ctx.Err() != nil {
				for _, f := range fetched {
					_ = os.Remove(f.file.Location)
				}
				return nil, 0, ctx.Err()
			}
			p.Error("%s: %v", label(d.id), err)
			failed++
			continue
		}
		row.Done()
		d.file = got
		fetched = append(fetched, d)
	}
	return fetched, failed, nil
}

// keptFolder is a folder left in place because other tracked addons use it.
type keptFolder struct {
	folder string
	users  string // "WeakAuras 65387, Plater 100547"
}

// splitShared separates folders that addon self may delete from those that
// another tracked addon also lists (the shared-folder rule, section 6.2).
func splitShared(addons map[int]state.Addon, self int, folders []string) (remove []string, kept []keptFolder) {
	for _, folder := range folders {
		var users []string
		for _, owner := range state.Owners(addons, folder) {
			if owner != self {
				users = append(users, addons[owner].Label(owner))
			}
		}
		if len(users) == 0 {
			remove = append(remove, folder)
			continue
		}
		kept = append(kept, keptFolder{folder: folder, users: strings.Join(users, ", ")})
	}
	return remove, kept
}

// deleteFolders deletes the named folders from the AddOns folder. Every name
// is validated before anything is deleted.
func deleteFolders(installPath string, folders []string) error {
	paths := make([]string, len(folders))
	for i, folder := range folders {
		path, err := filesystem.AddonPath(installPath, folder)
		if err != nil {
			return err
		}
		paths[i] = path
	}
	for _, path := range paths {
		if err := filesystem.Delete(path); err != nil {
			return err
		}
	}
	return nil
}

// printKept prints the "Kept ..." line for each shared folder.
func printKept(p *ui.Printer, kept []keptFolder) {
	for _, k := range kept {
		p.Line("Kept %s (also used by %s)", k.folder, k.users)
	}
}

// installDownloaded is the install phase for one addon. Before unpacking it
// warns about incoming folders that another tracked addon already uses, and
// deletes folders the installed version had that the new one does not
// (keeping shared ones). It then unpacks the zip, deletes it, and returns
// entry updated with the file details, folders, and a name resolved from the
// TOC files. entry.Pinned and entry.Slug are kept.
func installDownloaded(p *ui.Printer, client *curseforge.Client, dest string, addons map[int]state.Addon, id int, file curseforge.File, entry state.Addon) (state.Addon, error) {
	// The zip is no longer needed whatever happens; leftovers are temp data.
	defer os.Remove(file.Location)

	incoming, err := curseforge.ZipFolders(file.Location)
	if err != nil {
		return entry, fmt.Errorf("could not read %s: %w", file.Filename, err)
	}

	for _, folder := range incoming {
		if slices.Contains(entry.Folders, folder) {
			continue
		}
		_, kept := splitShared(addons, id, []string{folder})
		for _, k := range kept {
			p.Warn("folder %s is also used by %s", k.folder, k.users)
		}
	}

	var dropped []string
	for _, folder := range entry.Folders {
		if !slices.Contains(incoming, folder) {
			dropped = append(dropped, folder)
		}
	}
	remove, kept := splitShared(addons, id, dropped)
	var removed []string
	for _, folder := range remove {
		// Only report folders that are actually there; reinstall has
		// already deleted them.
		if _, err := os.Stat(filepath.Join(dest, folder)); err == nil {
			removed = append(removed, folder)
		}
	}
	if err := deleteFolders(dest, remove); err != nil {
		return entry, err
	}

	folders, err := client.InstallAddon(file, dest)
	if err != nil {
		return entry, fmt.Errorf("could not install addon %d into %s: %w", id, dest, err)
	}

	entry.FileID = file.Id
	entry.FileName = file.Filename
	entry.Version = file.DisplayName
	entry.FileDate = file.DateCreated.UTC().Format(time.RFC3339Nano)
	entry.Folders = folders
	entry.RefreshName(state.ResolveName(dest, folders, file.Filename))

	p.Header("Installing %s", joinNonEmpty(displayName(id, entry), entry.Version))
	primary := filepath.Join(dest, state.PrimaryFolder(dest, folders, file.Filename))
	p.Line("%s: %s, %s", primary, ui.Plural(len(folders), "folder"), ui.Size(folderSize(dest, folders)))
	for _, folder := range removed {
		p.Line("Removed %s (not in the new version)", folder)
	}
	if len(dropped) > 0 {
		printKept(p, kept)
	}
	return entry, nil
}

// refreshAPINames stores CurseForge's own name and slug for the given
// addons (name source "api", section 5.3) when an API key is set. It makes
// one batch request. Failures only warn: the TOC names already stored are
// good enough. It reports whether anything changed.
func refreshAPINames(ctx context.Context, p *ui.Printer, addons map[int]state.Addon, ids []int) bool {
	if len(ids) == 0 || viper.GetString("api-key") == "" {
		return false
	}
	mods, err := newCoreClient().GetMods(ctx, ids)
	if err != nil {
		p.Warn("could not fetch addon names from CurseForge: %v", err)
		return false
	}
	changed := false
	for _, mod := range mods {
		entry, ok := addons[mod.ID]
		if !ok {
			continue
		}
		if entry.RefreshName(mod.Name, state.SourceAPI) {
			changed = true
		}
		if mod.Slug != "" && entry.Slug != mod.Slug {
			entry.Slug = mod.Slug
			changed = true
		}
		addons[mod.ID] = entry
	}
	return changed
}

// folderSize is the total size of the regular files in the given folders.
func folderSize(dest string, folders []string) int64 {
	var total int64
	for _, folder := range folders {
		_ = filepath.WalkDir(filepath.Join(dest, folder), func(_ string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
			return nil
		})
	}
	return total
}

// installedVersion is the stored version, or "unknown" for entries saved
// before versions were tracked.
func installedVersion(a state.Addon) string {
	if a.FileID == 0 || a.Version == "" {
		return "unknown"
	}
	return a.Version
}

// versionOf is the file's display name, falling back to its file name.
func versionOf(f curseforge.File) string {
	if f.DisplayName != "" {
		return f.DisplayName
	}
	return f.Filename
}

// upToDateMessage is the line printed when no addon needs upgrading.
func upToDateMessage(n int) string {
	if n == 1 {
		return "1 addon is up to date."
	}
	return fmt.Sprintf("All %d addons are up to date.", n)
}

// pluralWord returns word with an "s" added when n is not 1.
func pluralWord(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// joinNonEmpty joins the non-empty parts with spaces.
func joinNonEmpty(parts ...string) string {
	kept := parts[:0:0]
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, " ")
}
