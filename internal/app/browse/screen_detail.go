package browse

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/props"
)

// DetailScreen shows the pretty-printed properties JSON of a single
// resource in a scrollable viewport, with an inline `/` search over the
// shown text (screen_detail_search.go).
type DetailScreen struct {
	vp         viewport.Model
	scope      Scope
	identifier string
	ready      bool
	// loaded is true once a SUCCESSFUL render has landed for identifier. The root
	// handler renders into the view only while !loaded, so the duplicate result
	// the priority lane can produce (it runs a second fetch when promoting over a
	// background prefetch of the same id) can neither reset the user's scroll
	// (show calls GotoTop) nor let a late error clobber shown content. An error
	// leaves loaded false, so a later success still replaces it.
	loaded bool
	// content is the raw text currently in the viewport; the search computes
	// its byte-offset matches against it. width/height are the last SetSize so
	// toggling the search bar can re-derive the viewport height (layout).
	content       string
	width, height int
	search        detailSearch
}

func NewDetailScreen() DetailScreen {
	return DetailScreen{vp: viewport.New()}
}

// reset prepares the viewport for a new resource and shows a loading message.
func (s *DetailScreen) Reset(identifier string) {
	s.ResetRef(Ref{Identifier: identifier})
}

func (s *DetailScreen) ResetRef(ref Ref) {
	s.scope = ref.Scope
	s.identifier = ref.Identifier
	s.ready = false
	s.loaded = false
	s.setBody("loading…")
}

// show renders pretty content for identifier immediately. Used both when the
// detail is already cached (prefetched), so the view opens with no API call or
// loading flicker, and from the root resourceDetailReadyMsg handler when a
// streamed fetch lands for the open resource. Empty content renders the
// "(no properties returned)" fallback.
func (s *DetailScreen) Show(identifier, pretty string) {
	s.ShowRef(Ref{Scope: s.scope, Identifier: identifier}, pretty)
}

func (s *DetailScreen) ShowRef(ref Ref, pretty string) {
	s.scope = ref.Scope
	s.identifier = ref.Identifier
	s.ready = true
	s.loaded = true
	if pretty == "" {
		s.setBody("(no properties returned)")
	} else {
		s.setBody(pretty)
	}
}

// ShowJSON renders raw Properties JSON for identifier at display time:
// embedded IAM policy documents (URL-encoded and/or minified JSON strings
// with a Statement member) expand into indented YAML blocks. This is the
// shared render seam for the detail view and peeks; the transform is
// render-only — the raw JSON the caller holds (fetch cache, peek chaining,
// edit seeds, exports) is never reshaped.
func (s *DetailScreen) ShowJSON(identifier, raw string) {
	s.ShowJSONRef(Ref{Scope: s.scope, Identifier: identifier}, raw)
}

func (s *DetailScreen) ShowJSONRef(ref Ref, raw string) {
	s.ShowRef(ref, props.PropertiesToDisplayYAML(raw))
}

// showError renders a fetch error for identifier in place of the content, so a
// failed GetResource surfaces instead of leaving the view stuck on "loading…".
func (s *DetailScreen) ShowError(identifier string, err error) {
	s.ShowErrorRef(Ref{Scope: s.scope, Identifier: identifier}, err)
}

func (s *DetailScreen) ShowErrorRef(ref Ref, err error) {
	s.scope = ref.Scope
	s.identifier = ref.Identifier
	s.ready = true
	s.setBody("⚠ could not load resource detail:\n\n" + awserror.Format(err))
}

// setBody replaces the viewport text. The inline search is cleared with it:
// its byte-offset matches were computed against the old content.
func (s *DetailScreen) setBody(content string) {
	s.content = content
	s.clearSearch()
	s.vp.SetContent(content)
	s.vp.GotoTop()
}

// Ref is the open resource's identity, falling back to the given scope when
// the screen was seeded without one.
func (s *DetailScreen) Ref(fallback Scope) Ref {
	return Ref{Scope: s.scope.WithFallback(fallback), Identifier: s.identifier}
}

// Loaded reports whether a successful render has landed for the open
// identifier (see the loaded field's contract).
func (s *DetailScreen) Loaded() bool { return s.loaded }

// Ready reports whether any render (success or error) has replaced the
// loading placeholder.
func (s *DetailScreen) Ready() bool { return s.ready }

// Refresh re-fetches the single resource currently shown, bypassing the
// cache. (Moved from the root model's refreshDetail.)
func (s *DetailScreen) Refresh(h Host) tea.Cmd {
	snap := h.Snapshot()
	ref := s.Ref(snap.Scope)
	sess := h.Session()
	if ref.Identifier == "" || sess.Fetch == nil {
		return nil
	}
	sess.Fetch.Invalidate(ref.Scope.CacheKey(), snap.TypeName, ref.Identifier)
	s.ResetRef(ref) // show "loading…" again
	req, err := h.DetailRequest(ref, true)
	if err != nil {
		s.ShowErrorRef(ref, err)
		return nil
	}
	sess.Fetch.EnqueueDetailRequestPriority(req)
	return h.SetBusy(true)
}

func (s *DetailScreen) SetSize(w, h int) {
	s.width, s.height = w, h
	s.layout()
}

// layout re-derives the viewport size from the stored body size: one line is
// reserved for the identifier header rendered in view(), plus one more for
// the search bar while it is open.
func (s *DetailScreen) layout() {
	s.vp.SetWidth(s.width)
	reserved := 1
	if s.search.active {
		reserved++
	}
	vpH := s.height - reserved
	if vpH < 1 {
		vpH = 1
	}
	s.vp.SetHeight(vpH)
}

func (s *DetailScreen) Update(h Host, msg tea.Msg) tea.Cmd {
	// Detail content arrives via the fetcher's resourceDetailReadyMsg, handled in
	// the root Update (which re-renders the open detail view through show); this
	// screen only handles its own key bindings + viewport scrolling.
	if msg, ok := msg.(tea.KeyPressMsg); ok {
		if s.search.typing {
			// The search input owns every key while it is focused (the app's
			// textEntryFocused gate keeps global single-char hotkeys away too).
			s.updateSearchInput(h, msg)
			return nil
		}
		// Refresh goes through the (config-overridable) keymap; esc stays literal.
		if key.Matches(msg, h.Session().Keys.Refresh) {
			// Refresh just this resource, bypassing the prefetch cache.
			return s.Refresh(h)
		}
		switch msg.String() {
		case "/":
			s.openSearch(h)
			return nil
		case "esc":
			// esc clears a committed search first; back navigation needs a
			// second esc, mirroring the overlay-then-screen goBack ritual.
			if s.search.active {
				s.clearSearch()
				return nil
			}
			return h.GoBack()
		case "n":
			if s.search.active {
				s.moveMatch(1)
				return nil
			}
		case "N":
			if s.search.active {
				s.moveMatch(-1)
				return nil
			}
		}
	}

	var cmd tea.Cmd
	s.vp, cmd = s.vp.Update(msg)
	return cmd
}

// helpBindings is the legacy browser set live on the detail view. keys.HelpLayout
// splits these into header actions and footer navigation help for rendering.
func (s *DetailScreen) HelpBindings(h Host) []key.Binding {
	km := h.Session().Keys
	bindings := []key.Binding{
		km.Up, km.Down, km.Back,
		km.Filter, keys.DetailSearch, km.Refresh, km.Edit, km.Delete, km.Copy,
		keys.RelatedRefs,
	}
	if s.search.active {
		bindings = append(bindings, keys.SearchNav)
	}
	return bindings
}

func (s *DetailScreen) HelpLayout(h Host) keys.HelpLayout {
	km := h.Session().Keys
	footer := []key.Binding{km.Up, km.Down, km.Back, km.Filter, keys.DetailSearch}
	if s.search.active {
		footer = append(footer, keys.SearchNav)
	}
	return keys.HelpLayout{
		Header: []key.Binding{km.Refresh, km.Edit, km.Delete, km.Copy, keys.RelatedRefs},
		Footer: footer,
	}
}

func (s *DetailScreen) View(h Host) string {
	header := h.Session().Styles.Accent.Render(s.identifier)
	if s.search.active {
		return lipgloss.JoinVertical(lipgloss.Left, header, s.searchBar(h), s.vp.View())
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, s.vp.View())
}
