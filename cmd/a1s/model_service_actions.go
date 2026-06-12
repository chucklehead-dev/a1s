package main

// Slice 1 of the service wave: the registered row actions. This is the proof
// that the ServiceAction seam (service_actions.go) preserves shipped behaviour
// — the already-released CloudWatch logs (l), CloudTrail history (H), metrics
// (M), SSM session (!), Lambda invoke (i), and copy-identifier (Y) actions move
// out of the hand-written handleRowActionKeys switch and onto the table, with
// no behaviour change. Every existing session/invoke/copy/streams/metrics test
// stays green against this dispatch.
//
// Each entry's Applies is the SAME type gate the *Available helper enforced;
// each Factory is the SAME open helper, returning handled=true so the gated key
// is consumed (matching the pre-port switch, where a matched-but-gated key
// returned handled=true and did not fall through). When Applies is false the
// key never reaches the entry, so it falls through to the screen — preserving
// overloads like l = logs on log-capable types, column-pan elsewhere.

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/invoke"
	"github.com/chucklehead-dev/a1s/internal/app/sessions"
	"github.com/chucklehead-dev/a1s/internal/app/streams"
	svcdynamo "github.com/chucklehead-dev/a1s/internal/app/svc/dynamodb"
	svcecs "github.com/chucklehead-dev/a1s/internal/app/svc/ecs"
	svceks "github.com/chucklehead-dev/a1s/internal/app/svc/eks"
	svckinesis "github.com/chucklehead-dev/a1s/internal/app/svc/kinesis"
	svcs3 "github.com/chucklehead-dev/a1s/internal/app/svc/s3"
	svcsecrets "github.com/chucklehead-dev/a1s/internal/app/svc/secrets"
	svcsfn "github.com/chucklehead-dev/a1s/internal/app/svc/sfn"
	svcsns "github.com/chucklehead-dev/a1s/internal/app/svc/sns"
	"github.com/chucklehead-dev/a1s/internal/app/svc/sqs"
)

// serviceActions is the flat registry table. Order is help-display and
// dispatch-walk order: logs/history/metrics first (the CloudWatch family), then
// the type-specific EC2/Lambda actions, then copy-identifier (type-agnostic,
// help lives in the Resource Table section so it carries no service Section).
//
// Future service features append entries here (and a cluster package). This is
// the only shared-file contention point named in the design's parallel-slice
// plan; keep appends small.
var serviceActions = []ServiceAction{
	{
		KeyFor: func(km keyMap) key.Binding { return km.Logs },
		// Convention-log-capable types (resolvable from the identifier), plus any
		// row whose cached detail properties carry a configured log group.
		Applies:  func(m *model, _ string) bool { return m.logsReachableForSelected() },
		Factory:  func(m *model) (tea.Cmd, bool) { return m.dispatchLogStream() },
		Section:  "CloudWatch & CloudTrail",
		HelpNote: "log-capable or log-configured rows",
	},
	{
		KeyFor:   func(km keyMap) key.Binding { return km.History },
		Applies:  func(m *model, typeName string) bool { return m.state == screenResourceList },
		Factory:  func(m *model) (tea.Cmd, bool) { return m.dispatchTrailStream() },
		Section:  "CloudWatch & CloudTrail",
		HelpNote: "any row",
	},
	{
		KeyFor: func(km keyMap) key.Binding { return km.Metrics },
		// Applies is list-screen, NOT catalog-gated: the pre-port switch claimed
		// M on any list row and let openMetrics set the "no metrics catalogued"
		// status note for an uncatalogued type. The catalog check lives in the
		// Factory's openMetrics, preserving that no-op-with-status behaviour.
		Applies: func(m *model, typeName string) bool { return m.state == screenResourceList },
		Factory: func(m *model) (tea.Cmd, bool) { return m.dispatchMetrics() },
		// No Section: the shipped help screen carries no metrics row (the metrics
		// hotkey only ever appeared in the HEADER, via metricsHelpBindings, which
		// the unchanged browse_adapters.go still sources). Keeping Section empty
		// preserves the help golden byte-for-byte while routing M through the
		// registry.
	},
	{
		KeyFor:   func(km keyMap) key.Binding { return km.Session },
		Applies:  func(m *model, typeName string) bool { return typeName == sessions.TargetTypeName },
		Factory:  func(m *model) (tea.Cmd, bool) { return m.dispatchSession() },
		Section:  "EC2",
		HelpNote: "SSM-managed instances only",
		ReadOnly: true,
	},
	{
		KeyFor:   func(km keyMap) key.Binding { return km.Invoke },
		Applies:  func(m *model, typeName string) bool { return typeName == invoke.TargetTypeName },
		Factory:  func(m *model) (tea.Cmd, bool) { return m.dispatchInvoke() },
		Section:  "Lambda",
		HelpNote: "Lambda function rows only",
		ReadOnly: true,
	},
	{
		// S3 bucket drill: enter on an AWS::S3::Bucket list row opens the svc/s3
		// object browser. handled=false off a bucket row, so enter keeps its
		// open-detail meaning everywhere else (the registry walk only reaches the
		// Factory when Applies passes the type gate). It precedes copy-identifier
		// so the type-specific drill resolves first.
		KeyFor:   func(km keyMap) key.Binding { return km.Select },
		Applies:  func(m *model, typeName string) bool { return typeName == svcs3.TargetTypeName },
		Factory:  func(m *model) (tea.Cmd, bool) { return m.dispatchS3Drill() },
		Section:  "S3",
		HelpNote: "drill into bucket objects",
	},
	{
		KeyFor:  func(km keyMap) key.Binding { return km.Copy },
		Applies: copyApplies,
		Factory: func(m *model) (tea.Cmd, bool) { return m.copyActiveIdentifier(), true },
		// No Section: copy-identifier's help row lives in the Resource Table
		// section (km.Copy), not a service section, so it stays there.
	},
	// --- Kinesis (slice 4 append) ---
	{
		// enter on a Kinesis stream row opens the shard table. The key is a
		// literal "enter" (not a rebindable global) so it is registered as a
		// fixed binding owned by the service entry.
		Key:     key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "shards")),
		KeyFor:  nil, // fixed literal, not rebindable
		Applies: func(m *model, typeName string) bool { return typeName == svckinesis.TargetTypeName },
		Factory: func(m *model) (tea.Cmd, bool) { return m.openKinesisShards() },
		Section: "Kinesis",
	},

	// --- DynamoDB: query-first viewer/editor ---
	//
	// Entry key: enter (km.Select) on AWS::DynamoDB::Table rows in the list screen.
	// This refines "select" for the table type — it is NOT an override of the
	// global select meaning; on DynamoDB table rows select means "open viewer".
	// No sign-off required per §5: "enter as drill into the type's primary
	// surface is the spine… only one type's surface is ever live."
	{
		KeyFor: func(km keyMap) key.Binding { return km.Select },
		Applies: func(m *model, typeName string) bool {
			return typeName == svcdynamo.TargetTypeName && m.state == screenResourceList
		},
		Factory:  func(m *model) (tea.Cmd, bool) { return m.dispatchDynamoViewer() },
		Section:  "DynamoDB",
		HelpNote: "DynamoDB table rows only",
	},
	// --- SQS (service wave) ---
	{
		KeyFor:   func(km keyMap) key.Binding { return km.Poll },
		Applies:  func(m *model, typeName string) bool { return typeName == sqs.TargetTypeName },
		Factory:  func(m *model) (tea.Cmd, bool) { return m.dispatchSQSPoll() },
		Section:  "SQS",
		HelpNote: "SQS queue rows only",
		ReadOnly: true,
	},
	// --- end SQS ---

	// ==== Step Functions (service wave extra) ====
	//
	// entry: enter (km.Select) on AWS::StepFunctions::StateMachine rows opens
	// the executions stream source in the event-stream pane. This is the
	// "drill into the type's primary surface" pattern (§5 of service-wave-design.md):
	// not an override — it refines select for the state machine type.
	{
		KeyFor: func(km keyMap) key.Binding { return km.Select },
		Applies: func(m *model, typeName string) bool {
			return typeName == svcsfn.TargetTypeName && m.state == screenResourceList
		},
		Factory:  func(m *model) (tea.Cmd, bool) { return m.openSFNExecutions() },
		Section:  "Step Functions",
		HelpNote: "state machine rows only",
	},
	// ==== end Step Functions ====
	// --- Secrets Manager (service wave: value viewer) ---
	// enter on an AWS::SecretsManager::Secret row opens the confirm gate then
	// reveals the secret value. The key is km.Select (enter), which is the
	// type's primary drill-in (per §5 of service-wave-design.md: "enter as
	// drill into the type's primary surface is the spine"). This is NOT an
	// override; it refines select for the Secrets type, gated by Applies.
	// ReadOnly is false: the reveal is a read action, but it is confirm-gated
	// regardless of read-only mode (design decision from §4.6 and §2.7).
	{
		KeyFor: func(km keyMap) key.Binding { return km.Select },
		Applies: func(m *model, typeName string) bool {
			return typeName == svcsecrets.TargetTypeName && m.state == screenResourceList
		},
		Factory:  func(m *model) (tea.Cmd, bool) { return m.dispatchSecretsReveal() },
		Section:  "Secrets Manager",
		HelpNote: "reveal secret value (confirm-gated)",
		ReadOnly: false, // read action; gated by confirm overlay, not read-only flag
	},
	// --- end Secrets Manager ---
	// --- SNS (service wave: extras) ---
	{
		// '+' on an AWS::SNS::Topic row opens the SNS publish surface. '+' is the
		// unified produce/publish hotkey across service types (Kinesis, SQS, SNS,
		// SFN, S3, DynamoDB). On topic rows it intercepts '+' before the screen's
		// Create handler (km.Create also defaults to '+'), so publish wins on
		// topics while create-a-new-topic moves to the command surface; on every
		// other type '+' still means create.
		KeyFor:   func(km keyMap) key.Binding { return km.Produce },
		Applies:  func(m *model, typeName string) bool { return typeName == svcsns.TargetTypeName },
		Factory:  func(m *model) (tea.Cmd, bool) { return m.dispatchSNSPublish() },
		Section:  "SNS",
		HelpNote: "publish to topic (SNS topic rows)",
		ReadOnly: true,
	},
	// --- end SNS ---
	// --- ECS exec (service wave extra) ---
	{
		// `x` = exec into a container. Literal binding (not rebindable) since it
		// is scoped to ECS service rows only — no global key overload risk.
		Key:    key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "exec")),
		KeyFor: nil, // fixed literal, not rebindable
		Applies: func(m *model, typeName string) bool {
			return typeName == svcecs.TargetTypeName && m.state == screenResourceList
		},
		Factory:  func(m *model) (tea.Cmd, bool) { return m.dispatchECSExec() },
		Section:  "ECS",
		HelpNote: "ECS service rows only",
		ReadOnly: true,
	},
	// --- end ECS exec ---
	// --- CloudFormation stack events (stream sources wave) ---
	//
	// enter (km.Select) on AWS::CloudFormation::Stack rows opens the stack's
	// DescribeStackEvents history in the event-stream pane — the "enter
	// drills into the type's primary surface" pattern (§5 of
	// service-wave-design.md), exactly the Step Functions executions shape:
	// not an override, a refinement of select for the stack type. Third
	// stream source, zero pane redesign.
	{
		KeyFor: func(km keyMap) key.Binding { return km.Select },
		Applies: func(m *model, typeName string) bool {
			return typeName == cfnStackTypeName && m.state == screenResourceList
		},
		Factory:  func(m *model) (tea.Cmd, bool) { return m.dispatchStackEvents() },
		Section:  "CloudFormation",
		HelpNote: "stack rows: event history",
	},
	// --- end CloudFormation stack events ---
	// --- EKS (service wave slice 6: kubeconfig + k9s handoff) ---
	{
		// enter on an AWS::EKS::Cluster row opens the k9s handoff confirm —
		// the §5 spine: enter drills into the type's primary surface, and a
		// cluster's primary surface is k9s. NOT an override; it refines select
		// for the EKS type, gated by Applies. ReadOnly is true (§5 marks the
		// row "read*"): the only AWS call is a read, but k9s holds a live
		// mutation-capable channel into the cluster — the ssm:StartSession
		// class. In read-only mode the Factory returns handled=false so enter
		// falls through to its non-mutating open-detail meaning (§2.3).
		KeyFor: func(km keyMap) key.Binding { return km.Select },
		Applies: func(m *model, typeName string) bool {
			return typeName == svceks.TargetTypeName && m.state == screenResourceList
		},
		Factory:  func(m *model) (tea.Cmd, bool) { return m.dispatchEKSHandoff() },
		Section:  "EKS",
		HelpNote: "EKS cluster rows only",
		ReadOnly: true,
	},
	// --- end EKS ---
}

// dispatchDynamoViewer opens the DynamoDB table viewer for the selected row.
// It resolves the origin-scope DynamoDB client and opens the overlayDynamo
// overlay. A no-op when no row is selected.
func (m *model) dispatchDynamoViewer() (tea.Cmd, bool) {
	if m.aws == nil || m.browse.List.SelectedID() == "" {
		return nil, false
	}
	tableName := m.browse.List.SelectedID()
	if m.aws == nil {
		return nil, false
	}
	client := m.aws.dynamoSDKClient()
	sess := svcdynamo.NewSession(client, tableName)
	m.overlay = overlayDynamo
	m.propagateSize()
	return m.dynamoViewer.Open(m, sess), true
}

// logCapableType mirrors the pre-port logStreamAvailable type gate: a type with
// a CloudWatch log group mapping. The "x" identifier probes the mapping shape;
// the real group resolves in the Factory from the selected row.
func logCapableType(typeName string) bool {
	_, ok := streams.LogGroupForType(typeName, "x")
	return ok
}

// copyApplies gates copy-identifier exactly as the pre-port switch did: it ran
// on the list and detail browser screens (the only states handleBrowserKeys
// reaches), with no type constraint. The dispatch's own list/detail+overlayNone
// guard already bounds the state, so this stays true there.
func copyApplies(m *model, _ string) bool {
	return m.state == screenResourceList || m.state == screenResourceDetail
}

// --- Factories: thin wrappers that adapt the existing open helpers to the
// (tea.Cmd, bool) Factory shape. Each returns handled=true because a matched,
// type-gated key was consumed in the pre-port switch even when the open helper
// produced nil (no row, plugin missing, uncatalogued) — the key did not fall
// through to a screen meaning once its type gate passed. ---

func (m *model) dispatchLogStream() (tea.Cmd, bool) {
	// logStreamAvailable adds the list-screen + selected-row gate on top of the
	// type gate Applies already passed; off it, the pre-port code fell through.
	if !m.logStreamAvailable() {
		return nil, false
	}
	return m.openLogStream(), true
}

func (m *model) dispatchTrailStream() (tea.Cmd, bool) {
	// History needed a selected row; the pre-port switch fell through otherwise.
	if m.state != screenResourceList || m.browse.List.SelectedID() == "" {
		return nil, false
	}
	return m.openTrailStream(), true
}

func (m *model) dispatchMetrics() (tea.Cmd, bool) {
	// Metrics needed a selected row; off it the pre-port switch fell through.
	if m.state != screenResourceList || m.browse.List.SelectedID() == "" {
		return nil, false
	}
	return m.openMetrics(), true
}

func (m *model) dispatchSession() (tea.Cmd, bool) {
	// sessionAvailable adds the selected-row gate; off it the pre-port `!`
	// fell through (the type gate already passed via Applies). The readOnlyGate
	// fires AFTER availability, exactly where the pre-port switch applied it:
	// both session kinds hand the operator a live channel into the instance.
	if !m.sessionAvailable() {
		return nil, false
	}
	if m.readOnlyGate() {
		return nil, true
	}
	return m.openSessionModal(), true
}

func (m *model) dispatchInvoke() (tea.Cmd, bool) {
	// Invoke calls lambda:Invoke (side effects), so it is read-only-gated after
	// the availability check, mirroring the pre-port switch.
	if !m.invokeAvailable() {
		return nil, false
	}
	if m.readOnlyGate() {
		return nil, true
	}
	return m.openInvokeModal(), true
}

// --- Secrets Manager (service wave: value viewer) ---

func (m *model) dispatchSecretsReveal() (tea.Cmd, bool) {
	if !m.secretsRevealAvailable() {
		return nil, false
	}
	return m.openSecretsReveal(), true
}

// --- end Secrets Manager ---

// --- SQS (service wave) ---

func (m *model) dispatchSQSPoll() (tea.Cmd, bool) {
	// SQS poll calls sqs:ReceiveMessage (side effects — receiveCount always
	// increments, DLQ-redrive risk). Read-only-gated for the consume/produce/
	// redrive actions inside the modal; the poll form itself is allowed
	// read-only so the operator can inspect messages without consuming.
	// Availability check gates the type + selected-row.
	if !m.sqsPollAvailable() {
		return nil, false
	}
	return m.openSQSPoll(), true
}

// --- end SQS ---
