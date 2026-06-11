package s3

import (
	"path"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Write-prompt flow. The app gathers the editor body / picked file path through
// its own $EDITOR + filepicker round-trips, then hands the result here to name
// the key (or confirm the delete). ResolveWritePrompt turns a committed prompt
// into the AWS command. This keeps the editor/filepicker effects app-side and
// the surface state (the prompt) in the cluster.

// BeginNewObjectKey opens the key prompt for a new $EDITOR-authored object,
// prefilling the key with the active prefix and any sentinel-declared key the
// editor body carried (editor key-precedent).
func (c *Component) BeginNewObjectKey(body []byte) tea.Cmd {
	suggestion := c.Browser.ActivePrefix()
	if declared := keyFromEditorBody(body); declared != "" {
		suggestion = c.Browser.ActivePrefix() + declared
	}
	cmd := c.Prompt.openKeyPrompt(PromptNewObjectKey, "new object key:", suggestion)
	c.Prompt.payload = body
	return cmd
}

// BeginUploadKey opens the key prompt for an uploaded local file, prefilling the
// key with the active prefix + the file's basename.
func (c *Component) BeginUploadKey(localPath string) tea.Cmd {
	suggestion := c.Browser.ActivePrefix() + path.Base(localPath)
	cmd := c.Prompt.openKeyPrompt(PromptUploadKey, "upload as key:", suggestion)
	c.Prompt.srcPath = localPath
	return cmd
}

// BeginExportPath opens the path prompt for a single-object export, prefilling
// with the object's basename (the typed filename wins on submit).
func (c *Component) BeginExportPath() (tea.Cmd, bool) {
	key, ok := c.SelectedObjectKey()
	if !ok {
		return nil, false
	}
	cmd := c.Prompt.openKeyPrompt(PromptExportPath, "export to path:", path.Base(key))
	c.Prompt.objKey = key
	return cmd, true
}

// BeginDeleteConfirm opens the y/n delete confirmation over the marked keys.
func (c *Component) BeginDeleteConfirm() bool {
	keys := c.Browser.MarkedKeys()
	if len(keys) == 0 {
		return false
	}
	c.Prompt.openConfirm("delete " + pluralN(len(keys), "object") + "?")
	return true
}

// UpdatePrompt feeds a key to the open prompt, returning the resolved intent.
func (c *Component) UpdatePrompt(msg tea.KeyPressMsg) PromptIntent {
	return c.Prompt.updatePrompt(msg)
}

// PromptActive reports whether a write prompt is open.
func (c *Component) PromptActive() bool { return c.Prompt.Active() }

// PromptTextEntryFocused reports whether the open prompt captures keystrokes.
func (c *Component) PromptTextEntryFocused() bool { return c.Prompt.TextEntryFocused() }

// CancelPrompt closes the prompt without acting.
func (c *Component) CancelPrompt() { c.Prompt.reset() }

// ResolveSubmittedPrompt turns a committed prompt into the AWS command and
// closes the prompt. h provides the busy/status seams.
func (c *Component) ResolveSubmittedPrompt(h Host) tea.Cmd {
	p := &c.Prompt
	switch p.Kind {
	case PromptNewObjectKey:
		key := normalizeKey(p.Value())
		body := p.payload
		p.reset()
		if key == "" {
			h.SetStatus("⚠ object key is required")
			return nil
		}
		return c.PutObject(h, key, body)
	case PromptUploadKey:
		key := normalizeKey(p.Value())
		src := p.srcPath
		p.reset()
		if key == "" {
			h.SetStatus("⚠ object key is required")
			return nil
		}
		return c.Upload(h, key, src)
	case PromptExportPath:
		dest := normalizeKey(p.Value())
		key := p.objKey
		p.reset()
		if dest == "" {
			h.SetStatus("⚠ export path is required")
			return nil
		}
		return c.exportSingle(h, key, dest)
	case PromptDeleteConfirm:
		p.reset()
		cmd, _ := c.DeleteMarked(h)
		return cmd
	default:
		p.reset()
		return nil
	}
}

// exportSingle writes one object's bytes to dest (the typed filename wins). It
// GETs the object and writes it to the local path.
func (c *Component) exportSingle(h Host, key, dest string) tea.Cmd {
	return tea.Batch(h.SetBusy(true), ExportObjectCmd(c.client, c.Browser.Gen, c.Browser.Bucket, key, dest))
}

// keyFromEditorBody extracts a sentinel-declared key from an editor buffer's
// first line: a leading "# key: <name>" comment (editor key-precedent). Returns
// "" when no sentinel is present so the prompt falls back to the prefix.
func keyFromEditorBody(body []byte) string {
	first := strings.SplitN(string(body), "\n", 2)[0]
	first = strings.TrimSpace(first)
	const sentinel = "# key:"
	if strings.HasPrefix(strings.ToLower(first), sentinel) {
		return strings.TrimSpace(first[len(sentinel):])
	}
	return ""
}

// NewObjectTemplate is the seed buffer for a `+` new object: a sentinel key
// comment the operator can fill, plus an empty body. The editor key-precedent
// reads the sentinel back to prefill the key prompt.
func NewObjectTemplate() string {
	return "# key: \n"
}

func pluralN(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}
