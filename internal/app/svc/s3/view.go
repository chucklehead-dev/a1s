package s3

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/viewport"

	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/dustin/go-humanize"
)

// ObjectView is the read-only object viewer overlay opened by `o`: a scrollable
// viewport rendering the (size-capped) body as text, pretty-printed JSON, or a
// hex head dump — or a refusal notice when the object exceeds the size cap. Gen
// stale-guards the fetch so a result for a superseded open is dropped.
type ObjectView struct {
	Bucket      string
	Key         string
	ContentType string
	Size        int64
	Render      ObjectRender
	MaxBytes    int64

	Gen     int
	Loading bool
	Err     string

	styles theme.Styles
	vp     viewport.Model

	width, height int
}

// SetSize sizes the viewport, leaving room for the title + a footer line.
func (v *ObjectView) SetSize(w, h int) {
	v.width = w
	v.height = h
	bodyH := h - 4
	if bodyH < 3 {
		bodyH = 3
	}
	v.vp.SetWidth(w)
	v.vp.SetHeight(bodyH)
}

// setBody installs the rendered body into the viewport.
func (v *ObjectView) setBody(content string) {
	v.vp.SetContent(content)
	v.vp.GotoTop()
}

// View renders the viewer: a title line (key + content-type + size), the body
// viewport, and a footer hint.
func (v *ObjectView) View() string {
	var b strings.Builder
	b.WriteString(v.styles.Crumb.Render(v.title()))
	b.WriteByte('\n')
	switch {
	case v.Err != "":
		b.WriteString(v.styles.Err.Render("⚠ " + v.Err))
	case v.Loading:
		b.WriteString(v.styles.Dim.Render("loading…"))
	case v.Render == RenderRefused:
		b.WriteString(v.styles.Err.Render(v.refusalNotice()))
	default:
		b.WriteString(v.vp.View())
	}
	b.WriteByte('\n')
	b.WriteString(v.styles.Dim.Render("esc back · ↑/↓ scroll"))
	return b.String()
}

func (v *ObjectView) title() string {
	parts := []string{v.Key}
	if v.ContentType != "" {
		parts = append(parts, v.ContentType)
	}
	if v.Size > 0 {
		parts = append(parts, humanize.Bytes(uint64(v.Size)))
	}
	parts = append(parts, v.renderLabel())
	return strings.Join(parts, " · ")
}

func (v *ObjectView) renderLabel() string {
	switch v.Render {
	case RenderJSON:
		return "json"
	case RenderText:
		return "text"
	case RenderHex:
		return "hex"
	case RenderRefused:
		return "too large"
	default:
		return ""
	}
}

func (v *ObjectView) refusalNotice() string {
	return fmt.Sprintf(
		"object is %s, above the %s view cap (s3.maxViewBytes); use ctrl+s to export it instead",
		humanize.Bytes(uint64(v.Size)), humanize.Bytes(uint64(v.MaxBytes)),
	)
}
