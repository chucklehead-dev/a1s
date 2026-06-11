package main

// ECS exec entry point: the list-row `x` hotkey on AWS::ECS::Service rows.
// The ECS client resolves through the row's origin scope (group rows exec
// through their member region, never the group); the task/container picker,
// enableExecuteCommand gate, confirm modal, ExecuteCommand call, and the
// session-manager-plugin ExecProcess handoff live in internal/app/svc/ecs.

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	svcecs "github.com/chucklehead-dev/a1s/internal/app/svc/ecs"
)

// ecsExecAvailable reports whether the selected list row can open the ECS exec
// modal: browsing AWS::ECS::Service with a row selected.
func (m *model) ecsExecAvailable() bool {
	if m.state != screenResourceList || m.aws == nil {
		return false
	}
	if m.aws.typeName != svcecs.TargetTypeName {
		return false
	}
	return m.browse.List.SelectedID() != ""
}

// openECSExec opens the ECS exec modal for the selected service row.
// It extracts the cluster name from the service ARN, resolves the origin-scope
// ECS API, and kicks off task resolution.
func (m *model) openECSExec() tea.Cmd {
	if !m.ecsExecAvailable() {
		return nil
	}
	pluginPath, ok := svcecs.LookPlugin()
	if !ok {
		m.status = svcecs.InstallHint
		return nil
	}
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	api, err := m.ecsExecClientForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open ECS exec", err, m.resourceErrorFields("ecs:ExecuteCommand", m.aws.typeName, ref.Scope)...)
		return nil
	}
	origin := m.originForScope(ref.Scope)
	cluster, serviceName := ecsClusterAndServiceFromIdentifier(ref.Identifier)
	target := svcecs.Target{
		Cluster:     cluster,
		ServiceName: serviceName,
		ScopeLabel:  strings.TrimSpace(origin.Context + " " + origin.Region),
		RoleLabel:   origin.Identity,
		Region:      origin.Region,
		Profile:     m.ssmProfileForScope(ref.Scope),
	}
	open := m.ecsExec.OpenModal(m, target, api, pluginPath)
	m.setOverlay(overlayECSExec)
	return open
}

// ecsClusterAndServiceFromIdentifier splits an ECS service ARN into the
// cluster name and service name. The ARN format is:
//
//	arn:aws:ecs:{region}:{account}:service/{cluster}/{service-name}
//
// For short identifiers (just a service name, no "/"), the cluster is assumed
// to be "default" — the ECS API requires a cluster name so we must provide
// something useful when the ARN form is unavailable.
func ecsClusterAndServiceFromIdentifier(identifier string) (cluster, serviceName string) {
	// Find the "service/" prefix in the ARN.
	const prefix = "service/"
	idx := strings.Index(identifier, prefix)
	if idx < 0 {
		// Not an ARN — treat the whole thing as the service name, cluster=default.
		return "default", identifier
	}
	rest := identifier[idx+len(prefix):]
	// rest is now "{cluster}/{service-name}" or "{service-name}" (old ARN format)
	if i := strings.Index(rest, "/"); i >= 0 {
		return rest[:i], rest[i+1:]
	}
	// Old ARN format: no cluster in path — use "default".
	return "default", rest
}

// dispatchECSExec is the ServiceAction Factory for ECS exec.
func (m *model) dispatchECSExec() (tea.Cmd, bool) {
	if !m.ecsExecAvailable() {
		return nil, false
	}
	if m.readOnlyGate() {
		return nil, true
	}
	return m.openECSExec(), true
}
