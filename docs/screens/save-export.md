# Save Export Overlay

Code: `cmd/a1s/screen_save_export.go`

`mutate.SaveExportScreen` (internal/app/mutate) collects a JSONL export path and export mode in a modal
layered over the current resource list. It is the first overlay migrated to
`internal/tui/form`.

## Ownership

- Uses `form.Model` for the path text input.
- Toggles between shown columns and all properties.
- Shown-columns export follows the visible selected-column order, including
  `AccountID` and `Region` only when those metadata columns are selected.
- All-properties export in grouped browsing includes origin metadata as
  `AccountID` and `Region`.
- Shows a large-export warning when configured thresholds apply.
- Renders the footer breadcrumbs as `<resource type> <save/export>` while the
  overlay is open.
- Shows an in-modal progress spinner/bar layered over the resource table for
  all-properties exports when rows need missing detail fetched before JSONL can
  be written. While the job runs, `esc` cancels it (advertised in the modal
  footer and help bindings): the job's file is closed, the partial output file
  is removed, and the cancellation is reported in status text. All other keys
  are ignored.
- Refuses to start an all-properties export while one is already running
  (status `⚠ export already running`); the live job, its file, and its overlay
  are left untouched.
- Queues missing detail through the shared fetcher priority lane, so export can
  fetch multiple rows concurrently while still respecting the configured fetch
  concurrency cap and per credential/region rate buckets.
- Calls root-model export helpers, reports successful completion in status text,
  and opens the shared error modal for file, detail-fetch, or write failures.

## Boundaries

The form owns only text input focus and value state. This overlay owns path
validation, warning state, export mode, progress state, and calls to
`exportShownColumnsJSONL` or `exportAllPropertiesJSONL`. The form, warning, and
progress states all render through the shared modal adapter over the resource
table. The all-properties progress job is driven by normal detail-ready messages
from `internal/fetch` so Bubble Tea can keep rendering while bounded fetch
workers populate the detail cache. Export failures close the export overlay and
open the shared error modal with `ExportResources`, the active scope context,
output path, and formatted error reason.

## Tests

Use `screen_save_export_test.go` when changing path validation, warning
behavior, export mode, or form focus behavior.
