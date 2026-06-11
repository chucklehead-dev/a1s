package main

import (
	tuimodal "github.com/chucklehead-dev/a1s/internal/tui/modal"
)

// Thin wrappers binding the app's themed border color to the frame-layout
// helpers in internal/tui/modal.
func modalContentWidth(width int) int { return tuimodal.ContentWidth(width) }

func (m model) modalBox(raw string, width, height int) string {
	return tuimodal.Boxed(raw, width, height, m.styles.TableBorder)
}
