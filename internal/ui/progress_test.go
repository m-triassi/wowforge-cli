package ui

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRowBody(t *testing.T) {
	tests := []struct {
		name        string
		file        string
		done, total int64
		state       rowState
		width       int
		nameWidth   int
		want        string
	}{
		{
			name: "half downloaded", file: "Details.zip", done: 3_450_000, total: 6_900_000,
			state: rowDownloading, width: 60, nameWidth: 11,
			// available 57; "   3.5MB/  6.9MB" is 16 wide; the bar fills
			// 57-16-11-1 = 29 columns, half of them "#".
			want: "Details.zip " + strings.Repeat("#", 15) + strings.Repeat(" ", 14) + "   3.5MB/  6.9MB",
		},
		{
			name: "unknown total", file: "Details.zip", done: 1_200, total: 0,
			state: rowDownloading, width: 40, nameWidth: 11,
			want: "Details.zip" + strings.Repeat(" ", 10) + "   1.2KB/-------",
		},
		{
			name: "finished", file: "Details.zip", done: 6_900_000, total: 6_900_000,
			state: rowDone, width: 40, nameWidth: 11,
			want: "Details.zip" + strings.Repeat(" ", 10) + "   6.9MB/  6.9MB",
		},
		{
			name: "failed shows only the name", file: "Details.zip", done: 10, total: 100,
			state: rowFailed, width: 40, nameWidth: 11,
			want: "Details.zip",
		},
		{
			name: "narrow terminal truncates the name", file: "Details-Details.20261124.15450.172.zip", done: 6_900_000, total: 6_900_000,
			state: rowDone, width: 30, nameWidth: 38,
			want: "Details-Det" + "   6.9MB/  6.9MB", // 27 columns: 11 for the name, 16 for sizes
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := rowBody(tt.file, tt.done, tt.total, tt.state, tt.width, tt.nameWidth)
			if got != tt.want {
				t.Errorf("rowBody =\n%q\nwant\n%q", got, tt.want)
			}
			if n := utf8.RuneCountInString(got); n > tt.width-3 {
				t.Errorf("row is %d columns, wider than %d", n, tt.width-3)
			}
		})
	}
}

func TestSize(t *testing.T) {
	tests := []struct {
		bytes int64
		short string
		row   string
	}{
		{22, "22B", " 22.0 B"},
		{999, "999B", "999.0 B"},
		{1_000, "1KB", "  1.0KB"},
		{21_400_000, "21.4MB", " 21.4MB"},
		{999_960, "1MB", "  1.0MB"},
		{7_226_339, "7.2MB", "  7.2MB"},
	}
	for _, tt := range tests {
		if got := Size(tt.bytes); got != tt.short {
			t.Errorf("Size(%d) = %q, want %q", tt.bytes, got, tt.short)
		}
		if got := rowSize(tt.bytes); got != tt.row {
			t.Errorf("rowSize(%d) = %q, want %q", tt.bytes, got, tt.row)
		}
	}
}

func TestProgress_NotATerminal(t *testing.T) {
	var out, errOut bytes.Buffer
	p := New(&out, &errOut)

	row := p.StartProgress("Details.zip", 11)
	row.Update(500, 1000)
	row.Update(1000, 1000)
	row.Done()
	p.StartProgress("DBM.zip", 11).Fail()

	if out.Len() != 0 {
		t.Errorf("stdout = %q, want nothing", out.String())
	}
	if got, want := errOut.String(), "✔︎ Details.zip\n✘ DBM.zip\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestProgress_TerminalRedrawsOneRow(t *testing.T) {
	var out, errOut bytes.Buffer
	p := &Printer{out: &out, err: &errOut, live: true, width: func() int { return 40 }}

	row := p.StartProgress("Details.zip", 11)
	row.Update(6_900_000, 6_900_000)
	row.Done()

	got := out.String()
	if !strings.HasPrefix(got, "\r") {
		t.Errorf("row does not start with a carriage return: %q", got)
	}
	if strings.Count(got, "\n") != 1 || !strings.HasSuffix(got, "\n") {
		t.Errorf("row should end with exactly one newline: %q", got)
	}
	final := got[strings.LastIndex(got, "\r")+1:]
	want := "✔︎ Details.zip" + strings.Repeat(" ", 10) + "   6.9MB/  6.9MB\033[K\n"
	if final != want {
		t.Errorf("final row = %q, want %q", final, want)
	}
	if strings.Contains(got, "\033[3") {
		t.Errorf("color codes written with color off: %q", got)
	}
	if errOut.Len() != 0 {
		t.Errorf("stderr = %q, want nothing on a terminal", errOut.String())
	}
}
