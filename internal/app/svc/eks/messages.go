package eks

// Async result messages for the EKS handoff modal. ClusterDescribedMsg
// carries the modal generation (bumped on every open/close); the handler
// drops mismatches — the stale-guard recipe in docs/ARCHITECTURE.md.
// K9sExitedMsg is matched by the live handoff's kubeconfig path (the modal
// closes BEFORE the terminal handoff, exactly as the sessions and ECS exec
// clusters document).

import "github.com/chucklehead-dev/a1s/internal/awsclient"

// ClusterDescribedMsg delivers the eks:DescribeCluster result, or the failure.
type ClusterDescribedMsg struct {
	Gen  int
	Info awsclient.EKSClusterInfo
	Err  error
}

// K9sExitedMsg reports k9s's exit after the tea.ExecProcess handoff.
// KubeconfigPath matches it to the live handoff and is the temp file the
// handler deletes (exit and cleanup ride the same message: the path is the
// handoff token precisely because cleanup must run on every exit).
type K9sExitedMsg struct {
	KubeconfigPath string
	Err            error
}
