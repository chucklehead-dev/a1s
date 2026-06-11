package browse

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// detailFakeHost is the minimal Host for detail-search tests: the search
// paths only read Session (keys/styles) and count GoBack calls.
type detailFakeHost struct {
	sess  Session
	backs int
}

func newDetailFakeHost() *detailFakeHost {
	return &detailFakeHost{sess: Session{
		Keys:   keys.Default(),
		Styles: theme.FromPalette(theme.Default),
	}}
}

func (f *detailFakeHost) Snapshot() Snapshot               { return Snapshot{} }
func (f *detailFakeHost) SaveSort(string)                  {}
func (f *detailFakeHost) Session() *Session                { return &f.sess }
func (f *detailFakeHost) Lister() awsclient.ResourceLister { return nil }
func (f *detailFakeHost) SchemaDescriber() awsclient.SchemaDescriber {
	return nil
}
func (f *detailFakeHost) DetailRequest(Ref, bool) (fetch.DetailRequest, error) {
	return fetch.DetailRequest{}, nil
}
func (f *detailFakeHost) Origin(Scope) Origin                         { return Origin{} }
func (f *detailFakeHost) GroupListingErrors() int                     { return 0 }
func (f *detailFakeHost) SetStatus(string)                            {}
func (f *detailFakeHost) SetBusy(bool) tea.Cmd                        { return nil }
func (f *detailFakeHost) Navigate(Surface)                            {}
func (f *detailFakeHost) GoBack() tea.Cmd                             { f.backs++; return nil }
func (f *detailFakeHost) ApplyColumns([]string) tea.Cmd               { return nil }
func (f *detailFakeHost) Reload() tea.Cmd                             { return nil }
func (f *detailFakeHost) ReportAWSError(string, Scope, string, error) {}

const detailSearchContent = "InstanceId: i-0abc\nState: running\nType: t3.micro\nTags:\n  Name: running-web\nZone: us-east-1a\n"

func searchableDetail(h Host) DetailScreen {
	s := NewDetailScreen()
	s.SetSize(40, 6)
	s.ShowRef(Ref{Identifier: "i-0abc"}, detailSearchContent)
	return s
}

func typeDetail(s *DetailScreen, h Host, text string) {
	for _, r := range text {
		s.Update(h, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestDetailSearchMatchesAndHighlights(t *testing.T) {
	h := newDetailFakeHost()
	s := searchableDetail(h)

	s.Update(h, tea.KeyPressMsg{Code: '/', Text: "/"})
	if !s.SearchActive() || !s.SearchFocused() {
		t.Fatalf("after /: active=%v focused=%v, want both", s.SearchActive(), s.SearchFocused())
	}
	typeDetail(&s, h, "running")
	if got := s.SearchMatches(); got != 2 {
		t.Fatalf("matches = %d, want 2 case-insensitive occurrences", got)
	}
	if got := s.searchStatus(); got != "1/2" {
		t.Fatalf("status = %q, want 1/2", got)
	}

	view := s.vp.View()
	if ansi.Strip(view) == view {
		t.Fatal("viewport view carries no styling; matches should be highlighted")
	}
	bar := ansi.Strip(s.View(h))
	if !strings.Contains(bar, "🔎/ running_") || !strings.Contains(bar, "[1/2]") {
		t.Fatalf("view = %q, want search bar with query cursor and counter", bar)
	}
}

func TestDetailSearchNavigationWrapsAndScrolls(t *testing.T) {
	h := newDetailFakeHost()
	s := searchableDetail(h)

	s.Update(h, tea.KeyPressMsg{Code: '/', Text: "/"})
	typeDetail(&s, h, "running")
	s.Update(h, tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.SearchFocused() {
		t.Fatal("enter should commit the query and unfocus the input")
	}
	if !s.SearchActive() {
		t.Fatal("committed search should stay active for n/N")
	}

	s.Update(h, tea.KeyPressMsg{Code: 'n', Text: "n"})
	if got := s.searchStatus(); got != "2/2" {
		t.Fatalf("after n: status = %q, want 2/2", got)
	}
	if s.vp.YOffset() == 0 {
		t.Fatal("stepping to the second match should scroll the viewport")
	}
	s.Update(h, tea.KeyPressMsg{Code: 'n', Text: "n"})
	if got := s.searchStatus(); got != "1/2" {
		t.Fatalf("n wraps: status = %q, want 1/2", got)
	}
	s.Update(h, tea.KeyPressMsg{Code: 'N', Text: "N"})
	if got := s.searchStatus(); got != "2/2" {
		t.Fatalf("N wraps backwards: status = %q, want 2/2", got)
	}
}

func TestDetailSearchNoMatchStatus(t *testing.T) {
	h := newDetailFakeHost()
	s := searchableDetail(h)

	s.Update(h, tea.KeyPressMsg{Code: '/', Text: "/"})
	typeDetail(&s, h, "zzz")
	if got := s.SearchMatches(); got != 0 {
		t.Fatalf("matches = %d, want 0", got)
	}
	if got := s.searchStatus(); got != "no matches" {
		t.Fatalf("status = %q, want no matches", got)
	}
	// n/N on a committed no-match search keep the status.
	s.Update(h, tea.KeyPressMsg{Code: tea.KeyEnter})
	s.Update(h, tea.KeyPressMsg{Code: 'n', Text: "n"})
	if got := s.searchStatus(); got != "no matches" {
		t.Fatalf("status after n = %q, want no matches", got)
	}
}

func TestDetailSearchEscClearsThenNavigatesBack(t *testing.T) {
	h := newDetailFakeHost()
	s := searchableDetail(h)

	s.Update(h, tea.KeyPressMsg{Code: '/', Text: "/"})
	typeDetail(&s, h, "running")
	s.Update(h, tea.KeyPressMsg{Code: tea.KeyEnter})

	s.Update(h, tea.KeyPressMsg{Code: tea.KeyEscape})
	if s.SearchActive() {
		t.Fatal("esc should clear the committed search")
	}
	if h.backs != 0 {
		t.Fatal("esc on an active search must not navigate back")
	}
	if view := s.vp.View(); ansi.Strip(view) != view {
		t.Fatal("highlights should be cleared with the search")
	}

	s.Update(h, tea.KeyPressMsg{Code: tea.KeyEscape})
	if h.backs != 1 {
		t.Fatalf("backs = %d, want 1 (esc without a search navigates back)", h.backs)
	}
}

func TestDetailSearchEscWhileTypingCancels(t *testing.T) {
	h := newDetailFakeHost()
	s := searchableDetail(h)

	s.Update(h, tea.KeyPressMsg{Code: '/', Text: "/"})
	typeDetail(&s, h, "run")
	s.Update(h, tea.KeyPressMsg{Code: tea.KeyEscape})

	if s.SearchActive() || s.SearchFocused() {
		t.Fatal("esc while typing should cancel the search entirely")
	}
	if h.backs != 0 {
		t.Fatal("esc while typing must not navigate back")
	}
}

func TestDetailSearchClearedByNewContent(t *testing.T) {
	h := newDetailFakeHost()
	s := searchableDetail(h)

	s.Update(h, tea.KeyPressMsg{Code: '/', Text: "/"})
	typeDetail(&s, h, "running")
	s.ShowRef(Ref{Identifier: "i-0abc"}, "Fresh: content\n")

	if s.SearchActive() {
		t.Fatal("new content invalidates match offsets; search must clear")
	}
}

func TestDetailSearchBackspaceEditsQuery(t *testing.T) {
	h := newDetailFakeHost()
	s := searchableDetail(h)

	s.Update(h, tea.KeyPressMsg{Code: '/', Text: "/"})
	typeDetail(&s, h, "runz")
	if got := s.SearchMatches(); got != 0 {
		t.Fatalf("matches = %d, want 0 for runz", got)
	}
	s.Update(h, tea.KeyPressMsg{Code: tea.KeyBackspace})
	if got := s.search.query; got != "run" {
		t.Fatalf("query = %q, want run after backspace", got)
	}
	if got := s.SearchMatches(); got != 2 {
		t.Fatalf("matches = %d, want 2 after backspace", got)
	}
}

func TestSearchMatchesByteRanges(t *testing.T) {
	got := searchMatches("AbcABCabc", "abc")
	want := [][]int{{0, 3}, {3, 6}, {6, 9}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("searchMatches = %v, want %v", got, want)
	}
	if got := searchMatches("anything", ""); got != nil {
		t.Fatalf("empty query matches = %v, want nil", got)
	}
	if got := searchMatches("aaaa", "aa"); !reflect.DeepEqual(got, [][]int{{0, 2}, {2, 4}}) {
		t.Fatalf("non-overlapping scan = %v", got)
	}
}
