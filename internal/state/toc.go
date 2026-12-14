package state

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	colorCode     = regexp.MustCompile(`\|c[0-9a-fA-F]{8}`)
	textureEscape = regexp.MustCompile(`\|T[^|]*\|t`)
	whitespace    = regexp.MustCompile(`\s+`)
)

// CleanTitle strips WoW UI escapes from a TOC title: color codes
// (|cAARRGGBB ... |r) and texture escapes (|T...|t).
func CleanTitle(title string) string {
	title = textureEscape.ReplaceAllString(title, "")
	title = colorCode.ReplaceAllString(title, "")
	title = strings.ReplaceAll(title, "|r", "")
	return strings.TrimSpace(whitespace.ReplaceAllString(title, " "))
}

type tocInfo struct {
	title   string
	hasDeps bool
}

func readTOC(path string) (tocInfo, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return tocInfo{}, err
	}
	info := tocInfo{}
	text := strings.TrimPrefix(string(data), "\ufeff")
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "##") {
			continue
		}
		key, value, found := strings.Cut(strings.TrimPrefix(line, "##"), ":")
		if !found {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "title":
			if info.title == "" {
				info.title = CleanTitle(value)
			}
		case "dependencies", "requireddeps":
			if strings.TrimSpace(value) != "" {
				info.hasDeps = true
			}
		}
	}
	return info, nil
}

// tocPath finds the TOC for a folder: <folder>.toc first, then the first
// flavor-specific <folder>_*.toc (such as <folder>_Mainline.toc).
func tocPath(installPath, folder string) (string, bool) {
	dir := filepath.Join(installPath, folder)
	exact := filepath.Join(dir, folder+".toc")
	if info, err := os.Stat(exact); err == nil && !info.IsDir() {
		return exact, true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() && strings.HasPrefix(name, folder+"_") && strings.EqualFold(filepath.Ext(name), ".toc") {
			return filepath.Join(dir, name), true
		}
	}
	return "", false
}

// PrimaryFolder picks the folder that represents the addon, in order:
//  1. the folder whose name is a prefix of every other folder;
//  2. the folder whose name begins the downloaded zip's file name, followed
//     by "-", "_", "." or the end (longest match, ignoring case), so
//     DBM-Core-12.1.26.zip picks DBM-Core; skipped when fileName is empty;
//  3. the first folder (alphabetically) whose TOC declares no dependencies;
//  4. the first folder alphabetically.
func PrimaryFolder(installPath string, folders []string, fileName string) string {
	if len(folders) == 0 {
		return ""
	}
	sorted := slices.Clone(folders)
	slices.Sort(sorted)

	for _, candidate := range sorted {
		prefixOfAll := true
		for _, other := range sorted {
			if !strings.HasPrefix(other, candidate) {
				prefixOfAll = false
				break
			}
		}
		if prefixOfAll {
			return candidate
		}
	}

	if match := folderFromFileName(sorted, fileName); match != "" {
		return match
	}

	for _, candidate := range sorted {
		path, ok := tocPath(installPath, candidate)
		if !ok {
			continue
		}
		if info, err := readTOC(path); err == nil && !info.hasDeps {
			return candidate
		}
	}
	return sorted[0]
}

// folderFromFileName returns the longest folder name that begins fileName
// and is followed by "-", "_", "." or the end of the name, ignoring case.
func folderFromFileName(folders []string, fileName string) string {
	name := strings.ToLower(fileName)
	best := ""
	for _, folder := range folders {
		rest, found := strings.CutPrefix(name, strings.ToLower(folder))
		if !found || (rest != "" && !strings.ContainsRune("-_.", rune(rest[0]))) {
			continue
		}
		if len(folder) > len(best) {
			best = folder
		}
	}
	return best
}

// ResolveName returns the addon name from the primary folder's TOC title
// (source "toc"), falling back to the primary folder name (source "folder").
// fileName is the downloaded zip's name, or empty when unknown (see
// PrimaryFolder). It returns empty strings when no folders are recorded.
func ResolveName(installPath string, folders []string, fileName string) (name, source string) {
	primary := PrimaryFolder(installPath, folders, fileName)
	if primary == "" {
		return "", ""
	}
	if path, ok := tocPath(installPath, primary); ok {
		if info, err := readTOC(path); err == nil && info.title != "" {
			return info.title, SourceTOC
		}
	}
	return primary, SourceFolder
}
