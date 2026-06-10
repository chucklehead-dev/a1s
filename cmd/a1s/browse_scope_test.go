package main

import (
	"context"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

type recordingDetailGetter struct {
	mu     sync.Mutex
	values map[string]string
	calls  []string
}

func (g *recordingDetailGetter) GetDetail(_ context.Context, _ string, id string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, id)
	return g.values[id], nil
}

func (g *recordingDetailGetter) callCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.calls)
}

func TestDetailRateKeyUsesCredentialAndRegion(t *testing.T) {
	m := withSession(newTestModel(t))

	got := m.detailRateKeyForScope(resourceContextBrowseScope("east"))
	want := fetch.RateKey{Credential: "sdk", Region: "us-east-1", Scope: "resourceContext:east"}
	if got != want {
		t.Fatalf("single-scope rate key = %#v, want %#v", got, want)
	}

	m.activeGroupScopeID = "both"
	m.activeGroupMembers = []*resourceContextRuntime{{
		context: config.RegionScope{ID: "west", Alias: "west", CredentialID: "role-west", Region: "us-west-2"},
	}}
	got = m.detailRateKeyForScope(resourceContextBrowseScope("west"))
	want = fetch.RateKey{Credential: "role-west", Region: "us-west-2", Scope: "resourceContext:west"}
	if got != want {
		t.Fatalf("group member rate key = %#v, want %#v", got, want)
	}
}

func TestResourceListPatchesDuplicateIdentifiersByOrigin(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.resourceList.cols = []string{"Arn"}

	east := resourceContextBrowseScope(config.RegionScopeID("east"))
	west := resourceContextBrowseScope(config.RegionScopeID("west"))
	m.resourceList.ids = []string{"shared-id", "shared-id"}
	m.resourceList.scopes = []browseScope{east, west}
	m.resourceList.listProps = []string{`{"Name":"east"}`, `{"Name":"west"}`}
	m.resourceList.refIndex = map[resourceRef]int{
		{Scope: east, Identifier: "shared-id"}: 0,
		{Scope: west, Identifier: "shared-id"}: 1,
	}
	m.resourceList.rows = m.resourceList.buildRows(&m)
	m.resourceList.setTable(&m, m.resourceList.columns(), m.resourceList.rows)

	m.fetch.Store(west.CacheKey(), m.aws.typeName, "shared-id", `{"Arn":"arn:west"}`)
	if !m.resourceList.patchDetailRef(&m, resourceRef{Scope: west, Identifier: "shared-id"}) {
		t.Fatal("expected west row to patch")
	}
	if got := m.resourceList.rows[0][1]; got != "" {
		t.Fatalf("east row Arn = %q, want unchanged empty cell", got)
	}
	if got := m.resourceList.rows[1][1]; got != "arn:west" {
		t.Fatalf("west row Arn = %q, want arn:west", got)
	}

	m.fetch.Store(east.CacheKey(), m.aws.typeName, "shared-id", `{"Arn":"arn:east"}`)
	if !m.resourceList.patchDetailRef(&m, resourceRef{Scope: east, Identifier: "shared-id"}) {
		t.Fatal("expected east row to patch")
	}
	if got := m.resourceList.rows[0][1]; got != "arn:east" {
		t.Fatalf("east row Arn = %q, want arn:east", got)
	}
	if got := m.resourceList.rows[1][1]; got != "arn:west" {
		t.Fatalf("west row Arn = %q, want still arn:west", got)
	}
}

func TestGroupedPrefetchAllQueuesScopedDetails(t *testing.T) {
	getter := &recordingDetailGetter{values: map[string]string{
		"shared-id": `{"Arn":"arn:shared"}`,
	}}
	m := withSession(newTestModel(t))
	m.providers.detail = func(*awsSession) fetch.DetailGetter { return getter }
	m.state = screenResourceList
	m.gen = 1
	m.activeGroupScopeID = config.GroupScopeID("both")
	m.fetch.Reset(m.gen, nil, m.browseScopeKey(), m.aws.typeName)
	m.resourceList.cols = []string{"Arn"}
	east := resourceContextBrowseScope(config.RegionScopeID("east"))
	west := resourceContextBrowseScope(config.RegionScopeID("west"))
	m.resourceList.ids = []string{"shared-id", "shared-id"}
	m.resourceList.scopes = []browseScope{east, west}
	m.resourceList.listProps = []string{`{"Name":"east"}`, `{"Name":"west"}`}
	m.resourceList.refIndex = map[resourceRef]int{
		{Scope: east, Identifier: "shared-id"}: 0,
		{Scope: west, Identifier: "shared-id"}: 1,
	}
	m.resourceList.rows = m.resourceList.buildRows(&m)
	m.resourceList.setTable(&m, m.resourceList.columns(), m.resourceList.rows)

	cmd := m.startPrefetchAll()
	if cmd != nil {
		t.Fatal("group prefetch-all should queue loaded details without a list-page command")
	}
	msgs := drain(t, m.fetch, 2)

	got := map[string]bool{}
	for _, msg := range msgs {
		got[msg.Scope.CacheKey()+"/"+msg.Identifier] = true
	}
	for _, want := range []string{
		east.CacheKey() + "/shared-id",
		west.CacheKey() + "/shared-id",
	} {
		if !got[want] {
			t.Fatalf("missing scoped detail result %q in %+v", want, msgs)
		}
	}
	if got := getter.callCount(); got != 2 {
		t.Fatalf("detail calls = %d, want 2", got)
	}
}

func TestResourcePageStaleGuardUsesRegionScopeID(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.gen = 1
	m.browseRegionScopeID = config.RegionScopeID("east")
	m.resourceList.reset()

	west := resourceContextBrowseScope(config.RegionScopeID("west"))
	m = step(m, resourcesPageMsg{
		Stamp:    browseStamp{Gen: m.gen, TypeName: m.aws.typeName, Scope: west},
		RowScope: west,
		IDs:      []string{"wrong-context"},
		Props:    []string{`{"Arn":"arn:west"}`},
	})
	if len(m.resourceList.ids) != 0 {
		t.Fatalf("stale west page appended ids %v", m.resourceList.ids)
	}

	east := m.browseScope()
	m = step(m, resourcesPageMsg{
		Stamp:    browseStamp{Gen: m.gen, TypeName: m.aws.typeName, Scope: east},
		RowScope: east,
		IDs:      []string{"right-context"},
		Props:    []string{`{"Arn":"arn:east"}`},
	})
	if len(m.resourceList.ids) != 1 || m.resourceList.ids[0] != "right-context" {
		t.Fatalf("east page ids = %v, want [right-context]", m.resourceList.ids)
	}
}

func TestGroupedResourcePagesAppendWithRowOriginsAndAggregateErrors(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.gen = 1
	m.activeGroupScopeID = config.GroupScopeID("both")
	m.activeGroupMembers = []*resourceContextRuntime{
		{
			context: config.RegionScope{ID: "west", Alias: "west-prod", Region: "us-west-2"},
			identity: credentialIdentity{
				AccountID:   "222222222222",
				AccountName: "West",
				RoleName:    "ReadOnly",
			},
		},
		{
			context: config.RegionScope{ID: "east", Alias: "east-prod", Region: "us-east-1"},
			identity: credentialIdentity{
				AccountID:   "111111111111",
				AccountName: "East",
				RoleName:    "Admin",
			},
		},
	}
	m.groupBrowse.pageLoads = 2
	m.resourceList.cols = browse.WithMetadataColumns([]string{"Name"})
	m.resourceList.showGroupOrigins = true
	group := m.browseScope()
	east := resourceContextBrowseScope(config.RegionScopeID("east"))
	west := resourceContextBrowseScope(config.RegionScopeID("west"))
	m.resourceList.reset()

	m = step(m, resourcesPageMsg{
		Stamp:    browseStamp{Gen: m.gen, TypeName: m.aws.typeName, Scope: group},
		RowScope: west,
		IDs:      []string{"shared-id"},
		Props:    []string{`{"Name":"west"}`},
	})
	if len(m.resourceList.ids) != 1 || m.resourceList.ids[0] != "shared-id" {
		t.Fatalf("ids after west page = %v, want [shared-id]", m.resourceList.ids)
	}
	if got := m.resourceList.scopes[0]; got.RegionID != "west" {
		t.Fatalf("row scope = %#v, want west RegionScope", got)
	}
	row := m.resourceList.rows[0]
	if got := row[0]; got != "shared-id" {
		t.Fatalf("row identifier = %q, want shared-id", got)
	}
	if got := row[1]; got != "222222222222" {
		t.Fatalf("row AccountID = %q, want 222222222222", got)
	}
	if got := row[2]; got != "us-west-2" {
		t.Fatalf("row region = %q, want us-west-2", got)
	}
	if got := row[3]; got != "west" {
		t.Fatalf("row Name cell = %q, want west", got)
	}
	if _, ok := m.resourceList.refIndex[resourceRef{Scope: west, Identifier: "shared-id"}]; !ok {
		t.Fatal("west row was not indexed by origin+identifier")
	}
	if m.groupBrowse.pageLoads != 1 || !m.spinnerActive {
		t.Fatalf("after first group page: loads=%d spinner=%v, want loads=1 spinner=true", m.groupBrowse.pageLoads, m.spinnerActive)
	}

	m = step(m, resourcesPageErrMsg{
		Stamp:    browseStamp{Gen: m.gen, TypeName: m.aws.typeName, Scope: group},
		RowScope: east,
		Err:      errStub("denied"),
	})
	if len(m.resourceList.ids) != 1 {
		t.Fatalf("group error removed successful rows: %v", m.resourceList.ids)
	}
	if m.groupBrowse.pageLoads != 0 || m.spinnerActive {
		t.Fatalf("after group error: loads=%d spinner=%v, want loads=0 spinner=false", m.groupBrowse.pageLoads, m.spinnerActive)
	}
	if len(m.groupBrowse.listingErrors) != 1 || m.groupBrowse.listingErrors[0].RegionScopeID != "east" {
		t.Fatalf("groupListingErrors = %#v, want one east error", m.groupBrowse.listingErrors)
	}
	if got := m.groupBrowse.listingErrors[0].Alias; got != "east-prod" {
		t.Fatalf("group listing error alias = %q, want east-prod", got)
	}
	if got := m.groupBrowse.listingErrors[0].Region; got != "us-east-1" {
		t.Fatalf("group listing error region = %q, want us-east-1", got)
	}
	if m.groupBrowse.listingErrors[0].OccurredAt.IsZero() {
		t.Fatal("group listing error did not record an occurrence timestamp")
	}
	if got := m.resourceList.statusLine(&m); !strings.Contains(got, "1 errors") {
		t.Fatalf("statusLine = %q, want error count", got)
	}
}

func TestGroupedResourcePageWithNextTokenContinuesSameMember(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.gen = 1
	m.activeGroupScopeID = config.GroupScopeID("both")
	m.activeGroupMembers = []*resourceContextRuntime{{
		context: config.RegionScope{ID: "west", Alias: "west-prod", Region: "us-west-2"},
		creds:   staticProvider("west-key"),
	}}
	m.groupBrowse.pageLoads = 1
	m.resourceList.cols = []string{"Name"}
	m.resourceList.showGroupOrigins = true
	group := m.browseScope()
	west := resourceContextBrowseScope(config.RegionScopeID("west"))
	m.resourceList.reset()

	next := "page-2"
	m = step(m, resourcesPageMsg{
		Stamp:     browseStamp{Gen: m.gen, TypeName: m.aws.typeName, Scope: group},
		RowScope:  west,
		IDs:       []string{"west-1"},
		Props:     []string{`{"Name":"first"}`},
		NextToken: &next,
	})
	if got := m.groupBrowse.pageLoads; got != 1 {
		t.Fatalf("groupPageLoads after queued next page = %d, want 1", got)
	}
	if !m.spinnerActive || !m.resourceList.loading {
		t.Fatalf("loading flags after queued next page: spinner=%v list=%v, want both true", m.spinnerActive, m.resourceList.loading)
	}

	m = step(m, resourcesPageMsg{
		Stamp:    browseStamp{Gen: m.gen, TypeName: m.aws.typeName, Scope: group},
		RowScope: west,
		IDs:      []string{"west-2"},
		Props:    []string{`{"Name":"second"}`},
	})
	if got := m.resourceList.ids; !reflect.DeepEqual(got, []string{"west-1", "west-2"}) {
		t.Fatalf("group ids = %v, want both pages", got)
	}
	if got := m.groupBrowse.pageLoads; got != 0 {
		t.Fatalf("groupPageLoads after final page = %d, want 0", got)
	}
	if m.spinnerActive || m.resourceList.loading {
		t.Fatalf("loading flags after final page: spinner=%v list=%v, want both false", m.spinnerActive, m.resourceList.loading)
	}
}

func TestGroupedErrorHotkeyOpensTable(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.activeGroupScopeID = config.GroupScopeID("both")
	m.contextIndex.GroupScopes = map[config.GroupScopeID]config.GroupScope{
		"both": {ID: "both", Alias: "both-prod"},
	}
	m.groupBrowse.listingErrors = []listingError{{
		GroupScopeID:  "both",
		RegionScopeID: "east",
		ResourceType:  m.aws.typeName,
		Alias:         "east-prod",
		Region:        "us-east-1",
		OccurredAt:    time.Date(2026, 6, 4, 12, 34, 56, 0, time.UTC),
		Err:           errStub("denied"),
	}}

	m = drive(m, hotkey('E'))

	if m.overlay != overlayGroupedErrors {
		t.Fatalf("overlay = %v, want overlayGroupedErrors", m.overlay)
	}
	if len(m.groupedErrs.rows) != 1 {
		t.Fatalf("groupedErrs rows = %d, want 1", len(m.groupedErrs.rows))
	}
	row := m.groupedErrs.rows[0]
	if got := row[0]; got != "both-prod" {
		t.Fatalf("error row group = %q, want both-prod", got)
	}
	if got := row[1]; got != "east-prod" {
		t.Fatalf("error row context = %q, want east-prod", got)
	}
	if got := row[2]; got != "us-east-1" {
		t.Fatalf("error row region = %q, want us-east-1", got)
	}
	if got := row[3]; got != m.aws.typeName {
		t.Fatalf("error row type = %q, want %s", got, m.aws.typeName)
	}
	if got := row[4]; !strings.Contains(got, "denied") {
		t.Fatalf("error row reason = %q, want denied", got)
	}
	if got := row[5]; got != "2026-06-04 12:34:56" {
		t.Fatalf("error row occurred = %q, want timestamp", got)
	}
}

func TestGroupedResourcePageStaleGuardUsesGroupScopeID(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.gen = 1
	m.activeGroupScopeID = config.GroupScopeID("both")
	m.resourceList.reset()

	otherGroup := groupContextBrowseScope(config.GroupScopeID("other"))
	west := resourceContextBrowseScope(config.RegionScopeID("west"))
	m = step(m, resourcesPageMsg{
		Stamp:    browseStamp{Gen: m.gen, TypeName: m.aws.typeName, Scope: otherGroup},
		RowScope: west,
		IDs:      []string{"wrong-group"},
		Props:    []string{`{"Name":"west"}`},
	})
	if len(m.resourceList.ids) != 0 {
		t.Fatalf("stale group page appended ids %v", m.resourceList.ids)
	}
}

func TestDetailResultStaleGuardUsesRegionScopeID(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceDetail
	m.gen = 1
	m.browseRegionScopeID = config.RegionScopeID("east")
	east := m.browseScope()
	west := resourceContextBrowseScope(config.RegionScopeID("west"))
	m.browse.Detail.ResetRef(resourceRef{Scope: east, Identifier: "shared-id"})

	m = step(m, resourceDetailReadyMsg{
		Stamp:      browseStamp{Gen: m.gen, TypeName: m.aws.typeName},
		Scope:      west,
		Identifier: "shared-id",
		JSON:       `{"Arn":"arn:west"}`,
	})
	if m.browse.Detail.Loaded() {
		t.Fatal("west detail result loaded the east detail view")
	}
	if got := m.browse.Detail.View(&m); strings.Contains(got, "arn:west") {
		t.Fatalf("west detail rendered into east view:\n%s", got)
	}

	m = step(m, resourceDetailReadyMsg{
		Stamp:      browseStamp{Gen: m.gen, TypeName: m.aws.typeName},
		Scope:      east,
		Identifier: "shared-id",
		JSON:       `{"Arn":"arn:east"}`,
	})
	if !m.browse.Detail.Loaded() {
		t.Fatal("east detail result did not load the east detail view")
	}
	if got := m.browse.Detail.View(&m); !strings.Contains(got, "arn:east") {
		t.Fatalf("east detail did not render:\n%s", got)
	}
}
