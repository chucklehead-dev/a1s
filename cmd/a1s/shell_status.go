package main

import (
	"fmt"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
)

// shellBreadcrumbs derives the crumb trail from m.state + m.overlay + the
// peek stack on every frame — crumbs are never stored (the load-bearing
// "no third stored breadcrumb" rule in docs/ARCHITECTURE.md).
//
// The trail obeys one ordering invariant: an operation only ever opens a new
// crumb to the RIGHT of the current stack, replaces the rightmost crumb, or
// replaces the whole stack — never to the LEFT. So the shape is always
// <type> <operation> [<target>] for a type-scoped operation, or a lone
// <global screen> for a global one (credential, scope, help). The active
// resource type is the base of the stack; every operation overlay nests to its
// right.
func (m model) shellBreadcrumbs() string {
	// Global screens (credential entry, encryption, scope switcher, help) are
	// their own screen: they REPLACE the whole stack rather than nesting under
	// the active type.
	if m.overlay != overlayNone && overlayReplacesStack(m.overlay) {
		return m.breadcrumbBox(overlayLabel(m.overlay))
	}

	parts := []string{}
	resourceCrumbs := m.aws != nil && m.aws.typeName != "" && (m.state == screenResourceList || m.state == screenResourceDetail)

	switch m.state {
	case screenContextTable:
		parts = append(parts, m.breadcrumbBox(m.contexts.Table.Title()))
	}

	if resourceCrumbs {
		// Base of the stack: the active resource type.
		parts = append(parts, m.breadcrumbBox(m.aws.typeName))
		// Detail-drill crumbs trail the type crumb directly: a peek chain names
		// the TOP of the stack and REPLACES that rightmost crumb on each chained
		// peek (depth renders in the peek body's own "peek N · type" line); a
		// related modal appends to the right; a bare detail shows <yaml>.
		switch {
		case len(m.peeks) > 0:
			parts = append(parts, m.breadcrumbBox(overlayLabel(overlayPeek)), m.breadcrumbBox(m.peekCrumbLabel()))
			if m.overlay == overlayRelated {
				parts = append(parts, m.breadcrumbBox(overlayLabel(overlayRelated)))
			}
		case m.overlay == overlayRelated:
			// The related modal's crumb replaces the detail's <yaml>.
			parts = append(parts, m.breadcrumbBox(overlayLabel(overlayRelated)))
		case m.state == screenResourceDetail:
			parts = append(parts, m.breadcrumbBox("yaml"))
		}
	}

	// Every other operation overlay (metrics, session, invoke, dynamodb, sqs
	// poll, secret reveal, sns publish, ecs exec, shards, object, upload, tags,
	// columns, create target, save/export, events, confirm, error, …) nests to
	// the RIGHT of the base — never to its left. The detail-drill overlays
	// (peek/related) are already placed above; the transient input prompts
	// (command palette, resource filter) carry no crumb.
	if m.overlay != overlayNone && !breadcrumbPlacedByDetailDrill(m.overlay) &&
		m.overlay != overlayTypePalette && m.overlay != overlayResourceFilter {
		parts = append(parts, m.breadcrumbBox(overlayLabel(m.overlay)))
	}

	return strings.Join(parts, "  ")
}

// overlayReplacesStack reports whether an overlay is a GLOBAL screen that
// replaces the whole breadcrumb stack (credential entry, encryption, scope
// switcher, help) rather than nesting under the active resource type.
func overlayReplacesStack(o overlayKind) bool {
	switch o {
	case overlayCredentialPrompt, overlayCredentialEncryption, overlayContextTable, overlayHelp:
		return true
	}
	return false
}

// breadcrumbPlacedByDetailDrill reports whether an overlay's crumb is already
// rendered by the detail-drill block (peek/related), so the generic
// right-append must skip it to avoid a duplicate.
func breadcrumbPlacedByDetailDrill(o overlayKind) bool {
	return o == overlayRelated || o == overlayPeek
}

// peekCrumbLabel names the top of the peek stack for the rightmost crumb:
// the peeked resource type's command alias when one is configured, else the
// full type name.
func (m model) peekCrumbLabel() string {
	top := m.peekTop()
	if top == nil {
		return ""
	}
	if alias := m.resourceTypeAliasFor(top.typeName); alias != "" {
		return alias
	}
	return top.typeName
}

// resourceTypeAliasFor reverse-resolves a type name through the validated
// alias index, picking the alphabetically-first alias for determinism.
func (m model) resourceTypeAliasFor(typeName string) string {
	best := ""
	for alias, t := range m.contexts.Index.ResourceTypeAliases {
		if t == typeName && (best == "" || alias < best) {
			best = alias
		}
	}
	return best
}

func (m model) breadcrumbBox(label string) string {
	if label == "" {
		return ""
	}
	return m.styles.Crumb.Render("<" + label + ">")
}

func (m model) shellActivity() string {
	status := m.loadingStatusText()
	if status == "" {
		// Quiet shell: the watch badges take the activity slot — the
		// ALARM-count state badge ("▲ N alarms" — see :alarms) beside the
		// scope change badge ("● N changes" — see :changes). Loading text
		// always wins the slot.
		if badge := joinBadges(m.streams.AlarmBadge(), m.streams.WatchBadge()); badge != "" {
			return m.styles.Dim.Render(badge)
		}
		return ""
	}
	if m.spinnerActive {
		if spin := strings.TrimSpace(m.spinner.View()); spin != "" {
			status = spin + " " + status
		}
	}
	return m.styles.Dim.Render(status)
}

// joinBadges renders the activity-slot badges side by side, dropping the
// quiet ones (a zero ALARM count and a zero change count each show nothing).
func joinBadges(badges ...string) string {
	parts := badges[:0]
	for _, b := range badges {
		if b != "" {
			parts = append(parts, b)
		}
	}
	return strings.Join(parts, "  ")
}

func (m model) loadingStatusText() string {
	if m.state == screenContextTable {
		if status := m.contexts.TableActivityText(); status != "" {
			return status
		}
	}
	if m.state == screenResourceList && m.browse.List.Loading {
		loaded := len(m.browse.List.IDs)
		if m.groupBrowse.pageLoads > 0 {
			return fmt.Sprintf("listing resources: %d pending, %d loaded", m.groupBrowse.pageLoads, loaded)
		}
		return fmt.Sprintf("listing resources: 1 pending, %d loaded", loaded)
	}
	if m.fetch != nil && !m.fetch.Idle() {
		counts := m.fetch.InFlightCounts()
		total := counts.Background + counts.Priority
		if counts.Priority > 0 {
			return fmt.Sprintf("fetching details: %d active, %d priority", total, counts.Priority)
		}
		return fmt.Sprintf("fetching details: %d active", total)
	}
	if len(m.mutate.DeleteBatch.InFlight) > 0 {
		// The shared row batch: "deleting" or "tagging" per the batch's op.
		return fmt.Sprintf("%s %d resource(s)", m.mutate.DeleteBatch.Op.Verbing(), len(m.mutate.DeleteBatch.InFlight))
	}
	if m.mutate.ExportJobActive() {
		return "exporting"
	}
	return ""
}

// shellToast collapses m.status to a single line: AWS SDK error strings (set by
// the errMsg handler) can be long and can embed newlines, and frame heights are
// fixed contracts (see bodyHeight), so a multi-line status would push the body
// out of the AltScreen frame.
func (m model) shellToast() string {
	return strings.TrimSpace(strings.ReplaceAll(m.status, "\n", " "))
}

func (m model) shellFooter() string {
	helpView := m.help.View(m.helpKeyMap())
	helpView = strings.Join(strings.Fields(strings.ReplaceAll(helpView, "\n", " ")), " ")
	if helpView == "" {
		helpView = "Use ':' for command mode, '?' for help."
	}
	return helpView
}

// helpKeyMap returns the help.KeyMap the footer renders. The help is
// context-sensitive: it renders the active screen/overlay's live bindings
// rather than the global keyMap superset, so e.g. the SSO-config and
// device-auth screens do not advertise a/g/s/c hotkeys that handleGlobalKeys
// gates to no-ops there. Screens with an explicit
// help layout can keep stable navigation/global table help in the footer while
// the header carries context-specific actions. Screens without a layout fall
// back to their legacy helpBindings split by activeHelpLayout.
func (m model) helpKeyMap() help.KeyMap {
	layout := m.activeHelpLayout()
	if layout.Footer == nil {
		return m.browse.Session.Keys
	}
	return appkeys.BindingHelp(append(append([]key.Binding{}, layout.Footer...), m.browse.Session.Keys.Help))
}

func (m model) activeHelpLayout() helpLayout {
	c := m.activeController()
	if c == nil {
		return helpLayout{Footer: nil}
	}
	if provider, ok := c.(helpLayoutController); ok {
		return provider.helpLayout(&m)
	}
	b := c.helpBindings(&m)
	if b == nil {
		return helpLayout{Footer: nil}
	}
	return helpLayout{
		Header: headerHelpBindings(b),
		Footer: b,
	}
}

func headerHelpBindings(bindings []key.Binding) []key.Binding {
	out := make([]key.Binding, 0, len(bindings))
	for _, b := range bindings {
		h := b.Help()
		if h.Key == "" || h.Desc == "" || headerActionSkipped(h.Desc) {
			continue
		}
		out = append(out, b)
	}
	return out
}

// activeController returns the controller backing the active overlay (if one is
// open) or the active screen, mirroring activeBody's resolution. nil when neither
// is registered. It binds the accessor to the value receiver m so callers reading
// it (helpKeyMap) see the rendered copy's state, not a captured instance.
func (m model) activeController() screenController {
	if m.overlay != overlayNone {
		if e, ok := overlayRegistry[m.overlay]; ok {
			return e.get(&m)
		}
	}
	if e, ok := screenRegistry[m.state]; ok {
		return e.get(&m)
	}
	return nil
}

// ansiTruncate cuts a (possibly styled) line to width cells, best-effort.
func ansiTruncate(s string, width int) string { return theme.Truncate(s, width) }

func clearLinesToEnd(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = line + "\x1b[K"
	}
	return strings.Join(lines, "\n")
}
