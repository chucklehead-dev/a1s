//go:build integration

package main

// Integration-tier swarm worlds: the real tea.Program drives the real AWS SDK
// clients against an in-process testworld mock, and the final model state is
// validated against the generator's oracle. This is the seam the pure-state
// tier cannot reach (actual SDK config/endpoint resolution, real HTTP, the
// paging command chain) without the cost or nondeterminism of a live run.
//
// The feature vectors are PINNED, not drawn: the integration tier wants a
// small matrix of deterministic, interesting worlds (token-chained pagination,
// a multi-region group scope, transparent throttle recovery); vector DIVERSITY
// belongs to the Bombadil swarm batches.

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
	cases := []struct {
		name     string
		seed     int64
		features testworld.SwarmFeatures
	}{
		{
			// Token-chained pages of two over twelve rows, terminated by an
			// empty final page the loader must treat as "no more", not "rows".
			name: "paginate_empty_final_page_many_rows",
			seed: 7,
			features: testworld.SwarmFeatures{
				Paginate:       true,
				EmptyFinalPage: true,
				ManyRows:       true,
			},
		},
		{
			// Multi-region worlds resume into a GROUP scope: rows interleave
			// from two regions and three types are configured (only the active
			// type lists). The oracle identifier set spans both regions.
			name: "multi_region_many_types_paginate",
			seed: 11,
			features: testworld.SwarmFeatures{
				MultiRegion: true,
				ManyTypes:   true,
				Paginate:    true,
			},
		},
		{
			// The first ListResources/GetResource call throttles once; the SDK
			// retryer must recover transparently, so the same oracle equality
			// holds with no extra interaction.
			name: "transient_errors_paginate_empty_final_page",
			seed: 13,
			features: testworld.SwarmFeatures{
				TransientErrors: true,
				Paginate:        true,
				EmptyFinalPage:  true,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			swarmWorldListMatchesOracle(t, tc.seed, tc.features)
		})
	}
}

// swarmWorldListMatchesOracle generates one pinned-vector swarm world, resumes
// the real program into it over the in-process AWS mock, walks the cursor to
// pull every page through the real loader, and asserts the loaded list equals
// the generator's oracle exactly. Uses t.Setenv, so callers must not be
// parallel.
func swarmWorldListMatchesOracle(t *testing.T, seed int64, features testworld.SwarmFeatures) {
	t.Helper()
	dir := t.TempDir()
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:     seed,
		Profile:  testworld.ProfileSwarm,
		Features: &features,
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

	// The world's active scope resumes straight into the list (multi-region
	// worlds resume into the GROUP scope); the first page (size 2) lands
	// without interaction.
	h.waitFor(world.Oracle.Identifiers[0])

	// Walk the cursor toward the end to pull every token-chained page
	// through the real loader. Presses are paced, not burst: the cursor
	// stops at the loaded frontier, so each next page must land before
	// further presses advance it. The loop waits for EVERY oracle
	// identifier, not just the last one — group scopes interleave rows from
	// two regions, so oracle order is not visible order.
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if frameContainsAll(ansi.Strip(h.out.String()), world.Oracle.Identifiers) {
			break
		}
		h.p.Send(tea.KeyPressMsg{Code: 'j', Text: "j"})
		time.Sleep(50 * time.Millisecond)
	}
	for _, id := range world.Oracle.Identifiers {
		h.waitFor(id)
	}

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

func frameContainsAll(frame string, subs []string) bool {
	for _, sub := range subs {
		if !strings.Contains(frame, sub) {
			return false
		}
	}
	return true
}
