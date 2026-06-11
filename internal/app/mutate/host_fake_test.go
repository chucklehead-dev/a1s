package mutate

// fakeHost is a recording mutate.Host for package-boundary tests: reads are
// configurable fields, effects append to a call log, and no method touches
// the root model or AWS. It is the seam that lets the write-path state
// machines be tested where they live instead of through cmd/a1s.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

type fakeHost struct {
	snap         browse.Snapshot
	session      browse.Session
	browseComp   browse.Component
	surface      BodySurface
	activeRef    browse.Ref
	groupMembers []browse.Scope

	mutator       awsclient.ResourceMutator
	mutatorErr    error
	mutatorScopes []browse.Scope // scopes Mutator resolved, in call order

	getter       fetch.DetailGetter
	getterErr    error
	getterScopes []browse.Scope // scopes PriorityDetailGetter resolved, in call order

	statuses  []string
	busy      []bool
	opened    []Overlay
	closed    int
	goBacks   int
	reloads   int
	shownErrs []string
}

var _ Host = (*fakeHost)(nil)

func newFakeHost() *fakeHost {
	return &fakeHost{
		snap:       browse.Snapshot{Gen: 1, HasSession: true, TypeName: "AWS::S3::Bucket"},
		browseComp: browse.New(browse.Options{}),
	}
}

func (f *fakeHost) lastStatus() string {
	if len(f.statuses) == 0 {
		return ""
	}
	return f.statuses[len(f.statuses)-1]
}

func (f *fakeHost) lastBusy() bool {
	if len(f.busy) == 0 {
		return false
	}
	return f.busy[len(f.busy)-1]
}

func (f *fakeHost) openedOverlay(o Overlay) bool {
	for _, got := range f.opened {
		if got == o {
			return true
		}
	}
	return false
}

// browse.Host

func (f *fakeHost) Snapshot() browse.Snapshot                  { return f.snap }
func (f *fakeHost) Session() *browse.Session                   { return &f.session }
func (f *fakeHost) Lister() awsclient.ResourceLister           { return nil }
func (f *fakeHost) SchemaDescriber() awsclient.SchemaDescriber { return nil }
func (f *fakeHost) DetailRequest(ref browse.Ref, priority bool) (fetch.DetailRequest, error) {
	return fetch.DetailRequest{}, nil
}
func (f *fakeHost) Origin(scope browse.Scope) browse.Origin { return browse.Origin{} }
func (f *fakeHost) GroupListingErrors() int                 { return 0 }
func (f *fakeHost) SetStatus(status string)                 { f.statuses = append(f.statuses, status) }
func (f *fakeHost) SetBusy(busy bool) tea.Cmd {
	f.busy = append(f.busy, busy)
	return nil
}
func (f *fakeHost) Navigate(surface browse.Surface)    {}
func (f *fakeHost) GoBack() tea.Cmd                    { f.goBacks++; return nil }
func (f *fakeHost) ApplyColumns(cols []string) tea.Cmd { return nil }
func (f *fakeHost) SaveSort(sort string)               {}
func (f *fakeHost) Reload() tea.Cmd                    { f.reloads++; return nil }
func (f *fakeHost) ReportAWSError(operation string, scope browse.Scope, identifier string, err error) {
	f.shownErrs = append(f.shownErrs, operation+": "+err.Error())
}

// mutate.Host

func (f *fakeHost) Browse() *browse.Component { return &f.browseComp }
func (f *fakeHost) Mutator(scope browse.Scope) (awsclient.ResourceMutator, error) {
	f.mutatorScopes = append(f.mutatorScopes, scope)
	return f.mutator, f.mutatorErr
}
func (f *fakeHost) MutationWaiter(scope browse.Scope) (awsclient.MutationWaiter, error) {
	return nil, nil
}
func (f *fakeHost) SchemaDescriberFor(scope browse.Scope) (awsclient.SchemaDescriber, error) {
	return nil, nil
}
func (f *fakeHost) PriorityDetailGetter(scope browse.Scope) (fetch.DetailGetter, error) {
	f.getterScopes = append(f.getterScopes, scope)
	return f.getter, f.getterErr
}
func (f *fakeHost) OpenOverlay(o Overlay)        { f.opened = append(f.opened, o) }
func (f *fakeHost) CloseOverlay()                { f.closed++ }
func (f *fakeHost) BodySurface() BodySurface     { return f.surface }
func (f *fakeHost) ActiveRef() browse.Ref        { return f.activeRef }
func (f *fakeHost) GroupMembers() []browse.Scope { return f.groupMembers }
func (f *fakeHost) GroupOrigin(scope browse.Scope) browse.Origin {
	return browse.Origin{}
}
func (f *fakeHost) SpinnerView() string { return "" }
func (f *fakeHost) ShowError(title, operation, typeName string, scope browse.Scope, err error, fields ...ErrorField) {
	f.shownErrs = append(f.shownErrs, title+": "+err.Error())
}
