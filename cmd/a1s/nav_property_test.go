package main

// Property/model-based navigation tests for the root model. The machine drives
// v2 browser navigation and overlays while ignoring returned tea.Cmd values, so
// it remains hermetic and focuses on synchronous state consistency plus render
// totality.

import (
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"

	"hegel.dev/go/hegel"
)

type navMachine struct {
	m           *model
	prevState   screen
	prevOverlay overlayKind
	prevGen     int
}

func newNavMachine(t *testing.T) *navMachine {
	t.Helper()
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fg := newFakeGetter()
	// Never closed: background prefetches block rather than racing the
	// machine's scheduled messages with empty-JSON Stores from their own
	// goroutines (see newTimingModel for the full rationale).
	fg.release = make(chan struct{})
	p := providers{
		types:     func(*awsSession) typeLister { return &fakeTypeLister{} },
		resources: func(*awsSession) resourceLister { return &fakeResourceLister{} },
		schema:    func(*awsSession) schemaDescriber { return &fakeSchemaDescriber{} },
		detail:    func(*awsSession) fetch.DetailGetter { return fg },
	}
	m := withSession(newModelWithProviders(st, config.Config{}, config.Creds{}, p))
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m.state = screenResourceList
	m.overlay = overlayNone
	m.gen = 1
	m.fetch.Reset(m.gen, fg, m.browseScopeKey(), m.aws.typeName)
	m.browse.List.Reset()
	return &navMachine{m: &m}
}

func inBrowser(m *model) bool {
	return m.state == screenResourceType || m.state == screenResourceList || m.state == screenResourceDetail
}

func canHostOverlay(m *model) bool {
	return inBrowser(m) || m.state == screenContextTable
}

func stepNav(mc *navMachine, msg tea.Msg) {
	next, _ := mc.m.Update(msg)
	m := next.(model)
	mc.m = &m
}

func (mc *navMachine) RuleResize(tc hegel.TestCase) {
	w := hegel.Draw(tc, hegel.Integers(1, 140))
	h := hegel.Draw(tc, hegel.Integers(1, 50))
	stepNav(mc, tea.WindowSizeMsg{Width: w, Height: h})
}

func (mc *navMachine) RuleGlobalKeyPress(tc hegel.TestCase) {
	key := hegel.Draw(tc, hegel.SampledFrom([]tea.KeyPressMsg{
		keyPress('?', "?"),
		keyPress(':', ":"),
		keyPress('s', "s"),
		keyPress('c', "c"),
		keyPress('o', "o"),
		keyPress('r', "r"),
		keyName(tea.KeyUp),
		keyName(tea.KeyDown),
		keyName(tea.KeyEnter),
		keyName(tea.KeyEscape),
		keyName(tea.KeyDelete),
	}))
	stepNav(mc, key)
}

func (mc *navMachine) RuleOpenTypePalette(tc hegel.TestCase) {
	tc.Assume(mc.m.overlay == overlayNone && inBrowser(mc.m))
	_ = mc.m.openTypePalette()
}

func (mc *navMachine) RuleOpenColumnPicker(tc hegel.TestCase) {
	tc.Assume(mc.m.state == screenResourceList && mc.m.overlay == overlayNone)
	_ = mc.m.openColumnPicker()
}

func (mc *navMachine) RuleOpenContextTable(tc hegel.TestCase) {
	tc.Assume(mc.m.overlay == overlayNone && inBrowser(mc.m))
	kind := hegel.Draw(tc, hegel.SampledFrom([]contexts.TableKind{
		contexts.TableCredentials,
		contexts.TableSSO,
		contexts.TableResources,
	}))
	_ = mc.m.openContextTable(kind)
}

func (mc *navMachine) RuleCloseOverlay(tc hegel.TestCase) {
	tc.Assume(mc.m.overlay != overlayNone)
	mc.m.closeOverlay()
}

func (mc *navMachine) RuleStartResourceList(tc hegel.TestCase) {
	tc.Assume(mc.m.aws != nil && mc.m.browseScopeKey() != "")
	before := mc.m.gen
	_ = mc.m.startResourceList()
	if mc.m.gen != before+1 {
		tc.Errorf("startResourceList: gen = %d, want %d", mc.m.gen, before+1)
		tc.FailNow()
	}
	if mc.m.state != screenResourceList {
		tc.Errorf("startResourceList: state = %v, want screenResourceList", mc.m.state)
		tc.FailNow()
	}
	if mc.m.overlay != overlayNone {
		tc.Errorf("startResourceList: overlay = %v, want overlayNone", mc.m.overlay)
		tc.FailNow()
	}
}

func (mc *navMachine) RuleGoBack(tc hegel.TestCase) {
	mc.prevState = mc.m.state
	mc.prevOverlay = mc.m.overlay
	mc.prevGen = mc.m.gen

	_ = mc.m.goBack()

	if mc.prevOverlay != overlayNone {
		if mc.m.overlay != overlayNone {
			tc.Errorf("goBack with overlay open: overlay = %v, want overlayNone", mc.m.overlay)
			tc.FailNow()
		}
		if mc.m.state != mc.prevState {
			tc.Errorf("goBack with overlay open: state = %v, want unchanged %v", mc.m.state, mc.prevState)
			tc.FailNow()
		}
	}
	if mc.m.gen != mc.prevGen {
		tc.Errorf("goBack bumped gen: %d -> %d", mc.prevGen, mc.m.gen)
		tc.FailNow()
	}
}

func (mc *navMachine) InvariantOverlayOnlyOverBrowser(tc hegel.TestCase) {
	if mc.m.overlay != overlayNone && !canHostOverlay(mc.m) {
		tc.Errorf("overlay %v open while state = %v", mc.m.overlay, mc.m.state)
		tc.FailNow()
	}
}

func (mc *navMachine) InvariantActiveScopeHasBrowseScope(tc hegel.TestCase) {
	if mc.m.activeTarget.Complete() && mc.m.browseScopeKey() == "" {
		tc.Errorf("active target %#v has empty browse scope", mc.m.activeTarget)
		tc.FailNow()
	}
}

func (mc *navMachine) InvariantGenNonNegative(tc hegel.TestCase) {
	if mc.m.gen < 0 {
		tc.Errorf("gen = %d, want >= 0", mc.m.gen)
		tc.FailNow()
	}
}

func (mc *navMachine) InvariantRenderTotal(tc hegel.TestCase) {
	defer func() {
		if r := recover(); r != nil {
			tc.Errorf("View panicked: %v", r)
			tc.FailNow()
		}
	}()
	_ = mc.m.View().Content
}

func TestNavigation_Stateful(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		hegel.RunStateful(ht, newNavMachine(ht.T))
	}, hegel.WithTestCases(25))
}

func TestGoBackChain(t *testing.T) {
	cases := []struct {
		name  string
		start screen
		want  screen
	}{
		{"detail->list", screenResourceDetail, screenResourceList},
		{"list->type", screenResourceList, screenResourceType},
		{"context->type", screenContextTable, screenResourceType},
		{"type->type (no-op)", screenResourceType, screenResourceType},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := withSession(newTestModel(t))
			m.state = tc.start
			m.overlay = overlayNone

			_ = m.goBack()

			if m.state != tc.want {
				t.Errorf("goBack from %v: state = %v, want %v", tc.start, m.state, tc.want)
			}
		})
	}
}
