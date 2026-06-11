package mutate

// The bulk tag editor flow: mark rows → `T` → the tag editor form (operation
// + key + value) → the shared confirmation overlay listing every affected
// row → a row batch of CloudControl UpdateResource RFC 6902 patches on the
// shared batch machinery (delete_batch.go), routed through each row's ORIGIN
// scope. Each target's patch is built against its FRESH current state at
// launch (tag_patch.go) — list rows are sparse and often omit Tags. The
// read-only gate lives at the entry-point dispatch in cmd/a1s, like the
// other mutating hotkeys.

import (
	tea "charm.land/bubbletea/v2"
)

// SelectedTagTargets resolves the rows a bulk tag edit applies to: the
// marked rows when any, else the selected list row. Tag editing is a
// list-surface action (detail editing of Tags goes through the full edit
// flow).
func (c *Component) SelectedTagTargets(h Host) []DeleteTarget {
	snap := h.Snapshot()
	if !snap.HasSession || h.BodySurface() != BodyList {
		return nil
	}
	if h.Browse().List.MarkCount() > 0 {
		return c.markedDeleteTargets(h)
	}
	ref := h.Browse().List.SelectedRef(h)
	if ref.Identifier == "" {
		return nil
	}
	return []DeleteTarget{c.deleteTargetForRef(h, ref)}
}

// OpenTagEditor opens the tag editor form over the resolved targets. A
// no-op with no target.
func (c *Component) OpenTagEditor(h Host) tea.Cmd {
	targets := c.SelectedTagTargets(h)
	if len(targets) == 0 {
		return nil
	}
	h.OpenOverlay(OverlayTagEditor)
	h.SetStatus("")
	return c.TagEditor.Open(targets)
}

// BeginTagConfirmation arms a fresh tag batch over the editor's targets and
// opens the shared confirmation overlay (stage two of the flow).
func (c *Component) BeginTagConfirmation(h Host, spec TagSpec, targets []DeleteTarget) tea.Cmd {
	snap := h.Snapshot()
	if len(targets) == 0 || !snap.HasSession {
		return nil
	}
	c.armBatch(BatchTag, spec, targets)
	c.Confirm.OpenTagBatch(snap.TypeName, spec, targets)
	h.OpenOverlay(OverlayConfirm)
	h.SetStatus("")
	return nil
}

// SubmitTagBatch starts the confirmed tag batch on the shared row-batch
// machinery.
func (c *Component) SubmitTagBatch(h Host) tea.Cmd {
	if c.DeleteBatch.Op != BatchTag {
		return nil
	}
	return c.submitBatch(h)
}

// CancelTagConfirmation discards the not-yet-running tag batch and steps
// back (esc at the confirm stage cancels the whole flow).
func (c *Component) CancelTagConfirmation(h Host) {
	if c.DeleteBatch.Status == DeleteBatchConfirming && c.DeleteBatch.Op == BatchTag {
		c.DeleteBatch = DeleteBatchState{}
	}
	h.GoBack()
	h.SetStatus("tag edit cancelled")
}
