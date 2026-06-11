# ECS Exec Modal

Code: `internal/app/svc/ecs` (cluster) + `cmd/a1s/model_ecs.go` /
`cmd/a1s/ecs_host.go` (entry point, facade, adapter).

`overlayECSExec` is the centered modal behind the list-row `x` hotkey on
`AWS::ECS::Service` rows: resolve a running task and container, confirm
against the cluster, service, task, and container, then issue
`ecs:ExecuteCommand` and hand the terminal to the external
`session-manager-plugin` via `tea.ExecProcess` — the same $EDITOR handoff
pattern as the SSM sessions flow. a1s never speaks the session's websocket
data channel; it observes only the start (`ecs:ExecuteCommand`) and the
plugin's exit.

The ECS `ExecuteCommand` response is an SSM session payload (SessionId,
TokenValue, StreamUrl) identical in shape to `SSM StartSession`; the same
`session-manager-plugin` binary consumes both.

The flow, in modal phases (`ecs.Phase`):

- **resolving**: `ecs:ListTasks` + `ecs:DescribeTasks` in a single
  async command. Tasks with `enableExecuteCommand=false` are filtered out;
  the result drives the next phase. `esc` cancels.
- **picking** (multi-container or multi-task): arrow/j/k cursor over
  `"shortID / container (status)"` rows; `enter` selects; `esc` cancels.
  Skipped when there is exactly one eligible task with one container (the
  fast path goes directly to confirm).
- **confirming**: shows the cluster, service name, task short ID (last path
  component of the task ARN), container name, and the literal
  "interactive shell (/bin/sh)". `y`/enter confirms; `n`/esc cancels.
- **starting**: `ecs:ExecuteCommand` with `Interactive=true` and the
  resolved cluster, task ARN, container name, and `/bin/sh` command.
  Success closes the modal and hands off; failure routes to the app's
  error modal.
- **no_tasks**: degrade shown when `ListTasks` returns no running tasks.
  `esc`/enter/n dismisses.
- **exec_disabled**: degrade when all tasks have `EnableExecuteCommand=false`.
  Displays a hint to restart the service task with ECS Exec enabled.
  `esc`/enter/n dismisses.
- **failed**: resolve or exec error; `esc`/enter/n dismisses.

## Gates

- `x` only fires on the resource list with `AWS::ECS::Service` active and a
  row selected; elsewhere it falls through (literal binding, not rebindable).
- Sits behind `readOnlyGate` at dispatch (opening an interactive shell into a
  live container is write-in-spirit, exactly like `ssm:StartSession`).
- A missing `session-manager-plugin` degrades to a status install hint
  before any AWS call (`svcecs.LookPlugin`, a test-overridable var).

## Cluster resolution

The CloudFormation physical resource ID for `AWS::ECS::Service` is a service
ARN of the form `arn:aws:ecs:REGION:ACCOUNT:service/CLUSTER/SERVICE`.
`ecsClusterAndServiceFromIdentifier` in `cmd/a1s/model_ecs.go` extracts the
cluster name and service name from the ARN. Old-format identifiers without a
cluster in the path fall back to cluster `"default"`.

## Plugin handoff

`svcecs.PluginArgs` mirrors the AWS CLI argv exactly (identical to
`sessions.PluginArgs`): the ExecuteCommand session JSON (SessionId, TokenValue,
StreamUrl), the region, `StartSession`, the source SDK profile name ("" for
non-profile credentials), the request parameters JSON with `Target` set to the
task ARN, and the SSM endpoint (`awsclient.SSMEndpoint`, honoring
`AWS_ENDPOINT_URL[_SSM]`). The endpoint is the SSM endpoint even for ECS exec
because the plugin always speaks the ssmmessages data-channel protocol.

## Staleness

`TasksResolvedMsg` and `ExecStartedMsg` carry the modal generation (bumped on
every open/close); handlers drop mismatches. `PluginExitedMsg` is the
documented exception: the modal closes BEFORE the handoff, so the exit matches
the live handoff's session id instead — same exception as `SessionPluginExited`
in the SSM flow (see `docs/ARCHITECTURE.md`).

## Ownership

The cluster owns the modal state machine, task/container resolution, the
exec-disabled and no-tasks degrade paths, both ends of the ExecProcess
round-trip, and the AWS commands. `cmd/a1s` owns the hotkey gate, origin-scope
client resolution (through `ecsExecClientForScope`), cluster/service name
extraction from the service ARN, and the overlay enum flip.
`svcecs.Host` is four methods (`SetStatus`/`SetBusy`/`CloseECSOverlay`/
`ShowECSError`), compile-asserted on `*model` in `ecs_host.go`.

## Testing

Package tests (`internal/app/svc/ecs/ecs_test.go`) cover the phase machine
(single-task fast path, multi-container picker, no-tasks degrade, exec-disabled
degrade, stale drops, plugin argv shape) and the `ecsShortID` helper. The mock
(`internal/testworld/mock_ecs.go`) serves ListTasks, DescribeTasks, and
ExecuteCommand with deterministic session payloads; smithy fidelity is gated by
real `*ecssdk.Client` round-trips in `mock_ecs_test.go`. The integration tier
(`cmd/a1s/vt_ecs_test.go`) drives the real program up to the `ExecuteCommand`
call against the testworld mock with a fake plugin binary on PATH, asserting the
6-element argv contract. The live session channel (actual interactive shell
traffic) is live-tier manual coverage only — the mock deliberately does not
model the ssmmessages websocket protocol.
