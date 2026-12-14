package ui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrinter_PlainWhenNotATerminal(t *testing.T) {
	var out, errOut bytes.Buffer
	p := New(&out, &errOut)
	p.Header("Downloading %s", "Details.zip")
	p.Line("Kept %s", "Ace3")
	p.Warn("folder %s is shared", "Ace3")
	p.Error("addon %d is not installed", 5)

	if got, want := out.String(), "==> Downloading Details.zip\nKept Ace3\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if got, want := errOut.String(), "Warning: folder Ace3 is shared\nError: addon 5 is not installed\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestPrinter_ColorWhenForced(t *testing.T) {
	var out, errOut bytes.Buffer
	p := &Printer{out: &out, err: &errOut, outColor: true, errColor: true}
	p.Header("Installing %s", "Details")
	p.Warn("careful")
	p.Error("failed")

	if got, want := out.String(), "\033[1;34m==>\033[0m \033[1mInstalling Details\033[0m\n"; got != want {
		t.Errorf("header = %q, want %q", got, want)
	}
	if !strings.Contains(errOut.String(), "\033[4;33mWarning\033[0m: careful") {
		t.Errorf("warning not colored: %q", errOut.String())
	}
	if !strings.Contains(errOut.String(), "\033[4;31mError\033[0m: failed") {
		t.Errorf("error not colored: %q", errOut.String())
	}
}

func TestColorEnabled(t *testing.T) {
	if colorEnabled(&bytes.Buffer{}) {
		t.Error("color enabled for a buffer")
	}

	f, err := os.Create(filepath.Join(t.TempDir(), "out.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if colorEnabled(f) {
		t.Error("color enabled for a regular file (redirected output)")
	}

	t.Setenv("NO_COLOR", "1")
	if colorEnabled(os.Stdout) {
		t.Error("color enabled with NO_COLOR set")
	}
}

func TestPlural(t *testing.T) {
	if got := Plural(1, "folder"); got != "1 folder" {
		t.Errorf("Plural(1) = %q", got)
	}
	if got := Plural(8, "folder"); got != "8 folders" {
		t.Errorf("Plural(8) = %q", got)
	}
	if got := Plural(0, "addon"); got != "0 addons" {
		t.Errorf("Plural(0) = %q", got)
	}
}
