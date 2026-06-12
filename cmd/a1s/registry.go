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

type helpLayoutController interface {
	helpLayout(m *model) helpLayout
}

// Compile-time assertions that every screen/overlay struct satisfies
// screenController, so a forgotten method fails the build here rather than
// surfacing as a missing controller at registry lookup.
var (
	_ screenController = (*resourceTypeScreen)(nil)
	_ screenController = (*groupedErrorsScreen)(nil)
	_ screenController = (*errorModalScreen)(nil)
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
	if s, ok := m.contextTableReturn.consume(); ok {
		next = s
	}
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
		screenResourceType: {
			get: func(m *model) screenController { return &m.resourceType },
		},
		screenResourceList: {
			get:  func(m *model) screenController { return listScreenAdapter{m} },
			back: backToResourceType,
		},
		screenResourceDetail: {
			get:  func(m *model) screenController { return detailScreenAdapter{m} },
			back: backToResourceList,
		},
		screenContextTable: {
			get:  func(m *model) screenController { return contextTableAdapter{m} },
			back: backFromContextTable,
		},
		screenS3Browser: {
			get:  func(m *model) screenController { return s3BrowserAdapter{m} },
			back: backFromS3Browser,
		},
	}
}

// backFromS3Browser is the S3 browser screen's esc target: the cluster pops one
// prefix segment (re-listing) or, at root, closes back to the bucket resource
// list. The browser owns the prefix-stack/crumb logic, so esc routes through it
// rather than unconditionally returning to the list.
func backFromS3Browser(m *model) tea.Cmd {
	return m.s3.UpdateBrowser(m, escKeyMsg())
}

// escKeyMsg builds the esc KeyPressMsg the back handler feeds the browser.
func escKeyMsg() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: tea.KeyEscape}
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
		prompt:       func(m *model) string { return m.resourceType.promptLine(m) },
	},
	overlayResourceFilter: {
		get:          func(m *model) screenController { return filterScreenAdapter{m} },
		label:        "filter",
		filterActive: func(m *model) bool { return m.browse.Filter.Focused() },
		render:       overlayRenderPrompt,
		prompt:       func(m *model) string { return m.browse.Filter.PromptLine() },
		promptBorder: func(m *model) string { return m.styles.FilterFrame },
	},
	overlayColumns: {
		get:   func(m *model) screenController { return columnPickerAdapter{m} },
		label: "columns",
		// filterActive: typing in the tag-key form must not trigger global
		// single-char hotkeys ('?' help, etc.). The picker's table itself has
		// no text entry, so outside the tag form this stays false.
		filterActive: func(m *model) bool { return m.browse.Columns.TextEntryFocused() },
		render:       overlayRenderCenteredModal,
	},
	overlayGroupedErrors: {
		get:   func(m *model) screenController { return &m.groupedErrs },
		label: "listing errors",
		// filterActive nil: read-only table overlay with no text entry.
	},
	overlayDeleteError: {
		get:   func(m *model) screenController { return deleteErrorAdapter{m} },
		label: "delete error",
		// filterActive nil: fixed-choice prompt with no text entry.
	},
	overlayCreateTarget: {
		get:          func(m *model) screenController { return createTargetAdapter{m} },
		label:        "create target",
		filterActive: func(m *model) bool { return m.mutate.CreateTarget.SettingFilter() },
	},
	overlayContextTable: {
		get:          func(m *model) screenController { return contextTableAdapter{m} },
		label:        "scope",
		filterActive: func(m *model) bool { return m.contexts.TableTextEntryFocused() },
	},
	overlaySaveExport: {
		get:          func(m *model) screenController { return saveExportAdapter{m} },
		label:        "save/export",
		filterActive: func(m *model) bool { return m.mutate.SaveExport.TextEntryFocused() },
		render:       overlayRenderCenteredModal,
	},
	overlayPrefetchWarning: {
		get:   func(m *model) screenController { return prefetchWarningAdapter{m} },
		label: "prefetch warning",
		// filterActive nil: fixed-choice prompt with no text entry.
	},
	overlayConfirm: {
		get:   func(m *model) screenController { return confirmAdapter{m} },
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
		get:          func(m *model) screenController { return credentialPromptAdapter{m} },
		label:        "credential",
		filterActive: func(m *model) bool { return m.contexts.CredentialPromptTextEntryFocused() },
	},
	overlayCredentialEncryption: {
		get:          func(m *model) screenController { return credentialEncryptionAdapter{m} },
		label:        "encryption",
		filterActive: func(m *model) bool { return m.contexts.Encryption.TextEntryFocused() },
	},
	overlayRelated: {
		get:    func(m *model) screenController { return &m.related },
		label:  "related",
		render: overlayRenderCenteredModal,
		// filterActive nil: read-only table overlay with no text entry.
	},
	overlayPeek: {
		get:   func(m *model) screenController { return peekAdapter{m} },
		label: "peek",
		// The peeked detail screen carries the inline `/` search input.
		filterActive: func(m *model) bool {
			top := m.peekTop()
			return top != nil && top.detail.SearchFocused()
		},
	},
	overlayEventStream: {
		get:   func(m *model) screenController { return streamsPaneAdapter{m} },
		label: "events",
		filterActive: func(m *model) bool {
			return m.streams.Pane.FilterFocused() || m.streams.Pane.SaveFocused()
		},
	},
	overlayMetrics: {
		get:   func(m *model) screenController { return metricsPaneAdapter{m} },
		label: "metrics",
		// filterActive nil: the metrics pane has no text entry.
	},
	overlayTagEditor: {
		get:          func(m *model) screenController { return tagEditorAdapter{m} },
		label:        "tags",
		filterActive: func(m *model) bool { return m.mutate.TagEditor.TextEntryFocused() },
	},
	overlaySession: {
		get:   func(m *model) screenController { return sessionModalAdapter{m} },
		label: "session",
		// filterActive: typing in the port-forward form must not trigger
		// global single-char hotkeys.
		filterActive: func(m *model) bool { return m.sessions.Modal.TextEntryFocused() },
		render:       overlayRenderCenteredModal,
	},
	overlayInvoke: {
		get:    func(m *model) screenController { return invokeModalAdapter{m} },
		label:  "invoke",
		render: overlayRenderCenteredModal,
		// filterActive nil: the invoke modal has no text-entry inputs.
	},
	overlayKinesisShards: {
		get:   func(m *model) screenController { return kinesisShardAdapter{m} },
		label: "shards",
		// filterActive nil: no text-entry inputs in the shard table.
	},
	overlayS3Object: {
		get:    func(m *model) screenController { return s3ObjectAdapter{m} },
		label:  "object",
		render: overlayRenderCenteredModal,
		// filterActive nil: the object viewer has no text entry.
	},
	overlayS3FilePicker: {
		get:    func(m *model) screenController { return s3FilePickerAdapter{m} },
		label:  "upload",
		render: overlayRenderCenteredModal,
		// filterActive: the filepicker navigates with single chars; suppress
		// global hotkeys while it is open.
		filterActive: func(m *model) bool { return m.s3Write.picker != nil },
	},
	overlayHelp: {
		get:    func(m *model) screenController { return &m.helpOverlay },
		label:  "help",
		render: overlayRenderFullBody,
		// filterActive nil: read-only viewport, no text entry.
	},
	overlayDynamo: {
		get:   func(m *model) screenController { return dynamoAdapter{m} },
		label: "dynamodb",
		// filterActive: typing in the query form must not trigger global single-char
		// hotkeys.
		filterActive: func(m *model) bool { return m.dynamoViewer.TextEntryFocused() },
		render:       overlayRenderFullBody,
	},
	overlaySQSPoll: {
		get:    func(m *model) screenController { return sqsPollModalAdapter{m} },
		label:  "sqs poll",
		render: overlayRenderCenteredModal,
		// filterActive: typing in the poll form must not trigger global
		// single-char hotkeys while the operator is filling in parameters.
		filterActive: func(m *model) bool { return m.sqsPoll.Poll.Focused() },
	},
	overlaySecretsReveal: {
		get:    func(m *model) screenController { return secretsRevealModalAdapter{m} },
		label:  "secret reveal",
		render: overlayRenderCenteredModal,
		// filterActive: the reveal surface has no text inputs, so global
		// hotkeys are never suppressed.
		filterActive: func(m *model) bool { return m.secretsReveal.Reveal.Focused() },
	},
	overlaySNSPublish: {
		get:    func(m *model) screenController { return snsPublishAdapter{m} },
		label:  "sns publish",
		render: overlayRenderCenteredModal,
		// filterActive: typing in the publish parameter form must not trigger
		// global single-char hotkeys while the operator is filling in parameters.
		filterActive: func(m *model) bool { return m.snsPublish.Publish.Focused() },
	},
	// --- ECS exec ---
	overlayECSExec: {
		get:    func(m *model) screenController { return ecsExecModalAdapter{m} },
		label:  "ecs exec",
		render: overlayRenderCenteredModal,
		// filterActive nil: no text-entry inputs in the ECS exec modal.
	},
	// --- end ECS exec ---
	overlayFilePicker: {
		get:    func(m *model) screenController { return filePickerAdapter{m} },
		label:  "produce from file",
		render: overlayRenderCenteredModal,
		// filterActive: the filepicker navigates with single chars; suppress
		// global hotkeys while it is open (mirrors overlayS3FilePicker).
		filterActive: func(m *model) bool { return m.filePicker.picker != nil },
	},
	// --- EKS handoff ---
	overlayEKS: {
		get:    func(m *model) screenController { return eksModalAdapter{m} },
		label:  "k9s handoff",
		render: overlayRenderCenteredModal,
		// filterActive nil: no text-entry inputs in the EKS handoff modal.
	},
	// --- end EKS handoff ---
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
// border color while the overlay is open (read from the passed model's
// Styles value, the single style source).
type overlayEntry struct {
	get          func(m *model) screenController
	label        string
	filterActive func(m *model) bool
	render       overlayRenderMode
	prompt       func(m *model) string
	promptBorder func(m *model) string
}
