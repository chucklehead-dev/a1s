package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"sort"
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/chucklehead-dev/a1s/internal/config"
	tuiprompt "github.com/chucklehead-dev/a1s/internal/tui/prompt"
)

func TestResourceTypeFilterUsesSortedSegmentMatches(t *testing.T) {
	s := newResourceTypeScreen()

	names := []string{"AWS::Alpha::HasBucketLate", "AWS::Zeta::BucketEarly"}
	sort.Strings(names) // production loads the types sorted
	items := make([]list.Item, len(names))
	for i, n := range names {
		items[i] = resourceTypeItem{typeName: n}
	}
	s.setItems(items)

	var got []string
	for _, it := range s.visibleItems("bucket") {
		got = append(got, it.(resourceTypeItem).typeName)
	}
	if len(got) != 2 {
		t.Fatalf("both items should match 'bucket', got %v", got)
	}
	want := []string{"AWS::Zeta::BucketEarly", "AWS::Alpha::HasBucketLate"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("filtered type results = %v, want sorted by matching segment %v", got, want)
	}
}

func TestResourceTypeAliasFiltersAndSelectsType(t *testing.T) {
	m := browsing(t)
	m.contexts.Index.ResourceTypeAliases = map[string]string{"buckets": "AWS::S3::Bucket"}
	items := []list.Item{
		resourceTypeItem{typeName: "AWS::EC2::Instance"},
		resourceTypeItem{typeName: "AWS::S3::Bucket"},
	}
	m.resourceType.setItems(resourceTypeItemsWithAliases(items, m.contexts.Index.ResourceTypeAliases))

	visible := m.resourceType.visibleItems("buckets")
	if len(visible) != 1 {
		t.Fatalf("visible items = %d, want one alias match", len(visible))
	}
	it, ok := visible[0].(resourceTypeItem)
	if !ok {
		t.Fatalf("visible item = %T, want resourceTypeItem", visible[0])
	}
	if it.typeName != "AWS::S3::Bucket" {
		t.Fatalf("alias selected typeName = %q, want AWS::S3::Bucket", it.typeName)
	}
	if got := it.FilterValue(); got != "AWS::S3::Bucket buckets" {
		t.Fatalf("FilterValue = %q, want type plus alias", got)
	}

	_ = m.resourceType.confirm(&m, it)
	if got := m.aws.typeName; got != "AWS::S3::Bucket" {
		t.Fatalf("confirmed type = %q, want AWS::S3::Bucket", got)
	}
}

func TestResourceTypeAliasTargetNotInLoadedListIsAdded(t *testing.T) {
	items := resourceTypeItemsWithAliases(
		[]list.Item{resourceTypeItem{typeName: "AWS::EC2::Instance"}},
		map[string]string{"queues": "AWS::SQS::Queue"},
	)
	if len(items) != 2 {
		t.Fatalf("items = %d, want loaded item plus alias target", len(items))
	}
	got := items[1].(resourceTypeItem)
	if got.typeName != "AWS::SQS::Queue" || got.FilterValue() != "AWS::SQS::Queue queues" {
		t.Fatalf("alias-only item = %+v filter=%q", got, got.FilterValue())
	}
}

func TestResourceTypeAliasDecorationUsesScopeIndex(t *testing.T) {
	m := withSession(newTestModel(t))
	cfg := config.Config{ResourceTypeAliases: map[string]string{"buckets": "AWS::S3::Bucket"}}
	m.contexts.Index, _ = cfg.ScopeIndex(builtinCommandAliases())
	m.typeCache[m.browseScopeKey()] = []list.Item{resourceTypeItem{typeName: "AWS::S3::Bucket"}}

	cmd := m.resourceType.enter(&m)
	if cmd != nil {
		_ = cmd()
	}
	if got := len(m.resourceType.visibleItems("buckets")); got != 1 {
		t.Fatalf("visible alias matches = %d, want 1", got)
	}
}

func TestCommandPaletteShowsBuiltInCommands(t *testing.T) {
	m := browsing(t)
	m.typeCache[m.browseScopeKey()] = []list.Item{resourceTypeItem{typeName: "AWS::S3::Bucket"}}

	cmd := m.resourceType.enter(&m)
	if cmd != nil {
		_ = cmd()
	}

	items := m.resourceType.items
	want := []string{"credentials", "scope", "aliases", "types", "changes", "alarms", "alias", "theme", "accent", "metrics", "q!"}
	if len(items) < len(want)+1 {
		t.Fatalf("palette items = %d, want commands plus resource type", len(items))
	}
	for i, title := range want {
		it, ok := items[i].(commandPaletteItem)
		if !ok {
			t.Fatalf("item %d = %T, want commandPaletteItem", i, items[i])
		}
		if it.Title() != title {
			t.Fatalf("command item %d title = %q, want %q", i, it.Title(), title)
		}
	}
}

func TestFirstTokenCompletionRanksCommandTitleBeforeAliasesAndTypes(t *testing.T) {
	m := browsing(t)
	m.contexts.Index.ResourceTypeAliases = map[string]string{
		"q":     "AWS::S3::Bucket",
		"queue": "AWS::SQS::Queue",
	}
	items := resourceTypeItemsWithAliases([]list.Item{
		resourceTypeItem{typeName: "AWS::S3::Bucket"},
		resourceTypeItem{typeName: "AWS::SQS::Queue"},
	}, m.contexts.Index.ResourceTypeAliases)
	m.resourceType.setItems(items)

	completions := m.resourceType.firstTokenCompletions("q")
	got := completionValues(completions)
	wantPrefix := []string{"q!", "q", "queue"}
	if len(got) < len(wantPrefix) {
		t.Fatalf("completions = %v, want at least %v", got, wantPrefix)
	}
	for i, want := range wantPrefix {
		if got[i] != want {
			t.Fatalf("completion %d = %q, want %q; all completions %v", i, got[i], want, got)
		}
	}

	if selected, ok := m.resourceType.visibleItems("q")[0].(commandPaletteItem); !ok || selected.command != "q!" {
		t.Fatalf("selected for q = %#v, want q! command", m.resourceType.visibleItems("q")[0])
	}
}

func TestFirstTokenCompletionRanksResourceTypeAliasesBeforeTypeSegments(t *testing.T) {
	m := browsing(t)
	m.contexts.Index.ResourceTypeAliases = map[string]string{"bucket": "AWS::SQS::Queue"}
	items := resourceTypeItemsWithAliases([]list.Item{
		resourceTypeItem{typeName: "AWS::S3::Bucket"},
		resourceTypeItem{typeName: "AWS::SQS::Queue"},
	}, m.contexts.Index.ResourceTypeAliases)
	m.resourceType.setItems(items)

	completions := completionValues(m.resourceType.firstTokenCompletions("bucket"))
	if len(completions) < 2 {
		t.Fatalf("completions = %v, want alias and type segment match", completions)
	}
	if completions[0] != "bucket" || completions[1] != "AWS::S3::Bucket" {
		t.Fatalf("completions = %v, want resource alias before segment match", completions)
	}
}

func TestSelectedBuiltInCommandOpensFromPalette(t *testing.T) {
	m := browsing(t)
	m.overlay = overlayTypePalette
	m.typeCache[m.browseScopeKey()] = []list.Item{resourceTypeItem{typeName: "AWS::S3::Bucket"}}
	if cmd := m.resourceType.enter(&m); cmd != nil {
		_ = cmd()
	}

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("context table should open synchronously")
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want none", m.overlay)
	}
	if m.state != screenContextTable {
		t.Fatalf("state = %v, want context table screen", m.state)
	}
	if m.contexts.Table.Kind != contexts.TableCredentials {
		t.Fatalf("context table kind = %v, want credentials", m.contexts.Table.Kind)
	}
}

func TestQPrefixRunsQuitCommand(t *testing.T) {
	m := browsing(t)
	m.overlay = overlayTypePalette
	setResourceTypePrompt(&m, "q")

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("q should select the q! command")
	}
}

func TestOperationalCommandsAreNotPaletteBuiltins(t *testing.T) {
	m := browsing(t)
	m.overlay = overlayTypePalette
	setResourceTypePrompt(&m, "columns")

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("columns should not run from the command palette")
	}
	if m.overlay != overlayTypePalette {
		t.Fatalf("overlay = %v, want palette to remain open", m.overlay)
	}
}

func TestBuiltinCommandAliasWinsOverResourceTypeAlias(t *testing.T) {
	m := browsing(t)
	m.overlay = overlayTypePalette
	m.contexts.Index.ResourceTypeAliases = map[string]string{"scope": "AWS::S3::Bucket"}
	items := []list.Item{resourceTypeItem{typeName: "AWS::S3::Bucket", aliases: []string{"scope"}}}
	m.resourceType.setItems(items)
	setResourceTypePrompt(&m, "scope")

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("scope command should open the table synchronously")
	}
	if m.state != screenContextTable || m.contexts.Table.Kind != contexts.TableResources {
		t.Fatalf("state/kind = %v/%v, want scope table", m.state, m.contexts.Table.Kind)
	}
	if got := m.aws.typeName; got == "AWS::S3::Bucket" {
		t.Fatalf("typeName = %q, built-in alias should win over resource alias", got)
	}
}

func TestResourceCommandCanTargetRegionScopeAlias(t *testing.T) {
	m := commandPaletteTargetModel(t)
	setResourceTypePrompt(&m, "buckets east")

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("targeted resource command should start a resource list load")
	}
	if m.activeRegionScope == nil || m.activeRegionScope.ID() != "east" {
		t.Fatalf("activeRegionScope = %#v, want east", m.activeRegionScope)
	}
	if m.activeGroupScopeID != "" {
		t.Fatalf("activeGroupScopeID = %q, want empty", m.activeGroupScopeID)
	}
	if got := m.browseScopeKey(); got != "resourceContext:east" {
		t.Fatalf("browseScopeKey = %q, want resourceContext:east", got)
	}
	if got := m.aws.typeName; got != "AWS::S3::Bucket" {
		t.Fatalf("typeName = %q, want AWS::S3::Bucket", got)
	}
	if got := m.cfg.ActiveScope; got != (config.ActiveScope{Kind: config.ScopeKindRegion, ID: "east", ResourceType: "AWS::S3::Bucket"}) {
		t.Fatalf("activeTarget = %#v", got)
	}
}

func TestResourceCommandCredentialChallengeOpensPromptForTargetRetry(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.contexts.Runtime = contexts.NewRuntime(m.contexts.Index, &fakeCredentialResolver{
		err: contexts.ChallengeError{
			CredentialID: "sdk",
			Kind:         contexts.ChallengeMFA,
			Err:          errStub("MFA required"),
		},
	})
	setResourceTypePrompt(&m, "buckets east")

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("credential challenge should not start resource loading")
	}
	if m.overlay != overlayCredentialPrompt {
		t.Fatalf("overlay = %v, want credential prompt", m.overlay)
	}
	if m.status != "" {
		t.Fatalf("status = %q, want prompt to remain the active feedback", m.status)
	}
	retry := m.contexts.CredPrompt.Retry
	if retry.Kind != contexts.RetryActivateTarget || retry.Target != (config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}) || retry.TypeName != "AWS::S3::Bucket" || !retry.Persist {
		t.Fatalf("retry = %#v, want persisted target activation", retry)
	}
}

func TestCommandPaletteCreatesResourceTypeAlias(t *testing.T) {
	m := commandPaletteTargetModel(t)
	setResourceTypePrompt(&m, "alias queues AWS::S3::Bucket")

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("alias creation should be synchronous")
	}
	if got := m.cfg.ResourceTypeAliases["queues"]; got != "AWS::S3::Bucket" {
		t.Fatalf("resource type alias = %q, want AWS::S3::Bucket", got)
	}
	if got, ok := m.contexts.Index.ResourceTypeByAlias("queues"); !ok || got != "AWS::S3::Bucket" {
		t.Fatalf("context index alias = %q ok=%v, want AWS::S3::Bucket", got, ok)
	}
	if !strings.Contains(m.status, "created resource type alias queues") {
		t.Fatalf("status = %q", m.status)
	}
}

func TestCommandPaletteCreatesResourceTypeAliasForCurrentListType(t *testing.T) {
	m := browsing(t)
	m.overlay = overlayTypePalette
	setResourceTypePrompt(&m, "alias instances")

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("alias creation should be synchronous")
	}
	if got := m.cfg.ResourceTypeAliases["instances"]; got != "AWS::EC2::Instance" {
		t.Fatalf("resource type alias = %q, want current list type", got)
	}
	if got, ok := m.contexts.Index.ResourceTypeByAlias("instances"); !ok || got != "AWS::EC2::Instance" {
		t.Fatalf("context index alias = %q ok=%v, want current list type", got, ok)
	}
	if !strings.Contains(m.status, "created resource type alias instances -> AWS::EC2::Instance") {
		t.Fatalf("status = %q", m.status)
	}
}

func TestCommandPaletteRejectsCurrentTypeAliasOutsideResourceList(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.state = screenResourceType
	setResourceTypePrompt(&m, "alias current")

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("invalid shorthand alias should not run a command")
	}
	if _, ok := m.cfg.ResourceTypeAliases["current"]; ok {
		t.Fatal("shorthand alias should not be stored outside the resource list")
	}
	if !strings.Contains(m.status, "alias <alias> [<resource-type-or-alias>]") {
		t.Fatalf("status = %q, want alias usage", m.status)
	}
}

func TestCommandPaletteRejectsBuiltinResourceTypeAlias(t *testing.T) {
	m := commandPaletteTargetModel(t)
	setResourceTypePrompt(&m, "alias scope AWS::S3::Bucket")

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("invalid alias should not run a command")
	}
	if _, ok := m.cfg.ResourceTypeAliases["scope"]; ok {
		t.Fatal("built-in command alias should not be stored as a resource type alias")
	}
	if !strings.Contains(m.status, "conflicts with built-in command") {
		t.Fatalf("status = %q, want built-in conflict", m.status)
	}
}

func TestCommandPaletteRejectsResourceTypeNameAlias(t *testing.T) {
	m := commandPaletteTargetModel(t)
	setResourceTypePrompt(&m, "alias AWS::S3::Bucket AWS::S3::Bucket")

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("invalid alias should not run a command")
	}
	if _, ok := m.cfg.ResourceTypeAliases["AWS::S3::Bucket"]; ok {
		t.Fatal("resource type name should not be stored as a resource type alias")
	}
	if !strings.Contains(m.status, "conflicts with resource type") {
		t.Fatalf("status = %q, want resource type conflict", m.status)
	}
}

func TestPromptCompletesBuiltInCommandInline(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.resourceType.prompt.SetValue("sco")
	m.resourceType.refreshPromptCompletions(&m)

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyTab})

	if cmd != nil {
		t.Fatal("tab completion should not run a command")
	}
	if got := m.resourceType.prompt.Value(); got != "scope" {
		t.Fatalf("prompt value = %q, want scope", got)
	}
}

func TestPromptCyclesTargetCompletionsWithoutChangingText(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.resourceType.prompt.SetValue("buckets ")
	m.resourceType.refreshPromptCompletions(&m)

	before := m.resourceType.prompt.Value()
	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyDown})

	if cmd != nil {
		t.Fatal("cycling completion should not run a command")
	}
	if got := m.resourceType.prompt.Value(); got != before {
		t.Fatalf("prompt value = %q, want unchanged %q", got, before)
	}
	if got := m.resourceType.prompt.CompletionIndex(); got != 1 {
		t.Fatalf("completion index = %d, want second target", got)
	}
}

func TestPromptSubmitsTargetedResourceCommand(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.resourceType.prompt.SetValue("buckets east")

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("targeted resource command should start a resource list load")
	}
	if m.activeRegionScope == nil || m.activeRegionScope.ID() != "east" {
		t.Fatalf("activeRegionScope = %#v, want east", m.activeRegionScope)
	}
	if got := m.aws.typeName; got != "AWS::S3::Bucket" {
		t.Fatalf("typeName = %q, want AWS::S3::Bucket", got)
	}
}

func TestPromptViewHidesOpeningColonAndDropdown(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: 80, Height: 10})
	m.resourceType.prompt.SetValue("sco")
	m.resourceType.refreshPromptCompletions(&m)

	got := m.resourceType.view(&m)
	if strings.Contains(got, ":sco") {
		t.Fatalf("prompt view exposed opening colon:\n%s", got)
	}
	if strings.Contains(got, "Resource Type") || strings.Contains(got, "AWS::S3::Bucket") {
		t.Fatalf("prompt view rendered old dropdown/list surface:\n%s", got)
	}
	if !strings.Contains(got, "sco") || !strings.Contains(got, "pe") {
		t.Fatalf("prompt view missing typed text or ghost completion:\n%s", got)
	}
}

func TestPromptOverlayKeepsUnderlyingBodyVisible(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.browse.List.Reset()
	m = step(m, samplePageMsg(m))
	m.overlay = overlayTypePalette
	m.resourceType.prompt.SetValue("sco")
	m.resourceType.refreshPromptCompletions(&m)
	m.propagateSize()

	got := frame(m)
	if !strings.Contains(got, "│🥩> sco_") {
		t.Fatalf("frame missing prompt overlay:\n%s", got)
	}
	if !strings.Contains(got, "bucket-alpha") {
		t.Fatalf("prompt overlay replaced the underlying resource body:\n%s", got)
	}
	if strings.Contains(got, "Resource Type") {
		t.Fatalf("prompt overlay rendered old dropdown/list surface:\n%s", got)
	}
}

func TestResourceCommandCanTargetGroupAlias(t *testing.T) {
	m := commandPaletteTargetModel(t)
	setResourceTypePrompt(&m, "buckets both")

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("targeted group command should start a grouped resource load")
	}
	if m.activeRegionScope != nil {
		t.Fatalf("activeRegionScope = %#v, want nil", m.activeRegionScope)
	}
	if m.activeGroupScopeID != "both" {
		t.Fatalf("activeGroupScopeID = %q, want both", m.activeGroupScopeID)
	}
	if got := m.browseScopeKey(); got != "groupContext:both" {
		t.Fatalf("browseScopeKey = %q, want groupContext:both", got)
	}
	if got := len(m.activeGroupMembers); got != 2 {
		t.Fatalf("activeGroupMembers = %d, want 2", got)
	}
	if got := m.cfg.ActiveScope; got != (config.ActiveScope{Kind: config.ScopeKindGroup, ID: "both", ResourceType: "AWS::S3::Bucket"}) {
		t.Fatalf("activeTarget = %#v", got)
	}
}

func TestResourceCommandUnknownTargetAliasStaysInPalette(t *testing.T) {
	m := commandPaletteTargetModel(t)
	setResourceTypePrompt(&m, "buckets missing")

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("unknown target alias should not start a resource load")
	}
	if !strings.Contains(m.status, "unknown scope alias") {
		t.Fatalf("status = %q, want unknown target alias warning", m.status)
	}
	if m.activeRegionScope != nil || m.activeGroupScopeID != "" {
		t.Fatalf("target changed despite unknown alias: resource=%#v group=%q", m.activeRegionScope, m.activeGroupScopeID)
	}
}

func TestApplyTypePersistsCurrentActiveScopeType(t *testing.T) {
	m := commandPaletteTargetModel(t)
	ref, ok := m.contexts.Index.ScopeByAlias("both")
	if !ok {
		t.Fatal("setup: missing group alias")
	}
	if _, ok := m.activateTarget(ref, "AWS::S3::Bucket", true); !ok {
		t.Fatal("setup: activate group target failed")
	}

	m.applyType("AWS::EC2::Instance")

	if got := m.cfg.ActiveScope; got != (config.ActiveScope{Kind: config.ScopeKindGroup, ID: "both", ResourceType: "AWS::EC2::Instance"}) {
		t.Fatalf("activeTarget = %#v", got)
	}
}

// TestCommandPromptHistoryRecall covers the ':' prompt's per-session submit
// history: a submitted command is recorded and recalled with up on an EMPTY
// prompt, while a non-empty prompt keeps today's completion cycling.
func TestCommandPromptHistoryRecall(t *testing.T) {
	m := browsing(t)
	m.overlay = overlayTypePalette
	setResourceTypePrompt(&m, "credentials")
	_ = m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.state != screenContextTable {
		t.Fatalf("setup: state = %v, want context table after submit", m.state)
	}

	// Reopen the prompt: the input resets to empty but history persists.
	m.resourceType.showCommands(&m)
	if got := m.resourceType.prompt.Value(); got != "" {
		t.Fatalf("reopened prompt value = %q, want empty", got)
	}
	_ = m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyUp})
	if got := m.resourceType.prompt.Value(); got != "credentials" {
		t.Fatalf("recalled value = %q, want credentials", got)
	}
}

func TestCommandPromptHistoryDoesNotInterruptCompletionCycling(t *testing.T) {
	m := browsing(t)
	m.overlay = overlayTypePalette
	setResourceTypePrompt(&m, "scopes")
	_ = m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	m.resourceType.showCommands(&m)
	setResourceTypePrompt(&m, "s")
	before := m.resourceType.prompt.CompletionIndex()
	_ = m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyDown})
	if got := m.resourceType.prompt.Value(); got != "s" {
		t.Fatalf("value = %q, want typed text unchanged by down", got)
	}
	if got := m.resourceType.prompt.CompletionIndex(); got == before {
		t.Fatalf("completion index = %d, want cycled away from %d", got, before)
	}
}

func TestCommandPromptHistoryDedupsConsecutiveSubmits(t *testing.T) {
	m := browsing(t)
	m.overlay = overlayTypePalette
	for i := 0; i < 2; i++ {
		setResourceTypePrompt(&m, "credentials")
		_ = m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})
		m.overlay = overlayTypePalette
	}

	if got := m.resourceType.prompt.History(); len(got) != 1 || got[0] != "credentials" {
		t.Fatalf("history = %v, want single credentials entry", got)
	}
}

// TestTypePaletteEnterClearsPriorPaletteText is the regression for item 14:
// the resource-type picker opened via scope activation must not inherit text
// that was typed in a prior command-palette session (e.g. the ":scopes" jump).
// The fix adds SetValue("") to enter()'s non-cached path; both the cached path
// and showCommands already cleared it.
func TestTypePaletteEnterClearsPriorPaletteText(t *testing.T) {
	// browsing() gives a model with m.aws set and an empty type cache, so
	// enter() takes the non-cached path (spinner + fetch) — the path that
	// previously kept the prior prompt value.
	m := browsing(t)

	// Simulate prior command-palette use leaving text in the prompt.
	m.resourceType.prompt.SetValue("scopes")
	m.resourceType.refreshPromptCompletions(&m)
	if got := m.resourceType.prompt.Value(); got != "scopes" {
		t.Fatalf("test setup: prompt = %q, want scopes", got)
	}

	// enter() is the code path called by activateTargetForTypeSelection.
	_ = m.resourceType.enter(&m)

	if got := m.resourceType.prompt.Value(); got != "" {
		t.Errorf("prompt after enter = %q, want empty (stale text should be cleared)", got)
	}
}

func commandPaletteTargetModel(t *testing.T) model {
	t.Helper()
	cfg := activeTargetGroupConfig()
	cfg.ResourceTypeAliases = map[string]string{"buckets": "AWS::S3::Bucket"}
	idx, issues := cfg.ScopeIndex(builtinCommandAliases())
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(st, cfg, config.Creds{})
	m.contexts.Index = idx
	m.contexts.Runtime = contexts.NewRuntime(idx, &fakeCredentialResolver{providers: map[config.CredentialID]aws.CredentialsProvider{
		"sdk": staticProvider("sdk-key"),
	}})
	items := []list.Item{resourceTypeItem{typeName: "AWS::S3::Bucket"}}
	m.resourceType.setItems(resourceTypeItemsWithAliases(items, m.contexts.Index.ResourceTypeAliases))
	return m
}

func setResourceTypePrompt(m *model, text string) {
	m.resourceType.prompt.SetValue(text)
	m.resourceType.refreshPromptCompletions(m)
}

func completionValues(completions []tuiprompt.Completion) []string {
	values := make([]string, len(completions))
	for i, completion := range completions {
		values[i] = completion.Value
	}
	return values
}
