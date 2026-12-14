// Package ui prints brew-style output: "==>" header lines, plain lines, and
// "Warning:" and "Error:" lines. Color is used only when the stream is a
// terminal and NO_COLOR is unset or empty (https://no-color.org).
package ui

import (
	"fmt"
	"io"
	"os"
)

const (
	reset         = "\033[0m"
	bold          = "\033[1m"
	boldBlue      = "\033[1;34m"
	blue          = "\033[34m"
	green         = "\033[32m"
	red           = "\033[31m"
	yellowText    = "\033[33m"
	underYellow   = "\033[4;33m"
	underRed      = "\033[4;31m"
	headerArrow   = "==>"
	warningPrefix = "Warning"
	errorPrefix   = "Error"
)

// Printer writes styled lines. Headers and plain lines go to out; warnings
// and errors go to err. Color is decided per stream.
type Printer struct {
	out, err           io.Writer
	outColor, errColor bool
	// live is true when out is a terminal that can redraw a line in place,
	// which progress rows need. NO_COLOR does not affect it.
	live bool
	// width returns the terminal width in columns.
	width func() int
}

// New returns a Printer for the given streams, typically cmd.OutOrStdout()
// and cmd.ErrOrStderr().
func New(out, err io.Writer) *Printer {
	return &Printer{
		out:      out,
		err:      err,
		outColor: colorEnabled(out),
		errColor: colorEnabled(err),
		live:     isTerminal(out) && os.Getenv("TERM") != "dumb",
		width:    func() int { return terminalWidth(out) },
	}
}

// colorEnabled reports whether w is a terminal and NO_COLOR is not set.
func colorEnabled(w io.Writer) bool {
	return os.Getenv("NO_COLOR") == "" && isTerminal(w)
}

// isTerminal reports whether w is a terminal. It uses only the standard
// library: a character device is treated as a terminal.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func style(on bool, code, text string) string {
	if !on {
		return text
	}
	return code + text + reset
}

// Header prints "==> <text>", with a bold blue arrow and bold text on a
// terminal.
func (p *Printer) Header(format string, a ...any) {
	fmt.Fprintf(p.out, "%s %s\n", style(p.outColor, boldBlue, headerArrow), style(p.outColor, bold, fmt.Sprintf(format, a...)))
}

// Level is the result of one check in "doctor".
type Level int

const (
	LevelOK Level = iota
	LevelInfo
	LevelWarn
	LevelError
)

var levelLabels = map[Level]struct{ text, color string }{
	LevelOK:    {"ok", green},
	LevelInfo:  {"info", blue},
	LevelWarn:  {"warn", yellowText},
	LevelError: {"error", red},
}

// Status prints a check result: a level label padded to 5 columns (green
// ok, blue info, yellow warn, red error on a terminal), then the message.
func (p *Printer) Status(level Level, format string, a ...any) {
	label := levelLabels[level]
	padded := fmt.Sprintf("%-5s", label.text)
	fmt.Fprintf(p.out, "%s  %s\n", style(p.outColor, label.color, padded), fmt.Sprintf(format, a...))
}

// Bold prints a line in bold on a terminal.
func (p *Printer) Bold(format string, a ...any) {
	fmt.Fprintln(p.out, style(p.outColor, bold, fmt.Sprintf(format, a...)))
}

// Line prints an unstyled line.
func (p *Printer) Line(format string, a ...any) {
	fmt.Fprintf(p.out, format+"\n", a...)
}

// Warn prints "Warning: <message>" to the error stream.
func (p *Printer) Warn(format string, a ...any) {
	fmt.Fprintf(p.err, "%s: %s\n", style(p.errColor, underYellow, warningPrefix), fmt.Sprintf(format, a...))
}

// Error prints "Error: <message>" to the error stream.
func (p *Printer) Error(format string, a ...any) {
	fmt.Fprintf(p.err, "%s: %s\n", style(p.errColor, underRed, errorPrefix), fmt.Sprintf(format, a...))
}

// Plural returns "<n> <word>" with an "s" added when n is not 1.
func Plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}
