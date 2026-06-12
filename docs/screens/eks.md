# EKS Kubeconfig + k9s Handoff Modal

Code: `internal/app/svc/eks` (cluster) + `cmd/a1s/model_eks.go` /
`cmd/a1s/eks_host.go` (entry point, facade, adapter).

`overlayEKS` is the centered modal behind the list-row `enter` hotkey on
`AWS::EKS::Cluster` rows (the cross-service key map's spine: `enter` drills
into the type's primary surface, and for an EKS cluster that surface is k9s):
confirm against the cluster and role, resolve the cluster endpoint + CA via
`eks:DescribeCluster` through the row's origin scope, write an EPHEMERAL
kubeconfig to a 0600 temp file (never the operator's `~/.kube/config`), and
hand the terminal to the external `k9s` binary via `tea.ExecProcess` with
`KUBECONFIG` pointed at the temp file — the same $EDITOR handoff pattern as
the SSM sessions and ECS exec flows. On k9s exit the temp kubeconfig is
deleted and the TUI repaints. a1s never speaks the Kubernetes API; it issues
exactly one AWS read per handoff and observes only the start and the exit.

The flow, in modal phases (`eks.Phase`):

- **confirm** (initial): names the cluster, scope, and role, and warns
  "ephemeral kubeconfig · aws eks get-token credentials · k9s can mutate the
  cluster". `y`/enter confirms; `n`/esc cancels. **No AWS call fires before
  the confirm** (unlike the SSM/ECS modals, whose opening verification is
  itself the pre-confirm content — here the confirm content is fully known
  from the row).
- **preparing**: `eks:DescribeCluster` through the origin-scope client. On an
  ACTIVE answer the kubeconfig is written and the modal closes into the
  handoff; a non-ACTIVE status (CREATING/UPDATING/DELETING/FAILED) parks on
  the failure step; an API failure routes to the app's error modal; a
  kubeconfig build/write failure parks on the failure step. `esc` cancels.
- **failed**: the not-ready status or kubeconfig failure shown until
  `esc`/enter/n dismisses.

## Gates

- `enter` only fires the handoff on the resource list with `AWS::EKS::Cluster`
  active and a row selected; elsewhere it keeps its global select/open-detail
  meaning (registered via `km.Select`, rebind-aware).
- Read-only-gated (`ReadOnly: true` on the registry entry): the only AWS call
  is a read, but k9s holds a live mutation-capable channel into the cluster —
  the `ssm:StartSession` class. **In read-only mode the entry returns
  handled=false** (the design's §2.3 skip semantics) so `enter` falls through
  to its non-mutating open-detail meaning, silently — unlike `!`/`x`, whose
  keys have no fallback meaning and consume the gate with a status notice.
- A missing `k9s` degrades to a status install hint before any AWS call
  (`svceks.LookK9s`, a test-overridable var — the session-manager-plugin
  precedent). A missing `aws` CLI degrades the same way (`svceks.LookAWSCLI`)
  because the kubeconfig's exec credential plugin runs `aws eks get-token`.

## Kubeconfig mechanism

`svceks.BuildKubeconfig` renders the `aws eks update-kubeconfig`-equivalent
document the design prescribes: one cluster/context/user named by the cluster
ARN, `certificate-authority-data` + `server` from DescribeCluster, and an
**exec credential plugin** (`client.authentication.k8s.io/v1beta1`) running
the resolved `aws` binary with
`--region <origin region> eks get-token --cluster-name <name> --output json`.
An embedded bearer token was rejected: get-token output expires in ~15
minutes, which would strand a longer k9s session, while the exec plugin
re-mints tokens on demand. When the origin credential is an SDK profile the
plugin gets `env: AWS_PROFILE=<profile>` (the `ssmProfileForScope` precedent);
non-profile credentials fall back to the CLI's ambient chain — the same
honest limitation as the plugin-handoff profile argument in the SSM flow.

The document is serialized as JSON (a YAML subset, loaded unchanged by
client-go's clientcmd, which k9s uses) — deterministic quoting for ARNs,
URLs, and base64 CA data without a YAML dependency. `WriteKubeconfig` writes
it to a fresh `a1s-eks-*.kubeconfig` temp file with 0600 permissions;
`RemoveKubeconfig` (idempotent) deletes it on every exit path.

## Staleness

`ClusterDescribedMsg` carries the modal generation (bumped on every
open/close); the handler drops mismatches and writes nothing. `K9sExitedMsg`
is the documented exception: the modal closes BEFORE the handoff, so the exit
matches the live handoff's **kubeconfig path** instead — the same exception
as `SessionPluginExited`'s session-id match, with the path doubling as the
cleanup target so deletion rides every exit.

## Ownership

The cluster owns the modal state machine, the kubeconfig document + file
lifecycle, both ends of the ExecProcess round-trip, and the AWS command.
`cmd/a1s` owns the hotkey gate, origin-scope client resolution (through
`eksDescriberForScope`; the runtime path builds the client app-side from the
runtime's exported credentials + region because the contexts package is
fenced), the binary probes, and the overlay enum flip. `svceks.Host` is four
methods (`SetStatus`/`SetBusy`/`CloseEKSOverlay`/`ShowEKSError`),
compile-asserted on `*model` in `eks_host.go`.

## Testing

Package tests (`internal/app/svc/eks/{eks,kubeconfig}_test.go`) cover the
phase machine (confirm gate, not-ACTIVE and write-failure degrades, stale
drops, cleanup on every exit path) and the kubeconfig contract (structure,
exec args, AWS_PROFILE env, 0600, temp path, idempotent removal). The mock
(`internal/testworld/mock_eks.go`) serves DescribeCluster from deterministic
fixtures; smithy fidelity is gated by real `*ekssdk.Client` round-trips in
`mock_eks_test.go`. The integration tier (`cmd/a1s/vt_eks_test.go`) drives
the real program through enter → confirm → the real DescribeCluster against
the testworld mock with a fake `k9s` on PATH, asserting the KUBECONFIG env,
the kubeconfig content, and the cleanup-on-exit. The k9s ExecProcess handoff
itself is the untestable-headless boundary, and live testing of a real k9s
session is DELIBERATELY OMITTED (maintainer decision) — the mock does not
model the Kubernetes API.
