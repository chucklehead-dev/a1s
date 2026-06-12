// Package shell owns the effect-free frame layout primitive: fixed-height
// header, bordered prompt/body boxes, and footer composition. Frame heights
// are fixed contracts shared with cmd/a1s bodyHeight(); change the constants
// and that helper together. Contract: docs/components/shell.md.
package shell

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	HeaderHeight = 4
	FooterHeight = 2
)

// Field is one label/value pair in the fixed header context block.
type Field struct {
	Label string
	Value string
}

// HeaderSpec describes the fixed-height header. Callers own the semantics of
// fields and actions.
type HeaderSpec struct {
	Fields  []Field
	Actions []string
	Logo    []string
}

// RenderStyles holds optional frame-level styling. The zero value preserves the
// plain renderer used by package tests and non-app callers.
type RenderStyles struct {
	HeaderLabel       lipgloss.Style
	HeaderValue       lipgloss.Style
	HeaderLogo        lipgloss.Style
	BodyBorderColor   string
	PromptBorderColor string
}

type BoxStyle struct {
	BorderColor string
}

// FrameSpec describes the full shell frame.
type FrameSpec struct {
	Width       int
	Height      int
	Header      HeaderSpec
	Prompt      string
	BodyTitle   string
	Body        string
	Breadcrumbs string
	Activity    string
	Toast       string
	Footer      string
	Styles      RenderStyles
}

func Render(spec FrameSpec) string {
	width := spec.Width
	if width < 1 {
		width = 1
	}
	header := Header(spec.Header, width, spec.Styles)
	prompt := []string{}
	if strings.TrimSpace(spec.Prompt) != "" {
		prompt = PromptBox(spec.Prompt, width, BoxStyle{BorderColor: spec.Styles.PromptBorderColor})
	}

	bodyHeight := spec.Height - len(header) - len(prompt) - FooterHeight
	if bodyHeight < 2 {
		bodyHeight = 2
	}

	lines := make([]string, 0, spec.Height)
	lines = append(lines, header...)
	lines = append(lines, prompt...)
	lines = append(lines, Box(spec.BodyTitle, spec.Body, width, bodyHeight, BoxStyle{BorderColor: spec.Styles.BodyBorderColor})...)
	lines = append(lines, Footer(spec.Breadcrumbs, spec.Toast, spec.Footer, width, spec.Activity)...)

	if spec.Height > 0 && len(lines) > spec.Height {
		lines = lines[:spec.Height]
	}
	for spec.Height > 0 && len(lines) < spec.Height {
		lines = append(lines, Fit("", width))
	}
	return strings.Join(lines, "\n")
}

// headerWidths splits a header's total width into its left info panel, the
// inter-column gap, the optional right-hand logo, and the remaining action-grid
// budget. It is the single source of truth for that split, shared by Header and
// the action-grid sizing (ActionWidth).
func headerWidths(width int) (leftWidth, gapWidth, logoWidth, actionWidth int) {
	logoWidth = 16
	if width < 110 {
		logoWidth = 0
	}
	leftWidth = min(width, 48)
	gapWidth = 4
	if width < leftWidth+logoWidth+gapWidth+8 {
		gapWidth = 0
	}
	actionWidth = width - leftWidth - gapWidth - logoWidth
	if actionWidth < 0 {
		actionWidth = 0
	}
	return
}

// ActionWidth is the width budget available to the header action grid at the
// given header width, so callers can choose a column count before composing the
// header (the action rows are built in cmd/a1s, ahead of Header).
func ActionWidth(width int) int {
	_, _, _, aw := headerWidths(width)
	return aw
}

func Header(spec HeaderSpec, width int, styles ...RenderStyles) []string {
	style := renderStyle(styles)
	fields := make([]Field, HeaderHeight)
	copy(fields, spec.Fields)
	out := make([]string, HeaderHeight)
	leftWidth, gapWidth, logoWidth, actionWidth := headerWidths(width)
	for i := 0; i < HeaderHeight; i++ {
		field := fields[i]
		if field.Label == "" {
			field.Label = " "
		}
		value := field.Value
		if value == "" {
			value = "n/a"
		}
		left := Fit(style.HeaderLabel.Render(field.Label+":"), 12) + style.HeaderValue.Render(value)
		action := ""
		if i < len(spec.Actions) {
			action = spec.Actions[i]
		}
		logo := ""
		if i < len(spec.Logo) {
			logo = style.HeaderLogo.Render(spec.Logo[i])
		}
		gap := ""
		if actionWidth > 0 && (gapWidth > 0 || logoWidth > 0) {
			gap = strings.Repeat(" ", gapWidth)
		}
		out[i] = Fit(Fit(left, leftWidth)+gap+Fit(action, actionWidth)+PadLeft(logo, logoWidth), width)
	}
	return out
}

func PromptBox(prompt string, width int, styles ...BoxStyle) []string {
	return Box("", prompt, width, 3, styles...)
}

func Box(title, body string, width, height int, styles ...BoxStyle) []string {
	style := boxStyle(styles)
	if width < 2 {
		width = 2
	}
	if height < 2 {
		height = 2
	}
	inner := width - 2
	bodyBlock := fixedBlock(body, inner, height-2)
	frameStyle := lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).
		Width(width).
		Height(height)
	if style.BorderColor != "" {
		frameStyle = frameStyle.BorderForeground(lipgloss.Color(style.BorderColor))
	}
	framed := frameStyle.Render(bodyBlock)
	if title == "" {
		return fixedLines(framed, width, height)
	}
	label := " " + title + " "
	labelWidth := lipgloss.Width(label)
	if labelWidth >= inner {
		return fixedLines(framed, width, height)
	}
	composed := lipgloss.NewCompositor(
		lipgloss.NewLayer(framed),
		lipgloss.NewLayer(label).X((width-labelWidth)/2).Y(0).Z(1),
	).Render()
	return fixedLines(composed, width, height)
}

func renderStyle(styles []RenderStyles) RenderStyles {
	if len(styles) == 0 {
		return RenderStyles{}
	}
	return styles[0]
}

func boxStyle(styles []BoxStyle) BoxStyle {
	if len(styles) == 0 {
		return BoxStyle{}
	}
	return styles[0]
}

func fixedBlock(s string, width, height int) string {
	lines := SplitLines(s)
	out := make([]string, height)
	for i := 0; i < height; i++ {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		out[i] = Fit(line, width)
	}
	return strings.Join(out, "\n")
}

func fixedLines(s string, width, height int) []string {
	lines := SplitLines(s)
	out := make([]string, height)
	for i := 0; i < height; i++ {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		out[i] = Fit(line, width)
	}
	return out
}

func Footer(breadcrumbs, toast, footer string, width int, activities ...string) []string {
	activity := ""
	if len(activities) > 0 {
		activity = activities[0]
	}
	crumbLine := Fit(breadcrumbs, width)
	if toast != "" {
		label := " " + toast + " "
		crumbLine = Center(label, width)
	}
	if activity != "" {
		activityWidth := lipgloss.Width(activity)
		if activityWidth >= width {
			crumbLine = ansi.Truncate(activity, width, "")
		} else {
			leftWidth := width - activityWidth
			crumbLine = Fit(ansi.Truncate(crumbLine, leftWidth, ""), leftWidth) + activity
		}
	}
	return []string{crumbLine, Fit(footer, width)}
}

func SplitLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func Fit(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) > width {
		return ansi.Truncate(s, width, "")
	}
	return s + strings.Repeat(" ", width-lipgloss.Width(s))
}

func PadLeft(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) > width {
		return ansi.Truncate(s, width, "")
	}
	return strings.Repeat(" ", width-lipgloss.Width(s)) + s
}

func Center(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) > width {
		return ansi.Truncate(s, width, "…")
	}
	left := (width - lipgloss.Width(s)) / 2
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", width-left-lipgloss.Width(s))
}
