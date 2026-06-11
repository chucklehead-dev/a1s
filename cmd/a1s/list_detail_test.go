package main

import (
	"context"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// listWithPage builds a resource-list model with the sample page loaded, the
// fetcher reset to the session scope at generation 1, and the given columns. The
// fetcher uses a blocking getter (release never closed) so background detail
// fetches never complete or write to the cache — the test drives the cache
// itself via fetcher.store, giving deterministic control over what each row's
// detail shows.
func listWithPage(t *testing.T, cols []string) model {
	t.Helper()
	m := newTestModel(t)
	m = withSession(m)
	m.state = screenResourceList
	m.browse.List.Cols = cols
	m.gen = 1
	g := newFakeGetter()
	g.release = make(chan struct{}) // never closed: getDetail blocks forever
	m.fetch.Reset(1, g, m.browseScopeKey(), m.aws.typeName)
	m.browse.List.Reset()
	m.propagateSize()
	m = step(m, samplePageMsg(m))
	return m
}

func TestResourceDetailShellShowsYAMLBreadcrumbAndContextTitle(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceDetail
	m.browse.Detail.Reset("i-0abc123")

	out := frame(m)

	if !strings.Contains(out, "YAML(east/i-0abc123)") {
		t.Fatalf("detail frame missing context title:\n%s", out)
	}
	if !strings.Contains(out, "<AWS::EC2::Instance>") || !strings.Contains(out, "<yaml>") {
		t.Fatalf("detail frame missing resource/yaml breadcrumbs:\n%s", out)
	}
}

// detailWithContent parks the model on the detail view with loaded text, the
// state from which the inline `/` search is live.
func detailWithContent(t *testing.T) model {
	t.Helper()
	m := withSession(newTestModel(t))
	m.state = screenResourceDetail
	m.browse.Detail.Reset("i-0abc123")
	m.browse.Detail.Show("i-0abc123", "InstanceId: i-0abc123\nState: running\n")
	return m
}

func TestDetailSlashOpensInlineSearch(t *testing.T) {
	m := detailWithContent(t)

	m = drive(m, hotkey('/'))

	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want none (detail search is inline, not the list filter)", m.overlay)
	}
	if !m.browse.Detail.SearchActive() || !m.browse.Detail.SearchFocused() {
		t.Fatal("detail search should open focused on /")
	}
	if !m.textEntryFocused() {
		t.Fatal("textEntryFocused must report the search input so global hotkeys are suppressed")
	}
}

func TestDetailSearchTypingSuppressesGlobalHotkeys(t *testing.T) {
	m := detailWithContent(t)

	// 'e' is the global edit hotkey; while the search input is focused it must
	// land in the query instead of opening the editor flow.
	m = drive(m, hotkey('/'), hotkey('e'))

	if m.overlay != overlayNone || m.state != screenResourceDetail {
		t.Fatalf("overlay/state = %v/%v, want unchanged detail view", m.overlay, m.state)
	}
	if got := m.browse.Detail.SearchMatches(); got == 0 {
		t.Fatal("typed 'e' should have reached the search query (matches in content)")
	}
}

func TestDetailSearchEscRestoresBackNavigation(t *testing.T) {
	m := detailWithContent(t)

	m = drive(m, hotkey('/'), hotkey('r'), keyName(tea.KeyEnter))
	if !m.browse.Detail.SearchActive() {
		t.Fatal("setup: committed search should be active")
	}

	// First esc clears the search and stays on the detail view.
	m = drive(m, keyName(tea.KeyEscape))
	if m.browse.Detail.SearchActive() {
		t.Fatal("first esc should clear the search")
	}
	if m.state != screenResourceDetail {
		t.Fatalf("state = %v, want detail after clearing search", m.state)
	}

	// Second esc performs the normal back navigation to the list.
	m = drive(m, keyName(tea.KeyEscape))
	if m.state != screenResourceList {
		t.Fatalf("state = %v, want resource list after second esc", m.state)
	}
}

// TestArnPopulatedFromDetail: a detail result patches the matching row's Arn
// cell. bucket-gamma has no Arn in its list props; a detail with an Arn fills it.
func TestArnPopulatedFromDetail(t *testing.T) {
	m := listWithPage(t, []string{"Arn"})

	// Before: bucket-gamma's Arn cell is blank (no Arn in list props).
	before := frame(m)
	if !strings.Contains(before, "bucket-gamma") {
		t.Fatalf("expected bucket-gamma row, got:\n%s", before)
	}

	// Cache a detail for bucket-gamma and deliver the ready message.
	m.fetch.Store(m.browseScopeKey(), m.aws.typeName, "bucket-gamma",
		`{"BucketName":"bucket-gamma","Arn":"arn:aws:s3:::bucket-gamma"}`)
	m = step(m, browse.DetailReadyMsg{
		Stamp:      browseStamp{Gen: m.gen},
		Identifier: "bucket-gamma",
		JSON:       `{"BucketName":"bucket-gamma","Arn":"arn:aws:s3:::bucket-gamma"}`,
	})

	after := frame(m)
	if !strings.Contains(after, "arn:aws:s3:::bucket-gamma") {
		t.Errorf("expected bucket-gamma Arn after detail patch, got:\n%s", after)
	}
}

// TestStaleGenerationDropped: a detail message from a superseded generation must
// not mutate any row.
func TestStaleGenerationDropped(t *testing.T) {
	m := listWithPage(t, []string{"Arn"})
	before := frame(m)

	// Cache a detail but deliver it tagged with an old generation.
	m.fetch.Store(m.browseScopeKey(), m.aws.typeName, "bucket-gamma",
		`{"Arn":"arn:aws:s3:::bucket-gamma"}`)
	m = step(m, browse.DetailReadyMsg{
		Stamp:      browseStamp{Gen: m.gen - 1}, // stale
		Identifier: "bucket-gamma",
		JSON:       `{"Arn":"arn:aws:s3:::bucket-gamma"}`,
	})

	after := frame(m)
	if before != after {
		t.Errorf("stale-generation detail mutated the view\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// TestColumnRebuild_NoRefetch: changing the selected columns re-derives cells
// from already-cached detail with no new fetches.
func TestColumnRebuild_NoRefetch(t *testing.T) {
	m := listWithPage(t, []string{"Arn"})

	// Cache full detail (Arn + State) for one resource.
	m.fetch.Store(m.browseScopeKey(), m.aws.typeName, "bucket-alpha",
		`{"Arn":"arn:aws:s3:::bucket-alpha","State":"active"}`)

	// Switch columns to include State; rebuild from cache (no refetch).
	m.browse.List.Cols = []string{"State", "Arn"}
	m.browse.List.RebuildAllRows(&m)

	out := frame(m)
	if !strings.Contains(out, "active") {
		t.Errorf("expected State cell 'active' after column change, got:\n%s", out)
	}
	if !strings.Contains(out, "arn:aws:s3:::bucket-alpha") {
		t.Errorf("expected Arn cell after column change, got:\n%s", out)
	}
}

// TestPageColumnsMatchRows guards a table panic found by the integration suite:
// if the table's columns were last set while s.Cols was still empty (or sizing
// was skipped at width 0), a page of multi-column rows must still render, because
// the page handler now sets columns to match the rows. Before the fix this
// panicked in table.renderRow (row had more cells than the table had columns).
func TestPageColumnsMatchRows(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	// Reproduce the precondition: table sized to 1 column while cols was empty,
	// then the column selection grows to 2 without an intervening re-size.
	m.browse.List.Cols = nil
	m.browse.List.SetSize(100, 20)                // table => 1 column (Identifier)
	m.browse.List.Cols = []string{"Arn", "State"} // 2 cols; table still 1 column
	m.browse.List.Reset()

	m = step(m, pageMsg(m, []string{"i-1"}, []string{`{"Arn":"arn:i-1","State":"running"}`}))

	out := frame(m)
	if !strings.Contains(out, "i-1") {
		t.Errorf("expected the resource row to render; got:\n%s", out)
	}
	if !strings.Contains(out, "running") {
		t.Errorf("expected the State cell to render; got:\n%s", out)
	}
}

// enterOnRow positions the cursor on the row for id and sends an enter keypress
// through the list screen, returning the resulting (model, cmd).
func enterOnRow(m model, id string) (model, tea.Cmd) {
	m.browse.List.Tbl.SetCursor(m.browse.List.IDIndex[id])
	cmd := m.browse.UpdateList(&m, tea.KeyPressMsg{Code: tea.KeyEnter})
	return m, cmd
}

// TestDetailReusesCachedDetail: opening a row whose detail is already prefetched
// renders the detail view synchronously from cache — no command (no GetResource
// call) and no spinner.
func TestDetailReusesCachedDetail(t *testing.T) {
	m := listWithPage(t, []string{"Arn"})
	m.fetch.Store(m.browseScopeKey(), m.aws.typeName, "bucket-beta",
		`{"BucketName":"bucket-beta","Arn":"arn:aws:s3:::bucket-beta"}`)

	m, cmd := enterOnRow(m, "bucket-beta")

	if m.state != screenResourceDetail {
		t.Fatalf("state = %v, want screenResourceDetail", m.state)
	}
	if cmd != nil {
		t.Error("cache hit should not issue a GetResource command")
	}
	if m.spinnerActive {
		t.Error("cache hit should not activate the spinner")
	}
	if !m.browse.Detail.Ready() {
		t.Error("detail screen should be ready from cache")
	}
	out := frame(m)
	if !strings.Contains(out, "BucketName: bucket-beta") {
		t.Errorf("expected cached detail rendered as YAML, got:\n%s", out)
	}
}

// TestDetailFetchesOnCacheMiss: opening a row with no cached detail falls back to
// a GetResource command and shows the spinner.
func TestDetailFetchesOnCacheMiss(t *testing.T) {
	m := listWithPage(t, []string{"Arn"})
	// Nothing cached for bucket-gamma (the blocking getter never completes).

	m, cmd := enterOnRow(m, "bucket-gamma")

	if m.state != screenResourceDetail {
		t.Fatalf("state = %v, want screenResourceDetail", m.state)
	}
	if cmd == nil {
		t.Error("cache miss should issue a GetResource command")
	}
	if !m.spinnerActive {
		t.Error("cache miss should activate the spinner")
	}
}

// TestDetailReusesCachedEmpty: a cached empty-properties result is a legitimate
// hit (resource had no properties) and must not trigger a refetch.
func TestDetailReusesCachedEmpty(t *testing.T) {
	m := listWithPage(t, []string{"Arn"})
	m.fetch.Store(m.browseScopeKey(), m.aws.typeName, "bucket-beta", "")

	m, cmd := enterOnRow(m, "bucket-beta")

	if cmd != nil {
		t.Error("cached empty detail should not issue a GetResource command")
	}
	out := frame(m)
	if !strings.Contains(out, "(no properties returned)") {
		t.Errorf("expected empty-properties message, got:\n%s", out)
	}
}

// newListFillModel builds a resource-list model whose resourceLister is a fake
// (no AWS), sized to the standard test terminal, ready to receive pages. Used to
// exercise the proactive page-fill (maybeFillPages) chaining.
func newListFillModel(t *testing.T, frl resourceLister) model {
	t.Helper()
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	m := newModelWithProviders(st, config.Config{}, config.Creds{}, providers{
		resources: func(*awsSession) resourceLister { return frl },
	})
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m = withSession(m)
	m.state = screenResourceList
	m.gen = 1
	m.browse.List.Reset()
	m.propagateSize()
	return m
}

// pageWithToken builds a browse.PageMsg with a next-page token for the model's
// scope, so the page-fill logic sees that more pages exist.
func pageWithToken(m model, ids []string) browse.PageMsg {
	props := make([]string, len(ids))
	for i := range ids {
		props[i] = "{}"
	}
	tok := "next-page-token"
	return browse.PageMsg{
		Stamp:     m.currentStamp(),
		IDs:       ids,
		Props:     props,
		NextToken: &tok,
	}
}

// TestPageFill_ChainsWhenBufferShallow: a delivered page that leaves fewer than
// PrefetchAhead rows beyond the cursor (and has a next token) immediately kicks
// off the next page fetch — proactively filling ahead without the user scrolling.
func TestPageFill_ChainsWhenBufferShallow(t *testing.T) {
	m := newListFillModel(t, &fakeResourceLister{})
	m.browse.Session.FetchCfg.PrefetchAhead = 100
	m.browse.Session.FetchCfg.PageSize = 25

	cmd := m.handleResourcesPage(pageWithToken(m, []string{"a", "b", "c"}))

	if !m.browse.List.Loading {
		t.Error("expected loading=true (next page in flight) after a shallow page with a next token")
	}
	if cmd == nil {
		t.Error("expected a follow-up page-fetch command to chain the next page")
	}
}

// TestPageFillContinuesWithInFlightPriorityFetch: list page-fill is independent
// from foreground detail fetching. Detail workers still yield internally, but
// ListResources pages should keep filling the table.
func TestPageFillContinuesWithInFlightPriorityFetch(t *testing.T) {
	g := newFakeGetter()
	g.release = make(chan struct{}) // the priority fetch blocks, staying in flight
	m := newListFillModel(t, &fakeResourceLister{})
	m.browse.Session.FetchCfg.PrefetchAhead = 100
	m.browse.Session.FetchCfg.PageSize = 25
	m.fetch.Reset(m.gen, g, m.browseScopeKey(), m.aws.typeName)
	m.fetch.EnqueueDetailPriority("open-row") // prioActive > 0 from here

	cmd := m.handleResourcesPage(pageWithToken(m, []string{"a", "b"}))

	if !m.browse.List.Loading {
		t.Error("page-fill should continue while a foreground detail fetch is in flight")
	}
	if cmd == nil {
		t.Error("expected a follow-up page-fetch command while a priority fetch is in flight")
	}
}

// TestPageFill_StopsWhenBufferDeep: once the loaded set already extends
// PrefetchAhead rows beyond the cursor, no further page is fetched even though a
// next token exists — the buffer is deep enough.
func TestPageFill_StopsWhenBufferDeep(t *testing.T) {
	m := newListFillModel(t, &fakeResourceLister{})
	m.browse.Session.FetchCfg.PrefetchAhead = 1 // clamps up to PageSize (1) -> buffer of 3 is deep enough
	m.browse.Session.FetchCfg.PageSize = 1

	cmd := m.handleResourcesPage(pageWithToken(m, []string{"a", "b", "c"}))

	if m.browse.List.Loading {
		t.Error("expected loading=false: the buffer already exceeds prefetchAhead, so no chaining")
	}
	if cmd != nil {
		t.Error("expected no follow-up page-fetch command when the buffer is deep enough")
	}
}

// TestDetailFetchErrorSurfaced: when the GetResource the user is waiting on
// fails, the detail view shows the error instead of staying on "loading…".
func TestDetailFetchErrorSurfaced(t *testing.T) {
	m := listWithPage(t, []string{"Arn"})
	m, _ = enterOnRow(m, "bucket-gamma") // cache miss -> detail screen, "loading…"
	if m.state != screenResourceDetail {
		t.Fatalf("state = %v, want screenResourceDetail", m.state)
	}

	m = step(m, browse.DetailReadyMsg{Stamp: browseStamp{Gen: m.gen}, Identifier: "bucket-gamma", Err: errStub("access denied")})

	out := frame(m)
	if !strings.Contains(out, "could not load") || !strings.Contains(out, "access denied") {
		t.Errorf("expected the fetch error surfaced in the detail view, got:\n%s", out)
	}
	if strings.Contains(out, "loading…") {
		t.Error("detail view still shows loading… after a fetch error")
	}
}

// TestDetailLateErrorDoesNotClobberSuccess: the priority lane can run a second
// fetch for the open id (promotion over a background prefetch). If that duplicate
// lands as an error after the first result already rendered successfully, it must
// NOT replace the shown content.
func TestDetailLateErrorDoesNotClobberSuccess(t *testing.T) {
	m := listWithPage(t, []string{"Arn"})
	m, _ = enterOnRow(m, "bucket-gamma") // cache miss -> detail screen, loading

	m = step(m, browse.DetailReadyMsg{Stamp: browseStamp{Gen: m.gen}, Identifier: "bucket-gamma",
		JSON: `{"BucketName":"bucket-gamma","Arn":"arn:ok"}`})
	if out := frame(m); !strings.Contains(out, "arn:ok") {
		t.Fatalf("expected the successful detail shown, got:\n%s", out)
	}

	// A late duplicate result errors — the already-shown success must survive.
	m = step(m, browse.DetailReadyMsg{Stamp: browseStamp{Gen: m.gen}, Identifier: "bucket-gamma", Err: errStub("throttled")})
	out := frame(m)
	if strings.Contains(out, "could not load") || strings.Contains(out, "throttled") {
		t.Errorf("a late error clobbered the successfully-shown detail:\n%s", out)
	}
	if !strings.Contains(out, "arn:ok") {
		t.Errorf("success no longer shown after the late error:\n%s", out)
	}
}

// TestDetailSuccessReplacesEarlierError: if the first result errors (nothing
// successful shown yet), a later success still replaces the error message.
func TestDetailSuccessReplacesEarlierError(t *testing.T) {
	m := listWithPage(t, []string{"Arn"})
	m, _ = enterOnRow(m, "bucket-gamma")

	m = step(m, browse.DetailReadyMsg{Stamp: browseStamp{Gen: m.gen}, Identifier: "bucket-gamma", Err: errStub("temporary")})
	if out := frame(m); !strings.Contains(out, "could not load") {
		t.Fatalf("expected the error shown first, got:\n%s", out)
	}

	m = step(m, browse.DetailReadyMsg{Stamp: browseStamp{Gen: m.gen}, Identifier: "bucket-gamma",
		JSON: `{"Arn":"arn:ok"}`})
	out := frame(m)
	if !strings.Contains(out, "arn:ok") || strings.Contains(out, "could not load") {
		t.Errorf("a later success did not replace the earlier error:\n%s", out)
	}
}

// TestStalePageGenerationDropped_List: a page from a superseded generation (an
// in-flight page-fill that 'r' refresh left running) must be dropped, not
// appended onto the freshly-reset rows.
func TestStalePageGenerationDropped_List(t *testing.T) {
	m := newListFillModel(t, &fakeResourceLister{}) // gen = 1
	m.handleResourcesPage(pageWithToken(m, []string{"a", "b"}))
	if len(m.browse.List.IDs) != 2 {
		t.Fatalf("setup: want 2 ids loaded, got %d", len(m.browse.List.IDs))
	}

	// Simulate 'r' refresh: new generation + reset clears the rows.
	m.gen++ // gen = 2
	m.browse.List.Reset()

	// A page from the prior generation (same type/scope) arrives late.
	stale := browse.PageMsg{
		Stamp: browseStamp{Gen: 1, TypeName: m.aws.typeName, Scope: m.browseScope()},
		IDs:   []string{"x", "y"}, Props: []string{"{}", "{}"},
	}
	m.handleResourcesPage(stale)

	if len(m.browse.List.IDs) != 0 {
		t.Errorf("stale-generation page was appended (ids=%v); want dropped", m.browse.List.IDs)
	}
}

// TestPageErrClearsLoadingOnlyForCurrentGen: a page-load error clears the list's
// loading flag (and surfaces the error) ONLY for the current generation — not a
// stale one, and not for an unrelated loader's generic errMsg (which would
// otherwise invite a double page fetch).
func TestPageErrClearsLoadingOnlyForCurrentGen(t *testing.T) {
	m := newListFillModel(t, &fakeResourceLister{})
	m.gen = 5
	m.browse.List.Loading = true

	m = step(m, browse.PageErrMsg{Stamp: browseStamp{Gen: 4}, Err: errStub("stale page load")})
	if !m.browse.List.Loading {
		t.Error("a stale-generation page error cleared loading")
	}

	m = step(m, errMsg{err: errStub("accounts list failed")})
	if !m.browse.List.Loading {
		t.Error("an unrelated generic errMsg cleared the list loading flag (double-fetch risk)")
	}
	if m.overlay != overlayError || !strings.Contains(m.errorModal.reason, "accounts list failed") {
		t.Fatalf("generic errMsg overlay = %v reason = %q, want error modal", m.overlay, m.errorModal.reason)
	}

	m = step(m, browse.PageErrMsg{Stamp: browseStamp{Gen: 5}, Err: errStub("not listable")})
	if m.browse.List.Loading {
		t.Error("the current-generation page error did not clear loading")
	}
	if m.browse.List.Err != "" {
		t.Errorf("resourceList.err = %q, want page errors surfaced by modal only", m.browse.List.Err)
	}
	if m.overlay != overlayError {
		t.Fatalf("overlay = %v, want error modal", m.overlay)
	}
	if !strings.Contains(m.errorModal.reason, "not listable") {
		t.Errorf("error modal reason = %q, want page error", m.errorModal.reason)
	}
	if !containsErrorField(m.errorModal.fields, "operation", "ListResources") {
		t.Errorf("error modal fields = %#v, want ListResources operation", m.errorModal.fields)
	}
}

func containsErrorField(fields []errorModalField, label, value string) bool {
	for _, field := range fields {
		if field.Label == label && field.Value == value {
			return true
		}
	}
	return false
}

// TestListBodyHeightHonest: the resource-list body (table + reserved status
// line) never exceeds the terminal height, so the footer is never pushed
// off-frame — including small terminals where the status line must be dropped.
func TestListBodyHeightHonest(t *testing.T) {
	for _, h := range []int{5, 6, 8, 12, 30} {
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.browse.List.Reset()
		m = step(m, samplePageMsg(m))
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: h})

		content := frame(m)
		lines := strings.Count(content, "\n") + 1
		if lines > h {
			t.Errorf("termHeight=%d: frame is %d lines (overflows by %d):\n%s", h, lines, lines-h, content)
		}
	}
}

// gatedGetter blocks every GetDetail until gate is closed, then returns value
// for any id. This keeps the initial page-load prefetch from auto-populating the
// cache (so a seeded stale value survives) until the test opens the gate for a
// controlled refresh.
type gatedGetter struct {
	value string
	gate  chan struct{}
}

func (g *gatedGetter) GetDetail(ctx context.Context, _, _ string) (string, error) {
	select {
	case <-g.gate:
		return g.value, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// TestDetailRefreshSingleResource: pressing ctrl+r on the detail view invalidates
// the cache and refetches just that resource, re-rendering the detail view with
// the fresh data, bypassing the prefetched value.
func TestDetailRefreshSingleResource(t *testing.T) {
	m := newTestModel(t)
	m = withSession(m)
	m.state = screenResourceList
	m.browse.List.Cols = []string{"Arn"}
	m.gen = 1
	g := &gatedGetter{value: `{"BucketName":"bucket-beta","Arn":"arn:new"}`, gate: make(chan struct{})}
	m.fetch.Reset(1, g, m.browseScopeKey(), m.aws.typeName)
	m.browse.List.Reset()
	m.propagateSize()
	m = step(m, samplePageMsg(m)) // prefetch fires but blocks on the gate

	// Seed a stale cached detail and open the detail view from cache.
	m.fetch.Store(m.browseScopeKey(), m.aws.typeName, "bucket-beta",
		`{"BucketName":"bucket-beta","Arn":"arn:stale"}`)
	m, _ = enterOnRow(m, "bucket-beta")
	if out := frame(m); !strings.Contains(out, "arn:stale") {
		t.Fatalf("expected stale detail before refresh, got:\n%s", out)
	}

	// Press ctrl+r on the detail screen, then open the gate so the refetch (and any
	// still-blocked prefetch) can complete. The refresh invalidated the stale
	// cache entry; the fresh fetch — or the inflight prefetch it rides, which is
	// fresh within this generation — repopulates it.
	cmd := m.browse.Detail.Update(&m, tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("detail ctrl+r should return a (spinner) command")
	}
	close(g.gate)

	// Deliver the bucket-beta result (drain past any other prefetch results that
	// also unblock once the gate opens).
	for {
		got := drain(t, m.fetch, 1)[0]
		m = step(m, got)
		if got.Identifier == "bucket-beta" {
			break
		}
	}

	out := frame(m)
	if !strings.Contains(out, "arn:new") {
		t.Errorf("expected refreshed detail 'arn:new', got:\n%s", out)
	}
	if strings.Contains(out, "arn:stale") {
		t.Error("stale detail still shown after refresh")
	}
}
