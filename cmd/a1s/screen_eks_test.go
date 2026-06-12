package main

// EKS kubeconfig + k9s handoff tests: hotkey gating (type, selection,
// read-only fall-through, k9s/aws-CLI presence), overlay routing, the
// confirm→preparing→handoff flow, kubeconfig lifecycle through the model's
// message routing, stale-result drops, and golden frames. Pure-state tier —
// commands are discarded; a fake EKSClusterDescriber stands in for AWS, and
// svceks.LookK9s/LookAWSCLI are stubbed so no test depends on local installs.
//
// BOUNDARY: the k9s tea.ExecProcess handoff itself is untestable headless
// (it hands the real terminal to a child process); these tests stop at the
// discarded handoff command and at the kubeconfig file the flow manages,
// exactly as the SSM/invoke suites document. Live testing of a real k9s
// session is DELIBERATELY OMITTED (maintainer decision).

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	svceks "github.com/chucklehead-dev/a1s/internal/app/svc/eks"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// fakeEKSAPI satisfies the providers seam so opening the modal never builds
// AWS clients (pure-state tests discard the describe command anyway).
type fakeEKSAPI struct{}

func (fakeEKSAPI) DescribeCluster(_ context.Context, name string) (awsclient.EKSClusterInfo, error) {
	return awsclient.EKSClusterInfo{
		Name:                     name,
		ARN:                      "arn:aws:eks:us-east-1:111111111111:cluster/" + name,
		Endpoint:                 "https://ABCDEF.gr7.us-east-1.eks.amazonaws.com",
		CertificateAuthorityData: "dGVzdC1jYS1kYXRh",
		Status:                   "ACTIVE",
		Version:                  "1.32",
	}, nil
}

// withFakeK9s stubs the k9s lookup for the test's duration.
func withFakeK9s(t *testing.T, present bool) {
	t.Helper()
	prev := svceks.LookK9s
	svceks.LookK9s = func() (string, bool) {
		if !present {
			return "", false
		}
		return "/fake/k9s", true
	}
	t.Cleanup(func() { svceks.LookK9s = prev })
}

// withFakeAWSCLI stubs the aws CLI lookup for the test's duration.
func withFakeAWSCLI(t *testing.T, present bool) {
	t.Helper()
	prev := svceks.LookAWSCLI
	svceks.LookAWSCLI = func() (string, bool) {
		if !present {
			return "", false
		}
		return "/fake/aws", true
	}
	t.Cleanup(func() { svceks.LookAWSCLI = prev })
}

// browsingClusters is browsingWithRows retyped to AWS::EKS::Cluster with the
// EKS provider stubbed, both binaries present, and the kubeconfig dir
// sandboxed.
func browsingClusters(t *testing.T) model {
	t.Helper()
	withFakeK9s(t, true)
	withFakeAWSCLI(t, true)
	m := withType(t, svceks.TargetTypeName)
	m.providers.eks = func(*awsSession) eksDescriberAPI { return fakeEKSAPI{} }
	m.eksHandoff.Session.KubeconfigDir = t.TempDir()
	return m
}

// activeClusterInfo is the ACTIVE DescribeCluster answer for the selected
// sample row (identifier "bucket-alpha" in the shared harness page).
func activeClusterInfo(name string) awsclient.EKSClusterInfo {
	return awsclient.EKSClusterInfo{
		Name:                     name,
		ARN:                      "arn:aws:eks:us-east-1:111111111111:cluster/" + name,
		Endpoint:                 "https://ABCDEF.gr7.us-east-1.eks.amazonaws.com",
		CertificateAuthorityData: "dGVzdC1jYS1kYXRh",
		Status:                   "ACTIVE",
		Version:                  "1.32",
	}
}

func TestEKSEnterOpensConfirmOnClusterRows(t *testing.T) {
	m := drive(browsingClusters(t), keyName(tea.KeyEnter))

	if m.overlay != overlayEKS {
		t.Fatalf("overlay = %v after enter, want overlayEKS", m.overlay)
	}
	if m.eksHandoff.Modal.Phase != svceks.PhaseConfirm {
		t.Fatalf("phase = %v, want the confirm", m.eksHandoff.Modal.Phase)
	}
	target := m.eksHandoff.Modal.Target
	if target.ClusterName != "bucket-alpha" {
		t.Fatalf("cluster = %q, want the selected row identifier", target.ClusterName)
	}
	if !strings.Contains(target.RoleLabel, "AdministratorAccess") {
		t.Fatalf("role label = %q, want the origin credential identity", target.RoleLabel)
	}
	if target.Region != "us-east-1" {
		t.Fatalf("region = %q, want the origin scope region", target.Region)
	}
	// The confirm names cluster and role before any AWS call.
	f := frame(m)
	for _, want := range []string{"Launch k9s", "bucket-alpha", "AdministratorAccess"} {
		if !strings.Contains(f, want) {
			t.Fatalf("confirm frame missing %q:\n%s", want, f)
		}
	}
}

func TestEKSEnterFallsThroughOnOtherTypes(t *testing.T) {
	m := browsingClusters(t)
	m.aws.typeName = "AWS::S3::Bucket" // not the kinesis/dynamo/sfn/secrets types either
	m = step(m, keyName(tea.KeyEnter))
	if m.overlay == overlayEKS {
		t.Fatal("enter on a non-EKS row opened the EKS handoff")
	}
}

func TestEKSEnterNoRowNoModal(t *testing.T) {
	m := browsingClusters(t)
	m.browse.List.Reset() // drop the rows; no selection target
	m = step(m, keyName(tea.KeyEnter))
	if m.overlay == overlayEKS {
		t.Fatal("enter with no rows opened the EKS handoff")
	}
}

// TestEKSEnterReadOnlyFallsThroughToDetail: in read-only mode the ReadOnly
// entry returns handled=false (the §2.3 skip), so enter keeps its
// non-mutating open-detail meaning on the row — no handoff, no status notice.
func TestEKSEnterReadOnlyFallsThroughToDetail(t *testing.T) {
	m := browsingClusters(t)
	m.readOnly = true
	m = step(m, keyName(tea.KeyEnter))
	if m.overlay == overlayEKS {
		t.Fatal("read-only mode opened the EKS handoff")
	}
	if m.state != screenResourceDetail {
		t.Fatalf("state = %v, want the detail screen (enter falls through)", m.state)
	}
	if strings.Contains(m.status, "read-only") {
		t.Fatalf("status = %q, want no notice (silent fall-through)", m.status)
	}
}

func TestEKSEnterDegradesToInstallHintWithoutK9s(t *testing.T) {
	m := browsingClusters(t)
	withFakeK9s(t, false)
	m = step(m, keyName(tea.KeyEnter))
	if m.overlay == overlayEKS {
		t.Fatal("missing k9s still opened the handoff")
	}
	if !strings.Contains(m.status, "k9s not found") {
		t.Fatalf("status = %q, want the k9s install hint", m.status)
	}
}

func TestEKSEnterDegradesToInstallHintWithoutAWSCLI(t *testing.T) {
	m := browsingClusters(t)
	withFakeAWSCLI(t, false)
	m = step(m, keyName(tea.KeyEnter))
	if m.overlay == overlayEKS {
		t.Fatal("missing aws CLI still opened the handoff")
	}
	if !strings.Contains(m.status, "aws CLI not found") {
		t.Fatalf("status = %q, want the aws CLI install hint", m.status)
	}
}

func TestEKSConfirmFlowReachesPreparingThenHandsOff(t *testing.T) {
	m := drive(browsingClusters(t), keyName(tea.KeyEnter))
	dir := m.eksHandoff.Session.KubeconfigDir

	m = step(m, hotkey('y'))
	if m.eksHandoff.Modal.Phase != svceks.PhasePreparing {
		t.Fatalf("phase = %v after confirm, want preparing", m.eksHandoff.Modal.Phase)
	}
	if m.overlay != overlayEKS {
		t.Fatalf("overlay = %v while preparing, want the handoff modal", m.overlay)
	}

	// DescribeCluster lands: the kubeconfig is written, the modal closes, and
	// the handoff status is set (the ExecProcess command itself is discarded —
	// the untestable-headless boundary).
	m = step(m, svceks.ClusterDescribedMsg{
		Gen:  m.eksHandoff.Modal.Gen,
		Info: activeClusterInfo("bucket-alpha"),
	})
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v after describe, want none (terminal handoff)", m.overlay)
	}
	if !strings.Contains(m.status, "k9s starting for bucket-alpha") {
		t.Fatalf("status = %q, want the starting notice", m.status)
	}
	matches, err := filepath.Glob(filepath.Join(dir, "a1s-eks-*.kubeconfig"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("kubeconfig files = %v (err %v), want exactly one", matches, err)
	}

	// k9s exits: the temp kubeconfig is deleted and the status repaints.
	m = step(m, svceks.K9sExitedMsg{KubeconfigPath: matches[0]})
	if want := "k9s session ended: bucket-alpha"; m.status != want {
		t.Fatalf("status = %q, want %q", m.status, want)
	}
	if _, err := os.Stat(matches[0]); !os.IsNotExist(err) {
		t.Fatalf("kubeconfig still present after exit: %v", err)
	}
}

func TestEKSStaleDescribeDropped(t *testing.T) {
	m := drive(browsingClusters(t), keyName(tea.KeyEnter), hotkey('y'))
	staleGen := m.eksHandoff.Modal.Gen

	// Esc closes the modal and bumps the generation.
	m = step(m, keyName(tea.KeyEscape))
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v after esc, want none", m.overlay)
	}
	m.status = ""

	m = step(m, svceks.ClusterDescribedMsg{Gen: staleGen, Info: activeClusterInfo("bucket-alpha")})
	if m.status != "" {
		t.Fatalf("status = %q after a stale describe, want untouched", m.status)
	}
	matches, _ := filepath.Glob(filepath.Join(m.eksHandoff.Session.KubeconfigDir, "a1s-eks-*"))
	if len(matches) != 0 {
		t.Fatalf("a stale describe wrote a kubeconfig: %v", matches)
	}
}

// TestEKSDescribeFailureOpensErrorModal verifies that a DescribeCluster
// failure closes the handoff modal and opens the app-level error modal with
// the full error text (the SSM start-failure routing precedent).
func TestEKSDescribeFailureOpensErrorModal(t *testing.T) {
	m := drive(browsingClusters(t), keyName(tea.KeyEnter), hotkey('y'))

	longErr := errStub("AccessDeniedException: user is not authorized to perform: eks:DescribeCluster on resource: arn:aws:eks:us-east-1:111111111111:cluster/bucket-alpha")
	m = step(m, svceks.ClusterDescribedMsg{Gen: m.eksHandoff.Modal.Gen, Err: longErr})

	if m.overlay != overlayError {
		t.Fatalf("overlay = %v after describe failure, want overlayError", m.overlay)
	}
	if !strings.Contains(m.errorModal.reason, "AccessDeniedException") {
		t.Errorf("errorModal.reason = %q, want the full AccessDeniedException text", m.errorModal.reason)
	}
}

func TestEKSEnterSuppressedWhileFilterFocused(t *testing.T) {
	// enter typed into the resource filter belongs to the filter, not the
	// handoff hotkey.
	m := drive(browsingClusters(t), hotkey('/'))
	if m.overlay != overlayResourceFilter {
		t.Fatalf("overlay = %v, want the filter prompt", m.overlay)
	}
	m = step(m, keyName(tea.KeyEnter))
	if m.overlay == overlayEKS {
		t.Fatal("enter in the filter prompt opened the EKS handoff")
	}
}

func TestEKSModalGoldens(t *testing.T) {
	m := drive(browsingClusters(t), keyName(tea.KeyEnter))
	assertGolden(t, "eks/confirm", frame(m))

	mPrep := drive(m, hotkey('y'))
	assertGolden(t, "eks/preparing", frame(mPrep))

	info := activeClusterInfo("bucket-alpha")
	info.Status = "CREATING"
	mFailed := step(mPrep, svceks.ClusterDescribedMsg{Gen: mPrep.eksHandoff.Modal.Gen, Info: info})
	assertGolden(t, "eks/not_active", frame(mFailed))
}
