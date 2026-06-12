//go:build integration

package main

// Integration coverage for the EKS kubeconfig + k9s handoff, mirroring the
// SSM session test in vt_ssm_test.go: a generated EKS-cluster world served by
// the in-process mock, the real tea.Program, enter → confirm → the real
// eks:DescribeCluster against the mock (call shape asserted from the call
// log), and the tea.ExecProcess handoff exercised against a fake k9s on PATH
// that records its KUBECONFIG env + the kubeconfig content and exits 0.
//
// Boundary: the mock does NOT model the Kubernetes API — the real k9s handoff
// (an actual interactive cluster session) is the untestable-headless edge.
// Live testing of a real k9s session is DELIBERATELY OMITTED (maintainer
// decision); this test proves the DescribeCluster call shape, the ephemeral
// kubeconfig contract (temp path, content, KUBECONFIG env), the
// suspend/resume round-trip, and the cleanup-on-exit.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/testworld"
)

// writeEKSCorpus writes the AWS::EKS::Cluster schema into a temp corpus dir
// and returns the dir path. The schema pins the active type to EKS clusters
// so the enter handoff entry is live.
func writeEKSCorpus(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	schema := map[string]any{
		"typeName":          "AWS::EKS::Cluster",
		"provisioningType":  "FULLY_MUTABLE",
		"primaryIdentifier": []string{"/properties/Name"},
		"properties": map[string]any{
			"Name": map[string]any{"type": "string"},
			"Arn":  map[string]any{"type": "string"},
		},
		"handlers": map[string]any{"read": map[string]any{}, "list": map[string]any{}},
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AWS__EKS__Cluster_schema.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// fakeK9s puts executable k9s and aws binaries on PATH. The fake k9s records
// its KUBECONFIG env value and copies the kubeconfig content (the file is
// deleted by the app after exit, so the copy is the post-hoc evidence), then
// exits 0. The fake aws is never executed — the kubeconfig's exec credential
// plugin only runs inside a real k9s — but LookAWSCLI must resolve it.
func fakeK9s(t *testing.T) (envPath, copyPath string) {
	t.Helper()
	dir := t.TempDir()
	envPath = filepath.Join(dir, "kubeconfig-env.txt")
	copyPath = filepath.Join(dir, "kubeconfig-copy.json")
	script := "#!/bin/sh\nprintf '%s\\n' \"$KUBECONFIG\" > \"" + envPath + "\"\ncat \"$KUBECONFIG\" > \"" + copyPath + "\"\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "k9s"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "aws"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return envPath, copyPath
}

// TestIntegration_EKSHandoffWritesKubeconfigAndCleansUp drives the whole
// handoff: enter opens the confirm naming cluster + role, 'y' confirms, the
// real SDK client issues DescribeCluster against the mock, the ephemeral
// kubeconfig is written and handed to the fake k9s via KUBECONFIG, and the
// exit deletes it.
func TestIntegration_EKSHandoffWritesKubeconfigAndCleansUp(t *testing.T) {
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:      53,
		Profile:   testworld.ProfileSwarm,
		Features:  &testworld.SwarmFeatures{}, // one region, one type, three rows
		CorpusDir: writeEKSCorpus(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	if world.Oracle.ActiveType != "AWS::EKS::Cluster" {
		t.Fatalf("active type = %s, want the EKS cluster corpus", world.Oracle.ActiveType)
	}
	region := world.Regions[0]

	// Seed a deterministic EKS cluster fixture per generated row, so whichever
	// row is selected resolves through the mock (the SSM-fixture pattern).
	for _, id := range world.Oracle.Identifiers {
		world.EKSClusters = append(world.EKSClusters, testworld.EKSClusterFixture{
			Region:                   region,
			Name:                     id,
			CertificateAuthorityData: "dGVzdC1jYS1kYXRh",
			Status:                   "ACTIVE",
			Version:                  "1.32",
		})
	}
	world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "eks")

	envPath, copyPath := fakeK9s(t)
	h, callsPath := launchWorld(t, world)
	for _, id := range world.Oracle.Identifiers {
		h.waitFor(id)
	}
	selected := world.Oracle.Identifiers[0]

	// tea.ExecProcess releases the terminal before running k9s; close the
	// write end of the pipe so the input read loop can exit.
	_ = h.pw.Close()

	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	// The confirm modal names the cluster and warns about the live channel.
	h.waitFor("Launch k9s")
	h.waitFor("cluster: " + selected)
	// Confirm: DescribeCluster hits the mock, the kubeconfig is written, the
	// fake k9s runs and exits 0, and the final status names the cluster.
	h.typeString("y")
	h.waitFor("k9s session ended: " + selected)

	calls, err := testworld.LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	describeCalls := 0
	for _, call := range calls {
		if call.Service != "eks" || call.Operation != "DescribeCluster" {
			continue
		}
		describeCalls++
		if !call.Matched {
			t.Errorf("DescribeCluster call unmatched: %#v", call)
		}
		if call.Region != region {
			t.Errorf("DescribeCluster signed for region %q, want %q", call.Region, region)
		}
		if got, _ := call.Request["name"].(string); got != selected {
			t.Errorf("DescribeCluster name = %q, want %q", got, selected)
		}
	}
	if describeCalls != 1 {
		t.Fatalf("observed %d DescribeCluster calls, want 1", describeCalls)
	}

	// The fake k9s received KUBECONFIG pointing at the ephemeral temp file.
	deadline := time.Now().Add(3 * time.Second)
	var rawEnv []byte
	for time.Now().Before(deadline) {
		if rawEnv, err = os.ReadFile(envPath); err == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("the fake k9s never recorded KUBECONFIG: %v", err)
	}
	kubeconfigPath := strings.TrimSpace(string(rawEnv))
	base := filepath.Base(kubeconfigPath)
	if !strings.HasPrefix(base, "a1s-eks-") || !strings.HasSuffix(base, ".kubeconfig") {
		t.Fatalf("KUBECONFIG = %q, want the a1s-eks-*.kubeconfig temp pattern", kubeconfigPath)
	}
	if strings.Contains(kubeconfigPath, ".kube"+string(os.PathSeparator)+"config") {
		t.Fatalf("KUBECONFIG = %q points at a real ~/.kube/config", kubeconfigPath)
	}
	// Cleanup: the temp kubeconfig is gone after the exit.
	if _, err := os.Stat(kubeconfigPath); !os.IsNotExist(err) {
		t.Fatalf("kubeconfig still present after k9s exit: %v", err)
	}

	// Content contract: the copy the fake k9s took is the update-kubeconfig
	// shape with the mocked endpoint/CA and the get-token exec plugin.
	rawCopy, err := os.ReadFile(copyPath)
	if err != nil {
		t.Fatalf("the fake k9s never copied the kubeconfig: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(rawCopy, &doc); err != nil {
		t.Fatalf("kubeconfig is not valid JSON/YAML: %v\n%s", err, rawCopy)
	}
	text := string(rawCopy)
	for _, want := range []string{
		"certificate-authority-data", "dGVzdC1jYS1kYXRh",
		".eks.amazonaws.com", "get-token",
		"--cluster-name", selected,
		"--region", region,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("kubeconfig missing %q:\n%s", want, text)
		}
	}

	fm := h.finalModel()
	if fm.overlay != overlayNone {
		t.Errorf("final overlay = %v, want none after the handoff round-trip", fm.overlay)
	}
	if !strings.Contains(fm.status, "k9s session ended: "+selected) {
		t.Errorf("final status = %q, want the ended notice naming the cluster", fm.status)
	}
}
