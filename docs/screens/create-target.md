# Create Target Overlay

Code: `cmd/a1s/screen_create_target.go`

`mutate.CreateTargetScreen` (internal/app/mutate) is the group-create target picker. It appears when create
is invoked while browsing a group and forces the user to choose one concrete
`RegionScope`.

## Ownership

- Flattens active group members into filterable list items.
- Displays scope alias, account identity, and region.
- Uses `internal/tui/palette` for filtering and one-pane list interaction.
- Opens the create flow for the selected member scope.

## Boundaries

Create remains single-target. The overlay selects the region scope, then
delegates to `model.openCreateForScope`; it does not build skeletons or submit
CloudControl requests.

## Tests

Use create-confirm and grouped-scope tests when changing group create target
selection.
