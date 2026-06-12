package main

// S3 object-browser entry + row-action dispatch (service-wave slice 2). Drilling
// `enter` on an AWS::S3::Bucket row opens the svc/s3 browser; the object row
// actions (y props, o open, Y presigned-URL, ctrl+d delete, + new, U upload,
// ctrl+s export) dispatch through the ServiceAction registry. The S3 client
// resolves through the row's origin scope (group rows browse through their
// member region, never the group).

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	svcs3 "github.com/chucklehead-dev/a1s/internal/app/svc/s3"
)

// s3BrowserAvailable reports whether the selected list row can drill into the S3
// object browser: browsing AWS::S3::Bucket with a row selected.
func (m *model) s3BrowserAvailable() bool {
	if m.state != screenResourceList || m.aws == nil {
		return false
	}
	if m.aws.typeName != svcs3.TargetTypeName {
		return false
	}
	return m.browse.List.SelectedID() != ""
}

// openS3Browser drills the selected bucket row into the object browser. The S3
// client resolves through the row's origin scope; the browser opens at root
// prefix and pages the first listing.
func (m *model) openS3Browser() tea.Cmd {
	if !m.s3BrowserAvailable() {
		return nil
	}
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	client, err := m.s3ObjectClientForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open S3 browser", err,
			m.resourceErrorFields("ListObjectsV2", svcs3.TargetTypeName, ref.Scope,
				errorModalField{Label: "bucket", Value: ref.Identifier})...)
		return nil
	}
	origin := m.originForScope(ref.Scope)
	scopeLabel := strings.TrimSpace(origin.Context + " " + origin.Region)
	open := m.s3.OpenBrowser(m, ref.Identifier, scopeLabel, client)
	m.state = screenS3Browser
	m.propagateSize()
	return open
}

// inS3Browser reports whether the S3 browser screen is the active body (no
// overlay other than the object viewer open).
func (m *model) inS3Browser() bool {
	return m.state == screenS3Browser
}

// handleS3BrowserKeys dispatches the S3 browser's object row ACTIONS (the keys
// that open an overlay / editor / confirm / export). It runs before the browser
// screen update so an action key never reaches the table. Navigation, enter
// (drill), esc (pop/close), `/` filter, and marks fall through to the screen.
// Returns handled=true when an action consumes the key.
func (m *model) handleS3BrowserKeys(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if m.state != screenS3Browser || m.overlay != overlayNone {
		return nil, false
	}
	// The cluster owns the `/` filter prompt; while it is focused, no action key
	// fires (text-entry suppression analogue).
	if m.s3.FilterFocused() {
		return nil, false
	}
	km := m.browse.Session.Keys
	switch {
	case key.Matches(msg, s3PropsBinding):
		return m.dispatchS3Props()
	case key.Matches(msg, s3OpenBinding):
		return m.dispatchS3Open()
	case key.Matches(msg, km.Copy):
		return m.dispatchS3Presign()
	case key.Matches(msg, km.Produce):
		return m.dispatchS3NewObject()
	case key.Matches(msg, s3UploadBinding):
		return m.dispatchS3Upload()
	case key.Matches(msg, km.Save):
		return m.dispatchS3Export()
	case key.Matches(msg, km.Delete):
		return m.dispatchS3Delete()
	}
	return nil, false
}

// --- ServiceAction dispatch helpers ---

// dispatchS3Drill drills the selected bucket into the object browser (enter on a
// bucket list row). handled=false off a bucket row so enter keeps its
// open-detail meaning.
func (m *model) dispatchS3Drill() (tea.Cmd, bool) {
	if !m.s3BrowserAvailable() {
		return nil, false
	}
	return m.openS3Browser(), true
}

// dispatchS3Props opens the props/metadata (y) detail for the selected object.
func (m *model) dispatchS3Props() (tea.Cmd, bool) {
	if !m.inS3Browser() {
		return nil, false
	}
	cmd, ok := m.s3.OpenProps(m)
	if !ok {
		return nil, false
	}
	m.setOverlay(overlayS3Object)
	return cmd, true
}

// dispatchS3Open opens the object viewer (o) for the selected object.
func (m *model) dispatchS3Open() (tea.Cmd, bool) {
	if !m.inS3Browser() {
		return nil, false
	}
	cmd, ok := m.s3.OpenObject(m)
	if !ok {
		return nil, false
	}
	m.setOverlay(overlayS3Object)
	return cmd, true
}

// dispatchS3Presign copies a presigned GET URL (Y) for the selected object.
func (m *model) dispatchS3Presign() (tea.Cmd, bool) {
	if !m.inS3Browser() {
		return nil, false
	}
	return m.s3.CopyPresignedURL(m)
}

// dispatchS3Delete deletes the marked objects via the batch engine (ctrl+d),
// behind the confirm overlay and read-only gate.
func (m *model) dispatchS3Delete() (tea.Cmd, bool) {
	if !m.inS3Browser() {
		return nil, false
	}
	if len(m.s3.MarkedKeys()) == 0 {
		m.status = "⚠ no objects marked"
		return nil, true
	}
	if m.readOnlyGate() {
		return nil, true
	}
	return m.openS3DeleteConfirm(), true
}

// s3BrowserHelpBindings are the header hotkeys shown while in the S3 browser.
func (m *model) s3BrowserHelpBindings() []key.Binding {
	km := m.browse.Session.Keys
	return []key.Binding{
		km.Select, km.Back,
		s3OpenBinding, km.Copy,
		km.Produce, s3UploadBinding,
		km.Save, km.Delete,
		s3FilterBinding,
	}
}

// Literal char bindings owned by the S3 browser (not in the rebindable global
// map): `o` open object, `U` upload, `/` filter.
var (
	s3OpenBinding = key.NewBinding(
		key.WithKeys("o"),
		key.WithHelp("o", "open"),
	)
	s3UploadBinding = key.NewBinding(
		key.WithKeys("U"),
		key.WithHelp("shift+u", "upload"),
	)
	s3FilterBinding = key.NewBinding(
		key.WithKeys("/"),
		key.WithHelp("/", "filter"),
	)
	s3PropsBinding = key.NewBinding(
		key.WithKeys("y"),
		key.WithHelp("y", "props"),
	)
)

// s3SurfaceHelpRows returns the documented in-surface keys for the S3 object
// browser. Single-sourced from the same bindings handleS3BrowserKeys matches
// so the fullscreen help screen never drifts from the real dispatch.
func s3SurfaceHelpRows(km keyMap) []helpRow {
	return []helpRow{
		bindingRow(s3OpenBinding, "in the object browser"),
		// s3PropsBinding's Help().Desc is "props" (terse, for the footer);
		// the fullscreen help uses a more descriptive label per convention.
		{key: s3PropsBinding.Help().Key, desc: "object metadata (HeadObject)"},
		bindingRow(km.Copy, "presigned GET URL"),
		{key: km.Produce.Help().Key, desc: "new object via $EDITOR"},
		bindingRow(s3UploadBinding, "upload local file"),
		bindingRow(km.Save, "download object to a path"),
		bindingRow(km.Delete, "delete marked objects"),
	}
}
