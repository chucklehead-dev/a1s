package modal

import (
	"strings"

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
