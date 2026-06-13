//go:build integration

package main

import (
	"net/http/httptest"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/streams"
	"github.com/chucklehead-dev/a1s/internal/config"
	appruntime "github.com/chucklehead-dev/a1s/internal/runtime"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

const (
	ingestStoryBucket        = "customer-ingest-dev"
	ingestStoryFunction      = "s3-processor-dev"
	ingestStoryAlarm         = "lambda-s3-processor-errors"
	ingestStoryAccessDenied  = "AccessDenied: s3:PutObject"
	ingestStoryProcessedPref = "processed/"
)

func TestIntegration_IngestDemoStoryResumesDevRO(t *testing.T) {
	h, callsPath, world := launchIngestDemoStory(t, false)
	waitForIngestStoryActiveList(h, world)

	fm := h.finalModel()
	if fm.state != screenResourceList {
		t.Fatalf("state = %v, status = %q, want resource list", fm.state, fm.status)
	}
	if fm.activeRegionScope == nil || fm.activeRegionScope.ID() != "dev-ro" {
		t.Fatalf("active region scope = %#v, want dev-ro", fm.activeRegionScope)
	}
	if fm.readOnly {
		t.Fatal("integration launcher should not force read-only")
	}
	calls, err := testworld.LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	report := testworld.CheckCalls(world, calls)
	if report.Observed["sts.GetCallerIdentity"] == 0 {
		t.Fatalf("mock calls at %s did not include sts.GetCallerIdentity: %#v", filepath.Dir(callsPath), calls)
	}
	if len(report.Unmatched) != 0 {
		t.Fatalf("unmatched mock calls: %#v", report.Unmatched)
	}
}

func TestIntegration_IngestDemoStoryAlarmPeek(t *testing.T) {
	h, _, world := launchIngestDemoStory(t, true)
	waitForIngestStoryActiveList(h, world)

	runPaletteCommand(h, "alarms")
	h.waitFor("Alarm updated from OK to ALARM")
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	h.waitFor("oldState")
	h.waitFor("newState")

	fm := h.finalModel()
	if fm.overlay != overlayEventStream {
		t.Fatalf("overlay = %v, want event stream", fm.overlay)
	}
	if fm.streams.Pane.Kind != streams.KindAlarms {
		t.Fatalf("pane kind = %v, want alarms", fm.streams.Pane.Kind)
	}
	if fm.streams.Pane.PeekIndex < 0 {
		t.Fatal("alarm event was not peeked; enter should open event detail")
	}
}

func TestIntegration_IngestDemoStoryS3ProcessedPrefixStartsEmpty(t *testing.T) {
	h, _, world := launchIngestDemoStory(t, true)
	waitForIngestStoryActiveList(h, world)

	runPaletteCommand(h, "buckets dev-ro")
	h.waitFor(ingestStoryBucket)
	h.p.Send(tea.KeyPressMsg{Code: '/', Text: "/"})
	h.typeString(ingestStoryBucket)
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	h.waitFor("incoming/")
	h.waitFor(ingestStoryProcessedPref)

	fm := h.finalModel()
	if fm.state != screenS3Browser {
		t.Fatalf("state = %v, want S3 browser", fm.state)
	}
	if fm.s3.Browser.Bucket != ingestStoryBucket {
		t.Fatalf("bucket = %q, want %q", fm.s3.Browser.Bucket, ingestStoryBucket)
	}
	if got := fm.s3.ActivePrefix(); got != "" {
		t.Fatalf("active prefix = %q, want bucket root", got)
	}
	gotFolders, gotObjects := map[string]bool{}, map[string]bool{}
	collectBrowserEntries(&fm.s3, gotFolders, gotObjects)
	for _, want := range []string{"incoming/", ingestStoryProcessedPref} {
		if !gotFolders[want] {
			t.Fatalf("root folder %q missing from the browser listing; got %#v", want, gotFolders)
		}
	}
	if len(gotObjects) != 0 {
		t.Fatalf("root objects = %#v, want only prefix folders before the policy fix", gotObjects)
	}
}

func TestIntegration_IngestDemoStoryLambdaTriage(t *testing.T) {
	h, callsPath, world := launchIngestDemoStory(t, true)
	waitForIngestStoryActiveList(h, world)

	runPaletteCommand(h, "lambda dev-ro")
	h.waitFor(ingestStoryFunction)
	h.p.Send(tea.KeyPressMsg{Code: '/', Text: "/"})
	h.typeString("s3-p")
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	h.p.Send(tea.KeyPressMsg{Code: 'i', Text: "i"})
	h.waitFor("read-only")

	h.p.Send(tea.KeyPressMsg{Code: 'M', Text: "M"})
	h.waitFor("metrics(" + ingestStoryFunction + ")")
	h.waitFor("Errors")
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	h.p.Send(tea.KeyPressMsg{Code: 'l', Text: "l"})
	h.waitFor("logs(/aws/lambda/" + ingestStoryFunction + ")")
	h.waitFor(ingestStoryAccessDenied)

	fm := h.finalModel()
	if fm.overlay != overlayEventStream {
		t.Fatalf("overlay = %v, want event stream", fm.overlay)
	}
	if fm.streams.Pane.Kind != streams.KindLogs {
		t.Fatalf("pane kind = %v, want logs", fm.streams.Pane.Kind)
	}
	calls, err := testworld.LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	if n := countCalls(calls, "lambda", "Invoke"); n != 0 {
		t.Fatalf("read-only invoke gate allowed %d lambda invoke call(s)", n)
	}
	report := testworld.CheckCalls(world, calls)
	if report.Observed["cloudwatch.GetMetricData"] == 0 {
		t.Fatal("metrics pane did not reach CloudWatch GetMetricData")
	}
	if report.Observed["logs.FilterLogEvents"] == 0 {
		t.Fatal("logs pane did not reach CloudWatch Logs FilterLogEvents")
	}
	if len(report.Unmatched) != 0 {
		t.Fatalf("unmatched mock calls: %#v", report.Unmatched)
	}
}

func launchIngestDemoStory(t *testing.T, readOnly bool) (*vtHarness, string, testworld.World) {
	t.Helper()
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:      1,
		DemoStory: testworld.DemoStoryIngest,
	})
	if err != nil {
		t.Fatal(err)
	}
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
		"AWS_ENDPOINT_URL_CLOUDWATCH":         srv.URL,
		"AWS_ENDPOINT_URL_CLOUDWATCH_LOGS":    srv.URL,
		"AWS_ENDPOINT_URL_LAMBDA":             srv.URL,
		"AWS_ENDPOINT_URL_S3":                 srv.URL,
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
	rt := appruntime.New(st, cfg, creds, appruntime.CacheOptions{
		DirOverride: filepath.Join(dir, "cache"),
	})
	rt.ReadOnly = readOnly
	h := startVT(t, newModelWithRuntime(rt))
	return h, callsPath, world
}

func runPaletteCommand(h *vtHarness, command string) {
	h.t.Helper()
	h.p.Send(tea.KeyPressMsg{Code: ':', Text: ":"})
	h.typeString(command)
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
}

func waitForIngestStoryActiveList(h *vtHarness, world testworld.World) {
	h.t.Helper()
	first := firstActiveTypeRow(world)
	if first == "" {
		h.t.Fatal("ingest story has no active-type row")
	}
	h.waitFor(first)
}
