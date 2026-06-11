package s3

import tea "charm.land/bubbletea/v2"

// Host is the svc/s3 cluster's facade onto the app, implemented by *model in
// cmd/a1s (s3_host.go, compile-asserted). Deliberately small, mirroring
// streams.Host / sessions.Host: the S3 client resolves app-side at open time
// through the row's origin scope, async results are stale-guarded inside the
// package on the browser generation, and cross-cluster reads ride exported
// Component methods (the free direction). The write surfaces (new-object editor,
// upload filepicker, batch delete, export) are opened app-side from the
// browser's selection through the existing mutate/filepicker machinery, so the
// Host does not grow a method per write flow.
//
// Growth beyond one-line delegations is facade leak (docs/ARCHITECTURE.md).
type Host interface {
	// SetStatus sets the footer status line.
	SetStatus(status string)
	// SetBusy arms or clears the global spinner; when arming it returns the
	// spinner tick command to batch (nil otherwise).
	SetBusy(busy bool) tea.Cmd
	// CloseS3Browser closes the browser screen (app-level state flip back to the
	// bucket list).
	CloseS3Browser()
	// CloseS3Object closes the object-view overlay (back to the browser table).
	CloseS3Object()
	// ShowS3Error routes an operation failure to the app's full-width error
	// modal, using title as the heading and naming the bucket/prefix/scope.
	ShowS3Error(title, op, bucket, prefix string, err error)
	// CopyToClipboard copies text to the system clipboard via OSC 52 (the same
	// path copy-identifier uses); used by the presigned-URL action.
	CopyToClipboard(text string) tea.Cmd
}
