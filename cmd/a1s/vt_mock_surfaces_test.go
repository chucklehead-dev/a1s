//go:build integration

package main

// Integration coverage over the testworld mock's newer surfaces, in the
// vt_swarm_test.go oracle shape: a generated world served by an in-process
// httptest mock, the real AWS SDK clients resolved through env, a real
// tea.Program, and the FINAL MODEL (plus the mock's call log) as the oracle.
//
//   - Assume-role chain: the world's config gains a base-SDK-profile →
//     assumeRole hop and the browse list must still load the oracle exactly,
//     with the mock observing the sts.AssumeRole call for the hop.
//   - Create → poll → refresh: the real create flow ($EDITOR is a script)
//     submits through CloudControl, the waiter polls the mutation token, and
//     the reloaded list shows the created row per the mutated world.
//   - Delete batch in a group world: marked rows across two regions delete
//     only via their member scopes' regional calls (the mock 404s a delete
//     issued against the wrong region, so batch success itself proves the
//     routing; the call log proves it on the wire).

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"gopkg.in/yaml.v3"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

// launchWorld materializes world, serves it over an in-process AWS mock,
// points SDK resolution at it through env, and starts the real program
// resumed into the world's config. Returns the harness and the call-log
// path. Uses t.Setenv, so callers must not be parallel.
func launchWorld(t *testing.T, world testworld.World) (*vtHarness, string) {
	t.Helper()
	dir := t.TempDir()
	if err := testworld.Materialize(dir, world); err != nil {
		t.Fatal(err)
	}
	callsPath := filepath.Join(dir, "calls.jsonl")
	srv := httptest.NewServer(testworld.NewMockHandler(world, callsPath))
	t.Cleanup(srv.Close)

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
	return startVT(t, newModel(st, cfg, creds)), callsPath
}

// assertListMatchesOracle quits the program and asserts the loaded list
// equals the oracle identifier set exactly, plus extras.
func assertListMatchesOracle(t *testing.T, h *vtHarness, world testworld.World, extras ...string) {
	t.Helper()
	fm := h.finalModel()
	if fm.state != screenResourceList {
		t.Fatalf("final state = %v, want screenResourceList", fm.state)
	}
	want := append(append([]string(nil), world.Oracle.Identifiers...), extras...)
	got := map[string]bool{}
	for _, id := range fm.browse.List.IDs {
		got[id] = true
	}
	for _, id := range want {
		if !got[id] {
			t.Errorf("identifier %q missing from the loaded list %v", id, fm.browse.List.IDs)
		}
	}
	if len(fm.browse.List.IDs) != len(want) {
		t.Errorf("loaded %d rows, want %d — the list must neither drop nor invent rows",
			len(fm.browse.List.IDs), len(want))
	}
}

// rebindScopesToAssumeRole rewrites the world's a1s config: an assumeRole
// credential chained onto the generated SDK-profile credential, with every
// region scope rebound to the hop.
func rebindScopesToAssumeRole(t *testing.T, world *testworld.World, roleARN string) {
	t.Helper()
	var cfg config.Config
	if err := yaml.Unmarshal([]byte(world.Config.ConfigYAML), &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Credentials) == 0 {
		t.Fatal("generated config has no credentials to chain from")
	}
	cfg.Credentials = append(cfg.Credentials, config.Credential{
		ID:       "mock-hop",
		Alias:    "hop",
		Provider: config.CredentialProviderAssumeRole,
		AssumeRole: &config.AssumeRoleCredentialProvider{
			SourceCredentialID: cfg.Credentials[0].ID,
			RoleARN:            roleARN,
			SessionName:        "a1s-integration",
		},
	})
	for i := range cfg.RegionScopes {
		cfg.RegionScopes[i].CredentialID = "mock-hop"
	}
	out, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	world.Config.ConfigYAML = string(out)
}

// TestIntegration_AssumeRoleChainBrowsesViaSTSHop resolves a base SDK
// profile → assumeRole credential chain end-to-end: the browse list loads
// the oracle exactly AND the mock observed the sts.AssumeRole call for the
// hop's role ARN.
func TestIntegration_AssumeRoleChainBrowsesViaSTSHop(t *testing.T) {
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:     21,
		Profile:  testworld.ProfileSwarm,
		Features: &testworld.SwarmFeatures{}, // all off: one region, one type, three rows
	})
	if err != nil {
		t.Fatal(err)
	}
	const hopARN = "arn:aws:iam::111111111111:role/a1s-int-hop"
	rebindScopesToAssumeRole(t, &world, hopARN)

	h, callsPath := launchWorld(t, world)
	for _, id := range world.Oracle.Identifiers {
		h.waitFor(id)
	}
	assertListMatchesOracle(t, h, world)

	calls, err := testworld.LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	assumes := 0
	for _, call := range calls {
		if call.Service != "sts" || call.Operation != "AssumeRole" {
			continue
		}
		assumes++
		if !call.Matched {
			t.Errorf("AssumeRole call unmatched: %#v", call)
		}
		if got, _ := call.Request["RoleArn"].(string); got != hopARN {
			t.Errorf("AssumeRole RoleArn = %q, want %q", got, hopARN)
		}
	}
	if assumes == 0 {
		t.Error("the mock observed no sts.AssumeRole calls for the hop")
	}
	if report := testworld.CheckCalls(world, calls); !report.Passed() {
		t.Errorf("call report did not pass: %#v", report)
	}
}

// writeCreateCorpus writes a single small all-string schema so the create
// flow's skeleton/validation behave predictably under the scripted $EDITOR.
func writeCreateCorpus(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	schema := map[string]any{
		"typeName":          "AWS::Mock::Widget",
		"provisioningType":  "FULLY_MUTABLE",
		"primaryIdentifier": []string{"/properties/Id"},
		"properties": map[string]any{
			"Id":   map[string]any{"type": "string"},
			"Name": map[string]any{"type": "string"},
			"Arn":  map[string]any{"type": "string"},
		},
		"handlers": map[string]any{"read": map[string]any{}, "list": map[string]any{}},
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AWS__Mock__Widget_schema.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// scriptedEditor returns an $EDITOR command that replaces the edited file
// with body — the create flow's editor handoff without an interactive editor.
func scriptedEditor(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	doc := filepath.Join(dir, "document.yaml")
	if err := os.WriteFile(doc, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "editor.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ncp \""+doc+"\" \"$1\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return script
}

// waitForCalls polls the mock's call log until pred holds.
func waitForCalls(t *testing.T, callsPath string, what string, pred func([]testworld.CallRecord) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		calls, err := testworld.LoadCalls(callsPath)
		if err == nil && pred(calls) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("waitForCalls(%s) timed out", what)
}

func countCalls(calls []testworld.CallRecord, service, operation string) int {
	n := 0
	for _, call := range calls {
		if call.Service == service && call.Operation == operation {
			n++
		}
	}
	return n
}

// TestIntegration_CreateFlowPollsAndRefreshes drives the mutate create flow
// at the model level: '+' opens the scripted $EDITOR (via the real
// tea.ExecProcess handoff), 'y' submits the validated document, the real
// CloudControl waiter polls the mutation token, and the reloaded list shows
// the created row per the mutated world.
func TestIntegration_CreateFlowPollsAndRefreshes(t *testing.T) {
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:      23,
		Profile:   testworld.ProfileSwarm,
		Features:  &testworld.SwarmFeatures{},
		CorpusDir: writeCreateCorpus(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	if world.Oracle.ActiveType != "AWS::Mock::Widget" {
		t.Fatalf("active type = %s, want the corpus widget", world.Oracle.ActiveType)
	}
	t.Setenv("EDITOR", scriptedEditor(t, "Id: vt-created\nName: vt-created\n"))

	h, callsPath := launchWorld(t, world)
	h.waitFor(world.Oracle.Identifiers[0])

	// tea.ExecProcess releases the terminal before running $EDITOR, and that
	// release BLOCKS until the input read loop exits — which, for the
	// harness's idle io.Pipe input, only happens at EOF (the fallback cancel
	// reader cannot interrupt a pending pipe read). Close the write end now:
	// keys keep flowing via p.Send, and the editor handoff can proceed.
	_ = h.pw.Close()

	h.p.Send(tea.KeyPressMsg{Code: '+', Text: "+"})
	h.waitFor("Submit this resource for creation?")
	listsBefore := 0
	waitForCalls(t, callsPath, "baseline ListResources", func(calls []testworld.CallRecord) bool {
		listsBefore = countCalls(calls, "cloudcontrol", "ListResources")
		return listsBefore > 0
	})

	h.typeString("y")
	h.waitFor("created vt-created") // the success status set after the waiter resolves

	// The success handler reloads the list; wait for that page request to hit
	// the mock so the refreshed rows land before the final-model assertion.
	waitForCalls(t, callsPath, "post-create reload", func(calls []testworld.CallRecord) bool {
		return countCalls(calls, "cloudcontrol", "ListResources") > listsBefore
	})
	time.Sleep(200 * time.Millisecond) // let the page message apply in the program loop

	assertListMatchesOracle(t, h, world, "vt-created")

	calls, err := testworld.LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := countCalls(calls, "cloudcontrol", "CreateResource"); got != 1 {
		t.Errorf("observed %d CreateResource calls, want 1", got)
	}
	if got := countCalls(calls, "cloudcontrol", "GetResourceRequestStatus"); got == 0 {
		t.Error("the waiter never polled GetResourceRequestStatus")
	}
}

// TestIntegration_DeleteBatchRoutesThroughMemberScopes marks every row of a
// two-region group world and deletes the batch: the mock 404s a delete
// issued against the wrong region, so the batch completing proves member
// routing — and the call log proves each DeleteResource was signed for the
// marked row's owning region.
func TestIntegration_DeleteBatchRoutesThroughMemberScopes(t *testing.T) {
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:     29,
		Profile:  testworld.ProfileSwarm,
		Features: &testworld.SwarmFeatures{MultiRegion: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if world.Oracle.ActiveScopeKind != "group" {
		t.Fatalf("active scope kind = %s, want group", world.Oracle.ActiveScopeKind)
	}
	regionByID := map[string]string{}
	for _, detail := range world.Details {
		if detail.TypeName == world.Oracle.ActiveType {
			regionByID[detail.Identifier] = detail.Region
		}
	}

	h, callsPath := launchWorld(t, world)
	for _, id := range world.Oracle.Identifiers {
		h.waitFor(id)
	}

	// Park the cursor on the first row, then mark every row top-to-bottom.
	rows := len(world.Oracle.Identifiers)
	for i := 0; i < rows+4; i++ {
		h.p.Send(tea.KeyPressMsg{Code: 'k', Text: "k"})
		time.Sleep(10 * time.Millisecond)
	}
	for i := 0; i < rows; i++ {
		h.p.Send(spaceKey())
		time.Sleep(15 * time.Millisecond)
		h.p.Send(tea.KeyPressMsg{Code: 'j', Text: "j"})
		time.Sleep(15 * time.Millisecond)
	}

	h.p.Send(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	h.waitFor(fmt.Sprintf("%d marked resources", rows)) // the confirm overlay's batch header
	h.typeString("y")
	h.waitFor(fmt.Sprintf("deleted %d resource(s)", rows))

	calls, err := testworld.LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	deletedRegions := map[string]string{}
	regionsHit := map[string]bool{}
	for _, call := range calls {
		if call.Service != "cloudcontrol" || call.Operation != "DeleteResource" {
			continue
		}
		if !call.Matched {
			t.Errorf("DeleteResource call unmatched: %#v", call)
		}
		id, _ := call.Request["Identifier"].(string)
		deletedRegions[id] = call.Region
		regionsHit[call.Region] = true
	}
	if len(deletedRegions) != rows {
		t.Errorf("observed deletes for %d identifiers, want %d: %#v", len(deletedRegions), rows, deletedRegions)
	}
	for id, region := range deletedRegions {
		if want := regionByID[id]; region != want {
			t.Errorf("delete for %q was signed for region %q, want its member scope %q", id, region, want)
		}
	}
	if len(regionsHit) != 2 {
		t.Errorf("deletes hit regions %v, want both member regions", regionsHit)
	}
}

// writeTagCorpus writes a widget schema with a list-shaped Tags property so
// generated rows carry deterministic [{Key,Value}] tags (the generator emits
// Name/Env tags for array properties named Tags).
func writeTagCorpus(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	schema := map[string]any{
		"typeName":          "AWS::Mock::Widget",
		"provisioningType":  "FULLY_MUTABLE",
		"primaryIdentifier": []string{"/properties/Id"},
		"properties": map[string]any{
			"Id":   map[string]any{"type": "string"},
			"Name": map[string]any{"type": "string"},
			"Tags": map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
		},
		"handlers": map[string]any{"read": map[string]any{}, "list": map[string]any{}},
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AWS__Mock__Widget_schema.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestIntegration_BulkTagEditorPatchesAndShowsTagColumn drives the bulk tag
// editor end-to-end against the testworld mock (whose UpdateResource applies
// RFC 6902): mark two rows, T → set Team=blue → confirm, then select a
// tag:Team column and assert the refreshed FINAL MODEL paints the new tag
// value on exactly the tagged rows — the tag-column round trip. The call log
// proves the wire: one append patch per marked row.
func TestIntegration_BulkTagEditorPatchesAndShowsTagColumn(t *testing.T) {
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:      31,
		Profile:   testworld.ProfileSwarm,
		Features:  &testworld.SwarmFeatures{}, // one region, one type, three rows
		CorpusDir: writeTagCorpus(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	if world.Oracle.ActiveType != "AWS::Mock::Widget" {
		t.Fatalf("active type = %s, want the corpus widget", world.Oracle.ActiveType)
	}

	h, callsPath := launchWorld(t, world)
	for _, id := range world.Oracle.Identifiers {
		h.waitFor(id)
	}

	// Park the cursor on the first row, then mark the first two rows.
	rows := len(world.Oracle.Identifiers)
	for i := 0; i < rows+4; i++ {
		h.p.Send(tea.KeyPressMsg{Code: 'k', Text: "k"})
		time.Sleep(10 * time.Millisecond)
	}
	for i := 0; i < 2; i++ {
		h.p.Send(spaceKey())
		time.Sleep(15 * time.Millisecond)
		h.p.Send(tea.KeyPressMsg{Code: 'j', Text: "j"})
		time.Sleep(15 * time.Millisecond)
	}

	// Stage one: the form. Typing the key text exercises suppression of
	// single-char hotkeys while the input is focused.
	h.p.Send(tea.KeyPressMsg{Code: 'T', Text: "T"})
	h.waitFor("Edit Tags")
	h.typeString("Team")
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyTab})
	h.typeString("blue")
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	// Stage two: the confirmation lists both rows and the danger line.
	h.waitFor(`set tag "Team" = "blue"`)
	h.waitFor("2 marked resources")
	h.waitFor("This modifies the Tags property of 2 resources")
	h.typeString("y")
	h.waitFor("tagged 2 resource(s)")

	// The wire: one UpdateResource per marked row, each appending the
	// canonical {Key,Value} element to the existing list-shaped Tags.
	waitForCalls(t, callsPath, "tag update patches", func(calls []testworld.CallRecord) bool {
		return countCalls(calls, "cloudcontrol", "UpdateResource") >= 2
	})
	calls, err := testworld.LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	tagged := map[string]bool{}
	for _, call := range calls {
		if call.Service != "cloudcontrol" || call.Operation != "UpdateResource" {
			continue
		}
		if !call.Matched {
			t.Errorf("UpdateResource call unmatched: %#v", call)
		}
		id, _ := call.Request["Identifier"].(string)
		tagged[id] = true
		patch, _ := call.Request["PatchDocument"].(string)
		if patch != `[{"op":"add","path":"/Tags/-","value":{"Key":"Team","Value":"blue"}}]` {
			t.Errorf("patch for %q = %s, want the canonical append", id, patch)
		}
	}
	if len(tagged) != 2 {
		t.Fatalf("observed UpdateResource for %v, want exactly the 2 marked rows", tagged)
	}

	// The round trip: select a tag:Team column via the picker's tag form;
	// the post-batch reload + detail fill paint the new value.
	h.typeString("c")
	h.waitFor("Columns")
	h.typeString("t")
	h.waitFor("Tag Column")
	h.typeString("Team")
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEnter}) // add tag:Team, selected
	time.Sleep(50 * time.Millisecond)
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEnter}) // save the picker
	h.waitFor("tag:Team")
	h.waitFor("blue")

	fm := h.finalModel()
	cols := fm.browse.List.ExportColumns()
	tagIdx := -1
	for i, col := range cols {
		if col == "tag:Team" {
			tagIdx = i
		}
	}
	if tagIdx < 0 {
		t.Fatalf("columns = %v, want tag:Team selected", cols)
	}
	for i, id := range fm.browse.List.IDs {
		row := fm.browse.List.ExportRow(&fm, i)
		want := ""
		if tagged[id] {
			want = "blue"
		}
		if got := row[tagIdx]; got != want {
			t.Errorf("row %q tag:Team = %q, want %q", id, got, want)
		}
	}
}
