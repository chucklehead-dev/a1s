package main

import "time"

// Async effect commands are grouped by domain:
//
//	commands_sso.go       — OIDC registration, device auth, SSO account/role loads
//	commands_scope.go     — credential regions, per-scope resource types
//	commands_resources.go — list pages, detail fetches, schema loads
//	commands_mutation.go  — create/update submission + completion waiter
//	commands_items.go     — shared list item adapters
//
// The shared call deadlines live here so every domain reads one contract.

// awsCallTimeout bounds every scope-loader AWS call. Without it a hung
// ListResources (or any paginated read) would block the issuing tea.Cmd
// goroutine forever; the deadline turns that into a surfaced errMsg. Device
// auth has its own poll deadline and is intentionally excluded.
const awsCallTimeout = 30 * time.Second

// mutationWaitTimeout bounds the ResourceRequestSuccessWaiter poll. Unlike
// awsCallTimeout (a single round-trip), a create/delete provisions server-side
// and can take minutes, so the completion waiter gets its own, generous deadline.
// The user can navigate away meanwhile; the late mutationDoneMsg is gen-dropped.
const mutationWaitTimeout = 5 * time.Minute
