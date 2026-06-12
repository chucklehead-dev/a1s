// Package eks is the EKS kubeconfig + k9s handoff cluster. It implements
// service-wave-design.md §4.5: a hotkey on AWS::EKS::Cluster rows that
// confirms against the cluster and role, resolves the cluster endpoint + CA
// via eks:DescribeCluster through the row's origin-scope client, writes an
// EPHEMERAL kubeconfig to a 0600 temp file (never the user's ~/.kube/config),
// and hands the terminal to the external k9s binary via tea.ExecProcess with
// KUBECONFIG pointed at the temp file — the sessions handoff pattern. On k9s
// exit the temp kubeconfig is deleted and the TUI repaints.
//
// Architecture (the sessions/ecs NEW-feature cluster shape):
//   - Host is the tiny compile-asserted facade for app-effect writes.
//   - Session carries construction-stable deps (keys, styles, the resolved
//     origin-scope describer bound at open time).
//   - Component embeds Session + ModalScreen; embedded once in *model.
//   - Async results carry Gen; mismatched results are dropped (stale guard).
//     The k9s exit is the documented exception: the modal closes BEFORE the
//     terminal handoff, so the exit matches the live handoff's kubeconfig
//     path instead (same exception as the SSM/ECS plugin exits).
//
// LIVE-TIER BOUNDARY: eks:DescribeCluster is mockable and the kubeconfig
// writing is unit-testable, but the k9s ExecProcess handoff is an interactive
// child process that owns the terminal — it cannot be exercised headless.
// Live testing of the actual k9s session is DELIBERATELY OMITTED (maintainer
// decision); harness coverage proves the DescribeCluster call shape, the
// kubeconfig contract, and the suspend/resume + cleanup round-trip against a
// fake k9s binary, never a real cluster interaction.
//
// READ-ONLY GATE: the handoff itself issues only a read (DescribeCluster),
// but k9s holds a live, mutation-capable channel into the cluster —
// write-in-spirit, the same class as ssm:StartSession and ecs:ExecuteCommand.
// The action is read-only-gated at the entry point.
package eks

import (
	"os/exec"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// TargetTypeName is the CloudFormation resource type that triggers the
// kubeconfig + k9s handoff. The AWS::EKS::Cluster primary identifier is the
// cluster name itself.
const TargetTypeName = "AWS::EKS::Cluster"

// K9sBinary is the external Kubernetes TUI the terminal is handed to. It owns
// the Kubernetes API channel end to end; a1s never speaks it.
const K9sBinary = "k9s"

// AWSCLIBinary is the exec credential plugin command the ephemeral kubeconfig
// invokes (`aws eks get-token`), exactly as `aws eks update-kubeconfig`
// prescribes. k9s runs it out-of-process to mint short-lived bearer tokens.
const AWSCLIBinary = "aws"

// InstallHint is the status-line degrade when k9s is missing (the
// session-manager-plugin missing-binary precedent).
const InstallHint = "⚠ k9s not found on PATH — see https://k9scli.io/topics/install/"

// AWSCLIInstallHint is the status-line degrade when the AWS CLI is missing.
// The kubeconfig's exec credential runs `aws eks get-token`, so a handoff
// without it would launch k9s into authentication failures.
const AWSCLIInstallHint = "⚠ aws CLI not found on PATH — the kubeconfig authenticates via `aws eks get-token`; see https://docs.aws.amazon.com/cli/latest/userguide/getting-started-install.html"

// Component bundles the cluster's state; embedded once in the root model.
type Component struct {
	Session Session
	Modal   ModalScreen
}

// Session carries the cluster's construction-stable dependencies. The
// describer is resolved app-side at open time from the row's origin scope.
type Session struct {
	Keys   keys.Map
	Styles theme.Styles

	// API is set by the ServiceAction Factory before OpenModal is called.
	API awsclient.EKSClusterDescriber

	// KubeconfigDir is where the ephemeral kubeconfig is written; empty means
	// the OS temp dir. Tests point it at a sandbox dir (and at an unwritable
	// one for the write-failure path).
	KubeconfigDir string
}

// Options are Component construction inputs; all construction-stable.
type Options struct {
	Keys   keys.Map
	Styles theme.Styles
}

// New constructs a Component with zero-value modal state.
func New(o Options) Component {
	return Component{
		Session: Session{Keys: o.Keys, Styles: o.Styles},
		Modal:   NewModalScreen(),
	}
}

// LookK9s reports the k9s path, or ("", false) when it is not on PATH. The
// lookup is a var so tests can fake a present or absent binary without
// touching PATH.
var LookK9s = func() (string, bool) {
	path, err := exec.LookPath(K9sBinary)
	if err != nil {
		return "", false
	}
	return path, true
}

// LookAWSCLI reports the aws CLI path, or ("", false) when it is not on PATH.
// A var for the same test-injection reason as LookK9s.
var LookAWSCLI = func() (string, bool) {
	path, err := exec.LookPath(AWSCLIBinary)
	if err != nil {
		return "", false
	}
	return path, true
}
