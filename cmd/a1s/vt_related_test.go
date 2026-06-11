//go:build integration

package main

// Integration-tier related-resource jump: the real tea.Program drives the
// full o -> related table -> enter -> peek flow against an in-process
// testworld mock whose RelationPair world seeds a source detail property
// with an existing target identifier (a relation the embedded catalog marks
// jumpable). The pure-state tier covers the routing; this covers the seam it
// cannot reach — the priority detail fetch landing through the real fetcher,
// the peek's direct GetResource for a FOREIGN type through real SDK clients,
// and the re-armed waiter chain.

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/refs"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

func TestIntegration_RelatedJumpOpensPeek(t *testing.T) {
	dir := t.TempDir()
	world, err := testworld.Generate(testworld.GenerateOptions{Seed: 21, RelationPair: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := testworld.Materialize(dir, world); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(testworld.NewMockHandler(world, filepath.Join(dir, "calls.jsonl")))
	defer srv.Close()

	for key, value := range map[string]string{
		"AWS_CONFIG_FILE":                     filepath.Join(dir, "aws", "config"),
		"AWS_SHARED_CREDENTIALS_FILE":         filepath.Join(dir, "aws", "credentials"),
		"AWS_PROFILE":                         "a1s-mock",
		"AWS_SDK_LOAD_CONFIG":                 "1",
		"AWS_EC2_METADATA_DISABLED":           "true",
		"AWS_REGION":                          "us-east-1",
		"AWS_DEFAULT_REGION":                  "us-east-1",
		"AWS_ENDPOINT_URL":                    srv.URL,
		"AWS_ENDPOINT_URL_STS":                srv.URL,
		"AWS_ENDPOINT_URL_CLOUDCONTROL":       srv.URL,
		"AWS_ENDPOINT_URL_CLOUDFORMATION":     srv.URL,
		"AWS_IGNORE_CONFIGURED_ENDPOINT_URLS": "false",
	} {
		t.Setenv(key, value)
	}

	st, err := config.NewStore(filepath.Join(dir, "config"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := st.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	creds, err := st.Creds.Load()
	if err != nil {
		t.Fatal(err)
	}

	rel := world.Relation
	if rel == nil {
		t.Fatal("RelationPair world carries no Relation seed")
	}
	scope := world.Oracle.ActiveScope
	targetID := rel.TargetIdentifierByScope[scope]
	if targetID == "" {
		t.Fatalf("no seeded target identifier for active scope %q", scope)
	}
	firstID := world.Oracle.Identifiers[0]

	// Compute the modal's expected rows with the SAME extraction the app
	// uses, so the cursor walk below targets the seeded row index whatever
	// pair the catalog+corpus yield.
	rowIdx := -1
	for _, d := range world.Details {
		if d.TypeName != rel.SourceType || d.Scope != scope || d.Identifier != firstID {
			continue
		}
		rows := refs.Extract(refs.ForType(rel.SourceType), d.Properties)
		for i, row := range rows {
			if row.Target == rel.TargetType && row.Value == targetID && row.Jumpable {
				rowIdx = i
				break
			}
		}
	}
	if rowIdx < 0 {
		t.Fatalf("seeded relation row not extractable for %s %q", rel.SourceType, firstID)
	}

	// A target YAML marker the peek alone can produce: a top-level string
	// property of the target detail mentioning the target's mock ARN path
	// (source frames only ever contain source-typed ARNs and the bare
	// target identifier).
	peekMarker := ""
	for _, d := range world.Details {
		if d.TypeName != rel.TargetType || d.Scope != scope || d.Identifier != targetID {
			continue
		}
		var props map[string]any
		if err := json.Unmarshal([]byte(d.Properties), &props); err != nil {
			t.Fatal(err)
		}
		for _, v := range props {
			if s, ok := v.(string); ok && len(s) > len(targetID) && s != targetID &&
				filepath.Base(s) == targetID { // arn:aws:mock:...:<short>/<id>
				peekMarker = s
				break
			}
		}
	}

	h := startVT(t, newModel(st, cfg, creds))

	// The world resumes straight into the source type's list.
	h.waitFor(firstID)

	// o opens the related table; the seeded target identifier appears only
	// once the priority detail fetch lands and rows are extracted.
	h.p.Send(tea.KeyPressMsg{Code: 'o', Text: "o"})
	h.waitFor(targetID)

	// Walk to the seeded row and jump.
	for i := 0; i < rowIdx; i++ {
		h.p.Send(tea.KeyPressMsg{Code: 'j', Text: "j"})
		time.Sleep(30 * time.Millisecond)
	}
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	// The peek fetches the FOREIGN type in the row's origin scope through
	// the real mock and renders its YAML.
	h.waitFor("peek 1 · " + rel.TargetType)
	if peekMarker != "" {
		h.waitFor(peekMarker)
	}

	// esc pops the peek back to the unchanged browse target.
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	time.Sleep(100 * time.Millisecond)

	fm := h.finalModel()
	if fm.state != screenResourceList {
		t.Fatalf("final state = %v, want screenResourceList", fm.state)
	}
	if fm.overlay != overlayNone {
		t.Fatalf("final overlay = %v, want none", fm.overlay)
	}
	if len(fm.peeks) != 0 {
		t.Fatalf("final peeks = %d, want 0", len(fm.peeks))
	}
	if fm.aws == nil || fm.aws.typeName != rel.SourceType {
		t.Fatalf("active type changed: %+v, want %s (peek must not mutate the browse target)", fm.aws, rel.SourceType)
	}
	got := map[string]bool{}
	for _, id := range fm.browse.List.IDs {
		got[id] = true
	}
	for _, id := range world.Oracle.Identifiers {
		if !got[id] {
			t.Errorf("oracle identifier %q missing from the loaded list after the peek flow", id)
		}
	}
}
