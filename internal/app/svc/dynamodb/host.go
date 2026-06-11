// Package dynamodb is the svc/dynamodb cluster: a query-first DynamoDB
// table viewer and item editor. The Host facade is deliberately tiny — three
// methods, like invoke.Host and sessions.Host. Growth beyond one-line
// delegations is facade leak; see docs/ARCHITECTURE.md.
package dynamodb

import tea "charm.land/bubbletea/v2"

// TargetTypeName is the CloudFormation type this cluster handles.
const TargetTypeName = "AWS::DynamoDB::Table"

// Host is the cluster's facade onto the root model, implemented by *model
// in cmd/a1s (dynamodb_host.go, compile-asserted). Every method runs on the
// Update goroutine; implementations are one-line delegations.
type Host interface {
	// SetStatus sets the footer status line.
	SetStatus(status string)
	// SetBusy arms or clears the global spinner; returns the tick command when
	// arming (nil otherwise).
	SetBusy(busy bool) tea.Cmd
	// CloseDynamoOverlay closes the DynamoDB overlay (app-level enum flip).
	CloseDynamoOverlay()
}
