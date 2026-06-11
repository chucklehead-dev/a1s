// Package modal renders bounded, bordered modal frames: width clamping,
// title/body splitting, and box composition. It is a pure rendering helper
// with no interaction state. Contract: docs/components/modal.md.
package modal

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/tui/shell"
)

// Spec describes one centered modal. Callers own modal content semantics.
type Spec struct {
	Title       string
	Body        string
	Width       int
	Height      int
	Y           int
	BorderColor string
}

func Render(spec Spec) string {
	return strings.Join(shell.Box(spec.Title, spec.Body, spec.Width, spec.Height, shell.BoxStyle{BorderColor: spec.BorderColor}), "\n")
}

// MaxFrameWidth caps modal frames so very wide terminals don't stretch
// dialogs into unreadable lines.
const MaxFrameWidth = 84

// FrameWidth is the modal frame width for a terminal width: the terminal
// minus side margins, clamped to [2, MaxFrameWidth]. A non-positive width
// (size not yet known) gets the full cap.
func FrameWidth(width int) int {
	if width <= 0 {
		return MaxFrameWidth
	}
	frame := width - 4
	if frame < 2 {
		frame = 2
	}
	if frame > MaxFrameWidth {
		frame = MaxFrameWidth
	}
	return frame
}

// ContentWidth is the usable content width inside a FrameWidth frame
// (borders subtracted), never less than 1.
func ContentWidth(width int) int {
	frame := FrameWidth(width)
	if frame <= 2 {
		return 1
	}
	return frame - 2
}

// TitleAndBody splits a raw view into its first line (the title) and the
// rest (the body), skipping one blank separator line if present. A single
// line is all body. The title is trimmed of trailing spaces: views composed
// with lipgloss.JoinVertical pad every line to the widest one, and a
// space-padded title would exceed the frame width and be dropped by Box.
func TitleAndBody(raw string) (string, string) {
	raw = strings.TrimRight(raw, "\n")
	lines := strings.Split(raw, "\n")
	if len(lines) < 2 {
		return "", raw
	}
	title := strings.TrimRight(lines[0], " ")
	bodyStart := 1
	if strings.TrimSpace(lines[1]) == "" {
		bodyStart = 2
	}
	if bodyStart >= len(lines) {
		return title, ""
	}
	return title, strings.Join(lines[bodyStart:], "\n")
}

// Boxed renders raw (title + body per TitleAndBody) in a bordered box sized
// for the terminal, NOT centered — callers compositing the box over another
// view place it themselves. The box height tracks the body (minimum 4 rows),
// clamped to the terminal height.
func Boxed(raw string, width, height int, borderColor string) string {
	title, body := TitleAndBody(raw)
	frameWidth := FrameWidth(width)
	frameHeight := lipgloss.Height(body) + 2
	if frameHeight < 4 {
		frameHeight = 4
	}
	if height > 0 && frameHeight > height {
		frameHeight = height
	}
	return Render(Spec{
		Title:       title,
		Body:        body,
		Width:       frameWidth,
		Height:      frameHeight,
		BorderColor: borderColor,
	})
}

// Framed renders Boxed output horizontally centered in the terminal width.
func Framed(raw string, width, height int, borderColor string) string {
	box := Boxed(raw, width, height, borderColor)
	boxWidth := lipgloss.Width(box)
	if width <= boxWidth {
		return box
	}
	left := (width - boxWidth) / 2
	lines := shell.SplitLines(box)
	for i, line := range lines {
		lines[i] = strings.Repeat(" ", left) + line
	}
	return strings.Join(lines, "\n")
}
