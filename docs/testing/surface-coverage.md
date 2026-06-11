# Surface-Obligation Coverage Map

Source: `allium plan specs/a1s.allium` — the 52 `surface_actor` /
`surface_exposure` / `surface_provides` obligations. Each row names the
existing test(s) that most directly witness the obligation, or marks it
UNCOVERED. "n/a (single-operator)" means the obligation is structural: a1s is
a single-operator TUI, every operator surface faces that one actor, and there
is no second actor whose exclusion a test could assert. Paths are relative to
the repo root; `bombadil:` rows are the opt-in terminal tier
(`tests/bombadil/lib/properties.ts`).

| Obligation | Coverage |
|---|---|
| surface-actor.Authorization | n/a (single-operator) |
| surface-exposure.Authorization | PARTIAL — `cmd/a1s/context_sso_registration_test.go` (`TestContextTableSSOModalDeviceAuthStartedPersistsRegistrationAndStatus` shows the device prompt with the verification URL); `expires_at` is exercised mechanically (`internal/app/contexts/commands_test.go` `TestPollTokenOnce_ExpiredTimesOut`) but its rendering is not asserted |
| surface-provides.Authorization | PARTIAL — DeviceApproved: `cmd/a1s/context_sso_registration_test.go` (`TestContextTableSSOModalAuthCompletePersistsTokenAndClearsDevicePrompt`), `internal/app/contexts/commands_test.go` (`TestPollTokenOnce_*`); ReregisterSsoRegistration: UNCOVERED (the `r register/reregister` binding in `internal/app/contexts/sso_registration.go` has no test) |
| surface-actor.CredentialTable | n/a (single-operator) |
| surface-exposure.CredentialTable | `cmd/a1s/screen_context_table_test.go` (`TestBuiltInCommandCredentialsOpensContextTable` golden frame), `cmd/a1s/context_sso_registration_test.go` (`TestContextTableSsoRowsDoNotExposeSecrets`) |
| surface-provides.CredentialTable | PARTIAL — SDK: `cmd/a1s/context_sdk_prompt_test.go`; SSO registration: `context_sso_registration_test.go`; SSO roles + selection: `context_sso_roles_test.go`; StartSsoAuthorization: `screen_credential_prompt_test.go`, `internal/app/contexts/commands_test.go` (`TestAuthorizeSSOClientCmd*`); assume-role: `context_assume_role_prompt_test.go`; rename: `context_rename_prompt_test.go`; deletion: `context_delete_workflow_test.go`; ReregisterSsoRegistration: UNCOVERED |
| surface-actor.SsoAccountRoleTable | n/a (single-operator) |
| surface-exposure.SsoAccountRoleTable | `cmd/a1s/context_sso_roles_test.go` (existing rows unmarked, default/edited aliases, streamed rows, marks following account+role keys) |
| surface-provides.SsoAccountRoleTable | `cmd/a1s/context_sso_roles_test.go` (`TestContextTableSSORoleCreatesMarkedCredentials`, `TestContextTableA1SSOExistingRowsAreNotMarkedOrCreated`) |
| surface-actor.RegionScopeTable | n/a (single-operator) |
| surface-exposure.RegionScopeTable | `cmd/a1s/screen_context_table_test.go` (`TestContextTableScopeAliasFitsAvailableWidth`, `TestGroupHeaderShowsDistinctCredentialAccountRegionCounts`) |
| surface-provides.RegionScopeTable | `cmd/a1s/context_resource_workflow_test.go` (CreateRegionScopes), `context_group_prompt_test.go` (CreateGroupScope), `context_rename_prompt_test.go` (both renames), `context_delete_workflow_test.go` (both deletions) |
| surface-actor.ScopeDeleteConfirmation | n/a (single-operator) |
| surface-exposure.ScopeDeleteConfirmation | `internal/app/contexts/delete_plan_test.go` (plan credentials/scopes/groups/modified-groups contents), `delete_plan_property_test.go` (generated closure) |
| surface-provides.ScopeDeleteConfirmation | `cmd/a1s/context_delete_workflow_test.go` (confirm applies the cascade); cancel path UNCOVERED as a named test (exercised only incidentally) |
| surface-actor.AliasTable | n/a (single-operator) |
| surface-exposure.AliasTable | UNCOVERED — no test opens `contexts.TableAliases` and asserts its alias/resource-type rows; alias data correctness is only covered indirectly via `cmd/a1s/commands_create_test.go` |
| surface-actor.CommandPrompt | n/a (single-operator) |
| surface-exposure.CommandPrompt | `cmd/a1s/screen_resourcetype_test.go` (inline completion over resource-type aliases and scope aliases), `cmd/a1s/command_alias_property_test.go` (alias namespace vs builtins) |
| surface-provides.CommandPrompt | `cmd/a1s/screen_context_table_test.go` (credentials/scope commands), `cmd/a1s/command_palette_test.go` (vocabulary incl. `q!`), `cmd/a1s/commands_create_test.go` (CreateResourceTypeAlias), `cmd/a1s/screen_resourcetype_test.go` (resource commands incl. scoped targets), `cmd/a1s/dispatch_test.go` (prompt routing) |
| surface-actor.ResourceBrowser | n/a (single-operator) |
| surface-exposure.ResourceBrowser | `cmd/a1s/screen_resourcelist_test.go` (`TestResourceListMetadataColumnsFromSingleRegionScope`), `cmd/a1s/browse_scope_test.go` (`TestGroupedResourcePagesAppendWithRowOriginsAndAggregateErrors`), `cmd/a1s/resource_list_property_test.go` (table shape + member-scope RefIndex origins), `cmd/a1s/screen_columns_test.go`; scope_change_count badge: `cmd/a1s/watch_test.go` (`TestScopeWatchBadgeRendersInActivitySlot`, `TestWatchSingleChangeBadgeGrammar` in `internal/app/streams/watch_test.go`); bombadil: `sdkMockResourceListShowsKnownRows`, `sdkMockVisibleIdentifiersComeFromOracle` |
| surface-provides.ResourceBrowser | PARTIAL — detail: `cmd/a1s/list_detail_test.go`; columns: `screen_columns_test.go` + `column_picker_property_test.go`; sort: `internal/app/browse/list_sort_test.go` (permutation/stability + 3-state cycle), `cmd/a1s/sort_test.go` (digit dispatch, persistence, restore, filter-prompt suppression); filter incl. modes: `internal/app/browse/filter_match_test.go` (`!`/`re:`/`~` grammar), `internal/app/browse/screen_filter_test.go`, `dispatch_test.go`, `screen_resourcelist_test.go`; marks: `resource_marks_test.go`; logs/history panes: `cmd/a1s/screen_streams_test.go` (`TestLogsHotkeyGatedByResourceType`, `TestHistoryHotkeyOpensTrailPaneForAnyType`); scope changes: `cmd/a1s/watch_test.go` (`TestChangesCommandOpensScopeWidePaneAndClearsBadge`); related references: `cmd/a1s/screen_related_test.go` (`TestRelatedHotkeyOpensOverlayFromList`); prefetch/export: `screen_save_export_test.go`; create/edit/delete + confirms: `screen_confirm_test.go`, `screen_edit_test.go`, `internal/app/mutate` flow tests; refresh: `resource_list_property_test.go` (`RuleRefreshList`), `keys_test.go`; grouped errors: `browse_scope_test.go` (`TestGroupedErrorHotkeyOpensTable`); CopyResourceIdentifier and ShowResourceConsoleURL: UNCOVERED — still not implemented anywhere in the code (spec is ahead of implementation) |
| surface-actor.ResourceDetail | n/a (single-operator) |
| surface-exposure.ResourceDetail | `cmd/a1s/list_detail_test.go` (`TestResourceDetailShellShowsYAMLBreadcrumbAndContextTitle`, `TestArnPopulatedFromDetail`) |
| surface-provides.ResourceDetail | `cmd/a1s/list_detail_test.go` (`TestDetailRefreshSingleResource`), `cmd/a1s/screen_confirm_test.go` (`TestDeleteHotkeyWorksFromDetail`), `cmd/a1s/screen_edit_test.go` (edit from detail), `cmd/a1s/screen_related_test.go` (`TestRelatedHotkeyOpensOverlayFromDetail`); bombadil: `detailFooterOmitsListOnlyActions` |
| surface-actor.RelatedReferences | n/a (single-operator) |
| surface-exposure.RelatedReferences | `cmd/a1s/screen_related_test.go` (populated rows, empty state, secondary-key marker, stale-detail drop, fetch error), `internal/refs/extract_test.go` + `extract_property_test.go` (scalar/array fan-out/secondary-key shapes), `internal/refs/derive_test.go` (ARN-derived identifiers), goldens `cmd/a1s/testdata/related/` |
| surface-provides.RelatedReferences | `cmd/a1s/screen_peek_test.go` (`TestPeekOpensFromJumpableRelatedRow`, `TestPeekSecondaryKeyRowIsNotJumpable` — the `is_primary_identifier` guard, `TestPeekFromDerivedArnReference`, `TestPeekDoesNotMutateBrowseTarget`, chaining + esc unwinding) |
| surface-actor.CreateTargetSelection | n/a (single-operator) |
| surface-exposure.CreateTargetSelection | `cmd/a1s/screen_confirm_test.go` (`TestCreateFromGroupOpensTargetSelection` — member rows listed); per-row credential identity/region rendering not asserted |
| surface-provides.CreateTargetSelection | `cmd/a1s/screen_confirm_test.go` (`TestCreateSchemaLoadedUsesSelectedGroupOrigin`, `TestSubmitCreateAttributesMutationToSelectedGroupOrigin`) |
| surface-actor.DeleteConfirmation | n/a (single-operator) |
| surface-exposure.DeleteConfirmation | `internal/app/mutate/screen_confirm_test.go` (`TestConfirmViewDeleteSingleTarget`, `TestConfirmViewDeleteBatchClampsTargetsToHeight`), `internal/app/mutate/delete_origins_property_test.go` (targets carry row origins) |
| surface-provides.DeleteConfirmation | `internal/app/mutate/delete_batch_test.go` (`TestSubmitDeleteBatchLaunchesFirstChunk`), `cmd/a1s/screen_confirm_test.go` (`TestDeleteConfirmIssuesDelete`) |
| surface-actor.DeleteErrorPrompt | n/a (single-operator) |
| surface-exposure.DeleteErrorPrompt | `internal/app/mutate/delete_batch_test.go` (`TestDeleteBatchFailurePausesAndOpensDecisionOverlay` — failed index, last error, ignore flag) |
| surface-provides.DeleteErrorPrompt | `internal/app/mutate/delete_batch_test.go` (`TestResolveDeleteBatchFailureAbort`/`Retry`/`ContinueSkipsFailedTarget`) |
| surface-actor.GroupedListingErrorTable | n/a (single-operator) |
| surface-exposure.GroupedListingErrorTable | PARTIAL — `cmd/a1s/browse_scope_test.go` (`TestGroupedResourcePagesAppendWithRowOriginsAndAggregateErrors`, `TestGroupedErrorHotkeyOpensTable`); `occurred_at` rendering not asserted |
| surface-actor.BulkJobPrompt | n/a (single-operator) |
| surface-exposure.BulkJobPrompt | `cmd/a1s/screen_save_export_test.go` (`TestPrefetchHotkeyWarnsAtConfiguredThresholdThenContinues`, `TestSaveExportWarnsAtConfiguredThresholdThenContinues` — threshold + dismiss checkbox in both prompts) |
| surface-provides.BulkJobPrompt | `cmd/a1s/screen_save_export_test.go` (`TestPrefetchBulkWarningCheckboxIsBatchScoped`, `TestSaveExportBulkWarningCheckboxIsBatchScoped`, `*BulkWarningDefaultSkipsPrompt`), `internal/app/mutate/save_export_test.go` (warning continue/cancel) |
| surface-actor.CredentialPrompt | n/a (single-operator) |
| surface-provides.CredentialPrompt | `cmd/a1s/screen_credential_prompt_test.go` (SSO authorization completes/cancels), `internal/app/contexts/credential_resolver_test.go` (`TestContextCredentialResolverAssumeRoleMFAChallenge`/`MFASubmission`) |
| surface-actor.EventStreamPane | n/a (single-operator) |
| surface-exposure.EventStreamPane | `cmd/a1s/screen_streams_test.go` (`TestEventStreamPaneGolden` logs Timestamp\|Summary, `TestEventStreamTrailPaneGolden` trail Timestamp\|Actor\|Summary + header line), `internal/app/streams/events_test.go` (oldest-first merge + event-id dedupe across overlapping reads) |
| surface-provides.EventStreamPane | refresh: `cmd/a1s/screen_streams_test.go` (`TestEventStreamRefreshKeyReloads`); window: `TestEventStreamRangeKeysReload`; follow: `TestEventStreamFollowToggleOnlyForFollowableSources`, `TestEventStreamFollowPollsForwardWithBackoff`, live-tail lifecycle tests; filter: `TestEventStreamFilterAppliesServerSidePattern`, `TestEventStreamFilterUnavailableForTrail`; peek: `TestEventStreamPeekAndReturn` + `TestEventStreamPeekGolden`; generation stale guard: `TestEventStreamStaleResultsDropped`, `TestEventStreamEscClosesAndStrandsInFlight`; integration: `cmd/a1s/vt_streams_test.go` (oracle pattern over a demo world) |
| surface-actor.ApplicationRuntime | n/a (single-operator) |
| surface-provides.ApplicationRuntime | `cmd/a1s/screen_startup_test.go` (fresh launch → credential table; credentials-only → scope table), `cmd/a1s/resume_test.go` (active region/group/SSO target resume, incomplete target → scope table); bombadil: `startupEventuallyClears` |
| surface-actor.AwsIntegration | n/a (faces the AWS SDK seam; contract `CloudControlApi` is pinned only by `internal/awsclient/endpoint_test.go` plus the live read-only bombadil spec; the new `CloudWatchLogsApi`/`CloudTrailApi` contracts are pinned by `internal/app/streams/sources_test.go` against the testworld mock through real SDK clients) |
| surface-provides.AwsIntegration | PARTIAL — page loads: `cmd/a1s/list_detail_test.go`, `cmd/a1s/browse_scope_test.go` (grouped loads + failures); mutation request done/failed: `cmd/a1s/screen_confirm_test.go` (`TestMutationDone*`); challenges + token refresh failures: `internal/app/contexts/credential_resolver_test.go`, `commands_test.go`; scope changes detected: `internal/app/streams/watch_test.go` (`TestWatchEventsAdvanceCursorAndBadge`, per-region fan-out, cursor seeding), `cmd/a1s/watch_test.go` (scope switch/teardown resets); warning thresholds + export completion: `cmd/a1s/screen_save_export_test.go`, `internal/app/mutate/save_export_test.go`; `TokenRefreshFailed` as a distinct surfaced event has no dedicated test (it is folded into the challenge-raised paths) |

## Honest gaps, summarised

- ReregisterSsoRegistration (Authorization + CredentialTable provides): no test.
- AliasTable exposure: the aliases table itself is never opened by a test.
- CopyResourceIdentifier / ShowResourceConsoleURL (ResourceBrowser provides):
  unimplemented — spec is ahead of the code; nothing to test yet.
- ScopeDeleteConfirmation cancel, CreateTargetSelection row metadata,
  GroupedListingErrorTable `occurred_at`, Authorization `expires_at`
  rendering: exercised only incidentally or mechanically, not asserted.
