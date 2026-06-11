package main

// Related-references overlay tests: 'o' dispatch from list and detail, the
// text-entry suppression, cache-hit extraction, the priority-fetch populate
// path with its stale guard, and the empty state. Pure-state (Cmds discarded)
// per docs/TESTING.md.

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
)

// instanceDetailJSON populates four reference shapes for the harness type
// AWS::EC2::Instance: a plain scalar (SubnetId), a scalar array fan-out
// (SecurityGroupIds), a secondary-key value (IamInstanceProfile), and an
// ARN whose identifier derives via the arn-final-segment recipe
// (HostResourceGroupArn -> ResourceGroups::Group "web-group").
const instanceDetailJSON = `{
	"InstanceId": "i-1",
	"SubnetId": "subnet-12345",
	"SecurityGroupIds": ["sg-1", "sg-2"],
	"IamInstanceProfile": "web-profile",
	"HostResourceGroupArn": "arn:aws:resource-groups:us-east-1:111111111111:group/web-group"
}`

// cacheActiveDetail stores detail JSON for the selected row through the
// fetcher cache, the same way a landed DetailReadyMsg would.
func cacheActiveDetail(m model, id, detailJSON string) model {
	m.fetch.Store(m.browseScope().CacheKey(), m.aws.typeName, id, detailJSON)
	return m
}

func TestRelatedHotkeyOpensOverlayFromList(t *testing.T) {
	m := browsingWithRows(t)
	m = cacheActiveDetail(m, "bucket-alpha", instanceDetailJSON)

	m = drive(m, hotkey('o'))

	if m.overlay != overlayRelated {
		t.Fatalf("overlay = %v, want overlayRelated", m.overlay)
	}
	if m.related.loading {
		t.Fatal("cached detail should extract immediately, not load")
	}
	wantRows := []struct{ field, target, value string }{
		// HostResourceGroupArn shows the DERIVED identifier, not the raw ARN.
		{"HostResourceGroupArn", "AWS::ResourceGroups::Group", "web-group"},
		{"IamInstanceProfile", "AWS::IAM::InstanceProfile", "web-profile"},
		{"SecurityGroupIds[0]", "AWS::EC2::SecurityGroup", "sg-1"},
		{"SecurityGroupIds[1]", "AWS::EC2::SecurityGroup", "sg-2"},
		{"SubnetId", "AWS::EC2::Subnet", "subnet-12345"},
	}
	if len(m.related.rows) != len(wantRows) {
		t.Fatalf("rows = %+v, want %d rows", m.related.rows, len(wantRows))
	}
	for i, want := range wantRows {
		got := m.related.rows[i]
		if got.Field != want.field || got.Target != want.target || got.Value != want.value {
			t.Errorf("row %d = %+v, want %+v", i, got, want)
		}
	}
	if !m.related.rows[0].Jumpable {
		t.Error("HostResourceGroupArn must be jumpable via arn derivation")
	}
	if m.related.rows[1].Jumpable {
		t.Error("IamInstanceProfile must be a secondary key (not jumpable)")
	}
	if !m.related.rows[4].Jumpable {
		t.Error("SubnetId must be jumpable")
	}
}

func TestRelatedHotkeyOpensOverlayFromDetail(t *testing.T) {
	m := browsingWithRows(t)
	m = cacheActiveDetail(m, "bucket-alpha", instanceDetailJSON)
	m = drive(m, keyName(tea.KeyEnter)) // enter opens the detail view for the selected row
	if m.state != screenResourceDetail {
		t.Fatalf("state = %v, want detail", m.state)
	}

	m = drive(m, hotkey('o'))

	if m.overlay != overlayRelated {
		t.Fatalf("overlay = %v, want overlayRelated", m.overlay)
	}
	if m.related.src.ref.Identifier != "bucket-alpha" {
		t.Fatalf("source ref = %+v, want bucket-alpha", m.related.src.ref)
	}
}

func TestRelatedHotkeySuppressedWhileFilterTyping(t *testing.T) {
	m := drive(browsingWithRows(t), hotkey('/'))
	if m.overlay != overlayResourceFilter {
		t.Fatalf("overlay = %v, want resource filter", m.overlay)
	}

	m = drive(m, hotkey('o'))

	if m.overlay != overlayResourceFilter {
		t.Fatalf("'o' while filter focused must stay in the filter prompt, got %v", m.overlay)
	}
	if got := m.browse.Filter.Value(); !strings.Contains(got, "o") {
		t.Fatalf("filter query = %q, want the typed 'o'", got)
	}
}

func TestRelatedHotkeyIgnoredOnContextTable(t *testing.T) {
	m := newTestModel(t)
	_ = m.openContextTable(contexts.TableCredentials)

	m = drive(m, hotkey('o'))

	if m.overlay == overlayRelated {
		t.Fatal("'o' on the context table must not open the related overlay (credentials-table 'o' is sso-role/new)")
	}
}

func TestRelatedNoSelectedRowIsNoOp(t *testing.T) {
	m := browsing(t) // no rows loaded

	m = drive(m, hotkey('o'))

	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want none (no target row)", m.overlay)
	}
}

func TestRelatedEmptyState(t *testing.T) {
	m := browsingWithRows(t)
	m = cacheActiveDetail(m, "bucket-alpha", `{"InstanceId":"i-1"}`)

	m = drive(m, hotkey('o'))

	if m.overlay != overlayRelated {
		t.Fatalf("overlay = %v, want overlayRelated", m.overlay)
	}
	if got := frame(m); !strings.Contains(got, "no populated references") {
		t.Fatalf("frame missing empty-state text:\n%s", got)
	}
}

func TestRelatedPopulatesWhenPriorityDetailLands(t *testing.T) {
	m := browsingWithRows(t)

	m = drive(m, hotkey('o'))
	if m.overlay != overlayRelated || !m.related.loading {
		t.Fatalf("overlay = %v loading = %v, want loading related overlay", m.overlay, m.related.loading)
	}
	if got := frame(m); !strings.Contains(got, "loading detail…") {
		t.Fatalf("frame missing loading text:\n%s", got)
	}

	m = step(m, browse.DetailReadyMsg{
		Stamp:      m.currentStamp(),
		Scope:      m.browseScope(),
		Identifier: "bucket-alpha",
		JSON:       instanceDetailJSON,
	})

	if m.related.loading {
		t.Fatal("detail landed; overlay should have populated")
	}
	if len(m.related.rows) != 5 {
		t.Fatalf("rows = %+v, want 5", m.related.rows)
	}
}

func TestRelatedDropsStaleDetail(t *testing.T) {
	m := browsingWithRows(t)
	m = drive(m, hotkey('o'))

	stale := browse.DetailReadyMsg{
		Stamp:      m.currentStamp(),
		Scope:      m.browseScope(),
		Identifier: "bucket-alpha",
		JSON:       instanceDetailJSON,
	}
	stale.Stamp.Gen-- // superseded generation
	m = step(m, stale)

	if !m.related.loading {
		t.Fatal("stale detail result must not populate the overlay")
	}

	otherRow := browse.DetailReadyMsg{
		Stamp:      m.currentStamp(),
		Scope:      m.browseScope(),
		Identifier: "bucket-beta", // current gen, different row
		JSON:       instanceDetailJSON,
	}
	m = step(m, otherRow)

	if !m.related.loading {
		t.Fatal("another row's detail must not populate the overlay")
	}
}

func TestRelatedShowsDetailFetchError(t *testing.T) {
	m := browsingWithRows(t)
	m = drive(m, hotkey('o'))

	m = step(m, browse.DetailReadyMsg{
		Stamp:      m.currentStamp(),
		Scope:      m.browseScope(),
		Identifier: "bucket-alpha",
		Err:        errStub("access denied"),
	})

	if m.related.loading {
		t.Fatal("error landed; overlay should stop loading")
	}
	if got := frame(m); !strings.Contains(got, "could not load resource detail") {
		t.Fatalf("frame missing fetch error:\n%s", got)
	}
	if m.overlay != overlayRelated {
		t.Fatalf("overlay = %v, want overlayRelated (error renders in-body, no error modal)", m.overlay)
	}
}

func TestRelatedEscClosesOverlay(t *testing.T) {
	m := browsingWithRows(t)
	m = cacheActiveDetail(m, "bucket-alpha", instanceDetailJSON)
	m = drive(m, hotkey('o'), keyName(tea.KeyEscape))

	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want none after esc", m.overlay)
	}
	if m.state != screenResourceList {
		t.Fatalf("state = %v, want list (browse target unchanged)", m.state)
	}
}

func TestRelatedSecondaryKeyMarkerRendered(t *testing.T) {
	m := browsingWithRows(t)
	m = cacheActiveDetail(m, "bucket-alpha", instanceDetailJSON)
	m = drive(m, hotkey('o'))

	if got := frame(m); !strings.Contains(got, "(secondary key)") {
		t.Fatalf("frame missing secondary-key marker:\n%s", got)
	}
}
