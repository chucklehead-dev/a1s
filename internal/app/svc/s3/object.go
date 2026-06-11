package s3

import (
	tea "charm.land/bubbletea/v2"
)

// OpenObject opens the read-only viewer for the selected object: a fresh view
// generation, the size-capped fetch, and the content sniff. A no-op on a folder
// row or with no selection. Returns the open command and whether a viewer was
// opened (so the app flips the overlay only when it should).
func (c *Component) OpenObject(h Host) (tea.Cmd, bool) {
	s := &c.Browser
	e, ok := s.SelectedEntry()
	if !ok || e.IsPrefix {
		return nil, false
	}
	v := &c.View
	v.Gen++
	v.Bucket = s.Bucket
	v.Key = e.Key
	v.ContentType = ""
	v.Size = e.Size
	v.Render = RenderText
	v.MaxBytes = c.Session.MaxViewBytes
	v.styles = c.Session.Styles
	v.Loading = true
	v.Err = ""
	v.setBody("")
	return tea.Batch(h.SetBusy(true), OpenObjectCmd(c.client, v.Gen, s.Bucket, e.Key, c.Session.MaxViewBytes)), true
}

// OpenProps opens the props/metadata detail (the `y` action) for the selected
// object: a HeadObject rendered as a metadata block in the viewer. A no-op on a
// folder row / no selection.
func (c *Component) OpenProps(h Host) (tea.Cmd, bool) {
	s := &c.Browser
	e, ok := s.SelectedEntry()
	if !ok || e.IsPrefix {
		return nil, false
	}
	v := &c.View
	v.Gen++
	v.Bucket = s.Bucket
	v.Key = e.Key
	v.ContentType = ""
	v.Size = e.Size
	v.Render = RenderText
	v.MaxBytes = c.Session.MaxViewBytes
	v.styles = c.Session.Styles
	v.Loading = true
	v.Err = ""
	v.setBody("")
	return tea.Batch(h.SetBusy(true), HeadCmd(c.client, v.Gen, s.Bucket, e.Key)), true
}

// UpdateObject handles a key/message for the open object viewer. esc closes it;
// the viewport handles scroll keys; ObjectResultMsg / HeadResultMsg install the
// fetched body.
func (c *Component) UpdateObject(h Host, msg tea.Msg) tea.Cmd {
	v := &c.View
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if msg.String() == "esc" {
			v.Gen++ // strand any in-flight fetch
			h.CloseS3Object()
			return nil
		}
		var cmd tea.Cmd
		v.vp, cmd = v.vp.Update(msg)
		return cmd
	case ObjectResultMsg:
		return c.handleObjectResult(h, msg)
	case HeadResultMsg:
		return c.handleHeadResult(h, msg)
	default:
		var cmd tea.Cmd
		v.vp, cmd = v.vp.Update(msg)
		return cmd
	}
}

func (c *Component) handleHeadResult(h Host, msg HeadResultMsg) tea.Cmd {
	v := &c.View
	if msg.Gen != v.Gen {
		return nil
	}
	busy := h.SetBusy(false)
	v.Loading = false
	if msg.Err != nil {
		v.Err = msg.Err.Error()
		h.ShowS3Error("Could not read object metadata", "HeadObject", v.Bucket, msg.Key, msg.Err)
		return busy
	}
	v.Err = ""
	v.ContentType = msg.Metadata.ContentType
	v.Size = msg.Metadata.ContentLength
	v.Render = RenderText
	v.setBody(formatMetadata(msg.Metadata))
	return busy
}

func (c *Component) handleObjectResult(h Host, msg ObjectResultMsg) tea.Cmd {
	v := &c.View
	if msg.Gen != v.Gen {
		return nil // stale: viewer closed / reopened since this fetch began
	}
	busy := h.SetBusy(false)
	v.Loading = false
	if msg.Err != nil {
		v.Err = msg.Err.Error()
		h.ShowS3Error("Could not open object", "GetObject", v.Bucket, msg.Key, msg.Err)
		return busy
	}
	v.Err = ""
	v.ContentType = msg.ContentType
	v.Size = msg.Size
	v.Render = msg.Render
	if msg.Render != RenderRefused {
		v.setBody(renderBody(msg.Render, msg.Body))
	}
	return busy
}

// CopyPresignedURL signs a presigned GET URL for the selected object and copies
// it to the clipboard. A no-op on a folder row or with no selection. Returns the
// command and whether it ran (so the app's dispatch reports handled correctly).
func (c *Component) CopyPresignedURL(h Host) (tea.Cmd, bool) {
	s := &c.Browser
	e, ok := s.SelectedEntry()
	if !ok || e.IsPrefix {
		return nil, false
	}
	return PresignCmd(c.client, s.Gen, s.Bucket, e.Key), true
}

// HandlePresignResult copies the signed URL to the clipboard (gen-guarded). The
// app routes PresignResultMsg here.
func (c *Component) HandlePresignResult(h Host, msg PresignResultMsg) tea.Cmd {
	if msg.Gen != c.Browser.Gen {
		return nil
	}
	if msg.Err != nil {
		h.ShowS3Error("Could not presign object", "PresignGetObject", c.Browser.Bucket, msg.Key, msg.Err)
		return nil
	}
	h.SetStatus("presigned URL copied (valid " + PresignExpiry.String() + ")")
	return h.CopyToClipboard(msg.URL)
}
