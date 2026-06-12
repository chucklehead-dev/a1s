package streams

import (
	"reflect"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestDefaultEventColumnIDs(t *testing.T) {
	got := DefaultEventColumnIDs()
	want := []string{"time", "event", "user"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("default columns = %v, want %v", got, want)
	}
}

func TestNormalizeEventColumnIDsForcesRequiredAndDropsUnknown(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"drops unknown", []string{"time", "event", "bogus"}, []string{"time", "event"}},
		{"dedupes", []string{"time", "time", "event"}, []string{"time", "event"}},
		{"forces required when missing", []string{"region", "user"}, []string{"time", "event", "region", "user"}},
		{"keeps selection order", []string{"event", "time", "region"}, []string{"event", "time", "region"}},
		{"empty yields required", nil, []string{"time", "event"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeEventColumnIDs(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("normalize(%v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestEventCellProjectsCatalogFields(t *testing.T) {
	ts := time.Date(2026, 6, 10, 9, 30, 0, 0, time.UTC)
	e := StreamEvent{
		Timestamp: ts,
		Kind:      KindTrail,
		Actor:     "alice",
		Summary:   "RunInstances",
		Resources: []EventResource{{Type: "AWS::EC2::Instance", Name: "i-123"}, {Name: "i-456"}},
		Detail: `{"awsRegion":"us-west-2","sourceIPAddress":"1.2.3.4",` +
			`"eventSource":"ec2.amazonaws.com","errorCode":"Client.Unauthorized",` +
			`"userAgent":"aws-cli/2","readOnly":false}`,
	}
	doc := parseTrailDoc(e.Detail)
	cases := map[string]string{
		"time":         "2026-06-10 09:30:00",
		"event":        "RunInstances",
		"user":         "alice",
		"region":       "us-west-2",
		"source_ip":    "1.2.3.4",
		"event_source": "ec2.amazonaws.com",
		"error":        "Client.Unauthorized",
		"resources":    "i-123, i-456",
		"user_agent":   "aws-cli/2",
		"read_only":    "false",
	}
	for id, want := range cases {
		if got := eventCell(id, e, doc); got != want {
			t.Errorf("eventCell(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestParseTrailDocTolerantOfBlankAndInvalid(t *testing.T) {
	for _, raw := range []string{"", "   ", "not json", "{"} {
		doc := parseTrailDoc(raw)
		if doc.AwsRegion != "" || doc.ReadOnly != nil {
			t.Fatalf("parseTrailDoc(%q) returned non-zero doc %+v", raw, doc)
		}
	}
}

// keyPress builds a printable single-rune key message for the picker tests.
func colKey(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }

func newOpenPicker(current []string) EventColumnPicker {
	p := newEventColumnPicker()
	p.setSize(120, 30)
	p.Open(current)
	return p
}

func TestColumnPickerOpenSeedsSelection(t *testing.T) {
	p := newOpenPicker(DefaultEventColumnIDs())
	if !p.Active() {
		t.Fatal("picker not active after Open")
	}
	if got := p.selectedIDs(); !reflect.DeepEqual(got, []string{"time", "event", "user"}) {
		t.Fatalf("seeded selection = %v, want the default set", got)
	}
}

func TestColumnPickerToggleAddsColumn(t *testing.T) {
	p := newOpenPicker(DefaultEventColumnIDs())
	// Rows: time, event, user (selected) then region, source_ip, ... Cursor at
	// row 3 (region); space toggles it on.
	p.tbl.SetCursor(3)
	applied, _, closed := p.update(colKey(' '))
	if applied || closed {
		t.Fatal("space must not apply or close the picker")
	}
	ids := p.selectedIDs()
	found := false
	for _, id := range ids {
		if id == "region" {
			found = true
		}
	}
	if !found {
		t.Fatalf("toggled selection = %v, want region included", ids)
	}
}

func TestColumnPickerCannotUnselectRequired(t *testing.T) {
	p := newOpenPicker(DefaultEventColumnIDs())
	p.tbl.SetCursor(0) // the time row (required)
	p.update(colKey(' '))
	if got := p.selectedIDs(); got[0] != "time" || got[1] != "event" {
		t.Fatalf("required columns dropped: %v", got)
	}
}

func TestColumnPickerReorderMovesRow(t *testing.T) {
	p := newOpenPicker(DefaultEventColumnIDs())
	// Move the user row (index 2) up one to swap with event (index 1).
	p.tbl.SetCursor(2)
	p.update(tea.KeyPressMsg{Code: 'K', Text: "K"})
	if got := p.selectedIDs(); !reflect.DeepEqual(got, []string{"time", "user", "event"}) {
		t.Fatalf("after move up: %v, want time,user,event", got)
	}
}

func TestColumnPickerApplyReturnsIDsAndCloses(t *testing.T) {
	p := newOpenPicker(DefaultEventColumnIDs())
	p.tbl.SetCursor(3) // region
	p.update(colKey(' '))
	applied, ids, closed := p.update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !applied || !closed {
		t.Fatalf("enter must apply and close: applied=%v closed=%v", applied, closed)
	}
	if p.Active() {
		t.Fatal("picker still active after enter")
	}
	want := []string{"time", "event", "user", "region"}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("applied ids = %v, want %v", ids, want)
	}
}

func TestColumnPickerEscDiscards(t *testing.T) {
	p := newOpenPicker(DefaultEventColumnIDs())
	p.tbl.SetCursor(3)
	p.update(colKey(' '))
	applied, _, closed := p.update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if applied {
		t.Fatal("esc must not apply")
	}
	if !closed || p.Active() {
		t.Fatal("esc must close the picker")
	}
}
