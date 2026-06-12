package main

// EKS kubeconfig + k9s handoff entry point: the list-row `enter` hotkey on
// AWS::EKS::Cluster rows (the §5 spine: enter drills into the type's primary
// surface, which for an EKS cluster IS the k9s handoff). The EKS describer
// resolves through the row's origin scope (group rows describe through their
// member region, never the group); the confirm modal, kubeconfig lifecycle,
// stale guards, and the k9s ExecProcess handoff live in internal/app/svc/eks.

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	svceks "github.com/chucklehead-dev/a1s/internal/app/svc/eks"
)

// eksHandoffAvailable reports whether the selected list row can open the EKS
// handoff modal: browsing AWS::EKS::Cluster with a row selected.
func (m *model) eksHandoffAvailable() bool {
	if m.state != screenResourceList || m.aws == nil {
		return false
	}
	if m.aws.typeName != svceks.TargetTypeName {
		return false
	}
	return m.browse.List.SelectedID() != ""
}

// openEKSHandoff opens the k9s confirm modal for the selected cluster row.
// Missing binaries degrade to status install hints before anything else
// happens (the session-manager-plugin precedent): k9s first, then the aws CLI
// the kubeconfig's exec credential plugin needs.
func (m *model) openEKSHandoff() tea.Cmd {
	if !m.eksHandoffAvailable() {
		return nil
	}
	k9sPath, ok := svceks.LookK9s()
	if !ok {
		m.status = svceks.InstallHint
		return nil
	}
	awsPath, ok := svceks.LookAWSCLI()
	if !ok {
		m.status = svceks.AWSCLIInstallHint
		return nil
	}
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	api, err := m.eksDescriberForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open k9s handoff", err, m.resourceErrorFields("eks:DescribeCluster", m.aws.typeName, ref.Scope)...)
		return nil
	}
	origin := m.originForScope(ref.Scope)
	target := svceks.Target{
		// The AWS::EKS::Cluster primary identifier is the cluster name.
		ClusterName: ref.Identifier,
		ScopeLabel:  strings.TrimSpace(origin.Context + " " + origin.Region),
		RoleLabel:   origin.Identity,
		Region:      origin.Region,
		Profile:     m.ssmProfileForScope(ref.Scope),
	}
	open := m.eksHandoff.OpenModal(m, target, api, k9sPath, awsPath)
	m.setOverlay(overlayEKS)
	return open
}

// dispatchEKSHandoff is the ServiceAction Factory for the k9s handoff.
// In read-only mode it returns handled=false — the §2.3 skip semantics —
// because the entry key is `enter`, which keeps its non-mutating open-detail
// meaning on the row (unlike `!`/`x`, whose keys have no fallback meaning and
// therefore consume the gate with a status notice).
func (m *model) dispatchEKSHandoff() (tea.Cmd, bool) {
	if !m.eksHandoffAvailable() {
		return nil, false
	}
	if m.readOnly {
		return nil, false
	}
	return m.openEKSHandoff(), true
}
