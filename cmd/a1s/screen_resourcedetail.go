package main

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/chucklehead-dev/a1s/internal/app/awserror"
)

// resourceDetailScreen shows the pretty-printed properties JSON of a single
// resource in a scrollable viewport.
type resourceDetailScreen struct {
	vp         viewport.Model
	scope      browseScope
	identifier string
	ready      bool
	// loaded is true once a SUCCESSFUL render has landed for identifier. The root
	// handler renders into the view only while !loaded, so the duplicate result
	// the priority lane can produce (it runs a second fetch when promoting over a
	// background prefetch of the same id) can neither reset the user's scroll
	// (show calls GotoTop) nor let a late error clobber shown content. An error
	// leaves loaded false, so a later success still replaces it.
	loaded bool
}

func newResourceDetailScreen() resourceDetailScreen {
	return resourceDetailScreen{vp: viewport.New()}
}

// reset prepares the viewport for a new resource and shows a loading message.
func (s *resourceDetailScreen) reset(identifier string) {
	s.resetRef(resourceRef{Identifier: identifier})
}

func (s *resourceDetailScreen) resetRef(ref resourceRef) {
	s.scope = ref.Scope
	s.identifier = ref.Identifier
	s.ready = false
	s.loaded = false
	s.vp.SetContent("loading…")
	s.vp.GotoTop()
}

// show renders pretty content for identifier immediately. Used both when the
// detail is already cached (prefetched), so the view opens with no API call or
// loading flicker, and from the root resourceDetailReadyMsg handler when a
// streamed fetch lands for the open resource. Empty content renders the
// "(no properties returned)" fallback.
func (s *resourceDetailScreen) show(identifier, pretty string) {
	s.showRef(resourceRef{Scope: s.scope, Identifier: identifier}, pretty)
}

func (s *resourceDetailScreen) showRef(ref resourceRef, pretty string) {
	s.scope = ref.Scope
	s.identifier = ref.Identifier
	s.ready = true
	s.loaded = true
	if pretty == "" {
		s.vp.SetContent("(no properties returned)")
	} else {
		s.vp.SetContent(pretty)
	}
	s.vp.GotoTop()
}

// showError renders a fetch error for identifier in place of the content, so a
// failed GetResource surfaces instead of leaving the view stuck on "loading…".
func (s *resourceDetailScreen) showError(identifier string, err error) {
	s.showErrorRef(resourceRef{Scope: s.scope, Identifier: identifier}, err)
}

func (s *resourceDetailScreen) showErrorRef(ref resourceRef, err error) {
	s.scope = ref.Scope
	s.identifier = ref.Identifier
	s.ready = true
	s.vp.SetContent("⚠ could not load resource detail:\n\n" + awserror.Format(err))
	s.vp.GotoTop()
}

func (s *resourceDetailScreen) ref(m *model) resourceRef {
	scope := s.scope
	if scope.Empty() && m != nil {
		scope = m.browseScope()
	}
	return resourceRef{Scope: scope, Identifier: s.identifier}
}

func (s *resourceDetailScreen) setSize(w, h int) {
	s.vp.SetWidth(w)
	// reserve one line for the identifier header rendered in view()
	vpH := h - 1
	if vpH < 1 {
		vpH = 1
	}
	s.vp.SetHeight(vpH)
}

func (s *resourceDetailScreen) update(m *model, msg tea.Msg) tea.Cmd {
	// Detail content arrives via the fetcher's resourceDetailReadyMsg, handled in
	// the root Update (which re-renders the open detail view through show); this
	// screen only handles its own key bindings + viewport scrolling.
	if msg, ok := msg.(tea.KeyPressMsg); ok {
		// Refresh goes through the (config-overridable) keymap; esc stays literal.
		if key.Matches(msg, m.keys.Refresh) {
			// Refresh just this resource, bypassing the prefetch cache.
			return m.refreshDetail()
		}
		switch msg.String() {
		case "esc":
			return m.goBack()
		}
	}

	var cmd tea.Cmd
	s.vp, cmd = s.vp.Update(msg)
	return cmd
}

// helpBindings is the legacy browser set live on the detail view. helpLayout
// splits these into header actions and footer navigation help for rendering.
func (s *resourceDetailScreen) helpBindings(m *model) []key.Binding {
	return []key.Binding{
		m.keys.Up, m.keys.Down, m.keys.Back,
		m.keys.Filter, m.keys.Refresh, m.keys.Edit, m.keys.Delete,
	}
}

func (s *resourceDetailScreen) helpLayout(m *model) helpLayout {
	return helpLayout{
		Header: []key.Binding{m.keys.Refresh, m.keys.Edit, m.keys.Delete},
		Footer: []key.Binding{m.keys.Up, m.keys.Down, m.keys.Back, m.keys.Filter},
	}
}

func (s *resourceDetailScreen) view(m *model) string {
	header := accentStyle.Render(s.identifier)
	return lipgloss.JoinVertical(lipgloss.Left, header, s.vp.View())
}
