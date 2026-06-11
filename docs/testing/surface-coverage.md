# Surface-Obligation Coverage Map

Source: `allium plan specs/a1s.allium` — the 144 `surface_actor` /
`surface_exposure` / `surface_provides` obligations across 53 surfaces. Each
row names the existing test(s) that most directly witness the obligation, or
marks it UNCOVERED. "n/a (single-operator)" means the obligation is
structural: a1s is a single-operator TUI, every operator surface faces that
one actor, and there is no second actor whose exclusion a test could assert.
Paths are relative to the repo root; `bombadil:` rows are the opt-in terminal
tier (`tests/bombadil/lib/properties.ts`).

## Pre-Service-Wave Surfaces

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

## Tag-Editor Surfaces

| Obligation | Coverage |
|---|---|
| surface-actor.TagEditor | n/a (single-operator) |
| surface-exposure.TagEditor | `cmd/a1s/screen_tag_editor_test.go` (`TestTagHotkeyOpensEditorOverMarkedRows`, `TestTagHotkeyFallsBackToSelectedRow`, `TestTagHotkeyNoOpWithoutRows`, `TestTagHotkeyListOnly`); `cmd/a1s/vt_mock_surfaces_test.go` (`TestIntegration_BulkTagEditorPatchesAndShowsTagColumn`) |
| surface-provides.TagEditor | `cmd/a1s/screen_tag_editor_test.go` (`TestTagEditorFlowConfirmsAndSubmits`, `TestTagEditorEscCancelsForm`, `TestTagConfirmEscCancelsWholeFlow`, `TestTagBatchBusyTextUsesTaggingVerb`); `internal/app/mutate/flow_tags_test.go` (`TestOpenTagEditorOpensFormOverTargets`, `TestTagEditorSubmitArmsConfirmingTagBatch`, `TestTagEditorRemoveSkipsValueAndArmsRemoveSpec`, `TestTagEditorEnterRequiresKey`, `TestTagEditorEscCancelsStageOne`) |
| surface-actor.TagBatchConfirmation | n/a (single-operator) |
| surface-exposure.TagBatchConfirmation | `internal/app/mutate/flow_tags_test.go` (`TestConfirmTagsViewListsRowsAndDanger`) |
| surface-provides.TagBatchConfirmation | `internal/app/mutate/flow_tags_test.go` (`TestCancelTagConfirmationCancelsStageTwo`, `TestSubmitTagBatchRoutesEachTargetThroughItsOrigin`, `TestTagBatchStartCmdFetchesPatchesAndUpdates`, `TestTagBatchStartCmdSkipsAlreadySatisfiedRows`); `cmd/a1s/vt_mock_surfaces_test.go` (`TestIntegration_BulkTagEditorPatchesAndShowsTagColumn`) |
| surface-actor.TagErrorPrompt | n/a (single-operator) |
| surface-exposure.TagErrorPrompt | `internal/app/mutate/flow_tags_test.go` (`TestTagBatchFailureOpensTagFlavoredDecision` — failed index, last error) |
| surface-provides.TagErrorPrompt | `internal/app/mutate/flow_tags_test.go` (`TestSubmitGuardsRequireMatchingBatchOp`); abort/retry/continue paths covered by analogous delete-batch tests in `internal/app/mutate/delete_batch_test.go` (shared decision overlay machinery) — tag-specific resolution paths PARTIAL |

## Metrics Pane Surface

| Obligation | Coverage |
|---|---|
| surface-actor.MetricsPane | n/a (single-operator) |
| surface-exposure.MetricsPane | `cmd/a1s/screen_metrics_test.go` (`TestMetricsHotkeyGatedByCatalog`, `TestMetricsAvailableRequiresRow`, `TestMetricsLoadAppliesSeries`, `TestMetricsStaleSeriesDropped`); `cmd/a1s/vt_metrics_test.go` (`TestIntegration_MetricsPaneMatchesOracle`) |
| surface-provides.MetricsPane | `cmd/a1s/screen_metrics_test.go` (`TestMetricsRangeStep`, `TestMetricsEscCloses`); `cmd/a1s/vt_metrics_test.go` (`TestIntegration_MetricsPaneMatchesOracle`) |

## SSM Session and Lambda Invoke Surfaces

| Obligation | Coverage |
|---|---|
| surface-actor.InstanceSessionModal | n/a (single-operator) |
| surface-exposure.InstanceSessionModal | `cmd/a1s/screen_session_test.go` (`TestSessionHotkeyOpensPickerOnInstanceRows`, `TestSessionHotkeyFallsThroughOnOtherTypes`, `TestSessionHotkeyNoRowNoModal`, `TestSessionHotkeyGatedInReadOnlyMode`, `TestSessionHotkeyDegradesToInstallHintWithoutPlugin`, `TestSessionHotkeyFallsThroughOnOtherTypes`, `TestSessionModalGoldens`) |
| surface-provides.InstanceSessionModal | `cmd/a1s/screen_session_test.go` (`TestSessionConfirmFlowReachesStartingPhase`, `TestSessionConfirmBeforeVerifyDoesNotStart`, `TestSessionStaleResultsDropped`, `TestSessionUnmanagedInstanceShowsFailure`, `TestSessionStartFailureOpensErrorModal`); `cmd/a1s/vt_ssm_test.go` (`TestIntegration_SSMSessionStartsAndHandsOffToPlugin`) |
| surface-actor.InvokeModal | n/a (single-operator) |
| surface-exposure.InvokeModal | `cmd/a1s/vt_invoke_test.go` (`TestIntegration_LambdaInvokeFlowEchoesPayload` — modal opens from Lambda row, payload echoed back); exposure of read-only gate: `TestIntegration_LambdaInvokeReadOnlyIsBlocked` |
| surface-provides.InvokeModal | `cmd/a1s/vt_invoke_test.go` (`TestIntegration_LambdaInvokeFlowEchoesPayload`, `TestIntegration_LambdaInvokeReadOnlyIsBlocked`); unit-tier invoke tests UNCOVERED — no `internal/app/svc/invoke` package exists; invoke flow lives in `cmd/a1s` without a dedicated unit test file |
| surface-actor.SessionPluginIntegration | n/a (faces the `session-manager-plugin` binary seam) |
| surface-provides.SessionPluginIntegration | `cmd/a1s/vt_ssm_test.go` (`TestIntegration_SSMSessionStartsAndHandsOffToPlugin` — argv contract + fake plugin handoff + suspend/resume round-trip); `cmd/a1s/vt_ecs_test.go` (`TestIntegration_ECSExecStartsAndHandsOffToPlugin` — identical argv shape for ECS exec) |

## Service Wave: S3

| Obligation | Coverage |
|---|---|
| surface-actor.S3BucketRow | n/a (single-operator) |
| surface-exposure.S3BucketRow | `internal/app/svc/s3/s3_behavior_test.go` (`TestPrefixListingSeparatesFoldersAndObjects`, `TestDrillIntoPrefixAndBreadcrumb`); `cmd/a1s/vt_s3_test.go` (`TestIntegration_S3DrillListOpenExport` — bucket row visible in the demo world) |
| surface-provides.S3BucketRow | `internal/app/svc/s3/s3_behavior_test.go` (`TestDrillIntoPrefixAndBreadcrumb` — enter drills into prefix), `TestDeleteMarkedBatch`, `TestFilterScopesToCurrentPrefix`, `TestPresignURLConstruction`; `cmd/a1s/vt_s3_test.go` (`TestIntegration_S3DrillListOpenExport`) |
| surface-actor.S3ObjectBrowser | n/a (single-operator) |
| surface-exposure.S3ObjectBrowser | `internal/app/svc/s3/s3_behavior_test.go` (`TestPrefixListingSeparatesFoldersAndObjects`, `TestDrillIntoPrefixAndBreadcrumb`, `TestFilterScopesToCurrentPrefix`, `TestStaleListResultDropped`); `cmd/a1s/vt_s3_test.go` (`TestIntegration_S3DrillListOpenExport`) |
| surface-provides.S3ObjectBrowser | `internal/app/svc/s3/s3_behavior_test.go` (`TestDeleteMarkedBatch`, `TestOpenJSONObjectSniffsJSON`); upload: `internal/app/svc/s3/upload_test.go` (`TestUploadSmallFileUsesPutObject`, `TestUploadLargeFileUsesMultipart`, `TestMultipartUploadAbortsOnPartFailure`); `cmd/a1s/vt_s3_test.go` (`TestIntegration_S3DrillListOpenExport`) |
| surface-actor.S3ObjectDetail | n/a (single-operator) |
| surface-exposure.S3ObjectDetail | `internal/app/svc/s3/s3_behavior_test.go` (`TestOpenJSONObjectSniffsJSON` — object viewer opens and renders sniffed content), `TestSizeCapRefusesLargeObject`; sniff rendering: `internal/app/svc/s3/sniff_test.go` (`TestSniffRender`, `TestHexDumpLayout`, `TestRenderBodyJSONExpandsShapes`); surface-provides.S3ObjectDetail: UNCOVERED — no provides obligations in spec (S3ObjectDetail is exposure-only; no interactive provides actions declared) |
| surface-actor.S3Integration | n/a (faces AWS S3 SDK seam; `internal/awsclient/s3.go` methods exercised through mock in svc/s3 tests) |
| surface-provides.S3Integration | `internal/app/svc/s3/s3_behavior_test.go` (mock-backed list/drill/delete/presign/upload round-trips); `cmd/a1s/vt_s3_test.go` (real SDK client against mock server end-to-end) |

## Service Wave: DynamoDB

| Obligation | Coverage |
|---|---|
| surface-actor.DynamoTableRow | n/a (single-operator) |
| surface-exposure.DynamoTableRow | `internal/app/svc/dynamodb/component_test.go` (`TestParseTableSchemaExtractsKeySchemaAndGSI`, `TestRebuildColumnsPinsPKSKFirst`) — table row exposes key schema columns |
| surface-provides.DynamoTableRow | `internal/app/svc/dynamodb/component_test.go` (`TestRunQueryRequiresPKValue`, `TestRunQueryWithPKIssuesQueryCmd`) — enter on a table row opens the query form |
| surface-actor.DynamoQueryForm | n/a (single-operator) |
| surface-exposure.DynamoQueryForm | `internal/app/svc/dynamodb/component_test.go` (`TestSKConditionEqualsRoundTrips`, `TestSKConditionBeginsWithRoundTrips`, `TestSKConditionBetweenRoundTrips`, `TestGSISelectionChangesActiveSchema`, `TestStartScanShowsWarningPhase`); `TestHelpBindingsAllPhases` |
| surface-provides.DynamoQueryForm | `internal/app/svc/dynamodb/component_test.go` (`TestConfirmScanIssuesScanCmdAndPhaseIsResults`, `TestScanCostCapLimitHonouredByMock`, `TestStaleGuardDropsSchemaReadyMsg`, `TestStaleGuardDropsQueryPageMsg`, `TestStaleGuardDropsScanPageMsg`) |
| surface-actor.DynamoResults | n/a (single-operator) |
| surface-exposure.DynamoResults | `internal/app/svc/dynamodb/component_test.go` (`TestOpenItemDetailSetsPhaseAndDetailItem`, `TestAttrJSONRoundTrip`) |
| surface-provides.DynamoResults | `internal/app/svc/dynamodb/component_test.go` (`TestPutItemResultClearsWriteSession`, `TestPutItemResultStalGuard`); write/put flow: `flow_write.go` unit tests in same package |
| surface-actor.DynamoIntegration | n/a (faces AWS DynamoDB SDK seam) |
| surface-provides.DynamoIntegration | `internal/app/svc/dynamodb/component_test.go` (mock-backed Query/Scan/PutItem round-trips through real SDK client against Smithy mock) |

## Service Wave: Kinesis

| Obligation | Coverage |
|---|---|
| surface-actor.KinesisStreamRow | n/a (single-operator) |
| surface-exposure.KinesisStreamRow | `internal/app/svc/kinesis/kinesis_test.go` (`TestShardTableMarkToggle`, `TestShardTableMoveCursor`, `TestHandleShardsCurrentApplied`, `TestActivityText`) |
| surface-provides.KinesisStreamRow | `internal/app/svc/kinesis/kinesis_test.go` (`TestMarkedShardIDsFallsBackToCursor`) — enter on stream row opens shard table; `cmd/a1s/vt_kinesis_test.go` (`TestIntegration_KinesisShardTailerReceivesSeededRecords`) |
| surface-actor.KinesisShardTableSurface | n/a (single-operator) |
| surface-exposure.KinesisShardTableSurface | `internal/app/svc/kinesis/kinesis_test.go` (`TestShardTableMarkToggle`, `TestShardTableMoveCursor`, `TestHandleShardsStaleDropped`, `TestHandleShardsCurrentApplied`, `TestHandleShardsError`); `cmd/a1s/vt_kinesis_test.go` (shard listing via ListShards mock) |
| surface-provides.KinesisShardTableSurface | `internal/app/svc/kinesis/kinesis_test.go` (`TestMarkedShardIDsFallsBackToCursor`); tail initiation: `cmd/a1s/vt_kinesis_test.go` (`TestIntegration_KinesisShardTailerReceivesSeededRecords` — enter on shard starts TRIM_HORIZON tail) |
| surface-actor.KinesisTailPane | n/a (single-operator) |
| surface-exposure.KinesisTailPane | `cmd/a1s/vt_kinesis_test.go` (`TestIntegration_KinesisShardTailerReceivesSeededRecords` — event-stream pane opens as KindKinesis, seeded records are visible) |
| surface-provides.KinesisTailPane | `cmd/a1s/vt_kinesis_test.go` (`TestIntegration_KinesisShardTailerReceivesSeededRecords` — GetShardIterator + GetRecords round-trip through real SDK client against mock); pane-level navigation/filter/esc: PARTIAL — shared EventStreamPane tests cover the overlay machinery; Kinesis-specific KindKinesis paths have no dedicated unit tests |
| surface-actor.KinesisIntegration | n/a (faces AWS Kinesis SDK seam) |
| surface-provides.KinesisIntegration | `cmd/a1s/vt_kinesis_test.go` (real SDK client against mock: ListShards + GetShardIterator + GetRecords end-to-end) |

## Service Wave: SQS

| Obligation | Coverage |
|---|---|
| surface-actor.QueueRow | n/a (single-operator) |
| surface-exposure.QueueRow | `internal/app/svc/sqs/sqs_test.go` (`TestHandleAttrsFetchedSetsIsFIFO`, `TestHandleAttrsFetchedDropsStale`, `TestFIFOMetaExtraction`, `TestFIFOMetaMissingGroupID`, `TestFIFOMetaGroupIDOnly`) — queue row exposes FIFO badge |
| surface-provides.QueueRow | `internal/app/svc/sqs/sqs_test.go` (`TestOpenPollInitializesState`) — enter on queue row opens poll modal |
| surface-actor.SqsPollSurface | n/a (single-operator) |
| surface-exposure.SqsPollSurface | `internal/app/svc/sqs/sqs_test.go` (`TestPeekSemanticsDocumentsDLQRisk`, `TestPeekPhaseResults`, `TestPollEmpty`, `TestPollErrorRoutesToErrorModal`, `TestFormValidationNMessages`, `TestFormValidationBadMessages`) |
| surface-provides.SqsPollSurface | `internal/app/svc/sqs/sqs_test.go` (`TestConsumeRequiresConfirmation`, `TestConsumeDeletesMessageFromList`, `TestRedriveInitiatesTask`, `TestStaleResultsDropped`, `TestClosePollClearsState`) |
| surface-actor.SqsIntegration | n/a (faces AWS SQS SDK seam) |
| surface-provides.SqsIntegration | `internal/app/svc/sqs/sqs_test.go` (mock-backed ReceiveMessage/DeleteMessage/StartMessageMoveTask round-trips); no cmd/a1s-level vt integration test for SQS — PARTIAL |

## Service Wave: Step Functions

| Obligation | Coverage |
|---|---|
| surface-actor.StateMachineRow | n/a (single-operator) |
| surface-exposure.StateMachineRow | `internal/app/svc/sfn/sfn_test.go` (`TestComponent_New`, `TestComponent_ApplyStyles`) — component construction; execution list headers UNCOVERED at cmd/a1s level |
| surface-provides.StateMachineRow | PARTIAL — `internal/app/svc/sfn/sfn_test.go` (`TestLoaders_StartExecution`) shows StartExecution wired; entry hotkey dispatch to sfn from cmd/a1s has no dedicated test |
| surface-actor.SFNExecutionsSurface | n/a (single-operator) |
| surface-exposure.SFNExecutionsSurface | `internal/app/svc/sfn/sfn_test.go` (`TestLoaders_ListExecutions`, `TestLoaders_ListExecutions_Error`) — execution rows loaded and error handled |
| surface-provides.SFNExecutionsSurface | `internal/app/svc/sfn/sfn_test.go` (`TestLoaders_StartExecution`, `TestLoaders_DescribeExecution`); no cmd/a1s-level vt test for SFN — PARTIAL |
| surface-actor.SFNIntegration | n/a (faces AWS SFN SDK seam) |
| surface-provides.SFNIntegration | `internal/app/svc/sfn/sfn_test.go` (mock-backed ListExecutions/StartExecution/DescribeExecution); no end-to-end integration test — PARTIAL |

## Service Wave: Secrets Manager

| Obligation | Coverage |
|---|---|
| surface-actor.SecretsManagerRow | n/a (single-operator) |
| surface-exposure.SecretsManagerRow | `internal/app/svc/secrets/secrets_test.go` (`TestOpenRevealStartsAtConfirmPhase`) — row action opens the reveal overlay |
| surface-provides.SecretsManagerRow | `internal/app/svc/secrets/secrets_test.go` (`TestOpenRevealStartsAtConfirmPhase`) |
| surface-actor.SecretRevealOverlay | n/a (single-operator) |
| surface-exposure.SecretRevealOverlay | `internal/app/svc/secrets/secrets_test.go` (`TestConfirmGateRequiresN`, `TestConfirmGateRequiresEsc`, `TestConfirmYAdvancesToPhaseFetch`, `TestHandleRevealResultSetsValueLoaded`, `TestRevealToggleMask`, `TestBinarySecretHandling`, `TestJSONPrettyPrint`, `TestNonJSONSecretIsPlain`) |
| surface-provides.SecretRevealOverlay | `internal/app/svc/secrets/secrets_test.go` (`TestValueClearedOnClose`, `TestStaleResultDropped`, `TestRevealErrorRoutesToErrorModal`, `TestEscInPhaseFetchCancels`, `TestEscInPhaseDisplayClosesAndClearsValue`, `TestOpenRevealClearsOldValue`) |
| surface-actor.SecretsManagerIntegration | n/a (faces AWS Secrets Manager SDK seam) |
| surface-provides.SecretsManagerIntegration | `internal/app/svc/secrets/secrets_test.go` (mock-backed GetSecretValue round-trip); no cmd/a1s-level vt test for Secrets Manager — PARTIAL |

## Service Wave: SNS

| Obligation | Coverage |
|---|---|
| surface-actor.TopicRow | n/a (single-operator) |
| surface-exposure.TopicRow | `internal/app/svc/sns/sns_test.go` (`TestFullPublishFlow` — publish hotkey opens form from topic row); `TestStaleAttrsFetchedDropped` |
| surface-provides.TopicRow | `internal/app/svc/sns/sns_test.go` (`TestFullPublishFlow`, `TestEmptyBodyCancels`, `TestFIFOTopicRequiresGroupID`, `TestFIFOTopicWithGroupIDAdvances`) |
| surface-actor.SnsPublishForm | n/a (single-operator) |
| surface-exposure.SnsPublishForm | `internal/app/svc/sns/sns_test.go` (`TestFullPublishFlow`, `TestFIFOTopicRequiresGroupID`, `TestStaleEditorCloseDropped`, `TestTempFileNamingMatchesCleanupSentinel`) |
| surface-provides.SnsPublishForm | `internal/app/svc/sns/sns_test.go` (`TestFullPublishFlow`, `TestEmptyBodyCancels`, `TestFIFOTopicWithGroupIDAdvances`, `TestStalePublishResultDropped`, `TestAWSErrorParksOnPhaseFailed`, `TestHelpBindingsPhases`) |
| surface-actor.SnsConfirmPublish | n/a (single-operator) |
| surface-exposure.SnsConfirmPublish | `internal/app/svc/sns/sns_test.go` (`TestFullPublishFlow` — confirm phase visible with message preview and subject); `TestConfirmCancelWithN` |
| surface-provides.SnsConfirmPublish | `internal/app/svc/sns/sns_test.go` (`TestFullPublishFlow` — 'y' publishes; `TestConfirmCancelWithN` — 'n' cancels) |
| surface-actor.SnsIntegration | n/a (faces AWS SNS SDK seam) |
| surface-provides.SnsIntegration | `internal/app/svc/sns/sns_test.go` (mock-backed GetTopicAttributes + Publish round-trips); no cmd/a1s-level vt test for SNS — PARTIAL |

## Service Wave: ECS

| Obligation | Coverage |
|---|---|
| surface-actor.ECSExecModal | n/a (single-operator) |
| surface-exposure.ECSExecModal | `internal/app/svc/ecs/ecs_test.go` (`TestSingleTaskSingleContainerSkipsPicker`, `TestMultipleContainersShowsPicker`, `TestNoTasksDegrades`, `TestExecDisabledDegrades`); `cmd/a1s/vt_ecs_test.go` (`TestIntegration_ECSExecStartsAndHandsOffToPlugin`) |
| surface-provides.ECSExecModal | `internal/app/svc/ecs/ecs_test.go` (`TestConfirmAndHandoff`, `TestExecFailureRoutesToAppErrorModal`, `TestStaleResultsAreDropped`, `TestReadOnlyGateIsDocumented`, `TestPluginArgsMatchAWSCLIShape`, `TestECSShortID`); `cmd/a1s/vt_ecs_test.go` (`TestIntegration_ECSExecStartsAndHandsOffToPlugin` — full exec handoff with fake plugin, argv shape asserted) |
| surface-actor.ECSIntegration | n/a (faces AWS ECS SDK seam) |
| surface-provides.ECSIntegration | `internal/app/svc/ecs/ecs_test.go` (mock-backed ListTasks/DescribeTasks/ExecuteCommand); `cmd/a1s/vt_ecs_test.go` (real SDK client against mock server end-to-end) |

## Honest Gaps, Summarised

**From pre-service-wave surfaces (unchanged):**
- ReregisterSsoRegistration (`surface-provides.Authorization` + `surface-provides.CredentialTable`): no test.
- `surface-exposure.AliasTable`: the aliases table itself is never opened by a test.
- CopyResourceIdentifier / ShowResourceConsoleURL (`surface-provides.ResourceBrowser`): unimplemented — spec is ahead of the code; nothing to test yet.
- `surface-provides.ScopeDeleteConfirmation` cancel, `surface-exposure.CreateTargetSelection` row metadata, `surface-exposure.GroupedListingErrorTable` `occurred_at`, `surface-exposure.Authorization` `expires_at` rendering: exercised only incidentally or mechanically, not asserted.

**From service-wave surfaces (new):**
- `surface-provides.InvokeModal`: no `internal/app/svc/invoke` package with unit tests; invoke flow tested only via vt integration tests in `cmd/a1s/vt_invoke_test.go`.
- `surface-provides.TagErrorPrompt`: abort/retry/continue tag-specific resolution paths only partially covered (shared machinery tested via delete-batch; tag-flavor decisions have incomplete named coverage).
- `surface-provides.KinesisTailPane`: Kinesis-specific KindKinesis pane navigation/filter/esc paths have no dedicated unit tests beyond the integration test.
- `surface-provides.StateMachineRow` / `surface-provides.SFNExecutionsSurface` / `surface-provides.SFNIntegration`: no cmd/a1s-level vt test; hotkey dispatch from resource list to SFN component has no dedicated test.
- `surface-provides.SqsIntegration`: no cmd/a1s-level vt integration test for SQS.
- `surface-provides.SecretsManagerIntegration`: no cmd/a1s-level vt test for Secrets Manager.
- `surface-provides.SnsIntegration`: no cmd/a1s-level vt test for SNS.
