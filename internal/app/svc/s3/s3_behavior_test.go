package s3

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// findMsg runs cmd (drilling through tea.Batch) and returns the first message
// of type T it produces. Commands are run synchronously; this is a pure-state
// test so no program loop runs.
func findMsg[T tea.Msg](t *testing.T, cmd tea.Cmd) T {
	t.Helper()
	var zero T
	for _, m := range flattenCmd(cmd) {
		if typed, ok := m.(T); ok {
			return typed
		}
	}
	t.Fatalf("no message of expected type produced")
	return zero
}

func flattenCmd(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, flattenCmd(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

// driveListRoot opens the browser and feeds back its (auto-paged) list results
// until the listing settles, returning the component + host in a loaded state.
func driveListRoot(t *testing.T, c *Component, h *fakeHost, fake *fakeS3) {
	t.Helper()
	cmd := c.OpenBrowser(h, "demo-bucket", "demo us-east-1", fake)
	for _, m := range flattenCmd(cmd) {
		if lr, ok := m.(ListResultMsg); ok {
			c.UpdateBrowser(h, lr)
		}
	}
}

func TestPrefixListingSeparatesFoldersAndObjects(t *testing.T) {
	fake := newFakeS3()
	fake.add("top.txt", "hello", "text/plain")
	fake.add("logs/a.log", "x", "text/plain")
	fake.add("logs/b.log", "y", "text/plain")
	fake.add("data/2024/jan.csv", "z", "text/csv")

	c := testComponent(5 << 20)
	h := &fakeHost{}
	driveListRoot(t, &c, h, fake)

	entries := c.Browser.visibleEntries()
	if len(entries) != 3 {
		t.Fatalf("root listing: want 3 entries (2 folders + 1 object), got %d: %+v", len(entries), entries)
	}
	// Folders sort first.
	if !entries[0].IsPrefix || !entries[1].IsPrefix {
		t.Fatalf("folders should sort above objects: %+v", entries)
	}
	if entries[2].IsPrefix || entries[2].Key != "top.txt" {
		t.Fatalf("object row wrong: %+v", entries[2])
	}
	if got := c.Browser.relativeKey(entries[0]); !strings.HasSuffix(got, "/") {
		t.Fatalf("folder relative key should keep trailing slash, got %q", got)
	}
}

func TestDrillIntoPrefixAndBreadcrumb(t *testing.T) {
	fake := newFakeS3()
	fake.add("logs/2024/a.log", "x", "text/plain")
	fake.add("logs/2024/b.log", "y", "text/plain")

	c := testComponent(5 << 20)
	h := &fakeHost{}
	driveListRoot(t, &c, h, fake)

	// Select the logs/ folder and drill.
	c.Browser.Tbl.SetCursor(0)
	cmd := c.drillSelected(h)
	for _, m := range flattenCmd(cmd) {
		if lr, ok := m.(ListResultMsg); ok {
			c.UpdateBrowser(h, lr)
		}
	}
	if got := c.Browser.ActivePrefix(); got != "logs/" {
		t.Fatalf("active prefix after drill: want logs/, got %q", got)
	}
	crumbs := c.Browser.Breadcrumb()
	if len(crumbs) != 2 || crumbs[0] != "demo-bucket" || crumbs[1] != "logs" {
		t.Fatalf("breadcrumb want [demo-bucket logs], got %v", crumbs)
	}
	// Drill again into 2024/.
	c.Browser.Tbl.SetCursor(0)
	cmd = c.drillSelected(h)
	for _, m := range flattenCmd(cmd) {
		if lr, ok := m.(ListResultMsg); ok {
			c.UpdateBrowser(h, lr)
		}
	}
	if got := c.Browser.ActivePrefix(); got != "logs/2024/" {
		t.Fatalf("active prefix after second drill: want logs/2024/, got %q", got)
	}
	// Back pops one segment.
	c.back(h)
	if got := c.Browser.ActivePrefix(); got != "logs/" {
		t.Fatalf("active prefix after back: want logs/, got %q", got)
	}
	// Back at the next-to-root and one more closes.
	c.back(h)
	if !c.Browser.AtRoot() {
		t.Fatalf("expected root after popping to logs/ root")
	}
	c.back(h)
	if !h.closedBr {
		t.Fatalf("back at root should close the browser")
	}
}

func TestSizeCapRefusesLargeObject(t *testing.T) {
	fake := newFakeS3()
	fake.add("big.bin", strings.Repeat("A", 100), "application/octet-stream")

	c := testComponent(10) // 10-byte cap
	h := &fakeHost{}
	driveListRoot(t, &c, h, fake)
	c.Browser.Tbl.SetCursor(0)

	cmd, ok := c.OpenObject(h)
	if !ok {
		t.Fatalf("OpenObject should apply to an object row")
	}
	msg := findMsg[ObjectResultMsg](t, cmd)
	if msg.Render != RenderRefused {
		t.Fatalf("object above cap should be refused, got render %v", msg.Render)
	}
	if msg.Size != 100 {
		t.Fatalf("refusal should report size 100, got %d", msg.Size)
	}
}

func TestOpenJSONObjectSniffsJSON(t *testing.T) {
	fake := newFakeS3()
	fake.add("config.json", `{"a":1,"b":[2,3]}`, "application/octet-stream") // generic CT, JSON body

	c := testComponent(5 << 20)
	h := &fakeHost{}
	driveListRoot(t, &c, h, fake)
	c.Browser.Tbl.SetCursor(0)

	cmd, ok := c.OpenObject(h)
	if !ok {
		t.Fatalf("OpenObject should apply")
	}
	msg := findMsg[ObjectResultMsg](t, cmd)
	if msg.Render != RenderJSON {
		t.Fatalf("JSON body should sniff as JSON despite octet-stream CT, got %v", msg.Render)
	}
}

func TestPresignURLConstruction(t *testing.T) {
	fake := newFakeS3()
	fake.add("file.txt", "hi", "text/plain")

	c := testComponent(5 << 20)
	h := &fakeHost{}
	driveListRoot(t, &c, h, fake)
	c.Browser.Tbl.SetCursor(0)

	cmd, ok := c.CopyPresignedURL(h)
	if !ok {
		t.Fatalf("CopyPresignedURL should apply to an object")
	}
	msg := findMsg[PresignResultMsg](t, cmd)
	if msg.Err != nil {
		t.Fatalf("presign error: %v", msg.Err)
	}
	// Route it through the handler to copy to clipboard.
	c.HandlePresignResult(h, msg)
	if !strings.Contains(h.clipboard, "demo-bucket/file.txt") {
		t.Fatalf("clipboard should hold the presigned URL, got %q", h.clipboard)
	}
}

func TestDeleteMarkedBatch(t *testing.T) {
	fake := newFakeS3()
	fake.add("a.txt", "1", "text/plain")
	fake.add("b.txt", "2", "text/plain")
	fake.add("c.txt", "3", "text/plain")

	c := testComponent(5 << 20)
	h := &fakeHost{}
	driveListRoot(t, &c, h, fake)

	// Mark a.txt and b.txt (cursor 0 and 1 after sort: a,b,c).
	c.Browser.Tbl.SetCursor(0)
	c.Browser.toggleMark()
	c.Browser.Tbl.SetCursor(1)
	c.Browser.toggleMark()
	if got := c.Browser.MarkedCount(); got != 2 {
		t.Fatalf("want 2 marked, got %d", got)
	}

	cmd, ok := c.DeleteMarked(h)
	if !ok {
		t.Fatalf("DeleteMarked should apply with marks set")
	}
	msg := findMsg[WriteResultMsg](t, cmd)
	if msg.Err != nil || msg.N != 2 {
		t.Fatalf("delete batch: err=%v N=%d", msg.Err, msg.N)
	}
	if len(fake.deleted) != 2 {
		t.Fatalf("fake should have recorded 2 deletes, got %v", fake.deleted)
	}
}

func TestFilterScopesToCurrentPrefix(t *testing.T) {
	fake := newFakeS3()
	fake.add("apple.txt", "1", "text/plain")
	fake.add("apricot.txt", "2", "text/plain")
	fake.add("banana.txt", "3", "text/plain")

	c := testComponent(5 << 20)
	h := &fakeHost{}
	driveListRoot(t, &c, h, fake)

	// Open the filter and type "ap".
	c.UpdateBrowser(h, keyMsg("/"))
	c.UpdateBrowser(h, textMsg("a"))
	c.UpdateBrowser(h, textMsg("p"))
	vis := c.Browser.visibleEntries()
	if len(vis) != 2 {
		t.Fatalf("filter 'ap' should match 2 entries, got %d: %+v", len(vis), vis)
	}
}

func TestFilteredPrefixCanBeDrilled(t *testing.T) {
	fake := newFakeS3()
	fake.add("incoming/order-042.json", "1", "application/json")
	fake.add("processed/order-042.json", "2", "application/json")

	c := testComponent(5 << 20)
	h := &fakeHost{}
	driveListRoot(t, &c, h, fake)

	c.UpdateBrowser(h, keyMsg("/"))
	for _, r := range "processed" {
		c.UpdateBrowser(h, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	c.UpdateBrowser(h, keyMsg("enter"))
	vis := c.Browser.visibleEntries()
	if len(vis) != 1 || !vis[0].IsPrefix || vis[0].Key != "processed/" {
		t.Fatalf("filtered entries = %+v, want processed/ prefix", vis)
	}
	selected, ok := c.Browser.SelectedEntry()
	if !ok {
		t.Fatalf("filtered selection missing; cursor=%d entries=%+v", c.Browser.Tbl.Cursor(), vis)
	}
	if !selected.IsPrefix || selected.Key != "processed/" {
		t.Fatalf("filtered selection = %+v, want processed/ prefix", selected)
	}

	cmd := c.drillSelected(h)
	for _, m := range flattenCmd(cmd) {
		if lr, ok := m.(ListResultMsg); ok {
			c.UpdateBrowser(h, lr)
		}
	}
	if got := c.Browser.ActivePrefix(); got != "processed/" {
		t.Fatalf("active prefix after filtered drill: want processed/, got %q", got)
	}
	vis = c.Browser.visibleEntries()
	if len(vis) != 1 || vis[0].IsPrefix || vis[0].Key != "processed/order-042.json" {
		t.Fatalf("processed prefix listing = %+v, want processed/order-042.json object", vis)
	}
}

func TestStaleListResultDropped(t *testing.T) {
	fake := newFakeS3()
	fake.add("x.txt", "1", "text/plain")
	c := testComponent(5 << 20)
	h := &fakeHost{}
	driveListRoot(t, &c, h, fake)
	before := len(c.Browser.entries)

	// A result carrying a stale generation must not mutate the listing.
	c.UpdateBrowser(h, ListResultMsg{Gen: c.Browser.Gen - 1, Page: Page{Prefix: "", Entries: []Entry{{Key: "ghost.txt"}}}})
	if len(c.Browser.entries) != before {
		t.Fatalf("stale list result mutated the listing")
	}
}

// keyMsg / textMsg construct KeyPressMsgs for the filter test.
func keyMsg(s string) tea.KeyPressMsg {
	switch s {
	case "/":
		return tea.KeyPressMsg{Code: '/', Text: "/"}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	}
	return tea.KeyPressMsg{Text: s}
}

func textMsg(s string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
}
