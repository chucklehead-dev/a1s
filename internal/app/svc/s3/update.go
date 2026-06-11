package s3

import (
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// client is the resolved origin-scope S3 client for the open browser. It is set
// on OpenBrowser and read by every command factory; the cluster never holds
// *awsSession.
//
// It lives on the Component (not the screen) so the object viewer opened from
// the browser reuses the same scope-resolved client.

// OpenBrowser (re)opens the object browser for a bucket at root prefix: fresh
// generation, cleared state, and the first listing load. scopeLabel is the
// "<context> <region>" origin label; client is the origin-scope S3 client.
func (c *Component) OpenBrowser(h Host, bucket, scopeLabel string, client awsclient.S3Client) tea.Cmd {
	s := &c.Browser
	s.Gen++
	c.client = client
	s.Bucket = bucket
	s.ScopeLabel = scopeLabel
	s.prefixStack = nil
	s.session = c.Session
	s.reset()
	return tea.Batch(h.SetBusy(true), ListCmd(client, s.Gen, bucket, "", ""))
}

// UpdateBrowser handles a key press on the browser table. Navigation keys reach
// the table; enter drills folders, esc pops/closes, the mark keys toggle marks,
// and `/` toggles the filter prompt. Object row ACTIONS (y/o/Y/+/U/ctrl+s/
// ctrl+d) are dispatched app-side through the service registry, not here.
func (c *Component) UpdateBrowser(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Browser
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		// A write prompt (key/path entry or delete confirm) captures keys first.
		if c.Prompt.Active() {
			return c.handlePromptKey(h, msg)
		}
		return c.handleBrowserKey(h, msg)
	case ListResultMsg:
		return c.handleListResult(h, msg)
	case WriteResultMsg:
		return c.HandleWriteResult(h, msg)
	case ExportResultMsg:
		return c.HandleExportResult(h, msg)
	case PresignResultMsg:
		return c.HandlePresignResult(h, msg)
	default:
		_ = msg
	}
	var cmd tea.Cmd
	s.Tbl, cmd = s.Tbl.Update(msg)
	return cmd
}

// handlePromptKey routes a key to the open write prompt and acts on the resolved
// intent (submit -> run the AWS command, cancel -> close).
func (c *Component) handlePromptKey(h Host, msg tea.KeyPressMsg) tea.Cmd {
	switch c.Prompt.updatePrompt(msg) {
	case IntentSubmit:
		return c.ResolveSubmittedPrompt(h)
	case IntentCancel:
		c.Prompt.reset()
		h.SetStatus("")
		return nil
	default:
		return nil
	}
}

func (c *Component) handleBrowserKey(h Host, msg tea.KeyPressMsg) tea.Cmd {
	s := &c.Browser
	if s.filtering {
		return c.handleFilterKey(h, msg)
	}
	switch msg.String() {
	case "enter":
		return c.drillSelected(h)
	case "esc":
		return c.back(h)
	case "/":
		s.filtering = true
		return nil
	case "ctrl+r":
		return c.refresh(h)
	}
	if isMarkKey(msg) {
		s.toggleMark()
		return nil
	}
	if isClearMarksKey(msg) {
		s.clearMarks()
		return nil
	}
	var cmd tea.Cmd
	s.Tbl, cmd = s.Tbl.Update(msg)
	return cmd
}

// handleFilterKey edits the live `/` filter; enter commits, esc clears+closes.
func (c *Component) handleFilterKey(h Host, msg tea.KeyPressMsg) tea.Cmd {
	s := &c.Browser
	switch msg.String() {
	case "enter":
		s.filtering = false
		s.rebuildRows()
	case "esc":
		s.filtering = false
		s.filter = ""
		s.rebuildRows()
	case "backspace":
		if s.filter != "" {
			s.filter = s.filter[:len(s.filter)-1]
			s.rebuildRows()
		}
	default:
		if t := msg.Text; t != "" {
			s.filter += t
			s.rebuildRows()
		}
	}
	return nil
}

// drillSelected drills into the selected folder; on an object row it is a no-op
// (object open is the `o` action).
func (c *Component) drillSelected(h Host) tea.Cmd {
	s := &c.Browser
	e, ok := s.SelectedEntry()
	if !ok || !e.IsPrefix {
		return nil
	}
	s.Gen++
	s.pushPrefix(e.Key)
	s.reset()
	return tea.Batch(h.SetBusy(true), ListCmd(c.client, s.Gen, s.Bucket, s.ActivePrefix(), ""))
}

// back pops one prefix segment and re-lists; at root it closes the surface.
func (c *Component) back(h Host) tea.Cmd {
	s := &c.Browser
	if !s.popPrefix() {
		c.CloseBrowser(h)
		return nil
	}
	s.Gen++
	s.reset()
	return tea.Batch(h.SetBusy(true), ListCmd(c.client, s.Gen, s.Bucket, s.ActivePrefix(), ""))
}

// refresh re-lists the active prefix from scratch under a new generation.
func (c *Component) refresh(h Host) tea.Cmd {
	s := &c.Browser
	s.Gen++
	s.reset()
	return tea.Batch(h.SetBusy(true), ListCmd(c.client, s.Gen, s.Bucket, s.ActivePrefix(), ""))
}

// CloseBrowser closes the browser surface and strands in-flight loads (gen bump).
func (c *Component) CloseBrowser(h Host) {
	c.Browser.Gen++
	c.client = nil
	h.CloseS3Browser()
}

func (c *Component) handleListResult(h Host, msg ListResultMsg) tea.Cmd {
	s := &c.Browser
	if msg.Gen != s.Gen {
		return nil // stale: surface closed / re-listed since this load began
	}
	busy := h.SetBusy(false)
	if msg.Err != nil {
		s.Loading = false
		s.Err = msg.Err.Error()
		h.ShowS3Error("S3 listing failed", "ListObjectsV2", s.Bucket, s.ActivePrefix(), msg.Err)
		return busy
	}
	s.Err = ""
	s.applyPage(msg.Page)
	// Auto-page the next continuation so the table fills (bounded by S3's 1000
	// keys/page; the table itself caps what is shown).
	if s.nextToken != "" {
		return tea.Batch(busy, ListCmd(c.client, s.Gen, s.Bucket, s.ActivePrefix(), s.nextToken))
	}
	return busy
}

// FilterFocused reports whether the `/` filter prompt is capturing input, so the
// shell suppresses global single-char hotkeys while filtering.
func (c *Component) FilterFocused() bool { return c.Browser.filtering }

// TextEntryFocused reports whether ANY of the browser's text inputs (the `/`
// filter or an open key/path write prompt) is capturing keystrokes, so the
// shell suppresses global single-char hotkeys. The delete-confirm prompt is a
// y/n modal (no text entry) and is excluded.
func (c *Component) TextEntryFocused() bool {
	return c.Browser.filtering || c.Prompt.TextEntryFocused()
}

// SetBrowserSize sizes the browser table and the write prompt together.
func (c *Component) SetBrowserSize(w, h int) {
	c.Browser.SetSize(w, h)
	c.Prompt.SetSize(w, h)
}

// isMarkKey / isClearMarksKey mirror the resource-list mark vocabulary (space /
// ctrl+\) so marking behaves identically in the object browser.
func isMarkKey(msg tea.KeyPressMsg) bool {
	k := msg.Key()
	if k.Mod != 0 {
		return false
	}
	return k.Code == tea.KeySpace || msg.String() == "space" || msg.String() == " "
}

func isClearMarksKey(msg tea.KeyPressMsg) bool {
	k := msg.Key()
	return k.Code == '\\' && k.Mod == tea.ModCtrl
}
