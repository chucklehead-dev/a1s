package main

import (
	"strings"

	"charm.land/lipgloss/v2"

	tuimodal "github.com/chucklehead-dev/a1s/internal/tui/modal"
	"github.com/chucklehead-dev/a1s/internal/tui/shell"
)

const maxModalWidth = 84

func modalContentWidth(width int) int {
	frame := modalFrameWidth(width)
	if frame <= 2 {
		return 1
	}
	return frame - 2
}

func modalFrameWidth(width int) int {
	if width <= 0 {
		return maxModalWidth
	}
	frame := width - 4
	if frame < 2 {
		frame = 2
	}
	if frame > maxModalWidth {
		frame = maxModalWidth
	}
	return frame
}

func framedModal(raw string, width, height int) string {
	box := modalBox(raw, width, height)
	frameWidth := lipgloss.Width(box)
	if width <= frameWidth {
		return box
	}
	left := (width - frameWidth) / 2
	lines := shell.SplitLines(box)
	for i, line := range lines {
		lines[i] = strings.Repeat(" ", left) + line
	}
	return strings.Join(lines, "\n")
}

func modalBox(raw string, width, height int) string {
	title, body := modalTitleAndBody(raw)
	frameWidth := modalFrameWidth(width)
	frameHeight := lipgloss.Height(body) + 2
	if frameHeight < 4 {
		frameHeight = 4
	}
	if height > 0 && frameHeight > height {
		frameHeight = height
	}
	box := tuimodal.Render(tuimodal.Spec{
		Title:       title,
		Body:        body,
		Width:       frameWidth,
		Height:      frameHeight,
		BorderColor: tableBorderColor,
	})
	return box
}

func modalTitleAndBody(raw string) (string, string) {
	raw = strings.TrimRight(raw, "\n")
	lines := strings.Split(raw, "\n")
	if len(lines) < 2 {
		return "", raw
	}
	title := lines[0]
	bodyStart := 1
	if strings.TrimSpace(lines[1]) == "" {
		bodyStart = 2
	}
	if bodyStart >= len(lines) {
		return title, ""
	}
	return title, strings.Join(lines[bodyStart:], "\n")
}
