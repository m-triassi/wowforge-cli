//go:build !unix

package ui

import "io"

// terminalWidth is not implemented outside Unix; releases target Linux and
// macOS only. Rows fall back to 80 columns.
func terminalWidth(io.Writer) int { return 0 }
