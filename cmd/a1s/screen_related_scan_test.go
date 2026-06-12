package main

// List-scan resolution for true secondary keys: enter on a non-jumpable
// related row whose value is a secondary key (e.g. a security-group GroupId)
// LISTs the target type in the source row's scope page by page, matches the
// value, and peeks the FOUND primary identifier. Bounded (page cap),
// cancellable (esc), and superseded by newer actions (generation guard).
//
// These tests drive the REAL scan command (captured via m.Update and run to
// produce the page message), exercising the lister plumbing end to end, then
// step the resulting relatedScanPageMsg the way production would deliver it.

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/refs"
)

// pagingResourceLister returns a pre-seeded sequence of pages, one per
// ListResources call, then keeps returning the final page (NextToken nil). It
// records how many calls it received so the page-cap test can assert the scan
// stopped issuing pages.
type pagingResourceLister struct {
	pages []awsclient.ResourcePage
	calls int
}

func (l *pagingResourceLister) ListResources(_ context.Context, _ string, _ *string, _ int) (awsclient.ResourcePage, error) {
	i := l.calls
	l.calls++
	if i >= len(l.pages) {
		if len(l.pages) == 0 {
			return awsclient.ResourcePage{}, nil
		}
		return l.pages[len(l.pages)-1], nil
	}
	return l.pages[i], nil
}

// page builds a ResourcePage from parallel ids/props with an optional next.
func page(next *string, ids []string, props []string) awsclient.ResourcePage {
	return awsclient.ResourcePage{IDs: ids, Props: props, NextToken: next}
}

func tokptr(s string) *string { return &s }

// secondaryKeyRow is a crafted true-secondary-key related row: its value is a
// GroupId, but the target type's primary identifier is Id, so it is not
// jumpable; TargetPath pins the field the scan matches GroupId against. The
// real Instance catalog has no scannable secondary key, so tests inject this
// shape directly (the scan operates on refs.Populated, not the catalog).
var secondaryKeyRow = refs.Populated{
	Field:      "SecurityGroupRef",
	Target:     "AWS::EC2::SecurityGroup",
	Value:      "sg-secondary-99",
	Jumpable:   false,
	TargetPath: "/properties/GroupId",
}

// relatedWithSecondaryKeyRow opens the related overlay on the instance and
// replaces its rows with a single scannable secondary-key row, cursor parked on
// it. The fake paging lister is installed via the providers seam so the scan
// resolves against test data, not AWS.
func relatedWithSecondaryKeyRow(t *testing.T, lister *pagingResourceLister) model {
	t.Helper()
	m := browsingWithRows(t)
	m = cacheActiveDetail(m, "bucket-alpha", instanceDetailJSON)
	m = drive(m, hotkey('o'))
	m.providers.resources = func(*awsSession) resourceLister { return lister }
	m.related.rows = []refs.Populated{secondaryKeyRow}
	m.related.rebuildTable(&m)
	m.related.tbl.SetCursor(0)
	return m
}

// runScanCmd applies the enter key, captures the returned command, and runs it
// to obtain the scan page message it would deliver — the deterministic
// stand-in for the async list landing.
func runScanCmd(t *testing.T, m model) (model, tea.Msg) {
	t.Helper()
	next, cmd := m.Update(keyName(tea.KeyEnter))
	m = next.(model)
	if cmd == nil {
		t.Fatal("enter on a scannable secondary-key row should issue a scan command")
	}
	return m, runUntilScanPage(t, cmd)
}

// runUntilScanPage runs a (possibly batched) command and returns the first
// relatedScanPageMsg it produces. tea.Batch flattens into a BatchMsg of the
// component commands; the spinner tick is discarded.
func runUntilScanPage(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			if c == nil {
				continue
			}
			if pm, ok := c().(relatedScanPageMsg); ok {
				return pm
			}
		}
		t.Fatal("batch produced no relatedScanPageMsg")
	}
	if pm, ok := msg.(relatedScanPageMsg); ok {
		return pm
	}
	t.Fatalf("command produced %T, want relatedScanPageMsg", msg)
	return nil
}

func TestScanResolvesSecondaryKeyOnFirstPage(t *testing.T) {
	lister := &pagingResourceLister{pages: []awsclient.ResourcePage{
		page(nil,
			[]string{"sg-aaa", "sg-bbb"},
			[]string{`{"Id":"sg-aaa","GroupId":"sg-other"}`, `{"Id":"sg-bbb","GroupId":"sg-secondary-99"}`}),
	}}
	m := relatedWithSecondaryKeyRow(t, lister)

	m, pm := runScanCmd(t, m)
	if !m.related.scan.active {
		t.Fatal("scan should be active while the first page is in flight")
	}
	if !strings.Contains(m.status, "searching AWS::EC2::SecurityGroup") {
		t.Fatalf("status = %q, want searching progress", m.status)
	}

	m = step(m, pm)

	if m.overlay != overlayPeek || len(m.peeks) != 1 {
		t.Fatalf("overlay = %v peeks = %d, want a peek of the found resource", m.overlay, len(m.peeks))
	}
	top := m.peekTop()
	if top.typeName != "AWS::EC2::SecurityGroup" || top.ref.Identifier != "sg-bbb" {
		t.Fatalf("peek target = %s %q, want the FOUND primary identifier sg-bbb", top.typeName, top.ref.Identifier)
	}
	if m.related.scan.active {
		t.Fatal("scan should be inactive after resolving")
	}
}

func TestScanResolvesSecondaryKeyOnLaterPage(t *testing.T) {
	lister := &pagingResourceLister{pages: []awsclient.ResourcePage{
		page(tokptr("p2"), []string{"sg-a"}, []string{`{"Id":"sg-a","GroupId":"sg-x"}`}),
		page(tokptr("p3"), []string{"sg-b"}, []string{`{"Id":"sg-b","GroupId":"sg-y"}`}),
		page(nil, []string{"sg-c"}, []string{`{"Id":"sg-c","GroupId":"sg-secondary-99"}`}),
	}}
	m := relatedWithSecondaryKeyRow(t, lister)

	m, pm := runScanCmd(t, m) // page 1
	m = step(m, pm)
	if m.overlay == overlayPeek {
		t.Fatal("must not resolve on page 1")
	}
	// Page 1 returned a next token: the handler issued the page-2 command. Run
	// it (and page 3) by re-deriving from the lister state, the same way the
	// command goroutine would.
	pm = nextScanPage(t, &m)
	m = step(m, pm)
	if m.overlay == overlayPeek {
		t.Fatal("must not resolve on page 2")
	}
	pm = nextScanPage(t, &m)
	m = step(m, pm)

	if m.overlay != overlayPeek || m.peekTop().ref.Identifier != "sg-c" {
		t.Fatalf("want a peek of sg-c found on page 3, got overlay %v", m.overlay)
	}
	if lister.calls != 3 {
		t.Fatalf("lister calls = %d, want 3 (one per page)", lister.calls)
	}
}

// nextScanPage re-issues the scan's next page command (the one the handler
// returned) and runs it to the landed message. It rebuilds the command from
// the live scan state, since the handler's returned cmd was discarded by step.
func nextScanPage(t *testing.T, m *model) relatedScanPageMsg {
	t.Helper()
	if !m.related.scan.active {
		t.Fatal("scan is not active; no further page to fetch")
	}
	lister, err := m.resourceListerForScope(m.related.scan.scope)
	if err != nil {
		t.Fatalf("resolve lister: %v", err)
	}
	cmd := relatedScanPageCmd(lister, m.related.scan, tokptr("more"), 25)
	pm, ok := cmd().(relatedScanPageMsg)
	if !ok {
		t.Fatal("expected a relatedScanPageMsg")
	}
	return pm
}

func TestScanGivesUpAtPageCap(t *testing.T) {
	// Every page returns a next token and never matches: the scan must stop at
	// the cap rather than page forever.
	lister := &pagingResourceLister{pages: []awsclient.ResourcePage{
		page(tokptr("more"), []string{"sg-x"}, []string{`{"Id":"sg-x","GroupId":"nope"}`}),
	}}
	m := relatedWithSecondaryKeyRow(t, lister)

	m, pm := runScanCmd(t, m)
	m = step(m, pm)
	for m.related.scan.active {
		pm = nextScanPage(t, &m)
		m = step(m, pm)
	}

	if m.overlay == overlayPeek {
		t.Fatal("an unmatched scan must not open a peek")
	}
	if lister.calls != relatedScanMaxPages {
		t.Fatalf("lister calls = %d, want exactly the page cap %d", lister.calls, relatedScanMaxPages)
	}
	if !strings.Contains(m.status, "not found in first") {
		t.Fatalf("status = %q, want an honest page-cap give-up", m.status)
	}
}

func TestScanGivesUpWhenPagesExhausted(t *testing.T) {
	// A single page with no next token and no match: give up immediately.
	lister := &pagingResourceLister{pages: []awsclient.ResourcePage{
		page(nil, []string{"sg-x"}, []string{`{"Id":"sg-x","GroupId":"nope"}`}),
	}}
	m := relatedWithSecondaryKeyRow(t, lister)

	m, pm := runScanCmd(t, m)
	m = step(m, pm)

	if m.related.scan.active || m.overlay == overlayPeek {
		t.Fatalf("exhausted scan should give up: active=%v overlay=%v", m.related.scan.active, m.overlay)
	}
	if !strings.Contains(m.status, "not found in AWS::EC2::SecurityGroup") {
		t.Fatalf("status = %q, want a not-found give-up", m.status)
	}
	if lister.calls != 1 {
		t.Fatalf("lister calls = %d, want 1", lister.calls)
	}
}

func TestScanEscCancelsMidScan(t *testing.T) {
	lister := &pagingResourceLister{pages: []awsclient.ResourcePage{
		page(tokptr("more"), []string{"sg-x"}, []string{`{"Id":"sg-x","GroupId":"nope"}`}),
	}}
	m := relatedWithSecondaryKeyRow(t, lister)

	m, _ = runScanCmd(t, m)
	if !m.related.scan.active {
		t.Fatal("scan should be active before cancellation")
	}
	genBefore := m.related.scan.gen

	m = drive(m, keyName(tea.KeyEscape)) // esc aborts the scan (first esc)

	if m.related.scan.active {
		t.Fatal("esc must abort the running scan")
	}
	if m.related.scan.gen == genBefore {
		t.Fatal("cancellation must bump the scan generation to drop in-flight pages")
	}
	if m.overlay != overlayRelated {
		t.Fatalf("overlay = %v, want the related overlay still open (esc cancelled the scan, not the overlay)", m.overlay)
	}
	if !strings.Contains(m.status, "cancelled") {
		t.Fatalf("status = %q, want a cancellation notice", m.status)
	}
}

func TestScanStalePageDroppedAfterCancel(t *testing.T) {
	lister := &pagingResourceLister{pages: []awsclient.ResourcePage{
		page(tokptr("more"), []string{"sg-x"}, []string{`{"Id":"sg-x","GroupId":"nope"}`}),
	}}
	m := relatedWithSecondaryKeyRow(t, lister)

	m, pm := runScanCmd(t, m)
	scanPage := pm.(relatedScanPageMsg)

	m = drive(m, keyName(tea.KeyEscape)) // cancel: bumps the generation

	// The in-flight page for the cancelled generation lands late and is dropped.
	m = step(m, scanPage)
	if m.related.scan.active || m.overlay == overlayPeek {
		t.Fatal("a page for a superseded generation must be dropped")
	}
}

func TestScanStalePageDroppedAfterSupersede(t *testing.T) {
	lister := &pagingResourceLister{pages: []awsclient.ResourcePage{
		page(tokptr("more"), []string{"sg-x"}, []string{`{"Id":"sg-x","GroupId":"sg-secondary-99"}`}),
	}}
	m := relatedWithSecondaryKeyRow(t, lister)

	m, pm := runScanCmd(t, m)
	stale := pm.(relatedScanPageMsg) // captured for the FIRST scan generation

	// A newer scan supersedes the first (re-enter starts a fresh generation).
	m, _ = runScanCmd(t, m)
	if m.related.scan.gen == stale.Gen {
		t.Fatal("a new scan must start a new generation")
	}

	// The first scan's page lands late: even though it WOULD match, it is
	// dropped because its generation was superseded.
	m = step(m, stale)
	if m.overlay == overlayPeek {
		t.Fatal("a stale (superseded) page must not resolve into a peek")
	}
}

func TestScanListErrorReportedHonestly(t *testing.T) {
	m := relatedWithSecondaryKeyRow(t, &pagingResourceLister{})

	next, cmd := m.Update(keyName(tea.KeyEnter))
	m = next.(model)
	_ = cmd
	// Deliver a list error the way a failed ListResources would.
	m = step(m, relatedScanPageMsg{
		Gen:      m.related.scan.gen,
		Target:   secondaryKeyRow.Target,
		Value:    secondaryKeyRow.Value,
		Field:    "GroupId",
		Page:     1,
		SrcField: secondaryKeyRow.Field,
		Err:      errStub("access denied"),
	})

	if m.related.scan.active {
		t.Fatal("a list error must end the scan")
	}
	if !strings.Contains(m.status, "could not search") {
		t.Fatalf("status = %q, want an honest search error", m.status)
	}
}

func TestScanNotTriggeredWithoutPinnedField(t *testing.T) {
	// A secondary-key row with no TargetPath cannot be scanned: enter falls
	// back to the dead-end notice, no command issued.
	m := browsingWithRows(t)
	m = cacheActiveDetail(m, "bucket-alpha", instanceDetailJSON)
	m = drive(m, hotkey('o'))
	m.related.rows = []refs.Populated{{
		Field: "IamInstanceProfile", Target: "AWS::IAM::InstanceProfile",
		Value: "web-profile", Jumpable: false, // no TargetPath
	}}
	m.related.rebuildTable(&m)
	m.related.tbl.SetCursor(0)

	next, cmd := m.Update(keyName(tea.KeyEnter))
	m = next.(model)

	if cmd != nil {
		t.Fatal("a non-scannable secondary key must not issue a scan command")
	}
	if m.related.scan.active {
		t.Fatal("no scan should start without a pinned field")
	}
	if !strings.Contains(m.status, "not jumpable") {
		t.Fatalf("status = %q, want the dead-end notice", m.status)
	}
}

func TestScanLeavesJumpablePeekUnchanged(t *testing.T) {
	// A jumpable row peeks directly (primary/ARN path), with no scan involved.
	m := relatedOpenOnInstance(t) // cursor parked on the jumpable SubnetId row
	m.fetch.Store(m.browseScope().CacheKey(), "AWS::EC2::Subnet", "subnet-12345", subnetDetailJSON)

	m = drive(m, keyName(tea.KeyEnter))

	if m.related.scan.active {
		t.Fatal("a primary-identifier jump must not start a scan")
	}
	if m.overlay != overlayPeek || m.peekTop().ref.Identifier != "subnet-12345" {
		t.Fatalf("jumpable row should peek directly, got overlay %v", m.overlay)
	}
}
