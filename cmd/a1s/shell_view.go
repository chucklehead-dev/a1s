package main

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	tuishell "github.com/chucklehead-dev/a1s/internal/tui/shell"
)

func (m model) View() tea.View {
	if m.width == 0 {
		v := tea.NewView("starting…")
		v.AltScreen = true
		return v
	}

	content := clearLinesToEnd(m.shellView())

	v := tea.NewView(content)
	v.AltScreen = true
	return v
}

func (m model) shellView() string {
	return tuishell.Render(tuishell.FrameSpec{
		Width:       m.width,
		Height:      m.height,
		Header:      m.shellHeader(),
		Prompt:      m.shellPrompt(),
		BodyTitle:   m.shellBodyTitle(),
		Body:        m.shellBody(),
		Breadcrumbs: m.shellBreadcrumbs(),
		Activity:    m.shellActivity(),
		Toast:       m.shellToast(),
		Footer:      m.shellFooter(),
		Styles:      m.shellStyles(),
	})
}

func (m model) shellStyles() tuishell.RenderStyles {
	promptBorder := paletteBorderColor
	if m.overlay == overlayResourceFilter {
		promptBorder = filterFrameColor
	}
	return tuishell.RenderStyles{
		HeaderLabel:       headerLabelStyle,
		HeaderValue:       headerValueStyle,
		HeaderLogo:        headerLogoStyle,
		BodyBorderColor:   tableBorderColor,
		PromptBorderColor: promptBorder,
	}
}

func (m model) shellPrompt() string {
	if !m.commandPromptVisible() {
		return ""
	}
	if m.overlay == overlayResourceFilter {
		return m.resourceFilter.promptLine()
	}
	return m.resourceType.promptLine()
}

func (m model) commandPromptVisible() bool {
	return m.overlay == overlayTypePalette || m.overlay == overlayResourceFilter || (m.overlay == overlayNone && m.state == screenResourceType)
}

func (m model) shellBody() string {
	if m.overlay == overlayTypePalette || m.overlay == overlayResourceFilter {
		return m.underlyingBody()
	}
	if m.overlay == overlaySaveExport {
		return m.bodyWithModal(m.underlyingBody(), modalBox(m.saveExport.view(&m), m.bodyWidth(), m.bodyHeight()))
	}
	if m.overlay == overlayError {
		return m.bodyWithModal(m.underlyingBody(), modalBox(m.errorModal.view(&m), m.bodyWidth(), m.bodyHeight()))
	}
	if m.overlay == overlayNone && m.state == screenResourceType {
		return ""
	}
	return m.activeBody()
}

func (m model) bodyWithModal(body, modal string) string {
	w, h := m.bodyWidth(), m.bodyHeight()
	if w < 1 || h < 1 {
		return body
	}
	base := fixedBodyBlock(body, w, h)
	modalW := lipgloss.Width(modal)
	modalH := lipgloss.Height(modal)
	x := (w - modalW) / 2
	if x < 0 {
		x = 0
	}
	y := (h - modalH) / 2
	if y < 0 {
		y = 0
	}
	return lipgloss.NewCompositor(
		lipgloss.NewLayer(base).X(0).Y(0).Z(0),
		lipgloss.NewLayer(modal).X(x).Y(y).Z(1),
	).Render()
}

func fixedBodyBlock(body string, width, height int) string {
	lines := tuishell.SplitLines(body)
	out := make([]string, height)
	for i := range out {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		out[i] = tuishell.Fit(line, width)
	}
	return strings.Join(out, "\n")
}

func (m model) underlyingBody() string {
	if e, ok := screenRegistry[m.state]; ok {
		return e.get(&m).view(&m)
	}
	return ""
}

// activeBody renders the active overlay (if any) or the active screen. It takes
// the address of the value receiver deliberately: View renders from a copy of
// the model, so the registry accessor must return &m.<field> on this copy to
// address the rendered state, not a captured pointer to some other instance.
func (m model) activeBody() string {
	if m.overlay != overlayNone {
		if e, ok := overlayRegistry[m.overlay]; ok {
			return e.get(&m).view(&m)
		}
	}
	if e, ok := screenRegistry[m.state]; ok {
		return e.get(&m).view(&m)
	}
	return ""
}

// overlayLabel is the header badge text for an open overlay. overlayNone and
// any unregistered kind yield "" via the zero-value entry.
func overlayLabel(o overlayKind) string {
	return overlayRegistry[o].label
}
