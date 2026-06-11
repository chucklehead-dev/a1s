package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

type exportDetailGetter struct {
	values map[string]string
	gate   chan struct{} // when non-nil, GetDetail blocks until closed
	mu     sync.Mutex
	calls  []string
}

func (g *exportDetailGetter) GetDetail(ctx context.Context, _ string, id string) (string, error) {
	if g.gate != nil {
		select {
		case <-g.gate:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	g.mu.Lock()
	g.calls = append(g.calls, id)
	g.mu.Unlock()
	raw, ok := g.values[id]
	if !ok {
		return "", fmt.Errorf("missing detail for %s", id)
	}
	return raw, nil
}

func (g *exportDetailGetter) callsSnapshot() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.calls...)
}

type blockingExportDetailGetter struct {
	values  map[string]string
	entered chan string
	release chan struct{}
	mu      sync.Mutex
	calls   []string
}

func newBlockingExportDetailGetter(values map[string]string) *blockingExportDetailGetter {
	return &blockingExportDetailGetter{
		values:  values,
		entered: make(chan string, len(values)),
		release: make(chan struct{}),
	}
}

func (g *blockingExportDetailGetter) GetDetail(ctx context.Context, _ string, id string) (string, error) {
	g.mu.Lock()
	g.calls = append(g.calls, id)
	g.mu.Unlock()
	g.entered <- id
	select {
	case <-g.release:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	raw, ok := g.values[id]
	if !ok {
		return "", fmt.Errorf("missing detail for %s", id)
	}
	return raw, nil
}

func (g *blockingExportDetailGetter) callCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.calls)
}

func TestSaveExportHotkeyOpensOverlay(t *testing.T) {
	m := browsing(t)
	m = step(m, samplePageMsg(m))

	cmd, handled := m.handleGlobalKeys(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

	if !handled {
		t.Fatal("ctrl+s should be handled as save/export")
	}
	if cmd == nil {
		t.Fatal("save/export should return the path input focus command")
	}
	if m.overlay != overlaySaveExport {
		t.Fatalf("overlay = %v, want save/export", m.overlay)
	}
	if got := m.mutate.SaveExport.PathValue(); !strings.HasPrefix(got, "a1s-aws-ec2-instance-") || !strings.HasSuffix(got, ".jsonl") {
		t.Fatalf("default path = %q, want timestamped jsonl", got)
	}
	body := frame(m)
	for _, want := range []string{"Path", "Mode", "Identifier"} {
		if !strings.Contains(body, want) {
			t.Fatalf("save/export form should render as modal over resource table, missing %q:\n%s", want, body)
		}
	}
	resourceIdx := strings.Index(body, "<AWS::EC2::Instance>")
	exportIdx := strings.Index(body, "<save/export>")
	if resourceIdx < 0 || exportIdx < 0 || resourceIdx > exportIdx {
		t.Fatalf("save/export breadcrumbs should render resource type before overlay:\n%s", body)
	}
}

func TestPrefetchHotkeyFillsRemainingPages(t *testing.T) {
	m := browsing(t)
	next := "more"
	m = step(m, browse.PageMsg{
		Stamp:     m.currentStamp(),
		IDs:       []string{"bucket-a"},
		Props:     []string{`{"Arn":"arn:a"}`},
		NextToken: &next,
	})
	m.browse.List.Loading = false
	m.spinnerActive = false

	cmd, handled := m.handleGlobalKeys(tea.KeyPressMsg{Text: "P"})

	if !handled {
		t.Fatal("P should be handled as prefetch-all")
	}
	if cmd == nil {
		t.Fatal("prefetch should return the next page command")
	}
	if !m.browse.List.FillAll {
		t.Fatal("prefetch should arm fill-all mode")
	}
	if !m.browse.List.Loading || !m.spinnerActive {
		t.Fatalf("loading flags: list=%v spinner=%v, want both true", m.browse.List.Loading, m.spinnerActive)
	}
}

func TestPrefetchHotkeyCanBeRebound(t *testing.T) {
	next := "more"
	setup := func() model {
		m := browsing(t)
		m.browse.Session.Keys = appkeys.Default().WithOverrides(map[string][]string{"prefetch": {"x"}})
		m = step(m, browse.PageMsg{
			Stamp:     m.currentStamp(),
			IDs:       []string{"bucket-a"},
			Props:     []string{`{"Arn":"arn:a"}`},
			NextToken: &next,
		})
		m.browse.List.Loading = false
		return m
	}

	defaultKeyModel := setup()
	if cmd, handled := defaultKeyModel.handleGlobalKeys(tea.KeyPressMsg{Text: "P"}); handled || cmd != nil {
		t.Fatal("default P should not prefetch after rebinding")
	}
	m := setup()
	cmd, handled := m.handleGlobalKeys(tea.KeyPressMsg{Text: "x"})
	if !handled || cmd == nil {
		t.Fatal("rebound x should prefetch remaining pages")
	}
	if !m.browse.List.FillAll {
		t.Fatal("rebound prefetch should arm fill-all mode")
	}
}

func TestPrefetchHotkeyWarnsAtConfiguredThresholdThenContinues(t *testing.T) {
	next := "more"
	m := browsing(t)
	m.mutate.Session.BulkWarnings = config.BulkWarningConfig{InitialThreshold: 1}
	m = step(m, browse.PageMsg{
		Stamp:     m.currentStamp(),
		IDs:       []string{"bucket-a"},
		Props:     []string{`{"Arn":"arn:a"}`},
		NextToken: &next,
	})
	m.browse.List.Loading = false
	m.spinnerActive = false

	cmd, handled := m.handleGlobalKeys(tea.KeyPressMsg{Text: "P"})

	if !handled {
		t.Fatal("P should be handled as prefetch-all")
	}
	if cmd != nil {
		t.Fatal("prefetch warning should open synchronously")
	}
	if m.overlay != overlayPrefetchWarning {
		t.Fatalf("overlay = %v, want prefetch warning", m.overlay)
	}
	if m.browse.List.FillAll {
		t.Fatal("prefetch should not arm fill-all before warning is accepted")
	}

	cmd = m.mutate.UpdatePrefetchWarning(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("continuing prefetch should return the next page command")
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want closed", m.overlay)
	}
	if !m.browse.List.FillAll {
		t.Fatal("prefetch should arm fill-all after warning is accepted")
	}
}

func TestPrefetchHotkeyDoesNotWarnForSmallGroupedLists(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.activeGroupScopeID = config.GroupScopeID("both")
	m.browse.List.IDs = make([]string, 16)
	for i := range m.browse.List.IDs {
		m.browse.List.IDs[i] = fmt.Sprintf("row-%02d", i)
	}

	cmd, handled := m.handleGlobalKeys(tea.KeyPressMsg{Text: "P"})

	if !handled {
		t.Fatal("P should be handled as prefetch-all")
	}
	if cmd != nil {
		t.Fatal("small grouped prefetch should not open a warning or start a page command")
	}
	if m.overlay == overlayPrefetchWarning {
		t.Fatal("small grouped prefetch should not warn")
	}
}

func TestPrefetchBulkWarningCheckboxIsBatchScoped(t *testing.T) {
	m := browsing(t)
	m.mutate.Session.BulkWarnings = config.BulkWarningConfig{InitialThreshold: 1}
	m = step(m, pageMsg(m,
		[]string{"bucket-a"},
		[]string{`{"Arn":"arn:a"}`},
	))
	_, _ = m.handleGlobalKeys(tea.KeyPressMsg{Text: "P"})

	_ = m.mutate.UpdatePrefetchWarning(&m, tea.KeyPressMsg{Code: tea.KeySpace})

	if !m.mutate.PrefetchWarn.Dismissed() {
		t.Fatal("space should check the batch-scoped dismissal checkbox")
	}
	if m.mutate.Session.BulkWarnings.DismissedDefault {
		t.Fatal("checkbox should not persist as a new YAML default")
	}
	if got := m.mutate.PrefetchWarn.View(&m); !strings.Contains(got, "[x] dismiss further warnings for this batch") {
		t.Fatalf("warning view missing checked checkbox:\n%s", got)
	}
}

func TestPrefetchBulkWarningDefaultSkipsPrompt(t *testing.T) {
	next := "more"
	m := browsing(t)
	m.mutate.Session.BulkWarnings = config.BulkWarningConfig{DismissedDefault: true, InitialThreshold: 1}
	m = step(m, browse.PageMsg{
		Stamp:     m.currentStamp(),
		IDs:       []string{"bucket-a"},
		Props:     []string{`{"Arn":"arn:a"}`},
		NextToken: &next,
	})
	m.browse.List.Loading = false

	cmd, handled := m.handleGlobalKeys(tea.KeyPressMsg{Text: "P"})

	if !handled || cmd == nil {
		t.Fatal("dismissedDefault prefetch should skip warning and return next page command")
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want none", m.overlay)
	}
	if !m.browse.List.FillAll {
		t.Fatal("prefetch should arm fill-all when warning default is dismissed")
	}
}

func TestSaveExportWritesShownColumnsJSONL(t *testing.T) {
	m := browsing(t)
	m.browse.List.Cols = []string{"Arn", "BucketName"}
	m = step(m, pageMsg(m,
		[]string{"bucket-a", "bucket-b"},
		[]string{`{"Arn":"arn:a","BucketName":"alpha"}`, `{"Arn":"arn:b","BucketName":"beta"}`},
	))
	path := filepath.Join(t.TempDir(), "export.jsonl")

	count, err := m.mutate.ExportShownColumnsJSONL(&m, path)

	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("count = %d, want 2", count)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.Contains(got, `"Identifier":"bucket-a"`) || !strings.Contains(got, `"Arn":"arn:a"`) || !strings.Contains(got, `"BucketName":"alpha"`) {
		t.Fatalf("export missing first row shown columns:\n%s", got)
	}
	if !strings.Contains(got, `"Identifier":"bucket-b"`) || !strings.Contains(got, `"Arn":"arn:b"`) || !strings.Contains(got, `"BucketName":"beta"`) {
		t.Fatalf("export missing second row shown columns:\n%s", got)
	}
}

func TestSaveExportWritesGroupedMetadataShownColumnsJSONL(t *testing.T) {
	m := groupedExportModel(t)
	m.browse.List.Cols = browse.WithMetadataColumns([]string{"BucketName"})
	path := filepath.Join(t.TempDir(), "export.jsonl")

	count, err := m.mutate.ExportShownColumnsJSONL(&m, path)

	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{
		`"Identifier":"bucket-a"`,
		`"AccountID":"222222222222"`,
		`"Region":"us-west-2"`,
		`"BucketName":"alpha"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("grouped shown export missing %s:\n%s", want, got)
		}
	}
	for _, old := range []string{`"Context":`, `"Identity":`} {
		if strings.Contains(got, old) {
			t.Fatalf("grouped shown export kept old origin column %s:\n%s", old, got)
		}
	}
}

func TestSaveExportWritesAllPropertiesJSONLFromCache(t *testing.T) {
	m := browsing(t)
	m = step(m, pageMsg(m,
		[]string{"bucket-a"},
		[]string{`{"Arn":"list-arn"}`},
	))
	m.fetch.Store(m.browseScopeKey(), m.aws.typeName, "bucket-a", `{"Arn":"detail-arn","State":"ready","Nested":{"A":1}}`)
	path := filepath.Join(t.TempDir(), "export.jsonl")

	cmd := m.mutate.StartAllPropertiesExportJob(&m, path)

	if m.mutate.ExportJobActive() || cmd != nil {
		t.Fatalf("fully-cached export should flush and finish synchronously (active=%v cmd=%v)", m.mutate.ExportJobActive(), cmd)
	}
	if !strings.Contains(m.status, "exported 1 row") {
		t.Fatalf("status = %q, want an exported-1-row notice", m.status)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{`"Identifier":"bucket-a"`, `"Arn":"detail-arn"`, `"State":"ready"`, `"Nested":{"A":1}`} {
		if !strings.Contains(got, want) {
			t.Fatalf("all-properties export missing %s:\n%s", want, got)
		}
	}
}

func TestSaveExportAllPropertiesKeepsPolicyDocumentsRaw(t *testing.T) {
	// Regression for the render-time policy expansion: the detail VIEW expands
	// URL-encoded policy documents, but export reads the raw fetch cache —
	// saved JSON must carry the original encoded string byte-for-byte.
	m := browsing(t)
	m = step(m, pageMsg(m, []string{"app-role"}, []string{`{"RoleName":"app-role"}`}))
	m.fetch.Store(m.browseScopeKey(), m.aws.typeName, "app-role", sampleEncodedPolicyRoleProps)
	path := filepath.Join(t.TempDir(), "export.jsonl")

	if cmd := m.mutate.StartAllPropertiesExportJob(&m, path); m.mutate.ExportJobActive() || cmd != nil {
		t.Fatalf("fully-cached export should finish synchronously (active=%v cmd=%v)", m.mutate.ExportJobActive(), cmd)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var row map[string]any
	if err := json.Unmarshal(data, &row); err != nil {
		t.Fatalf("export line is not JSON: %v\n%s", err, data)
	}
	var src map[string]any
	if err := json.Unmarshal([]byte(sampleEncodedPolicyRoleProps), &src); err != nil {
		t.Fatal(err)
	}
	want := src["AssumeRolePolicyDocument"].(string)
	if got, _ := row["AssumeRolePolicyDocument"].(string); got != want {
		t.Fatalf("exported policy document was transformed:\n  want %q\n  got  %q", want, got)
	}
	if strings.Contains(string(data), "sts:AssumeRole") {
		t.Fatalf("exported JSONL carries decoded policy text:\n%s", data)
	}
}

func TestSaveExportAllPropertiesIncludesGroupedMetadata(t *testing.T) {
	m := groupedExportModel(t)
	west := resourceContextBrowseScope(config.RegionScopeID("west"))
	m.fetch.Store(west.CacheKey(), m.aws.typeName, "bucket-a", `{"Arn":"detail-arn","State":"ready"}`)
	path := filepath.Join(t.TempDir(), "export.jsonl")

	cmd := m.mutate.StartAllPropertiesExportJob(&m, path)

	if m.mutate.ExportJobActive() || cmd != nil {
		t.Fatalf("fully-cached export should flush and finish synchronously (active=%v cmd=%v)", m.mutate.ExportJobActive(), cmd)
	}
	if !strings.Contains(m.status, "exported 1 row") {
		t.Fatalf("status = %q, want an exported-1-row notice", m.status)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{
		`"Identifier":"bucket-a"`,
		`"AccountID":"222222222222"`,
		`"Region":"us-west-2"`,
		`"Arn":"detail-arn"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("grouped all-properties export missing %s:\n%s", want, got)
		}
	}
	for _, old := range []string{`"Context":`, `"Identity":`} {
		if strings.Contains(got, old) {
			t.Fatalf("grouped all-properties export kept old origin column %s:\n%s", old, got)
		}
	}
}

func TestSaveExportAllPropertiesFetchesMissingDetails(t *testing.T) {
	// The gate keeps the page-load's background prefetch from caching the
	// detail before the export starts, so the job must go async and resolve the
	// missing row through the priority lane.
	getter := &exportDetailGetter{
		values: map[string]string{"bucket-a": `{"Arn":"detail-arn","State":"ready"}`},
		gate:   make(chan struct{}),
	}
	m := browsing(t)
	m.providers.detail = func(*awsSession) fetch.DetailGetter { return getter }
	m = step(m, pageMsg(m,
		[]string{"bucket-a"},
		[]string{`{"Arn":"list-arn"}`},
	))
	path := filepath.Join(t.TempDir(), "export.jsonl")

	cmd := m.mutate.StartAllPropertiesExportJob(&m, path)

	if cmd == nil || !m.mutate.ExportJobActive() {
		t.Fatalf("missing details should start an async job (active=%v cmd=%v)", m.mutate.ExportJobActive(), cmd)
	}
	close(getter.gate)
	for i := 0; i < 4 && m.mutate.ExportJobActive(); i++ {
		for _, msg := range drain(t, m.fetch, 1) {
			m = step(m, msg)
		}
	}
	if m.mutate.ExportJobActive() {
		t.Fatal("job should finish once the missing detail lands")
	}
	if !strings.Contains(m.status, "exported 1 row") {
		t.Fatalf("status = %q, want an exported-1-row notice", m.status)
	}
	if got := getter.callsSnapshot(); len(got) == 0 || got[0] != "bucket-a" {
		t.Fatalf("detail calls = %v, want at least one bucket-a fetch", got)
	}
	if cached, ok := m.fetch.Cached(m.browseScopeKey(), m.aws.typeName, "bucket-a"); !ok || !strings.Contains(cached, `"State":"ready"`) {
		t.Fatalf("fetched detail was not cached: raw=%q ok=%v", cached, ok)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); !strings.Contains(got, `"Arn":"detail-arn"`) || !strings.Contains(got, `"Identifier":"bucket-a"`) {
		t.Fatalf("all-properties export missing fetched detail:\n%s", got)
	}
}

func TestSaveExportSubmitAllPropertiesClosesOverlay(t *testing.T) {
	m := browsing(t)
	m = step(m, pageMsg(m,
		[]string{"bucket-a"},
		[]string{`{"Arn":"list-arn"}`},
	))
	m.fetch.Store(m.browseScopeKey(), m.aws.typeName, "bucket-a", `{"Arn":"detail-arn","State":"ready"}`)
	path := filepath.Join(t.TempDir(), "export.jsonl")
	m.overlay = overlaySaveExport
	_ = m.mutate.SaveExport.Open(path)
	m.mutate.SaveExport.Mode = mutate.SaveExportAllProperties

	cmd := m.mutate.UpdateSaveExport(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("all-properties export should complete synchronously")
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want closed", m.overlay)
	}
	if !strings.Contains(m.status, "exported 1 row") {
		t.Fatalf("status = %q, want export success", m.status)
	}
}

func TestSaveExportSubmitAllPropertiesShowsProgressWhenFetchingDetails(t *testing.T) {
	// The gate keeps the page-load's background prefetch from caching the
	// details before the export starts, so the submit must go async. Without
	// it, fast/contended runners race the prefetch goroutines to a synchronous
	// completion and the "should start async" assertion flakes.
	getter := &exportDetailGetter{
		values: map[string]string{
			"bucket-a": `{"Arn":"detail-arn-a","State":"ready"}`,
			"bucket-b": `{"Arn":"detail-arn-b","State":"ready"}`,
		},
		gate: make(chan struct{}),
	}
	m := browsing(t)
	m.providers.detail = func(*awsSession) fetch.DetailGetter { return getter }
	m = step(m, pageMsg(m,
		[]string{"bucket-a", "bucket-b"},
		[]string{`{"Arn":"list-arn-a"}`, `{"Arn":"list-arn-b"}`},
	))
	m.fetch = fetch.New(m.browse.Session.FetchCfg)
	m.browse.Session.Fetch = m.fetch // keep the Session mirror on the same pointer
	m.fetch.Reset(m.gen, getter, m.browseScopeKey(), m.aws.typeName)
	path := filepath.Join(t.TempDir(), "export.jsonl")
	m.overlay = overlaySaveExport
	_ = m.mutate.SaveExport.Open(path)
	m.mutate.SaveExport.Mode = mutate.SaveExportAllProperties

	cmd := m.mutate.UpdateSaveExport(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("missing details should start an async export command")
	}
	if m.overlay != overlaySaveExport || !m.mutate.ExportJobActive() {
		t.Fatalf("overlay=%v active=%v, want save/export progress", m.overlay, m.mutate.ExportJobActive())
	}
	if !m.spinnerActive {
		t.Fatal("progress export should activate the spinner")
	}
	view := m.mutate.SaveExport.View(&m)
	for _, want := range []string{"Exporting All Properties", "0 of 2 rows exported", "0 of 2 details fetched"} {
		if !strings.Contains(view, want) {
			t.Fatalf("progress view missing %q:\n%s", want, view)
		}
	}
	body := frame(m)
	for _, want := range []string{"Exporting All Properties", "Identifier", "bucket-a"} {
		if !strings.Contains(body, want) {
			t.Fatalf("progress should render as modal over resource table, missing %q:\n%s", want, body)
		}
	}

	// Release the gate now that the async path is proven; the export's
	// priority-lane fetch resolves the missing details and the job completes.
	close(getter.gate)
	m = newCommandHarness(t).drive(m, cmd)

	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want closed", m.overlay)
	}
	if !strings.Contains(m.status, "exported 2 rows") {
		t.Fatalf("status = %q, want export success", m.status)
	}
	calls := getter.callsSnapshot()
	if got := mapFromStrings(calls); len(got) != 2 || !got["bucket-a"] || !got["bucket-b"] {
		t.Fatalf("detail calls = %v, want bucket-a and bucket-b", calls)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{`"Identifier":"bucket-a"`, `"Identifier":"bucket-b"`, `"detail-arn-a"`, `"detail-arn-b"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("export missing %s:\n%s", want, got)
		}
	}
}

func TestSaveExportAllPropertiesFetchesDetailsInParallel(t *testing.T) {
	getter := newBlockingExportDetailGetter(map[string]string{
		"bucket-a": `{"Arn":"detail-arn-a"}`,
		"bucket-b": `{"Arn":"detail-arn-b"}`,
	})
	m := browsing(t)
	m = step(m, pageMsg(m,
		[]string{"bucket-a", "bucket-b"},
		[]string{`{"Arn":"list-arn-a"}`, `{"Arn":"list-arn-b"}`},
	))
	m.browse.Session.FetchCfg.DetailFetchers = 2
	m.browse.Session.FetchCfg.Burst = 2
	m.browse.Session.FetchCfg.RatePerSecond = 1000000
	m.fetch = fetch.New(m.browse.Session.FetchCfg)
	m.browse.Session.Fetch = m.fetch // keep the Session mirror on the same pointer
	m.fetch.Reset(m.gen, getter, m.browseScopeKey(), m.aws.typeName)
	path := filepath.Join(t.TempDir(), "export.jsonl")
	m.overlay = overlaySaveExport
	_ = m.mutate.SaveExport.Open(path)
	m.mutate.SaveExport.Mode = mutate.SaveExportAllProperties

	cmd := m.mutate.UpdateSaveExport(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("missing details should start an async export command")
	}
	waitForExportCalls(t, getter, 2)
	close(getter.release)
	h := newCommandHarness(t)
	h.timeout = 250 * time.Millisecond
	m = h.drive(m, cmd)

	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want closed", m.overlay)
	}
	if !strings.Contains(m.status, "exported 2 rows") {
		t.Fatalf("status = %q, want export success", m.status)
	}
}

func TestSaveExportWarnsAtConfiguredThresholdThenContinues(t *testing.T) {
	m := browsing(t)
	m.mutate.Session.BulkWarnings = config.BulkWarningConfig{InitialThreshold: 1}
	m = step(m, pageMsg(m,
		[]string{"bucket-a"},
		[]string{`{"Arn":"list-arn"}`},
	))
	path := filepath.Join(t.TempDir(), "export.jsonl")
	m.overlay = overlaySaveExport
	_ = m.mutate.SaveExport.Open(path)

	cmd := m.mutate.UpdateSaveExport(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("bulk warning should open synchronously")
	}
	if !m.mutate.SaveExport.Warning {
		t.Fatal("save/export should pause on bulk warning")
	}
	if m.overlay != overlaySaveExport {
		t.Fatalf("overlay = %v, want save/export", m.overlay)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("export file exists before warning is accepted: err=%v", err)
	}

	cmd = m.mutate.UpdateSaveExport(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("export should complete synchronously after warning")
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want closed", m.overlay)
	}
	if !strings.Contains(m.status, "exported 1 row") {
		t.Fatalf("status = %q, want export success", m.status)
	}
}

func TestSaveExportBulkWarningCheckboxIsBatchScoped(t *testing.T) {
	m := browsing(t)
	m.mutate.Session.BulkWarnings = config.BulkWarningConfig{InitialThreshold: 1}
	m = step(m, pageMsg(m,
		[]string{"bucket-a"},
		[]string{`{"Arn":"list-arn"}`},
	))
	m.overlay = overlaySaveExport
	_ = m.mutate.SaveExport.Open(filepath.Join(t.TempDir(), "export.jsonl"))
	_ = m.mutate.UpdateSaveExport(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	_ = m.mutate.UpdateSaveExport(&m, tea.KeyPressMsg{Code: tea.KeySpace})

	if !m.mutate.SaveExport.WarningDismissed {
		t.Fatal("space should check the batch-scoped dismissal checkbox")
	}
	if m.mutate.Session.BulkWarnings.DismissedDefault {
		t.Fatal("checkbox should not persist as a new YAML default")
	}
	if got := m.mutate.SaveExport.View(&m); !strings.Contains(got, "[x] dismiss further warnings for this batch") {
		t.Fatalf("warning view missing checked checkbox:\n%s", got)
	}
}

func TestSaveExportBulkWarningDefaultSkipsPrompt(t *testing.T) {
	m := browsing(t)
	m.mutate.Session.BulkWarnings = config.BulkWarningConfig{DismissedDefault: true, InitialThreshold: 1}
	m = step(m, pageMsg(m,
		[]string{"bucket-a"},
		[]string{`{"Arn":"list-arn"}`},
	))
	path := filepath.Join(t.TempDir(), "export.jsonl")
	m.overlay = overlaySaveExport
	_ = m.mutate.SaveExport.Open(path)

	_ = m.mutate.UpdateSaveExport(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.mutate.SaveExport.Warning {
		t.Fatal("dismissedDefault should skip the export warning prompt")
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want closed", m.overlay)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("export file missing after skipped warning: %v", err)
	}
}

func TestSaveExportRefusesOverwrite(t *testing.T) {
	m := browsing(t)
	m = step(m, samplePageMsg(m))
	path := filepath.Join(t.TempDir(), "export.jsonl")
	if err := os.WriteFile(path, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := m.mutate.ExportShownColumnsJSONL(&m, path); err == nil {
		t.Fatal("export should refuse to overwrite existing files")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "keep\n" {
		t.Fatalf("existing file was overwritten:\n%s", data)
	}
}

func waitForExportCalls(t *testing.T, getter *blockingExportDetailGetter, want int) {
	t.Helper()
	deadline := time.After(250 * time.Millisecond)
	for getter.callCount() < want {
		select {
		case <-getter.entered:
		case <-deadline:
			t.Fatalf("detail calls = %d, want %d before release", getter.callCount(), want)
		}
	}
}

func mapFromStrings(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		out[value] = true
	}
	return out
}

func groupedExportModel(t *testing.T) model {
	t.Helper()
	m := withSession(newTestModel(t))
	westMember := &contexts.RegionRuntime{
		Context: config.RegionScope{ID: "west", Alias: "west-prod", Region: "us-west-2"},
		Identity: contexts.CredentialIdentity{
			AccountID:   "222222222222",
			AccountName: "West",
			RoleName:    "ReadOnly",
		},
	}
	m.state = screenResourceList
	m.activeTarget = config.ScopeRef{Kind: config.ScopeKindGroup, ID: "both"}
	m.browseRegionScopeID = ""
	m.activeRegionScope = nil
	m.activeGroupScopeID = "both"
	m.activeGroupMembers = []*contexts.RegionRuntime{westMember}
	m.aws = awsSessionForGroupScope(config.GroupScope{ID: "both", Alias: "both-prod"}, m.activeGroupMembers, m.aws.typeName)
	m.browse.List.ShowGroupOrigins = true
	m.browse.List.IDs = []string{"bucket-a"}
	m.browse.List.Scopes = []browseScope{resourceContextBrowseScope("west")}
	m.browse.List.ListProps = []string{`{"BucketName":"alpha"}`}
	return m
}
