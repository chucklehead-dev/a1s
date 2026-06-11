//go:build integration

package main

// Integration-tier swarm world: the real tea.Program drives the real AWS SDK
// clients against an in-process testworld mock, and the final model state is
// validated against the generator's oracle. This is the seam the pure-state
// tier cannot reach (actual SDK config/endpoint resolution, real HTTP, the
// paging command chain) without the cost or nondeterminism of a live run.
//
// The feature vector is PINNED, not drawn: the integration tier wants one
// deterministic, interesting world (token-chained pagination, twelve rows);
// vector diversity belongs to the Bombadil swarm batches.

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

func TestIntegration_SwarmWorldListMatchesOracle(t *testing.T) {
	dir := t.TempDir()
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:    7,
		Profile: testworld.ProfileSwarm,
		Features: &testworld.SwarmFeatures{
			Paginate:       true,
			EmptyFinalPage: true,
			ManyRows:       true,
		},
	})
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

	h := startVT(t, newModel(st, cfg, creds))

	// The world's active scope resumes straight into the list; the first
	// page (size 2) lands without interaction.
	h.waitFor(world.Oracle.Identifiers[0])

	// Walk the cursor toward the end to pull every token-chained page
	// through the real loader. Presses are paced, not burst: the cursor
	// stops at the loaded frontier, so each next page must land before
	// further presses advance it.
	last := world.Oracle.Identifiers[len(world.Oracle.Identifiers)-1]
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(ansi.Strip(h.out.String()), last) {
			break
		}
		h.p.Send(tea.KeyPressMsg{Code: 'j', Text: "j"})
		time.Sleep(50 * time.Millisecond)
	}
	h.waitFor(last)

	fm := h.finalModel()
	if fm.state != screenResourceList {
		t.Fatalf("final state = %v, want screenResourceList", fm.state)
	}
	got := map[string]bool{}
	for _, id := range fm.browse.List.IDs {
		got[id] = true
	}
	for _, id := range world.Oracle.Identifiers {
		if !got[id] {
			t.Errorf("oracle identifier %q missing from the loaded list", id)
		}
	}
	if len(fm.browse.List.IDs) != len(world.Oracle.Identifiers) {
		t.Errorf("loaded %d rows, oracle has %d — pagination must neither drop nor invent rows",
			len(fm.browse.List.IDs), len(world.Oracle.Identifiers))
	}
}
