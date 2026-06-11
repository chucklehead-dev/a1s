package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/mutate"
)

// confirmAdapter binds mutate.ConfirmScreen onto screenController. The y/e/n
// dispatch below is TRANSITIONAL: it still calls the model's submit/cancel
// methods until those flows finish migrating (then Component.UpdateConfirm
// owns it in-package).
type confirmAdapter struct{ m *model }

var _ screenController = confirmAdapter{}

func (a confirmAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	s := &m.mutate.Confirm
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch km.String() {
	case "y", "enter":
		switch s.Kind {
		case mutate.ConfirmDelete:
			// Every delete confirm — single-row or marked — is armed by
			// beginDeleteConfirmation, so the batch state is always populated
			// here (submitDeleteBatch no-ops defensively if it is not).
			return m.mutate.SubmitDeleteBatch(m)
		case mutate.ConfirmTags:
			// Armed by BeginTagConfirmation; runs on the shared row-batch
			// machinery with one UpdateResource tag patch per row.
			return m.mutate.SubmitTagBatch(m)
		case mutate.ConfirmUpdate:
			return m.mutate.SubmitUpdate(m)
		default:
			return m.mutate.SubmitCreate(m)
		}
	case "e":
		switch s.Kind {
		case mutate.ConfirmCreate:
			return m.mutate.EditAgain(m)
		case mutate.ConfirmUpdate:
			return m.mutate.EditAgainUpdate(m)
		}
		return nil
	case "n", "esc":
		switch s.Kind {
		case mutate.ConfirmCreate:
			m.mutate.CancelCreate(m, "create cancelled")
			return nil
		case mutate.ConfirmUpdate:
			m.mutate.CancelEdit(m, "edit cancelled")
			return nil
		case mutate.ConfirmDelete:
			m.mutate.CancelDeleteConfirmation(m)
			return nil
		case mutate.ConfirmTags:
			m.mutate.CancelTagConfirmation(m)
			return nil
		}
		return m.goBack()
	}
	return nil
}

func (a confirmAdapter) view(m *model) string { return m.mutate.Confirm.View(m) }

func (a confirmAdapter) setSize(w, h int) { a.m.mutate.Confirm.SetSize(w, h) }

func (a confirmAdapter) helpBindings(m *model) []key.Binding {
	return m.mutate.Confirm.HelpBindings(m)
}

// createTargetAdapter binds mutate.CreateTargetScreen onto screenController.
type createTargetAdapter struct{ m *model }

var _ screenController = createTargetAdapter{}

func (a createTargetAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.mutate.UpdateCreateTarget(m, msg)
}
func (a createTargetAdapter) view(m *model) string { return m.mutate.CreateTarget.View(m) }
func (a createTargetAdapter) setSize(w, h int)     { a.m.mutate.CreateTarget.SetSize(w, h) }
func (a createTargetAdapter) helpBindings(m *model) []key.Binding {
	return m.mutate.CreateTarget.HelpBindings(m)
}

// deleteErrorAdapter binds mutate.DeleteErrorScreen onto screenController.
type deleteErrorAdapter struct{ m *model }

var _ screenController = deleteErrorAdapter{}

func (a deleteErrorAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.mutate.UpdateDeleteError(m, msg)
}
func (a deleteErrorAdapter) view(m *model) string {
	return m.mutate.DeleteError.View(m, m.mutate.DeleteBatch)
}
func (a deleteErrorAdapter) setSize(w, h int) { a.m.mutate.DeleteError.SetSize(w, h) }
func (a deleteErrorAdapter) helpBindings(m *model) []key.Binding {
	return m.mutate.DeleteError.HelpBindings(m)
}

// saveExportAdapter binds mutate.SaveExportScreen onto screenController.
type saveExportAdapter struct{ m *model }

var _ screenController = saveExportAdapter{}

func (a saveExportAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.mutate.UpdateSaveExport(m, msg)
}
func (a saveExportAdapter) view(m *model) string { return m.mutate.SaveExport.View(m) }
func (a saveExportAdapter) setSize(w, h int)     { a.m.mutate.SaveExport.SetSize(w, h) }
func (a saveExportAdapter) helpBindings(m *model) []key.Binding {
	return m.mutate.SaveExport.HelpBindings(m)
}

// tagEditorAdapter binds mutate.TagEditorScreen onto screenController.
type tagEditorAdapter struct{ m *model }

var _ screenController = tagEditorAdapter{}

func (a tagEditorAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.mutate.UpdateTagEditor(m, msg)
}
func (a tagEditorAdapter) view(m *model) string { return m.mutate.TagEditor.View(m) }
func (a tagEditorAdapter) setSize(w, h int)     { a.m.mutate.TagEditor.SetSize(w, h) }
func (a tagEditorAdapter) helpBindings(m *model) []key.Binding {
	return m.mutate.TagEditor.HelpBindings(m)
}

// prefetchWarningAdapter binds mutate.PrefetchWarningScreen onto
// screenController.
type prefetchWarningAdapter struct{ m *model }

var _ screenController = prefetchWarningAdapter{}

func (a prefetchWarningAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.mutate.UpdatePrefetchWarning(m, msg)
}
func (a prefetchWarningAdapter) view(m *model) string { return m.mutate.PrefetchWarn.View(m) }
func (a prefetchWarningAdapter) setSize(w, h int)     { a.m.mutate.PrefetchWarn.SetSize(w, h) }
func (a prefetchWarningAdapter) helpBindings(m *model) []key.Binding {
	return m.mutate.PrefetchWarn.HelpBindings(m)
}
