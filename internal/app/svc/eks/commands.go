package eks

import (
	"context"
	"os"
	"os/exec"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// CallTimeout bounds the single AWS call the handoff flow issues.
const CallTimeout = 30 * time.Second

// DescribeClusterCmd resolves the cluster's connection material through the
// row's origin-scope client. Gen attributes the result to the live modal.
func DescribeClusterCmd(api awsclient.EKSClusterDescriber, gen int, name string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		info, err := api.DescribeCluster(ctx, name)
		return ClusterDescribedMsg{Gen: gen, Info: info, Err: err}
	}
}

// K9sHandoffCmd suspends the TUI and hands the terminal to k9s via
// tea.ExecProcess (the $EDITOR pattern), with KUBECONFIG pointed at the
// ephemeral kubeconfig, returning K9sExitedMsg when k9s ends. The package
// owns both ends of the round-trip: this command and the message its handler
// consumes (which deletes the kubeconfig).
//
// LIVE BOUNDARY: this command is the untestable-headless edge — ExecProcess
// hands the real terminal to a child process. Tests exercise it only against
// a fake k9s binary (argv/env/cleanup contract); live testing of an actual
// k9s session is DELIBERATELY OMITTED (maintainer decision), exactly as the
// SSM/ECS plugin handoffs document their websocket channel.
func K9sHandoffCmd(k9sPath, kubeconfigPath string) tea.Cmd {
	cmd := exec.Command(k9sPath) //nolint:gosec // k9sPath comes from exec.LookPath(K9sBinary)
	cmd.Env = append(os.Environ(), "KUBECONFIG="+kubeconfigPath)
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return K9sExitedMsg{KubeconfigPath: kubeconfigPath, Err: err}
	})
}
