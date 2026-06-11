package main

// *model implements svc/s3's Host: the cluster's facade onto the root model.
// Every method is a one-line delegation to an existing model method — growth
// beyond that is facade leak (docs/ARCHITECTURE.md). The S3 client resolves
// app-side at open time through the row's origin scope; the cluster holds only
// the resolved awsclient.S3Client interface.

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	svcs3 "github.com/chucklehead-dev/a1s/internal/app/svc/s3"
)

var _ svcs3.Host = (*model)(nil)

// SetStatus and SetBusy are shared with browse.Host (same signatures, same
// model methods).

// CloseS3Browser flips back from the S3 browser screen to the bucket resource
// list (the screen the drill descended from).
func (m *model) CloseS3Browser() {
	m.state = screenResourceList
	m.propagateSize()
}

// CloseS3Object closes the object-view overlay (back to the browser table).
func (m *model) CloseS3Object() { m.closeOverlay() }

// ShowS3Error routes an S3 operation failure to the full-width error modal,
// naming the bucket/prefix and the browse scope.
func (m *model) ShowS3Error(title, op, bucket, prefix string, err error) {
	fields := m.resourceErrorFields(op, svcs3.TargetTypeName, m.browseScope(),
		errorModalField{Label: "bucket", Value: bucket})
	if prefix != "" {
		fields = append(fields, errorModalField{Label: "prefix", Value: prefix})
	}
	m.showErrorModal(title, err, fields...)
}

// CopyToClipboard copies text to the system clipboard via OSC 52 (the same path
// copy-identifier uses).
func (m *model) CopyToClipboard(text string) tea.Cmd { return tea.SetClipboard(text) }

// --- screen / overlay adapters ---

// s3BrowserAdapter binds the svc/s3 browser screen (which takes svc/s3.Host)
// onto the registry's screenController contract, constructed per-lookup.
type s3BrowserAdapter struct{ m *model }

var _ screenController = s3BrowserAdapter{}

func (a s3BrowserAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.s3.UpdateBrowser(m, msg)
}
func (a s3BrowserAdapter) view(m *model) string { return m.s3.BrowserView() }
func (a s3BrowserAdapter) setSize(w, h int)     { a.m.s3.SetBrowserSize(w, h) }
func (a s3BrowserAdapter) helpBindings(m *model) []key.Binding {
	return m.s3BrowserHelpBindings()
}

// s3ObjectAdapter binds the svc/s3 object viewer overlay onto the registry.
type s3ObjectAdapter struct{ m *model }

var _ screenController = s3ObjectAdapter{}

func (a s3ObjectAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.s3.UpdateObject(m, msg)
}
func (a s3ObjectAdapter) view(m *model) string { return m.s3.View.View() }
func (a s3ObjectAdapter) setSize(w, h int)     { a.m.s3.View.SetSize(w, h) }
func (a s3ObjectAdapter) helpBindings(m *model) []key.Binding {
	return []key.Binding{m.browse.Session.Keys.Back}
}

// s3FilePickerAdapter binds the upload filepicker overlay onto the registry.
type s3FilePickerAdapter struct{ m *model }

var _ screenController = s3FilePickerAdapter{}

func (a s3FilePickerAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.updateS3FilePicker(msg)
}
func (a s3FilePickerAdapter) view(m *model) string {
	if m.s3Write.picker == nil {
		return ""
	}
	return m.s3Write.picker.View()
}
func (a s3FilePickerAdapter) setSize(w, h int) {
	if a.m.s3Write.picker != nil {
		a.m.s3Write.picker.SetSize(w, h)
	}
}
func (a s3FilePickerAdapter) helpBindings(m *model) []key.Binding {
	return []key.Binding{m.browse.Session.Keys.Back}
}
