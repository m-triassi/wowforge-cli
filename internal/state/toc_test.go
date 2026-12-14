package state

import "testing"

func TestCleanTitle(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"Details! Damage Meter", "Details! Damage Meter"},
		{"|cffffaa00Details!|r Damage Meter", "Details! Damage Meter"},
		{"|cFF00FF00Deadly|r |cffFFFFFFBoss Mods|r", "Deadly Boss Mods"},
		{"|TInterface\\Icons\\INV_Misc_Bag_08:16|t Bagnon", "Bagnon"},
		{"  WeakAuras   2 ", "WeakAuras 2"},
	}
	for _, tt := range tests {
		if got := CleanTitle(tt.in); got != tt.want {
			t.Errorf("CleanTitle(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestResolveName_ReadsTOCTitle(t *testing.T) {
	install := t.TempDir()
	// Byte order mark and CRLF line endings, as some authors ship them.
	writeTOC(t, install, "Bagnon", "Bagnon.toc", "\ufeff## Interface: 110200\r\n## Title: |cff00ff00Bagnon|r\r\n## Notes: Bags\r\n")

	name, source := ResolveName(install, []string{"Bagnon"}, "")
	if name != "Bagnon" || source != SourceTOC {
		t.Errorf("ResolveName = %q (%s), want Bagnon (toc)", name, source)
	}
}

func TestResolveName_FlavorTOC(t *testing.T) {
	install := t.TempDir()
	writeTOC(t, install, "Questie", "Questie_Vanilla.toc", "## Title: Questie Vanilla\n")
	writeTOC(t, install, "Questie", "Questie_Mainline.toc", "## Title: Questie\n")

	// Alphabetically first flavor TOC wins when there is no Questie.toc.
	name, source := ResolveName(install, []string{"Questie"}, "")
	if name != "Questie" || source != SourceTOC {
		t.Errorf("ResolveName = %q (%s), want Questie (toc)", name, source)
	}

	writeTOC(t, install, "Questie", "Questie.toc", "## Title: Questie Generic\n")
	if name, _ := ResolveName(install, []string{"Questie"}, ""); name != "Questie Generic" {
		t.Errorf("ResolveName = %q, want the exact <folder>.toc to win", name)
	}
}

func TestResolveName_FallsBackToFolder(t *testing.T) {
	name, source := ResolveName(t.TempDir(), []string{"DBM-Core"}, "")
	if name != "DBM-Core" || source != SourceFolder {
		t.Errorf("ResolveName = %q (%s), want DBM-Core (folder)", name, source)
	}
	if name, source := ResolveName(t.TempDir(), nil, ""); name != "" || source != "" {
		t.Errorf("ResolveName(no folders) = %q (%s), want empty", name, source)
	}
}

func TestPrimaryFolder(t *testing.T) {
	t.Run("prefix of every other folder", func(t *testing.T) {
		got := PrimaryFolder(t.TempDir(), []string{"Details_DataStorage", "Details", "Details_EncounterDetails"}, "")
		if got != "Details" {
			t.Errorf("PrimaryFolder = %q, want Details", got)
		}
	})

	t.Run("folder without dependencies", func(t *testing.T) {
		install := t.TempDir()
		writeTOC(t, install, "Alpha_Plugin", "Alpha_Plugin.toc", "## Title: Plugin\n## Dependencies: Main\n")
		writeTOC(t, install, "Main", "Main_Mainline.toc", "## Title: Main\n")
		writeTOC(t, install, "Zed", "Zed.toc", "## Title: Zed\n## RequiredDeps: Main\n")
		// No folder is a prefix of the others, and Main is not first
		// alphabetically, so only the dependency rule picks it.
		got := PrimaryFolder(install, []string{"Zed", "Alpha_Plugin", "Main"}, "")
		if got != "Main" {
			t.Errorf("PrimaryFolder = %q, want Main", got)
		}
	})

	t.Run("zip file name beats the dependency rule", func(t *testing.T) {
		// Deadly Boss Mods: DBM-Core depends on DBM-StatusBarTimers, so the
		// dependency rule alone would pick the timers module.
		install := t.TempDir()
		writeTOC(t, install, "DBM-Core", "DBM-Core.toc", "## Title: <DBM Core> Main Core\n## Dependencies: DBM-StatusBarTimers\n")
		writeTOC(t, install, "DBM-StatusBarTimers", "DBM-StatusBarTimers.toc", "## Title: <DBM Core> Status Bar Timers\n")
		writeTOC(t, install, "DBM-GUI", "DBM-GUI.toc", "## Title: <DBM Core> GUI\n## RequiredDeps: DBM-Core\n")
		folders := []string{"DBM-StatusBarTimers", "DBM-GUI", "DBM-Core"}

		if got := PrimaryFolder(install, folders, "DBM-Core-12.1.26.zip"); got != "DBM-Core" {
			t.Errorf("PrimaryFolder with zip name = %q, want DBM-Core", got)
		}
		if got := PrimaryFolder(install, folders, ""); got != "DBM-StatusBarTimers" {
			t.Errorf("PrimaryFolder without zip name = %q, want the dependency rule's pick", got)
		}
		if name, _ := ResolveName(install, folders, "DBM-Core-12.1.26.zip"); name != "<DBM Core> Main Core" {
			t.Errorf("ResolveName = %q, want the DBM-Core title", name)
		}
	})

	t.Run("zip file name match rules", func(t *testing.T) {
		tests := []struct {
			fileName string
			want     string
		}{
			{"DBM-Core-12.1.26.zip", "DBM-Core"}, // longest match beats "DBM"
			{"dbm-core_v12.zip", "DBM-Core"},     // case-insensitive, "_" delimiter
			{"DBM-Core.zip", "DBM-Core"},         // "." delimiter
			{"DBM-CoreExtras-1.zip", "DBM"},      // "DBM-Core" lacks a delimiter after it
			{"DBMish-1.zip", ""},                 // "DBM" lacks a delimiter after it
			{"Something-Else-1.0.zip", ""},       // no folder matches
		}
		for _, tt := range tests {
			if got := folderFromFileName([]string{"DBM", "DBM-Core", "DBM-GUI"}, tt.fileName); got != tt.want {
				t.Errorf("folderFromFileName(%q) = %q, want %q", tt.fileName, got, tt.want)
			}
		}
	})

	t.Run("alphabetical fallback", func(t *testing.T) {
		got := PrimaryFolder(t.TempDir(), []string{"Zeta", "Alpha", "Mu"}, "")
		if got != "Alpha" {
			t.Errorf("PrimaryFolder = %q, want Alpha", got)
		}
	})
}
