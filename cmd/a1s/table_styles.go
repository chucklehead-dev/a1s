package main

import (
	"charm.land/bubbles/v2/table"
	"charm.land/lipgloss/v2"
)

func appTableStyles() table.Styles {
	styles := table.DefaultStyles()
	styles.Selected = lipgloss.NewStyle().Reverse(true)
	return styles
}
