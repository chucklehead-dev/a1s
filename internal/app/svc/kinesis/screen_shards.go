package kinesis

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// Pane-local key bindings for the shard table overlay.
var (
	ShardMarkKey = key.NewBinding(
		key.WithKeys("space"),
		key.WithHelp("space", "mark shard"),
	)
	ShardTailKey = key.NewBinding(
		key.WithKeys("enter"),
		key.WithHelp("enter", "tail marked/selected"),
	)
	ShardLatestKey = key.NewBinding(
		key.WithKeys("L"),
		key.WithHelp("L", "LATEST (default)"),
	)
	ShardTrimKey = key.NewBinding(
		key.WithKeys("t"),
		key.WithHelp("t", "TRIM_HORIZON"),
	)
)

// OpenShardTable opens the shard table overlay for the named stream, bumping
// the table generation and issuing a ListShards command.
func (c *Component) OpenShardTable(h Host, client awsclient.KinesisShardLister, streamName string) tea.Cmd {
	t := &c.Table
	t.Gen++
	t.StreamName = streamName
	t.Shards = nil
	t.Cursor = 0
	t.Loading = true
	t.Err = ""
	t.IteratorType = awsclient.KinesisIteratorTypeLatest
	t.AfterSequence = ""
	return tea.Batch(h.SetBusy(true), ListShards(client, streamName, t.Gen))
}

// CloseShardTable closes the overlay and strands any in-flight loads.
func (c *Component) CloseShardTable(h Host) {
	c.Table.Gen++
	c.Table.Shards = nil
	c.Table.Loading = false
	h.CloseKinesisOverlay()
}

// HandleShards applies a ListShards result, stale-guarded by generation.
func (c *Component) HandleShards(h Host, msg ShardsMsg) tea.Cmd {
	t := &c.Table
	if msg.Gen != t.Gen {
		return nil
	}
	t.Loading = false
	cmd := h.SetBusy(false)
	if msg.Err != nil {
		t.Err = awserror.Format(msg.Err)
		return cmd
	}
	t.Shards = make([]ShardRef, 0, len(msg.Shards))
	for _, s := range msg.Shards {
		t.Shards = append(t.Shards, ShardRef{
			ShardID:       s.ShardID,
			ParentShardID: s.ParentShardID,
		})
	}
	if t.Cursor >= len(t.Shards) {
		t.Cursor = 0
	}
	return cmd
}

// UpdateShardTable drives the shard table key handler.
func (c *Component) UpdateShardTable(h Host, msg tea.Msg) (tea.Cmd, bool) {
	t := &c.Table
	km := c.Session.Keys

	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil, false
	}

	switch {
	case key.Matches(keyMsg, km.Up):
		t.MoveCursor(-1)
		return nil, true
	case key.Matches(keyMsg, km.Down):
		t.MoveCursor(1)
		return nil, true
	case key.Matches(keyMsg, ShardMarkKey):
		t.ToggleMark()
		return nil, true
	case key.Matches(keyMsg, ShardLatestKey):
		t.IteratorType = awsclient.KinesisIteratorTypeLatest
		return nil, true
	case key.Matches(keyMsg, ShardTrimKey):
		t.IteratorType = awsclient.KinesisIteratorTypeTrimHorizon
		return nil, true
	case key.Matches(keyMsg, ShardTailKey):
		// Tail action: caller must handle (needs access to streams component).
		return nil, false // let the caller's dispatchKinesis handle it
	case key.Matches(keyMsg, km.Back):
		c.CloseShardTable(h)
		return nil, true
	}
	return nil, false
}

// ShardTableView renders the shard table overlay. Returns a styled string.
func (c *Component) ShardTableView() string {
	t := &c.Table
	styles := c.Session.Styles

	header := styles.Accent.Render(fmt.Sprintf("shards(%s)", t.StreamName))
	iterLabel := fmt.Sprintf("  iterator: %s", string(t.IteratorType))
	header += styles.Dim.Render(iterLabel)
	if t.Loading {
		header += "  " + styles.Dim.Render("loading…")
	}

	if t.Err != "" {
		return lipgloss.JoinVertical(lipgloss.Left,
			header,
			styles.Err.Render("⚠ could not list shards:\n\n"+t.Err))
	}

	if len(t.Shards) == 0 && !t.Loading {
		body := styles.Dim.Render("no shards (stream may be empty or inactive)")
		return lipgloss.JoinVertical(lipgloss.Left, header, body)
	}

	var rows []string
	for i, s := range t.Shards {
		cursor := "  "
		if i == t.Cursor {
			cursor = styles.Accent.Render("> ")
		}
		mark := "[ ]"
		if s.Marked {
			mark = styles.Accent.Render("[x]")
		}
		label := s.ShardID
		if s.ParentShardID != "" {
			label += styles.Dim.Render(" ← " + s.ParentShardID)
		}
		rows = append(rows, cursor+mark+" "+label)
	}
	body := strings.Join(rows, "\n")

	footer := styles.Dim.Render("space=mark  enter=tail  t=TRIM_HORIZON  L=LATEST  esc=close")

	return lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
}

// ShardTableHelpBindings returns the live key bindings for the shard table.
func (c *Component) ShardTableHelpBindings() []key.Binding {
	km := c.Session.Keys
	return []key.Binding{km.Up, km.Down, ShardMarkKey, ShardTailKey, km.Back}
}

// SurfaceHelpRows returns the documented keys for the Kinesis in-surface
// experience: shard table overlay keys and stream-pane keys (follow, decode).
// These are sourced from the same bindings the dispatch actually matches, so
// the fullscreen help screen never drifts from the real keys. Catalog-style:
// returns the full documented set regardless of current phase (both shard-table
// and pane keys are always documented).
func SurfaceHelpRows(km appkeys.Map) []appkeys.HelpRow {
	produce := km.Produce.Help().Key // tracks a rebind
	return []appkeys.HelpRow{
		appkeys.BindingHelpRow(ShardMarkKey, "in the shard table"),
		appkeys.BindingHelpRow(ShardLatestKey),
		appkeys.BindingHelpRow(ShardTrimKey),
		// FollowKey is defined in internal/app/streams; document it here by
		// value so kinesis does not import streams (that package imports
		// source_kinesis.go which imports the kinesis svc — a cycle).
		// The follow binding is fixed ("f") and stream-pane global.
		{Key: "f", Desc: "follow", Note: "live follow, in the stream pane"},
		{Key: "d", Desc: "decode record body"},
		{Key: produce, Desc: "produce a record"},
		{Key: km.Save.Help().Key, Desc: "save record body to a file"},
		{Key: "U", Desc: "produce a record from a file"},
	}
}

// ApplyStyles propagates updated Styles into the session (called by the root
// model's applyStyles funnel whenever the palette changes).
func (c *Component) ApplyStyles(s theme.Styles) {
	c.Session.Styles = s
}
