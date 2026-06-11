package main

import (
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// *model implements browse.Host: the browse cluster's facade onto the root
// model. Every method is a one-line delegation to an existing model method —
// growth beyond that is facade leak and a signal the boundary is wrong (see
// docs/ARCHITECTURE.md).
var _ browse.Host = (*model)(nil)

func (m *model) Snapshot() browse.Snapshot { return m.browseSnapshot() }

func (m *model) Session() *browse.Session { return &m.browse.Session }

func (m *model) Lister() awsclient.ResourceLister { return m.resourceLister() }

func (m *model) SchemaDescriber() awsclient.SchemaDescriber { return m.schemaDescriber() }

func (m *model) DetailRequest(ref browse.Ref, priority bool) (fetch.DetailRequest, error) {
	return m.detailRequestForRef(ref, priority)
}

func (m *model) Origin(scope browse.Scope) browse.Origin { return m.originForScope(scope) }

func (m *model) GroupListingErrors() int { return m.groupListingErrorCount() }

func (m *model) SetStatus(status string) { m.status = status }

func (m *model) SetBusy(busy bool) tea.Cmd {
	m.spinnerActive = busy
	if busy {
		return m.spinner.Tick
	}
	return nil
}

func (m *model) Navigate(surface browse.Surface) {
	switch surface {
	case browse.SurfaceDetail:
		m.state = screenResourceDetail
	default:
		m.state = screenResourceList
	}
	m.status = ""
	m.propagateSize()
}

func (m *model) GoBack() tea.Cmd { return m.goBack() }

func (m *model) ApplyColumns(cols []string) tea.Cmd { return m.applyColumns(cols) }

func (m *model) SaveSort(sort string) { m.persistSortColumn(sort) }

func (m *model) Reload() tea.Cmd { return m.reloadResourceList() }

func (m *model) ReportAWSError(operation string, scope browse.Scope, identifier string, err error) {
	var fields []errorModalField
	if identifier != "" {
		fields = append(fields, errorModalField{Label: "identifier", Value: identifier})
	}
	m.showErrorModal("Could not "+operation, err,
		m.resourceErrorFields(operation, m.browseSnapshot().TypeName, scope, fields...)...)
}
