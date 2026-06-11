package invoke

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// ModalView renders the invoke modal for the active phase. Pure read of
// component state (rendered inside every frame while the overlay is open).
func (c *Component) ModalView() string {
	s := &c.Modal
	st := c.Session.Styles
	var lines []string
	switch s.Phase {
	case PhaseEditor:
		// Editor owns the terminal; this view is not displayed.
		lines = []string{st.Accent.Render("Opening editor…")}
	case PhaseConfirm:
		lines = s.confirmLines(st)
	case PhaseInvoking:
		lines = s.contextLines(st, "Invoking…")
		lines = append(lines, "", "waiting for lambda:Invoke…", "", st.Dim.Render("esc cancel"))
	case PhaseResult:
		lines = s.resultLines(st)
	case PhaseFailed:
		lines = s.contextLines(st, "Invocation failed")
		lines = append(lines, "", st.Err.Render("⚠ "+s.failure), "", st.Dim.Render("esc close"))
	}
	if s.note != "" {
		lines = append(lines, "", st.Dim.Render(s.note))
	}
	if s.w > 0 {
		for i, line := range lines {
			lines[i] = theme.Truncate(line, s.w)
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

// contextLines is the shared header every phase shows: a styled title plus
// function name and scope.
func (s *ModalScreen) contextLines(st theme.Styles, title string) []string {
	return []string{
		st.Accent.Render(title),
		st.Dim.Render("function: ") + s.FunctionName,
		st.Dim.Render("scope: ") + s.ScopeLabel,
	}
}

func (s *ModalScreen) confirmLines(st theme.Styles) []string {
	payloadSize := len([]byte(s.payloadBody))

	typeLabel := string(s.InvocationType)
	if s.InvocationType == awsclient.InvocationTypeRequestResponse {
		typeLabel += " (sync)"
	} else {
		typeLabel += " (async)"
	}

	lines := s.contextLines(st, "Invoke Lambda function")
	lines = append(lines,
		st.Dim.Render("payload:  ")+fmt.Sprintf("%d bytes", payloadSize),
		st.Dim.Render("type:     ")+typeLabel,
		"",
		st.Err.Render("invokes the function — side effects run"),
		"",
		st.Dim.Render("y/enter invoke · t/tab toggle type · n/esc cancel"),
	)
	return lines
}

func (s *ModalScreen) resultLines(st theme.Styles) []string {
	r := s.result
	statusStr := fmt.Sprintf("%d", r.StatusCode)
	lines := s.contextLines(st, "Invocation result")
	lines = append(lines,
		st.Dim.Render("status:   ")+statusStr,
	)

	if r.FunctionError != "" {
		lines = append(lines, st.Err.Render("error:    ")+r.FunctionError)
	}
	if r.ExecutedVersion != "" {
		lines = append(lines, st.Dim.Render("version:  ")+r.ExecutedVersion)
	}

	// Pretty-print the response payload if it's valid JSON.
	if len(r.Payload) > 0 {
		lines = append(lines, "")
		pretty := prettyJSON(r.Payload)
		lines = append(lines, st.Dim.Render("payload:")+" "+pretty)
	}

	// Log tail (RequestResponse only).
	if r.LogTail != "" {
		lines = append(lines, "")
		lines = append(lines, st.Dim.Render("log tail:"))
		for _, logLine := range strings.Split(strings.TrimRight(r.LogTail, "\n"), "\n") {
			lines = append(lines, "  "+logLine)
		}
	}

	lines = append(lines, "", st.Dim.Render("l logs · esc close"))
	return lines
}

// prettyJSON returns a compact pretty-printed JSON string for display. If the
// input is not valid JSON the raw bytes are returned as a string.
func prettyJSON(raw []byte) string {
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		return string(raw)
	}
	return buf.String()
}
