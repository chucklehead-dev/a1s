package eks

// Kubeconfig generation tests: document structure (the update-kubeconfig
// shape: cluster/context/user named by ARN, exec credential via
// `aws eks get-token`), profile env propagation, required-field guards, and
// the write contract (temp path, 0600, idempotent removal). JSON is asserted
// by unmarshalling — JSON is a YAML subset, so this is exactly what
// client-go's kubeconfig loader (k9s) consumes.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testConnection() ClusterConnection {
	return ClusterConnection{
		Name:                     "prod-cluster",
		ARN:                      "arn:aws:eks:us-east-1:111111111111:cluster/prod-cluster",
		Endpoint:                 "https://ABCDEF.gr7.us-east-1.eks.amazonaws.com",
		CertificateAuthorityData: "dGVzdC1jYS1kYXRh",
		Region:                   "us-east-1",
	}
}

func decodeKubeconfig(t *testing.T, raw []byte) kubeconfig {
	t.Helper()
	var doc kubeconfig
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("kubeconfig is not valid JSON: %v\n%s", err, raw)
	}
	return doc
}

func TestBuildKubeconfigShape(t *testing.T) {
	raw, err := BuildKubeconfig(testConnection(), "/usr/local/bin/aws", "")
	if err != nil {
		t.Fatal(err)
	}
	doc := decodeKubeconfig(t, raw)

	if doc.APIVersion != "v1" || doc.Kind != "Config" {
		t.Fatalf("apiVersion/kind = %q/%q, want v1/Config", doc.APIVersion, doc.Kind)
	}
	arn := testConnection().ARN
	if len(doc.Clusters) != 1 || doc.Clusters[0].Name != arn {
		t.Fatalf("clusters = %+v, want one entry named by the cluster ARN", doc.Clusters)
	}
	if got := doc.Clusters[0].Cluster.Server; got != testConnection().Endpoint {
		t.Fatalf("server = %q, want the DescribeCluster endpoint", got)
	}
	if got := doc.Clusters[0].Cluster.CertificateAuthorityData; got != "dGVzdC1jYS1kYXRh" {
		t.Fatalf("certificate-authority-data = %q, want the CA verbatim", got)
	}
	if doc.CurrentContext != arn {
		t.Fatalf("current-context = %q, want the ARN", doc.CurrentContext)
	}
	if len(doc.Contexts) != 1 || doc.Contexts[0].Context.Cluster != arn || doc.Contexts[0].Context.User != arn {
		t.Fatalf("contexts = %+v, want cluster+user both the ARN", doc.Contexts)
	}
	if len(doc.Users) != 1 {
		t.Fatalf("users = %+v, want one entry", doc.Users)
	}
	exec := doc.Users[0].User.Exec
	if exec.APIVersion != execAPIVersion {
		t.Fatalf("exec apiVersion = %q, want %q", exec.APIVersion, execAPIVersion)
	}
	if exec.Command != "/usr/local/bin/aws" {
		t.Fatalf("exec command = %q, want the resolved aws CLI path", exec.Command)
	}
	wantArgs := []string{"--region", "us-east-1", "eks", "get-token", "--cluster-name", "prod-cluster", "--output", "json"}
	if strings.Join(exec.Args, " ") != strings.Join(wantArgs, " ") {
		t.Fatalf("exec args = %v, want %v", exec.Args, wantArgs)
	}
	if len(exec.Env) != 0 {
		t.Fatalf("exec env = %v for a non-profile credential, want none", exec.Env)
	}
	if exec.InteractiveMode != "Never" {
		t.Fatalf("interactiveMode = %q, want Never", exec.InteractiveMode)
	}
}

func TestBuildKubeconfigProfileEnv(t *testing.T) {
	raw, err := BuildKubeconfig(testConnection(), "/usr/local/bin/aws", "prod-admin")
	if err != nil {
		t.Fatal(err)
	}
	doc := decodeKubeconfig(t, raw)
	env := doc.Users[0].User.Exec.Env
	if len(env) != 1 || env[0].Name != "AWS_PROFILE" || env[0].Value != "prod-admin" {
		t.Fatalf("exec env = %v, want AWS_PROFILE=prod-admin", env)
	}
}

func TestBuildKubeconfigNamesByClusterNameWithoutARN(t *testing.T) {
	conn := testConnection()
	conn.ARN = ""
	raw, err := BuildKubeconfig(conn, "/usr/local/bin/aws", "")
	if err != nil {
		t.Fatal(err)
	}
	doc := decodeKubeconfig(t, raw)
	if doc.CurrentContext != "prod-cluster" {
		t.Fatalf("current-context = %q, want the cluster-name fallback", doc.CurrentContext)
	}
}

func TestBuildKubeconfigRejectsIncompleteMaterial(t *testing.T) {
	for _, breakIt := range []func(*ClusterConnection){
		func(c *ClusterConnection) { c.Name = "" },
		func(c *ClusterConnection) { c.Endpoint = "" },
		func(c *ClusterConnection) { c.CertificateAuthorityData = "" },
	} {
		conn := testConnection()
		breakIt(&conn)
		if _, err := BuildKubeconfig(conn, "/usr/local/bin/aws", ""); err == nil {
			t.Fatalf("BuildKubeconfig accepted incomplete material: %+v", conn)
		}
	}
}

func TestWriteKubeconfigTempPathAndPerms(t *testing.T) {
	dir := t.TempDir()
	path, err := WriteKubeconfig(dir, []byte("{}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != dir {
		t.Fatalf("path dir = %q, want %q", filepath.Dir(path), dir)
	}
	base := filepath.Base(path)
	if !strings.HasPrefix(base, "a1s-eks-") || !strings.HasSuffix(base, ".kubeconfig") {
		t.Fatalf("path base = %q, want the a1s-eks-*.kubeconfig pattern", base)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Fatalf("perms = %o, want 0600", perm)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "{}\n" {
		t.Fatalf("content = %q, want the document verbatim", raw)
	}
}

func TestWriteKubeconfigDefaultsToOSTempDir(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	path, err := WriteKubeconfig("", []byte("{}\n"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
	if filepath.Dir(path) != os.TempDir() {
		t.Fatalf("path dir = %q, want the OS temp dir %q", filepath.Dir(path), os.TempDir())
	}
}

func TestRemoveKubeconfigIdempotent(t *testing.T) {
	dir := t.TempDir()
	path, err := WriteKubeconfig(dir, []byte("{}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := RemoveKubeconfig(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file still present: %v", err)
	}
	// A second removal (and a blank path) must be no-ops.
	if err := RemoveKubeconfig(path); err != nil {
		t.Fatalf("second removal errored: %v", err)
	}
	if err := RemoveKubeconfig(""); err != nil {
		t.Fatalf("blank-path removal errored: %v", err)
	}
}
