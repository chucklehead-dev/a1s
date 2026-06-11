package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// *model implements mutate.Host: the mutate cluster's facade onto the root
// model, embedding browse.Host (already implemented in browse_host.go). Every
// method is a one-line delegation to an existing model method — growth beyond
// that is facade leak and a signal the boundary is wrong (see
// docs/ARCHITECTURE.md).
var _ mutate.Host = (*model)(nil)

func (m *model) Browse() *browse.Component { return &m.browse }

func (m *model) Mutator(scope browse.Scope) (awsclient.ResourceMutator, error) {
	return m.mutatorForScope(scope)
}

func (m *model) MutationWaiter(scope browse.Scope) (awsclient.MutationWaiter, error) {
	return m.mutationWaiterForScope(scope)
}

func (m *model) SchemaDescriberFor(scope browse.Scope) (awsclient.SchemaDescriber, error) {
	return m.schemaDescriberForScope(scope)
}

func (m *model) PriorityDetailGetter(scope browse.Scope) (fetch.DetailGetter, error) {
	return m.priorityDetailGetterForScope(scope)
}

func (m *model) OpenOverlay(o mutate.Overlay) {
	switch o {
	case mutate.OverlayConfirm:
		m.overlay = overlayConfirm
	case mutate.OverlayCreateTarget:
		m.overlay = overlayCreateTarget
	case mutate.OverlayDeleteError:
		m.overlay = overlayDeleteError
	case mutate.OverlaySaveExport:
		m.overlay = overlaySaveExport
	case mutate.OverlayPrefetchWarning:
		m.overlay = overlayPrefetchWarning
	case mutate.OverlayTagEditor:
		m.overlay = overlayTagEditor
	default:
		m.overlay = overlayNone
	}
	m.propagateSize()
}

func (m *model) CloseOverlay() { m.closeOverlay() }

func (m *model) BodySurface() mutate.BodySurface {
	switch m.state {
	case screenResourceList:
		return mutate.BodyList
	case screenResourceDetail:
		return mutate.BodyDetail
	default:
		return mutate.BodyOther
	}
}

func (m *model) ActiveRef() browse.Ref { return m.activeResourceRef() }

func (m *model) GroupMembers() []browse.Scope {
	scopes := make([]browse.Scope, 0, len(m.activeGroupMembers))
	for _, member := range m.activeGroupMembers {
		if member == nil {
			continue
		}
		scopes = append(scopes, browse.RegionScope(member.ID()))
	}
	return scopes
}

func (m *model) GroupOrigin(scope browse.Scope) browse.Origin { return m.groupOriginForScope(scope) }

func (m *model) SpinnerView() string { return m.spinner.View() }

func (m *model) ShowError(title, operation, typeName string, scope browse.Scope, err error, fields ...mutate.ErrorField) {
	extra := make([]errorModalField, 0, len(fields))
	for _, f := range fields {
		extra = append(extra, errorModalField{Label: f.Label, Value: f.Value})
	}
	m.showErrorModal(title, err, m.resourceErrorFields(operation, typeName, scope, extra...)...)
}
