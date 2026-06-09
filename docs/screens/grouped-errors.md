# Grouped Errors Overlay

Code: `cmd/a1s/screen_grouped_errors.go`

`groupedErrorsScreen` is a read-only table of listing failures accumulated
during the current grouped browse operation.

## Ownership

- Builds rows from `model.groupListingErrors`.
- Shows group alias, region-scope alias, region, resource type, reason, and
  occurrence time.
- Supports table navigation and back navigation.

## Boundaries

This overlay is diagnostic only. It must not retry loads, mutate scope state,
or clear listing errors.

## Tests

Use grouped-listing and screen tests that exercise partial group failures when
changing this surface.
