//go:build integration

package main

import (
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/chucklehead-dev/a1s/internal/config"
	appruntime "github.com/chucklehead-dev/a1s/internal/runtime"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

func TestIntegration_IngestDemoStoryResumesDevRO(t *testing.T) {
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
	h := startVT(t, newModelWithRuntime(rt))
	h.waitFor(world.Oracle.Identifiers[0])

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
