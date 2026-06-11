# TUI Screens

This directory documents the screen and overlay controllers in `cmd/a1s`.
Screens are not independent `tea.Model`s. Each controller mutates the root
`model` through `update(m *model, msg tea.Msg) tea.Cmd`, renders with
`view(m *model) string`, accepts measured body size through `setSize`, and
reports live help through `helpBindings` or an optional `helpLayout`.

## Registry

`cmd/a1s/registry.go` is the single registration point for screens and overlays.
Add new surfaces there so update routing, body rendering, size propagation, back
navigation, overlay labels, and text-entry suppression stay in one place.

Full-screen states:

- [`screenResourceType`](resource-type.md)
- [`screenResourceList`](resource-list.md)
- [`screenResourceDetail`](resource-detail.md)
- [`screenContextTable`](context-table.md)
- [`screenS3Browser`](s3.md)

Overlay surfaces (mirrors `overlayRegistry` in `cmd/a1s/registry.go`, in
`overlayKind` declaration order — keep both in sync when adding a surface):

- [`overlayTypePalette`](resource-type.md)
- [`overlayResourceFilter`](resource-list.md)
- [`overlayColumns`](columns.md)
- [`overlayGroupedErrors`](grouped-errors.md)
- [`overlayDeleteError`](delete-error.md)
- [`overlayCreateTarget`](create-target.md)
- [`overlayContextTable`](context-table.md)
- [`overlaySaveExport`](save-export.md)
- [`overlayPrefetchWarning`](prefetch-warning.md)
- [`overlayConfirm`](confirm.md)
- [`overlayError`](error-modal.md)
- [`overlayCredentialPrompt`](credential-prompt.md)
- [`overlayCredentialEncryption`](credential-encryption.md)
- [`overlayRelated`](related.md)
- [`overlayPeek`](peek.md)
- [`overlayEventStream`](streams.md)
- [`overlayMetrics`](metrics.md)
- [`overlayTagEditor`](tag-editor.md)
- [`overlaySession`](session.md)
- `overlayInvoke` (ownership doc pending with the invoke flow's docs)
- [`overlayKinesisShards`](kinesis.md)
- [`overlayS3Object`](s3.md) (object viewer / props detail)
- [`overlayS3FilePicker`](s3.md) (upload file picker)
- [`overlayHelp`](help.md)
- [`overlayDynamo`](dynamodb.md) (DynamoDB table viewer: query form, scan, results, item detail, write)
- [`overlaySQSPoll`](sqs.md) (SQS bounded-poll form, message list, peek, consume, redrive)
- [`overlaySecretsReveal`](secrets.md) (Secrets Manager confirm-gated reveal, masked display)
- [`overlaySNSPublish`](sns.md) (SNS publish: editor message, FIFO group-id, confirm)
- [`overlayECSExec`](ecs.md) (ECS exec: task/container resolver, confirm, session-manager-plugin handoff)
- [`overlayEventStream` (SFN executions source)](stepfunctions.md) (Step Functions execution stream via `overlayEventStream`)

## Maintenance Rules

- Keep root-model mutation, app effects, AWS work, persistence, and routing in
  screens or root-model helpers, not in reusable `internal/tui` components.
- Keep `helpBindings` and `helpLayout` side-effect free. Footer rendering
  measures layout and may call them during size propagation.
- Put stable table/navigation help in the footer and context-specific action
  help in the header when a surface implements `helpLayout`.
- Guard async loader results by generation, scope, type, or screen-specific IDs
  before repainting active surfaces.
- Preserve existing keybindings, config shape, cache paths, stale guards,
  CloudControl behavior, and golden output unless a task explicitly changes
  them.
- When splitting a screen, split by ownership boundary: rows, workflow
  orchestration, mutation adapters, and reusable components should not keep the
  same implicit state machine hidden across files.
