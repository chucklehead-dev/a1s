# Prefetch Warning Overlay

Code: `cmd/a1s/screen_prefetch_warning.go`

`mutate.PrefetchWarningScreen` (internal/app/mutate) confirms large prefetch-all requests before loading
missing detail for all visible resources.

## Ownership

- Captures the current row count and configured warning threshold when opened.
- Tracks a batch-scoped dismissed checkbox.
- Starts `model.startPrefetchAll` on confirm.
- Opens only when the current fetched row count meets the configured initial
  threshold; small grouped lists prefetch immediately.

## Boundaries

The dismissed checkbox affects only the current batch. The overlay does not
persist bulk-warning defaults.

## Tests

Use save/export and prefetch tests when changing bulk-warning behavior.
