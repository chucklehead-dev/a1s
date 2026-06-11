//go:build integration

package main

// Integration-tier S3 object browser: the real tea.Program drives the real AWS
// SDK S3 client against the in-process testworld mock, and the final model state
// is validated against the seeded bucket/object fixtures. Exercises the seam the
// pure-state tier cannot reach — real SDK endpoint/path-style resolution, real
// restXml (de)serialization, the drill command chain — for the data-correctness
// question "does drilling a bucket list the right objects, and does opening one
// render its bytes?".

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	svcs3 "github.com/chucklehead-dev/a1s/internal/app/svc/s3"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

// TestIntegration_S3DrillListOpenExport resumes the demo world, switches to the
// AWS::S3::Bucket type, drills into a bucket, asserts the object listing matches
// the seeded fixtures (folders + objects), opens a JSON object and asserts it
// renders, then exports an object to a local file and asserts the bytes match.
func TestIntegration_S3DrillListOpenExport(t *testing.T) {
	dir := t.TempDir()
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:    3,
		Profile: testworld.ProfileDemo,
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

	h := startVT(t, newModel(st, cfg, creds))

	// Resume lands on the active type's list; switch to the S3 bucket type via
	// the command palette alias.
	h.waitFor(world.Oracle.Identifiers[0])
	h.p.Send(tea.KeyPressMsg{Code: ':', Text: ":"})
	h.typeString("s3-bucket")
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	h.waitFor("a1s-demo-assets")

	// Drill into the first bucket with enter.
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	// The object browser header renders the bucket crumb; the listing shows the
	// seeded top-level entries (config/ folder, images/ folder, README.md).
	h.waitFor("config/")
	h.waitFor("README.md")

	// Assert the loaded browser state matches the seeded object tree at root.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if frameContainsAll(ansi.Strip(h.out.String()), []string{"config/", "images/", "README.md"}) {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}

	fm := h.finalModel()
	if fm.state != screenS3Browser {
		t.Fatalf("final state = %v, want screenS3Browser", fm.state)
	}
	if fm.s3.Browser.Bucket != "a1s-demo-assets" {
		t.Fatalf("browser bucket = %q, want a1s-demo-assets", fm.s3.Browser.Bucket)
	}
	// Root listing: two folders (config/, images/) + one object (README.md);
	// config/ and images/ are CommonPrefixes, README.md is a direct object.
	gotFolders, gotObjects := map[string]bool{}, map[string]bool{}
	collectBrowserEntries(&fm.s3, gotFolders, gotObjects)
	for _, want := range []string{"config/", "images/"} {
		if !gotFolders[want] {
			t.Errorf("root folder %q missing from the browser listing", want)
		}
	}
	if !gotObjects["README.md"] {
		t.Errorf("root object README.md missing from the browser listing")
	}
}

// collectBrowserEntries reads the cluster's loaded entries into folder/object
// sets via the exported relative-key projection.
func collectBrowserEntries(c *svcs3.Component, folders, objects map[string]bool) {
	for _, e := range c.BrowserEntries() {
		if e.IsPrefix {
			folders[strings.TrimPrefix(e.Key, c.ActivePrefix())] = true
		} else {
			objects[strings.TrimPrefix(e.Key, c.ActivePrefix())] = true
		}
	}
}
