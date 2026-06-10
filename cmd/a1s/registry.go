package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// screenController is the shared behaviour of every screen and overlay: a pure
// state transition driven by the root model. Screens are NOT tea.Models — each
// mutates the root model through the *model pointer rather than owning its own
// state machine. The concrete screen structs satisfy this with pointer
// receivers, so the registry hands back *concreteScreen via an accessor (see
// screenEntry.get) rather than storing a controller value.
//
// helpBindings reports the screen's live bindings in legacy footer display order.
// Screens that need different header/footer placement can additionally implement
// helpLayoutController. Both methods must be side-effect-free reads of m because
// helpKeyMap/headerActions read them inside every rendered frame (shellFooter,
// shellHeader).
type screenController interface {
	update(m *model, msg tea.Msg) tea.Cmd
	view(m *model) string
	setSize(w, h int)
	helpBindings(m *model) []key.Binding
}

type helpLayout struct {
	Header []key.Binding
	Footer []key.Binding
}

type helpLayoutController interface {
	helpLayout(m *model) helpLayout
}

// Compile-time assertions that every screen/overlay struct satisfies
// screenController, so a forgotten method fails the build here rather than
// surfacing as a missing controller at registry lookup.
var (
	_ screenController = (*deviceAuthScreen)(nil)
	_ screenController = (*resourceTypeScreen)(nil)
	_ screenController = (*resourceFilterScreen)(nil)
	_ screenController = (*resourceListScreen)(nil)
	_ screenController = (*resourceDetailScreen)(nil)
	_ screenController = (*columnPickerScreen)(nil)
	_ screenController = (*groupedErrorsScreen)(nil)
	_ screenController = (*deleteErrorScreen)(nil)
	_ screenController = (*createTargetScreen)(nil)
	_ screenController = (*contextTableScreen)(nil)
	_ screenController = (*saveExportScreen)(nil)
	_ screenController = (*prefetchWarningScreen)(nil)
	_ screenController = (*confirmScreen)(nil)
	_ screenController = (*errorModalScreen)(nil)
	_ screenController = (*credentialPromptScreen)(nil)
	_ screenController = (*credentialEncryptionScreen)(nil)
)

// screenEntry registers one full-screen view. get returns the live controller
// for the screen — it must return &m.<field> (a pointer into the *passed* model)
// rather than a captured pointer, because View()/activeBody() render from a COPY
// of the model: binding to one model instance would render stale state. back is
// the esc target's transition (nil for screens with no back step), letting
// goBack stay a single registry lookup instead of a per-screen switch.
type screenEntry struct {
	get  func(m *model) screenController
	back func(m *model) tea.Cmd
}

// The back handlers below are package-level functions, not inline closures in
// the screenRegistry map literal — extracted so the registry entry list reads as
// a flat table of (get, back) instead of a nest of multi-line closures.
//
// They cannot, on their own, turn screenRegistry into a plain var literal: each
// calls m.propagateSize(), which reads screenRegistry, so referencing one in the
// var initializer is still an initialization cycle. Go's cycle analysis follows
// references *transitively through function bodies* (screenRegistry ->
// backToSSOConfig -> propagateSize -> screenRegistry), regardless of whether the
// handler is an inline closure or a named function — the compiler does not care
// that the call only happens at runtime. So screenRegistry stays populated in
// init() (an assignment statement is exempt from that analysis). overlayRegistry
// has no such back handlers and so IS a plain var literal (see below).

// backToResourceType is the resource-list screen's esc target; it re-enters the
// type picker so the type list is reloaded for the current scope.
func backToResourceType(m *model) tea.Cmd {
	m.state = screenResourceType
	m.propagateSize()
	return m.resourceType.enter(m)
}

// backToResourceList is the resource-detail screen's esc target.
func backToResourceList(m *model) tea.Cmd {
	m.state = screenResourceList
	m.propagateSize()
	return nil
}

func backFromContextTable(m *model) tea.Cmd {
	next := screenResourceType
	if m.contextTableReturnSet {
		next = m.contextTableReturnState
	}
	m.contextTableReturnSet = false
	m.state = next
	m.overlay = overlayNone
	m.propagateSize()
	return nil
}

// screenRegistry is the single registration point for screens: adding a screen
// means adding one entry here (plus the struct field + constructor), collapsing
// the former parallel switches in updateScreen, activeBody, propagateSize, and
// goBack.
//
// Populated in init() rather than a var literal because its back handlers reach
// propagateSize, which reads this map — a static initialization cycle (see the
// note above the back handlers). An assignment statement sidesteps that.
var screenRegistry map[screen]screenEntry

func init() {
	screenRegistry = map[screen]screenEntry{
		screenDeviceAuth: {
			get: func(m *model) screenController { return &m.deviceAuth },
		},
		screenResourceType: {
			get: func(m *model) screenController { return &m.resourceType },
		},
		screenResourceList: {
			get:  func(m *model) screenController { return &m.resourceList },
			back: backToResourceType,
		},
		screenResourceDetail: {
			get:  func(m *model) screenController { return &m.resourceDtl },
			back: backToResourceList,
		},
		screenContextTable: {
			get:  func(m *model) screenController { return &m.contextTable },
			back: backFromContextTable,
		},
	}
}

// overlayRenderMode declares how an open overlay composes into the shell frame.
// It lives on the registry entry so registering an overlay decides its
// rendering too — there is no second dispatch to update in shell_view.go.
type overlayRenderMode int

const (
	// overlayRenderFullBody replaces the shell body with the overlay's view.
	overlayRenderFullBody overlayRenderMode = iota
	// overlayRenderPrompt renders the overlay as the command prompt line; the
	// body keeps showing the underlying screen. Entries with this mode must set
	// the prompt closure.
	overlayRenderPrompt
	// overlayRenderCenteredModal composites the overlay's view centered over
	// the underlying screen's body.
	overlayRenderCenteredModal
)

// overlayRegistry is the single registration point for overlays, collapsing the
// former switches in updateOverlay, the overlay arm of activeBody, overlayLabel,
// the overlay arm of textEntryFocused, and the render-mode/prompt dispatch in
// shellBody/shellPrompt/commandPromptVisible/shellStyles. Unlike screenRegistry
// it IS a plain var literal: its entries hold only closures over the passed
// model and no back handlers, so nothing in its initializer reaches a function
// that reads this var — no init cycle to dodge.
var overlayRegistry = map[overlayKind]overlayEntry{
	overlayTypePalette: {
		get:          func(m *model) screenController { return &m.resourceType },
		label:        "command",
		filterActive: func(m *model) bool { return m.resourceType.prompt.Focused() },
		render:       overlayRenderPrompt,
		prompt:       func(m *model) string { return m.resourceType.promptLine() },
	},
	overlayResourceFilter: {
		get:          func(m *model) screenController { return &m.resourceFilter },
		label:        "filter",
		filterActive: func(m *model) bool { return m.resourceFilter.prompt.Focused() },
		render:       overlayRenderPrompt,
		prompt:       func(m *model) string { return m.resourceFilter.promptLine() },
		promptBorder: func() string { return filterFrameColor },
	},
	overlayColumns: {
		get:   func(m *model) screenController { return &m.columnPicker },
		label: "columns",
		// filterActive nil: the column picker's Available filter does not suppress
		// global keys (matches the former textEntryFocused switch, which omitted
		// overlayColumns and fell through to false).
	},
	overlayGroupedErrors: {
		get:   func(m *model) screenController { return &m.groupedErrs },
		label: "listing errors",
		// filterActive nil: read-only table overlay with no text entry.
	},
	overlayDeleteError: {
		get:   func(m *model) screenController { return &m.deleteError },
		label: "delete error",
		// filterActive nil: fixed-choice prompt with no text entry.
	},
	overlayCreateTarget: {
		get:          func(m *model) screenController { return &m.createTarget },
		label:        "create target",
		filterActive: func(m *model) bool { return m.createTarget.list.SettingFilter() },
	},
	overlayContextTable: {
		get:          func(m *model) screenController { return &m.contextTable },
		label:        "scope",
		filterActive: func(m *model) bool { return m.contextTable.textEntryFocused() },
	},
	overlaySaveExport: {
		get:          func(m *model) screenController { return &m.saveExport },
		label:        "save/export",
		filterActive: func(m *model) bool { return m.saveExport.form.Focused(saveExportPathField) },
		render:       overlayRenderCenteredModal,
	},
	overlayPrefetchWarning: {
		get:   func(m *model) screenController { return &m.prefetchWarn },
		label: "prefetch warning",
		// filterActive nil: fixed-choice prompt with no text entry.
	},
	overlayConfirm: {
		get:   func(m *model) screenController { return &m.confirm },
		label: "confirm",
		// filterActive nil: a y/n modal with no text entry.
	},
	overlayError: {
		get:    func(m *model) screenController { return &m.errorModal },
		label:  "error",
		render: overlayRenderCenteredModal,
		// filterActive nil: read-only modal with no text entry.
	},
	overlayCredentialPrompt: {
		get:          func(m *model) screenController { return &m.credentialPrompt },
		label:        "credential",
		filterActive: func(m *model) bool { return m.credentialPrompt.textEntryFocused() },
	},
	overlayCredentialEncryption: {
		get:          func(m *model) screenController { return &m.encryptionPrompt },
		label:        "encryption",
		filterActive: func(m *model) bool { return m.encryptionPrompt.textEntryFocused() },
	},
}

// overlayEntry registers one modal picker layered over the resource browser. The
// picker structs may also back full-screen surfaces, so get points at the same
// field as the corresponding screenEntry. label feeds the header badge;
// filterActive reports whether a text-entry/filter is focused (nil when the
// overlay has no such input — e.g. the column picker, which deliberately does
// NOT suppress global keys while its Available filter is active, preserving
// prior behaviour). render declares frame composition (zero value: the overlay
// view replaces the body); prompt supplies the prompt line for
// overlayRenderPrompt entries; promptBorder optionally overrides the prompt
// border color while the overlay is open (a closure because theme application
// reassigns the package color vars at startup).
type overlayEntry struct {
	get          func(m *model) screenController
	label        string
	filterActive func(m *model) bool
	render       overlayRenderMode
	prompt       func(m *model) string
	promptBorder func() string
}
