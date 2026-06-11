package mutate

// Spec-propagated stateful property (specs/a1s.allium): CreatesCarryADraft and
// UpdatesCarryADraft, plus the editor-session transition obligations. A hegel
// machine drives the create AND edit $EDITOR flows through the fakeHost seam
// with real temp files — open, valid/empty/unchanged/invalid closes, editor
// failure, edit-again, cancel — and checks after every step that an active
// session always owns a live temp file, a terminated session is exactly the
// zero value with its temp file gone, and a confirmation opened by a valid
// close always carries a non-empty draft (Desired; Desired+Patch for edits).
// Returned tea.Cmds are never run (EditorCmd would launch a real editor).

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"

	"hegel.dev/go/hegel"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
)

type editorLifecycleMachine struct {
	c *Component
	h *fakeHost

	// Expected state, tracked independently of the component.
	seq             int      // makes every invalid body unique: re-writing the SAME invalid body after an errored reopen matches LastHash and cancels instead of reopening
	deadCreatePaths []string // temp paths of terminated/superseded create sessions
	deadEditPaths   []string
	// fileMatchesLastHash: the temp file's (stripped) body still hashes to the
	// session's LastHash, so a close WITHOUT an edit cancels; after a valid
	// close wrote a new body, a further unchanged close re-validates instead.
	createFileMatchesHash bool
	editFileMatchesHash   bool
	// confirm*Pending: the confirm overlay was opened by a valid close and the
	// session hasn't moved since — the drafts invariant applies.
	confirmCreatePending bool
	confirmEditPending   bool
}

func newEditorLifecycleMachine(t *testing.T) *editorLifecycleMachine {
	t.Helper()
	c := New(Options{})
	h := newFakeHost()
	h.snap.Scope = browse.OpaqueScope("test-scope")
	h.activeRef = browse.Ref{Identifier: "my-bucket"}
	cachedSchema(&c, h, "") // cached empty schema: create launches synchronously
	t.Cleanup(func() {
		c.ClearCreateSession()
		c.ClearEditSession()
	})
	return &editorLifecycleMachine{c: &c, h: h}
}

// write replaces the live temp file's content. Different signature from
// Rule*/Invariant*, so hegel's reflection skips it.
func (em *editorLifecycleMachine) write(tc hegel.TestCase, path, body string) {
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		tc.Errorf("write temp file: %v", err)
		tc.FailNow()
	}
}

func (em *editorLifecycleMachine) lastOpened() Overlay {
	if len(em.h.opened) == 0 {
		return OverlayNone
	}
	return em.h.opened[len(em.h.opened)-1]
}

// --- create flow rules ---

func (em *editorLifecycleMachine) RuleOpenCreate(tc hegel.TestCase) {
	if prev := em.c.CreateSess.Path; prev != "" {
		em.deadCreatePaths = append(em.deadCreatePaths, prev) // superseded
	}
	cmd := em.c.OpenCreateForScope(em.h, em.h.snap.Scope)
	if cmd == nil || !em.c.CreateSess.Active || em.c.CreateSess.Pending {
		tc.Errorf("open create: cmd=%v sess=%+v, want launched session", cmd, em.c.CreateSess)
		tc.FailNow()
	}
	em.createFileMatchesHash = true
	em.confirmCreatePending = false
}

func (em *editorLifecycleMachine) RuleCloseCreateValid(tc hegel.TestCase) {
	tc.Assume(em.c.CreateSess.Active)
	path := em.c.CreateSess.Path
	name := hegel.Draw(tc, hegel.SampledFrom([]string{"bucket-1", "bucket-2"}))
	em.write(tc, path, "Name: "+name+"\n")
	_ = em.c.HandleEditorClosed(em.h, EditorClosedMsg{Path: path})
	if !em.c.CreateSess.Active || em.c.Confirm.Kind != ConfirmCreate || em.lastOpened() != OverlayConfirm {
		tc.Errorf("valid close: sess=%+v confirm=%d overlay=%d, want create confirmation",
			em.c.CreateSess, em.c.Confirm.Kind, em.lastOpened())
		tc.FailNow()
	}
	em.createFileMatchesHash = false // LastHash still predates this body
	em.confirmCreatePending = true
}

func (em *editorLifecycleMachine) RuleCloseCreateEmpty(tc hegel.TestCase) {
	tc.Assume(em.c.CreateSess.Active)
	path := em.c.CreateSess.Path
	em.write(tc, path, "   \n")
	_ = em.c.HandleEditorClosed(em.h, EditorClosedMsg{Path: path})
	if em.c.CreateSess.Active {
		tc.Errorf("empty close must cancel the create, sess=%+v", em.c.CreateSess)
		tc.FailNow()
	}
	em.deadCreatePaths = append(em.deadCreatePaths, path)
	em.confirmCreatePending = false
}

func (em *editorLifecycleMachine) RuleCloseCreateUnchanged(tc hegel.TestCase) {
	tc.Assume(em.c.CreateSess.Active)
	path := em.c.CreateSess.Path
	_ = em.c.HandleEditorClosed(em.h, EditorClosedMsg{Path: path})
	if em.createFileMatchesHash {
		// File still matches LastHash (untouched skeleton or annotated error
		// body): the close cancels.
		if em.c.CreateSess.Active {
			tc.Errorf("unchanged close must cancel the create, sess=%+v", em.c.CreateSess)
			tc.FailNow()
		}
		em.deadCreatePaths = append(em.deadCreatePaths, path)
		em.confirmCreatePending = false
		return
	}
	// The file holds a previously-validated body (valid close, then closed
	// again): it re-validates back into the confirmation.
	if !em.c.CreateSess.Active || em.c.Confirm.Kind != ConfirmCreate {
		tc.Errorf("re-close of validated body: sess=%+v confirm=%d, want confirmation",
			em.c.CreateSess, em.c.Confirm.Kind)
		tc.FailNow()
	}
	em.confirmCreatePending = true
}

func (em *editorLifecycleMachine) RuleCloseCreateInvalid(tc hegel.TestCase) {
	tc.Assume(em.c.CreateSess.Active)
	path := em.c.CreateSess.Path
	em.seq++
	em.write(tc, path, fmt.Sprintf("- not-a-mapping-%d\n", em.seq))
	cmd := em.c.HandleEditorClosed(em.h, EditorClosedMsg{Path: path})
	if cmd == nil || !em.c.CreateSess.Active {
		tc.Errorf("invalid close: cmd=%v sess=%+v, want reopened session", cmd, em.c.CreateSess)
		tc.FailNow()
	}
	em.createFileMatchesHash = true // reopen recorded the invalid body's hash
	em.confirmCreatePending = false
}

func (em *editorLifecycleMachine) RuleCreateEditorFailure(tc hegel.TestCase) {
	tc.Assume(em.c.CreateSess.Active)
	path := em.c.CreateSess.Path
	_ = em.c.HandleEditorClosed(em.h, EditorClosedMsg{Path: path, Err: errors.New("exit 1")})
	if em.c.CreateSess.Active {
		tc.Errorf("editor failure must cancel the create, sess=%+v", em.c.CreateSess)
		tc.FailNow()
	}
	em.deadCreatePaths = append(em.deadCreatePaths, path)
	em.confirmCreatePending = false
}

func (em *editorLifecycleMachine) RuleEditAgainCreate(tc hegel.TestCase) {
	tc.Assume(em.c.CreateSess.Active)
	if cmd := em.c.EditAgain(em.h); cmd == nil {
		tc.Errorf("edit-again with a live create session must reopen the editor")
		tc.FailNow()
	}
	em.confirmCreatePending = false // back in the editor; no confirm showing
}

func (em *editorLifecycleMachine) RuleCancelCreate(tc hegel.TestCase) {
	tc.Assume(em.c.CreateSess.Active)
	path := em.c.CreateSess.Path
	em.c.CancelCreate(em.h, "create cancelled")
	em.deadCreatePaths = append(em.deadCreatePaths, path)
	em.confirmCreatePending = false
}

// --- edit flow rules ---

func (em *editorLifecycleMachine) RuleOpenEdit(tc hegel.TestCase) {
	if prev := em.c.EditSess.Path; prev != "" {
		em.deadEditPaths = append(em.deadEditPaths, prev) // superseded
	}
	if cmd := em.c.OpenEdit(em.h); cmd == nil {
		tc.Errorf("open edit must return the load command")
		tc.FailNow()
	}
	cmd := em.c.HandleEditReady(em.h, EditReadyMsg{
		ScopeKey:   "test-scope",
		TypeName:   em.h.snap.TypeName,
		Identifier: "my-bucket",
		Current:    `{"Name":"alpha"}`,
	})
	if cmd == nil || !em.c.EditSess.Active || em.c.EditSess.Pending {
		tc.Errorf("edit ready: cmd=%v sess=%+v, want launched session", cmd, em.c.EditSess)
		tc.FailNow()
	}
	em.editFileMatchesHash = true
	em.confirmEditPending = false
}

func (em *editorLifecycleMachine) RuleCloseEditValid(tc hegel.TestCase) {
	tc.Assume(em.c.EditSess.Active)
	path := em.c.EditSess.Path
	// Never "alpha": that is the semantic no-change cancel, not the valid path.
	name := hegel.Draw(tc, hegel.SampledFrom([]string{"beta", "gamma"}))
	em.write(tc, path, "Name: "+name+"\n")
	_ = em.c.HandleEditorClosed(em.h, EditorClosedMsg{Path: path})
	if !em.c.EditSess.Active || em.c.Confirm.Kind != ConfirmUpdate || em.lastOpened() != OverlayConfirm {
		tc.Errorf("valid close: sess=%+v confirm=%d overlay=%d, want update confirmation",
			em.c.EditSess, em.c.Confirm.Kind, em.lastOpened())
		tc.FailNow()
	}
	em.editFileMatchesHash = false
	em.confirmEditPending = true
}

func (em *editorLifecycleMachine) RuleCloseEditEmpty(tc hegel.TestCase) {
	tc.Assume(em.c.EditSess.Active)
	path := em.c.EditSess.Path
	em.write(tc, path, "   \n")
	_ = em.c.HandleEditorClosed(em.h, EditorClosedMsg{Path: path})
	if em.c.EditSess.Active {
		tc.Errorf("empty close must cancel the edit, sess=%+v", em.c.EditSess)
		tc.FailNow()
	}
	em.deadEditPaths = append(em.deadEditPaths, path)
	em.confirmEditPending = false
}

func (em *editorLifecycleMachine) RuleCloseEditUnchanged(tc hegel.TestCase) {
	tc.Assume(em.c.EditSess.Active)
	path := em.c.EditSess.Path
	_ = em.c.HandleEditorClosed(em.h, EditorClosedMsg{Path: path})
	if em.editFileMatchesHash {
		if em.c.EditSess.Active {
			tc.Errorf("unchanged close must cancel the edit, sess=%+v", em.c.EditSess)
			tc.FailNow()
		}
		em.deadEditPaths = append(em.deadEditPaths, path)
		em.confirmEditPending = false
		return
	}
	if !em.c.EditSess.Active || em.c.Confirm.Kind != ConfirmUpdate {
		tc.Errorf("re-close of validated body: sess=%+v confirm=%d, want confirmation",
			em.c.EditSess, em.c.Confirm.Kind)
		tc.FailNow()
	}
	em.confirmEditPending = true
}

func (em *editorLifecycleMachine) RuleCloseEditInvalid(tc hegel.TestCase) {
	tc.Assume(em.c.EditSess.Active)
	path := em.c.EditSess.Path
	em.seq++
	em.write(tc, path, fmt.Sprintf("- not-a-mapping-%d\n", em.seq))
	cmd := em.c.HandleEditorClosed(em.h, EditorClosedMsg{Path: path})
	if cmd == nil || !em.c.EditSess.Active {
		tc.Errorf("invalid close: cmd=%v sess=%+v, want reopened session", cmd, em.c.EditSess)
		tc.FailNow()
	}
	em.editFileMatchesHash = true
	em.confirmEditPending = false
}

func (em *editorLifecycleMachine) RuleEditEditorFailure(tc hegel.TestCase) {
	tc.Assume(em.c.EditSess.Active)
	path := em.c.EditSess.Path
	_ = em.c.HandleEditorClosed(em.h, EditorClosedMsg{Path: path, Err: errors.New("exit 1")})
	if em.c.EditSess.Active {
		tc.Errorf("editor failure must cancel the edit, sess=%+v", em.c.EditSess)
		tc.FailNow()
	}
	em.deadEditPaths = append(em.deadEditPaths, path)
	em.confirmEditPending = false
}

func (em *editorLifecycleMachine) RuleEditAgainUpdate(tc hegel.TestCase) {
	tc.Assume(em.c.EditSess.Active)
	if cmd := em.c.EditAgainUpdate(em.h); cmd == nil {
		tc.Errorf("edit-again with a live edit session must reopen the editor")
		tc.FailNow()
	}
	em.confirmEditPending = false
}

func (em *editorLifecycleMachine) RuleCancelEdit(tc hegel.TestCase) {
	tc.Assume(em.c.EditSess.Active)
	path := em.c.EditSess.Path
	em.c.CancelEdit(em.h, "edit cancelled")
	em.deadEditPaths = append(em.deadEditPaths, path)
	em.confirmEditPending = false
}

// --- invariants ---

// InvariantCreateSessionFile: an active create session owns a live temp file;
// an inactive one is exactly the zero value and every prior temp file is gone.
func (em *editorLifecycleMachine) InvariantCreateSessionFile(tc hegel.TestCase) {
	sess := em.c.CreateSess
	if sess.Active {
		if sess.Path == "" {
			tc.Errorf("active create session has no temp path: %+v", sess)
			tc.FailNow()
		}
		if _, err := os.Stat(sess.Path); err != nil {
			tc.Errorf("active create session's temp file %s missing: %v", sess.Path, err)
			tc.FailNow()
		}
	} else if !reflect.DeepEqual(sess, CreateSession{}) {
		tc.Errorf("inactive create session is not the zero value: %+v", sess)
		tc.FailNow()
	}
	for _, dead := range em.deadCreatePaths {
		if _, err := os.Stat(dead); !errors.Is(err, os.ErrNotExist) {
			tc.Errorf("terminated create session's temp file %s still exists (err=%v)", dead, err)
			tc.FailNow()
		}
	}
}

// InvariantEditSessionFile mirrors InvariantCreateSessionFile for edits.
func (em *editorLifecycleMachine) InvariantEditSessionFile(tc hegel.TestCase) {
	sess := em.c.EditSess
	if sess.Active {
		if sess.Path == "" {
			tc.Errorf("active edit session has no temp path: %+v", sess)
			tc.FailNow()
		}
		if _, err := os.Stat(sess.Path); err != nil {
			tc.Errorf("active edit session's temp file %s missing: %v", sess.Path, err)
			tc.FailNow()
		}
	} else if !reflect.DeepEqual(sess, EditSession{}) {
		tc.Errorf("inactive edit session is not the zero value: %+v", sess)
		tc.FailNow()
	}
	for _, dead := range em.deadEditPaths {
		if _, err := os.Stat(dead); !errors.Is(err, os.ErrNotExist) {
			tc.Errorf("terminated edit session's temp file %s still exists (err=%v)", dead, err)
			tc.FailNow()
		}
	}
}

// InvariantConfirmedDrafts: a confirmation opened by a valid close carries the
// draft — CreatesCarryADraft / UpdatesCarryADraft reduce to these fields,
// which the submit handlers hand to the mutation request.
func (em *editorLifecycleMachine) InvariantConfirmedDrafts(tc hegel.TestCase) {
	if em.confirmCreatePending && em.c.CreateSess.Desired == "" {
		tc.Errorf("create confirmation without a desired-state draft: %+v", em.c.CreateSess)
		tc.FailNow()
	}
	if em.confirmEditPending && (em.c.EditSess.Desired == "" || em.c.EditSess.Patch == "") {
		tc.Errorf("update confirmation without desired+patch drafts: %+v", em.c.EditSess)
		tc.FailNow()
	}
}

func TestEditorSessionLifecycle_Stateful(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		hegel.RunStateful(ht, newEditorLifecycleMachine(ht.T))
	}, hegel.WithTestCases(40))
}
