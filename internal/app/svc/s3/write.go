package s3

import (
	"strconv"

	tea "charm.land/bubbletea/v2"
)

// Write entry points. These build the AWS commands from the browser selection +
// marks using the resolved origin-scope client; the app owns the editor /
// filepicker / confirm UI that gathers their inputs (the cluster Host stays
// small). Each returns the command and whether it applies (so app dispatch can
// fall through on a no-op).

// Bucket is the open browser's bucket name.
func (c *Component) Bucket() string { return c.Browser.Bucket }

// ActivePrefix is the open browser's active prefix (the key prefix new objects
// land under and the breadcrumb root for the editor key prompt).
func (c *Component) ActivePrefix() string { return c.Browser.ActivePrefix() }

// Gen is the browser's current generation, attached to a write command so a
// result arriving after the surface moved on is dropped.
func (c *Component) Gen() int { return c.Browser.Gen }

// MarkedKeys are the marked object keys (sorted) for batch delete / multi-export.
func (c *Component) MarkedKeys() []string { return c.Browser.MarkedKeys() }

// SelectedObjectKey returns the selected object's full key and true, or "" and
// false on a folder row / no selection.
func (c *Component) SelectedObjectKey() (string, bool) {
	e, ok := c.Browser.SelectedEntry()
	if !ok || e.IsPrefix {
		return "", false
	}
	return e.Key, true
}

// PutObject builds the PutObject command for a new object (the `+` editor flow):
// the editor body bytes under the operator-chosen key.
func (c *Component) PutObject(h Host, key string, body []byte) tea.Cmd {
	return tea.Batch(h.SetBusy(true), PutObjectCmd(c.client, c.Browser.Gen, c.Browser.Bucket, key, body))
}

// Upload builds the upload command for a local file under key (the `U`
// filepicker flow). Large files use the multipart family.
func (c *Component) Upload(h Host, key, localPath string) tea.Cmd {
	return tea.Batch(h.SetBusy(true), UploadCmd(c.client, c.Browser.Gen, c.Browser.Bucket, key, localPath))
}

// DeleteMarked builds the batch DeleteObjects command for the marked keys (the
// `ctrl+d` flow). A no-op (nil, false) with nothing marked.
func (c *Component) DeleteMarked(h Host) (tea.Cmd, bool) {
	keys := c.Browser.MarkedKeys()
	if len(keys) == 0 {
		return nil, false
	}
	return tea.Batch(h.SetBusy(true), DeleteMarkedCmd(c.client, c.Browser.Gen, c.Browser.Bucket, keys)), true
}

// HandleWriteResult applies a write outcome: status + a re-list of the active
// prefix on success (so the new/deleted objects appear), gen-guarded.
func (c *Component) HandleWriteResult(h Host, msg WriteResultMsg) tea.Cmd {
	s := &c.Browser
	if msg.Gen != s.Gen {
		return nil
	}
	busy := h.SetBusy(false)
	if msg.Err != nil {
		h.ShowS3Error(writeErrorTitle(msg.Op), writeOpName(msg.Op), msg.Bucket, s.ActivePrefix(), msg.Err)
		return busy
	}
	h.SetStatus(writeSuccessStatus(msg))
	if msg.Op == OpDeleteMarked {
		s.clearMarks()
	}
	// Re-list under a new generation so the listing reflects the write.
	s.Gen++
	s.reset()
	return tea.Batch(busy, ListCmd(c.client, s.Gen, s.Bucket, s.ActivePrefix(), ""))
}

// HandleExportResult applies a single-object export outcome (gen-guarded).
func (c *Component) HandleExportResult(h Host, msg ExportResultMsg) tea.Cmd {
	if msg.Gen != c.Browser.Gen {
		return nil
	}
	busy := h.SetBusy(false)
	if msg.Err != nil {
		h.ShowS3Error("Export failed", "GetObject", c.Browser.Bucket, c.Browser.ActivePrefix(), msg.Err)
		return busy
	}
	h.SetStatus("exported " + msg.Key + " to " + msg.Dest)
	return busy
}

func writeOpName(op WriteOp) string {
	switch op {
	case OpPutObject:
		return "PutObject"
	case OpUpload:
		return "Upload"
	case OpDeleteMarked:
		return "DeleteObjects"
	default:
		return "S3Write"
	}
}

func writeErrorTitle(op WriteOp) string {
	switch op {
	case OpPutObject:
		return "Could not create object"
	case OpUpload:
		return "Upload failed"
	case OpDeleteMarked:
		return "Delete failed"
	default:
		return "S3 write failed"
	}
}

func writeSuccessStatus(msg WriteResultMsg) string {
	switch msg.Op {
	case OpPutObject:
		return "object created"
	case OpUpload:
		return "uploaded 1 object"
	case OpDeleteMarked:
		return pluralizeDeleted(msg.N)
	default:
		return "done"
	}
}

func pluralizeDeleted(n int) string {
	if n == 1 {
		return "deleted 1 object"
	}
	return "deleted " + strconv.Itoa(n) + " objects"
}
