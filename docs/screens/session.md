# SSM Session Modal

Code: `internal/app/sessions` (cluster) + `cmd/a1s/model_sessions.go` /
`cmd/a1s/sessions_host.go` (entry point, facade, adapter).

`overlaySession` is the centered modal behind the list-row `!` hotkey on
`AWS::EC2::Instance` rows: pick a session kind (interactive shell or port
forward), confirm against the instance, role, and scope, then start an SSM
Session Manager session and hand the terminal to the external
`session-manager-plugin` via `tea.ExecProcess` — the same $EDITOR handoff
pattern as the mutate flows. a1s never speaks the session's websocket data
channel; it observes only the start (`ssm:StartSession`) and the plugin's
exit.

The flow, in modal phases (`sessions.Phase`):

- **pick**: shell vs port forward. Opening immediately fires
  `ssm:DescribeInstanceInformation` through the row's ORIGIN scope client
  (group rows verify through their member region) so the answer usually
  lands before confirmation; the picker shows live verification state.
- **ports** (port forward only): local/remote ports in a `tui/form` modal
  form (integers 1–65535, defaults 8080 → 80). Typing suppresses global
  single-char hotkeys via the registry's `filterActive`.
- **confirm**: names the instance, the origin credential identity (role),
  the scope, the session kind, and the port mapping for forwards. `y` before
  verification completes is a no-op with a note.
- **starting**: `ssm:StartSession` (shell: bare target; forward: the
  `AWS-StartPortForwardingSession` document with `portNumber` /
  `localPortNumber`). Success closes the modal and hands off; failure parks
  on the failure phase with the reason.
- **failed**: verify/start failure (not SSM-managed, agent offline, denied);
  `esc` dismisses.

## Gates

- `!` only fires on the resource list with `AWS::EC2::Instance` active and a
  row selected; elsewhere it falls through.
- BOTH kinds sit behind `readOnlyGate` at dispatch (a shell or forwarded
  port is a live channel into the instance).
- A missing `session-manager-plugin` degrades to a status install hint
  before any AWS call (`sessions.LookPlugin`, a test-overridable var).

## Plugin handoff

`sessions.PluginArgs` mirrors the AWS CLI argv exactly: the StartSession
response JSON, the region, `StartSession`, the source SDK profile name (""
for non-profile credentials), the request parameters JSON, and the SSM
endpoint (`awsclient.SSMEndpoint`, honoring `AWS_ENDPOINT_URL[_SSM]`).

## Staleness

`VerifiedMsg`/`StartedMsg` carry the modal generation (bumped on every
open/close) and handlers drop mismatches. `PluginExitedMsg` is the documented
exception: the modal closes BEFORE the handoff, so the exit matches the live
handoff's session id instead — kin to the editor-close path's temp-file
match (see `docs/ARCHITECTURE.md`).

## Ownership

The cluster owns the modal state machine, the port validation, both ends of
the ExecProcess round-trip, and the AWS commands. `cmd/a1s` owns the hotkey
gate, origin-scope client/identity/profile resolution, and the overlay enum
flip. `sessions.Host` is three methods (`SetStatus`/`SetBusy`/
`CloseSessionOverlay`), compile-asserted on `*model`.

## Testing

Package tests cover the phase machine, port validation, plugin argv, and
stale drops; `cmd/a1s/screen_session_test.go` covers dispatch gating and
golden frames; the integration tier drives the real program up to the
`StartSession` call against the testworld mock with a fake plugin binary on
PATH. The live session channel (actual shell/port traffic) is live-tier
manual coverage only — the mock deliberately does not model the websocket
protocol.
