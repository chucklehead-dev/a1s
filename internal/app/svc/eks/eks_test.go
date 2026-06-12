package eks

// Package tests for the EKS kubeconfig + k9s handoff cluster: the modal phase
// machine (confirm gate, preparing, not-ACTIVE and write-failure degrades,
// stale drops), kubeconfig lifecycle on every exit path, and the exit-status
// contract. The k9s ExecProcess handoff itself is the untestable-headless
// boundary — these tests stop at the command the handler returns and at the
// temp file it manages; the integration tier drives a fake k9s binary, and
// live testing of a real k9s session is DELIBERATELY OMITTED (maintainer
// decision).

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// fakeHost records app effects; the package tests assert on them plus modal
// state, never on a real model.
type fakeHost struct {
	status     string
	busy       bool
	closed     int
	errorTitle string
	errorErr   error
}

func (h *fakeHost) SetStatus(status string) { h.status = status }
func (h *fakeHost) SetBusy(busy bool) tea.Cmd {
	h.busy = busy
	return nil
}
func (h *fakeHost) CloseEKSOverlay() { h.closed++ }
func (h *fakeHost) ShowEKSError(title string, _ Target, err error) {
	h.errorTitle = title
	h.errorErr = err
}

type fakeAPI struct {
	info      awsclient.EKSClusterInfo
	err       error
	described []string
}

func (f *fakeAPI) DescribeCluster(_ context.Context, name string) (awsclient.EKSClusterInfo, error) {
	f.described = append(f.described, name)
	if f.err != nil {
		return awsclient.EKSClusterInfo{}, f.err
	}
	return f.info, nil
}

func testComponent(t *testing.T) *Component {
	t.Helper()
	c := New(Options{Keys: appkeys.Default(), Styles: theme.FromPalette(theme.Default)})
	c.Session.KubeconfigDir = t.TempDir()
	return &c
}

func testTarget() Target {
	return Target{
		ClusterName: "prod-cluster",
		ScopeLabel:  "dev us-east-1",
		RoleLabel:   "Admin @ dev (111111111111)",
		Region:      "us-east-1",
		Profile:     "",
	}
}

func activeInfo() awsclient.EKSClusterInfo {
	return awsclient.EKSClusterInfo{
		Name:                     "prod-cluster",
		ARN:                      "arn:aws:eks:us-east-1:111111111111:cluster/prod-cluster",
		Endpoint:                 "https://ABCDEF.gr7.us-east-1.eks.amazonaws.com",
		CertificateAuthorityData: "dGVzdC1jYS1kYXRh",
		Status:                   "ACTIVE",
		Version:                  "1.32",
	}
}

func press(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	default:
		return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
	}
}

// openConfirm opens the modal into the confirm phase with a fake API.
func openConfirm(t *testing.T, api *fakeAPI) (*Component, *fakeHost) {
	t.Helper()
	c := testComponent(t)
	h := &fakeHost{}
	if cmd := c.OpenModal(h, testTarget(), api, "/fake/k9s", "/fake/aws"); cmd != nil {
		t.Fatal("OpenModal returned a command; confirm must fire no AWS call")
	}
	if c.Modal.Phase != PhaseConfirm {
		t.Fatalf("phase = %v after open, want confirm", c.Modal.Phase)
	}
	return c, h
}

// describeTo runs the confirm and lands the DescribeCluster result, returning
// the handoff command HandleClusterDescribed produced.
func describeTo(t *testing.T, c *Component, h *fakeHost, msg ClusterDescribedMsg) tea.Cmd {
	t.Helper()
	if cmd := c.UpdateModal(h, press("y")); cmd == nil {
		t.Fatal("confirm returned no command; want the DescribeCluster batch")
	}
	if c.Modal.Phase != PhasePreparing {
		t.Fatalf("phase = %v after confirm, want preparing", c.Modal.Phase)
	}
	msg.Gen = c.Modal.Gen
	return c.HandleClusterDescribed(h, msg)
}

func TestConfirmFiresDescribeOnlyAfterY(t *testing.T) {
	api := &fakeAPI{info: activeInfo()}
	c, h := openConfirm(t, api)
	if len(api.described) != 0 {
		t.Fatalf("DescribeCluster fired before confirm: %v", api.described)
	}
	cmd := c.UpdateModal(h, press("y"))
	if cmd == nil {
		t.Fatal("confirm returned no command")
	}
	// Running the batched command executes DescribeClusterCmd (and the spinner
	// tick, nil here from the fake host).
	runCmdTree(t, cmd)
	if len(api.described) != 1 || api.described[0] != "prod-cluster" {
		t.Fatalf("described = %v, want [prod-cluster]", api.described)
	}
}

func TestCancelFromConfirmClosesWithoutAWSCall(t *testing.T) {
	api := &fakeAPI{info: activeInfo()}
	c, h := openConfirm(t, api)
	if cmd := c.UpdateModal(h, press("n")); cmd != nil {
		t.Fatal("cancel returned a command")
	}
	if h.closed != 1 {
		t.Fatalf("closed = %d, want 1", h.closed)
	}
	if !strings.Contains(h.status, "cancelled") {
		t.Fatalf("status = %q, want the cancelled notice", h.status)
	}
	if len(api.described) != 0 {
		t.Fatalf("DescribeCluster fired on cancel: %v", api.described)
	}
}

func TestDescribeSuccessWritesKubeconfigAndHandsOff(t *testing.T) {
	c, h := openConfirm(t, &fakeAPI{info: activeInfo()})
	cmd := describeTo(t, c, h, ClusterDescribedMsg{Info: activeInfo()})
	if cmd == nil {
		t.Fatal("HandleClusterDescribed returned no handoff command")
	}
	if h.closed != 1 {
		t.Fatalf("closed = %d, want the modal closed before the handoff", h.closed)
	}
	if !strings.Contains(h.status, "k9s starting for prod-cluster") {
		t.Fatalf("status = %q, want the starting notice", h.status)
	}
	path := c.Modal.handoffKubeconfig
	if path == "" {
		t.Fatal("no handoff kubeconfig path recorded")
	}
	if !strings.HasPrefix(filepath.Base(path), "a1s-eks-") || !strings.HasSuffix(path, ".kubeconfig") {
		t.Fatalf("kubeconfig path = %q, want the a1s-eks-*.kubeconfig temp pattern", path)
	}
	if filepath.Dir(path) != c.Session.KubeconfigDir {
		t.Fatalf("kubeconfig dir = %q, want the session dir %q (never ~/.kube)", filepath.Dir(path), c.Session.KubeconfigDir)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("kubeconfig not written: %v", err)
	}
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Fatalf("kubeconfig perms = %o, want 0600", perm)
	}
}

func TestDescribeFailureRoutesToErrorModalAndWritesNothing(t *testing.T) {
	c, h := openConfirm(t, &fakeAPI{})
	cmd := describeTo(t, c, h, ClusterDescribedMsg{Err: errors.New("AccessDeniedException: nope")})
	if cmd != nil {
		t.Fatal("a failed describe returned a handoff command")
	}
	if h.errorTitle == "" || h.errorErr == nil {
		t.Fatal("describe failure did not route to the app error modal")
	}
	if h.closed != 1 {
		t.Fatalf("closed = %d, want the modal closed into the error modal", h.closed)
	}
	assertNoKubeconfig(t, c.Session.KubeconfigDir)
}

func TestNotActiveClusterDegradesInModal(t *testing.T) {
	info := activeInfo()
	info.Status = "CREATING"
	c, h := openConfirm(t, &fakeAPI{info: info})
	cmd := describeTo(t, c, h, ClusterDescribedMsg{Info: info})
	if cmd != nil {
		t.Fatal("a not-ready cluster returned a handoff command")
	}
	if c.Modal.Phase != PhaseFailed {
		t.Fatalf("phase = %v, want failed for a CREATING cluster", c.Modal.Phase)
	}
	if !strings.Contains(c.Modal.failure, "CREATING") {
		t.Fatalf("failure = %q, want the cluster status named", c.Modal.failure)
	}
	assertNoKubeconfig(t, c.Session.KubeconfigDir)
}

func TestKubeconfigWriteFailureDegradesInModal(t *testing.T) {
	c, h := openConfirm(t, &fakeAPI{info: activeInfo()})
	c.Session.KubeconfigDir = filepath.Join(t.TempDir(), "missing-subdir") // CreateTemp fails
	cmd := describeTo(t, c, h, ClusterDescribedMsg{Info: activeInfo()})
	if cmd != nil {
		t.Fatal("a failed kubeconfig write returned a handoff command")
	}
	if c.Modal.Phase != PhaseFailed {
		t.Fatalf("phase = %v, want failed for a kubeconfig write failure", c.Modal.Phase)
	}
	if !strings.Contains(c.Modal.failure, "kubeconfig") {
		t.Fatalf("failure = %q, want the kubeconfig named", c.Modal.failure)
	}
}

func TestStaleDescribeResultDropped(t *testing.T) {
	c, h := openConfirm(t, &fakeAPI{info: activeInfo()})
	if cmd := c.UpdateModal(h, press("y")); cmd == nil {
		t.Fatal("confirm returned no command")
	}
	staleGen := c.Modal.Gen
	// Esc cancels and bumps the generation.
	if cmd := c.UpdateModal(h, press("esc")); cmd != nil {
		t.Fatal("esc returned a command")
	}
	if cmd := c.HandleClusterDescribed(h, ClusterDescribedMsg{Gen: staleGen, Info: activeInfo()}); cmd != nil {
		t.Fatal("a stale describe produced a handoff command")
	}
	assertNoKubeconfig(t, c.Session.KubeconfigDir)
}

func TestK9sExitCleansUpKubeconfig(t *testing.T) {
	c, h := openConfirm(t, &fakeAPI{info: activeInfo()})
	if cmd := describeTo(t, c, h, ClusterDescribedMsg{Info: activeInfo()}); cmd == nil {
		t.Fatal("no handoff command")
	}
	path := c.Modal.handoffKubeconfig

	if cmd := c.HandleK9sExited(h, K9sExitedMsg{KubeconfigPath: path}); cmd != nil {
		t.Fatal("exit handler returned a command")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("kubeconfig still present after exit: %v", err)
	}
	if want := "k9s session ended: prod-cluster"; h.status != want {
		t.Fatalf("status = %q, want %q", h.status, want)
	}
	if c.Modal.handoffKubeconfig != "" {
		t.Fatal("handoff token not cleared after exit")
	}
}

func TestK9sFailureExitStillCleansUp(t *testing.T) {
	c, h := openConfirm(t, &fakeAPI{info: activeInfo()})
	if cmd := describeTo(t, c, h, ClusterDescribedMsg{Info: activeInfo()}); cmd == nil {
		t.Fatal("no handoff command")
	}
	path := c.Modal.handoffKubeconfig

	c.HandleK9sExited(h, K9sExitedMsg{KubeconfigPath: path, Err: errors.New("exit status 1")})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("kubeconfig still present after a failed exit: %v", err)
	}
	if !strings.Contains(h.status, "k9s failed") {
		t.Fatalf("status = %q, want the failure warning", h.status)
	}
}

func TestK9sExitForOtherHandoffIgnored(t *testing.T) {
	c, h := openConfirm(t, &fakeAPI{info: activeInfo()})
	if cmd := describeTo(t, c, h, ClusterDescribedMsg{Info: activeInfo()}); cmd == nil {
		t.Fatal("no handoff command")
	}
	live := c.Modal.handoffKubeconfig
	h.status = ""
	c.HandleK9sExited(h, K9sExitedMsg{KubeconfigPath: "/tmp/not-this-handoff.kubeconfig"})
	if h.status != "" {
		t.Fatalf("status = %q for an unmatched exit, want untouched", h.status)
	}
	if c.Modal.handoffKubeconfig != live {
		t.Fatal("an unmatched exit cleared the live handoff token")
	}
}

// assertNoKubeconfig asserts the session kubeconfig dir holds no leftover
// temp files (the cleanup-on-error contract).
func assertNoKubeconfig(t *testing.T, dir string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "a1s-eks-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("leftover kubeconfig files: %v", matches)
	}
}

// runCmdTree executes a tea.Cmd and, when it yields a batch, every command in
// it — enough to drive DescribeClusterCmd synchronously in tests.
func runCmdTree(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, sub := range batch {
			runCmdTree(t, sub)
		}
	}
}
