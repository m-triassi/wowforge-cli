package ui

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// CheckMark is U+2714 followed by U+FE0E, which forces text (not emoji)
	// rendering, as brew does.
	CheckMark = "✔︎"
	crossMark = "✘"

	redrawInterval = 50 * time.Millisecond
	frameInterval  = 100 * time.Millisecond
	defaultWidth   = 80
	unknownTotal   = "-------"
)

// spinnerFrames are brew's download spinner frames.
var spinnerFrames = []string{"⠋", "⠙", "⠚", "⠞", "⠖", "⠦", "⠴", "⠲", "⠳", "⠓"}

type rowState int

const (
	rowDownloading rowState = iota
	rowDone
	rowFailed
)

// Progress is one download's row. On a terminal it redraws in place every
// 50 ms until Done or Fail; otherwise Done or Fail prints a single line to
// the error stream.
type Progress struct {
	p         *Printer
	name      string
	nameWidth int
	started   time.Time

	mu          sync.Mutex
	done, total int64

	stop, stopped chan struct{}
}

// StartProgress begins a row for a download named name. nameWidth is the
// longest name in the batch, so bars line up across rows.
func (p *Printer) StartProgress(name string, nameWidth int) *Progress {
	r := &Progress{
		p:         p,
		name:      name,
		nameWidth: max(nameWidth, utf8.RuneCountInString(name)),
		started:   time.Now(),
	}
	if p.live {
		r.stop = make(chan struct{})
		r.stopped = make(chan struct{})
		r.mu.Lock()
		r.draw(rowDownloading, "\r", "")
		r.mu.Unlock()
		go r.redraw()
	}
	return r
}

func (r *Progress) redraw() {
	defer close(r.stopped)
	ticker := time.NewTicker(redrawInterval)
	defer ticker.Stop()
	for {
		select {
		case <-r.stop:
			return
		case <-ticker.C:
			r.mu.Lock()
			r.draw(rowDownloading, "\r", "")
			r.mu.Unlock()
		}
	}
}

// Update records the bytes downloaded so far and the total (0 if unknown).
// It has the signature curseforge.Client.Download expects.
func (r *Progress) Update(done, total int64) {
	r.mu.Lock()
	r.done, r.total = done, total
	r.mu.Unlock()
}

// Done ends the row with a check mark.
func (r *Progress) Done() { r.finish(rowDone) }

// Fail ends the row with a cross.
func (r *Progress) Fail() { r.finish(rowFailed) }

func (r *Progress) finish(state rowState) {
	if r.p.live {
		close(r.stop)
		<-r.stopped
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.p.live {
		r.draw(state, "\r", "\n")
		return
	}
	fmt.Fprintf(r.p.err, "%s %s\n", r.status(state, r.p.errColor), r.name)
}

// draw writes the row; the caller holds r.mu.
func (r *Progress) draw(state rowState, prefix, suffix string) {
	width := defaultWidth
	if r.p.width != nil {
		if w := r.p.width(); w > 0 {
			width = w
		}
	}
	body := rowBody(r.name, r.done, r.total, state, width, r.nameWidth)
	fmt.Fprintf(r.p.out, "%s%s %s\033[K%s", prefix, r.status(state, r.p.outColor), body, suffix)
}

func (r *Progress) status(state rowState, color bool) string {
	switch state {
	case rowDone:
		return style(color, green, CheckMark)
	case rowFailed:
		return style(color, red, crossMark)
	}
	frame := int(time.Since(r.started)/frameInterval) % len(spinnerFrames)
	return style(color, blue, spinnerFrames[frame])
}

// rowBody lays out everything after the status glyph, following brew's
// message_with_progress: the name padded to fill the line, then a bar while
// downloading, then "<done>/<total>". The result fits in width-3 columns.
func rowBody(name string, done, total int64, state rowState, width, nameWidth int) string {
	available := width - 3
	if available <= 0 {
		return ""
	}
	if state == rowFailed {
		return truncate(name, available)
	}

	doneSize := rowSize(done)
	totalSize := unknownTotal
	switch {
	case state == rowDone:
		totalSize = doneSize
	case total > 0:
		totalSize = rowSize(total)
	}
	progress := " " + doneSize + "/" + totalSize

	if state == rowDownloading && total > 0 {
		barLen := max(4, available-len(progress)-nameWidth-1)
		fraction := math.Min(1, math.Max(0, float64(done)/float64(total)))
		used := int(math.Round(fraction * float64(barLen)))
		progress = " " + strings.Repeat("#", used) + strings.Repeat(" ", barLen-used) + progress
	}

	nameLen := available - len(progress)
	if nameLen <= 0 {
		return truncate(name, available)
	}
	name = truncate(name, nameLen)
	return name + strings.Repeat(" ", nameLen-utf8.RuneCountInString(name)) + progress
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// sizeUnit converts bytes to brew's SI units (1 KB = 1,000 bytes).
func sizeUnit(bytes int64) (float64, string) {
	size := float64(bytes)
	unit := "B"
	for _, next := range []string{"KB", "MB", "GB"} {
		if math.Round(math.Abs(size)*10)/10 < 1000 {
			break
		}
		size /= 1000
		unit = next
	}
	return size, unit
}

// rowSize formats a size for a progress row in fixed width: "  6.9MB".
func rowSize(bytes int64) string {
	size, unit := sizeUnit(bytes)
	return fmt.Sprintf("%5.1f%2s", size, unit)
}

// Size formats a size in brew's short form: "21.4MB", "22B".
func Size(bytes int64) string {
	size, unit := sizeUnit(bytes)
	size = math.Round(size*10) / 10
	if size == math.Trunc(size) {
		return fmt.Sprintf("%d%s", int64(size), unit)
	}
	return fmt.Sprintf("%.1f%s", size, unit)
}
