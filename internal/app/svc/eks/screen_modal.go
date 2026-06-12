package eks

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// Phase is the modal's interaction step. §4.5's states map onto it as
// confirm → preparing(kubeconfig) → handoff(k9s) → exited(cleanup): the
// handoff and exit happen after the modal closes (the documented stale-guard
// exception), so only the pre-handoff steps are phases here.
type Phase int

const (
	// PhaseConfirm is the y/n confirmation naming cluster, scope, and role —
	// shown BEFORE any AWS call (the handoff is read-only-gated and
	// confirm-gated; DescribeCluster only fires once the operator commits).
	PhaseConfirm Phase = iota
	// PhasePreparing waits on DescribeCluster, then writes the kubeconfig.
	PhasePreparing
	// PhaseFailed shows a not-ready cluster or kubeconfig failure until
	// dismissed (DescribeCluster API failures route to the app error modal).
	PhaseFailed
)

// Target identifies the cluster a handoff targets, plus the display and
// kubeconfig context resolved app-side from the row's origin scope.
type Target struct {
	// ClusterName is the EKS cluster name (the AWS::EKS::Cluster identifier).
	ClusterName string
	ScopeLabel  string // origin scope alias + region for display
	RoleLabel   string // credential identity ("role @ account")
	Region      string
	// Profile is the source SDK profile name exported to the kubeconfig's
	// exec plugin via AWS_PROFILE ("" for non-profile credentials; the
	// get-token call then uses the CLI's ambient chain).
	Profile string
}

// ModalScreen is the EKS handoff modal: confirmation and the
// describe/kubeconfig/handoff tail.
type ModalScreen struct {
	Phase Phase
	// Gen is the modal generation, the stale-guard discriminator for
	// ClusterDescribedMsg.
	Gen    int
	Target Target

	failure string

	k9sPath    string
	awsCLIPath string

	// handoffKubeconfig is the live handoff's temp kubeconfig path — the
	// token K9sExitedMsg is matched by (and the file the handler deletes).
	handoffKubeconfig string
	handoffCluster    string // cluster name for the exit notice

	w, h int
}

func NewModalScreen() ModalScreen {
	return ModalScreen{}
}

func (s *ModalScreen) SetSize(w, h int) {
	s.w, s.h = w, h
}

// TextEntryFocused always returns false (no text fields in this modal).
func (s *ModalScreen) TextEntryFocused() bool { return false }

// OpenModal opens the confirmation for the given target. No AWS call fires
// until the operator confirms — the confirm gate precedes DescribeCluster,
// unlike the SSM/ECS modals whose opening verification is itself the
// pre-confirm content.
func (c *Component) OpenModal(h Host, target Target, api awsclient.EKSClusterDescriber, k9sPath, awsCLIPath string) tea.Cmd {
	s := &c.Modal
	s.Gen++
	s.Phase = PhaseConfirm
	s.Target = target
	s.failure = ""
	s.k9sPath = k9sPath
	s.awsCLIPath = awsCLIPath
	c.Session.API = api
	h.SetStatus("")
	return nil
}

// closeModal is the shared teardown: bump the generation so in-flight results
// drop, clear the spinner, and flip the app overlay closed.
func (c *Component) closeModal(h Host) {
	c.Modal.Gen++
	c.Modal.Phase = PhaseConfirm
	h.SetBusy(false)
	h.CloseEKSOverlay()
}

// UpdateModal routes one message to the modal.
func (c *Component) UpdateModal(h Host, msg tea.Msg) tea.Cmd {
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch c.Modal.Phase {
	case PhaseConfirm:
		return c.updateConfirm(h, km)
	case PhasePreparing:
		// Waiting for async — only allow cancel.
		if km.String() == "esc" {
			c.closeModal(h)
			h.SetStatus("k9s handoff cancelled")
		}
		return nil
	case PhaseFailed:
		switch km.String() {
		case "esc", "enter", "n":
			c.closeModal(h)
		}
		return nil
	}
	return nil
}

func (c *Component) updateConfirm(h Host, km tea.KeyPressMsg) tea.Cmd {
	s := &c.Modal
	switch km.String() {
	case "y", "enter":
		s.Phase = PhasePreparing
		return tea.Batch(h.SetBusy(true), DescribeClusterCmd(c.Session.API, s.Gen, s.Target.ClusterName))
	case "n", "esc":
		c.closeModal(h)
		h.SetStatus("k9s handoff cancelled")
	}
	return nil
}

// fail parks the modal on the failure screen.
func (s *ModalScreen) fail(reason string) {
	s.Phase = PhaseFailed
	s.failure = reason
}

// clusterStatusActive is the only DescribeCluster status that accepts
// Kubernetes API traffic (generated eks/types ClusterStatus enum string).
const clusterStatusActive = "ACTIVE"

// HandleClusterDescribed lands the DescribeCluster result. Stale generations
// drop; an API failure closes the modal into the app error modal; a
// non-ACTIVE cluster or a kubeconfig write failure parks on PhaseFailed. On
// success the ephemeral kubeconfig is written (0600, temp path) and the modal
// closes before the terminal is handed to k9s.
func (c *Component) HandleClusterDescribed(h Host, msg ClusterDescribedMsg) tea.Cmd {
	s := &c.Modal
	if msg.Gen != s.Gen {
		return nil
	}
	h.SetBusy(false)
	if msg.Err != nil {
		target := s.Target
		c.closeModal(h)
		h.ShowEKSError("Could not describe EKS cluster", target, msg.Err)
		return nil
	}
	if msg.Info.Status != clusterStatusActive {
		s.fail("cluster status is " + msg.Info.Status + " — only ACTIVE clusters accept API traffic")
		return nil
	}
	doc, err := BuildKubeconfig(ClusterConnection{
		Name:                     msg.Info.Name,
		ARN:                      msg.Info.ARN,
		Endpoint:                 msg.Info.Endpoint,
		CertificateAuthorityData: msg.Info.CertificateAuthorityData,
		Region:                   s.Target.Region,
	}, s.awsCLIPath, s.Target.Profile)
	if err != nil {
		s.fail("could not build the kubeconfig: " + err.Error())
		return nil
	}
	path, err := WriteKubeconfig(c.Session.KubeconfigDir, doc)
	if err != nil {
		s.fail("could not write the kubeconfig: " + err.Error())
		return nil
	}
	s.handoffKubeconfig = path
	s.handoffCluster = msg.Info.Name
	k9sPath := s.k9sPath
	c.closeModal(h)
	h.SetStatus("k9s starting for " + msg.Info.Name)
	return K9sHandoffCmd(k9sPath, path)
}

// HandleK9sExited lands k9s's exit after the terminal handoff, matched by the
// live handoff's kubeconfig path. The ephemeral kubeconfig is deleted on
// EVERY exit path — success and failure alike — and the status repaints.
func (c *Component) HandleK9sExited(h Host, msg K9sExitedMsg) tea.Cmd {
	s := &c.Modal
	if s.handoffKubeconfig == "" || msg.KubeconfigPath != s.handoffKubeconfig {
		return nil
	}
	cluster := s.handoffCluster
	s.handoffKubeconfig = ""
	s.handoffCluster = ""
	cleanupErr := RemoveKubeconfig(msg.KubeconfigPath)
	switch {
	case msg.Err != nil:
		h.SetStatus("⚠ " + K9sBinary + " failed: " + msg.Err.Error())
	case cleanupErr != nil:
		h.SetStatus("⚠ k9s session ended: " + cluster + " (kubeconfig cleanup failed: " + cleanupErr.Error() + ")")
	default:
		h.SetStatus("k9s session ended: " + cluster)
	}
	return nil
}

// ModalHelpBindings reports the modal's live key help for the footer.
func (c *Component) ModalHelpBindings() []key.Binding {
	switch c.Modal.Phase {
	case PhaseConfirm:
		return []key.Binding{
			key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "launch k9s")),
			key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "cancel")),
		}
	default:
		return []key.Binding{
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "close")),
		}
	}
}
