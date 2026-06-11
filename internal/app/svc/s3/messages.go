package s3

import "time"

// Async result messages for the S3 browser. Each carries the browser generation
// (Gen) so handlers drop results that arrived after the surface was closed,
// re-listed (prefix drill), or refreshed — the standard stale-guard recipe.

// Entry is one row in a listing: an object or a CommonPrefixes "folder".
// IsPrefix distinguishes them; folders carry only Key (the full prefix, trailing
// "/"), objects carry size/modified/storage-class.
type Entry struct {
	Key          string
	IsPrefix     bool
	Size         int64
	LastModified time.Time
	StorageClass string
	ETag         string
}

// Page is one ListObjectsV2 result mapped off the SDK output: the entries under
// a prefix plus a continuation token for paging.
type Page struct {
	Prefix    string
	Entries   []Entry
	NextToken string
}

// ListResultMsg delivers one prefix listing page.
type ListResultMsg struct {
	Gen  int
	Page Page
	Err  error
}

// ObjectRender is the chosen render mode for an opened object.
type ObjectRender int

const (
	// RenderText renders UTF-8 text verbatim.
	RenderText ObjectRender = iota
	// RenderJSON pretty-prints (with shape-detector expansion) parsed JSON.
	RenderJSON
	// RenderHex renders a hex+ASCII dump of the head bytes for binary content.
	RenderHex
	// RenderRefused signals the object exceeded the size cap and was not fetched.
	RenderRefused
)

// ObjectResultMsg delivers a fetched object's bytes (or a refusal/error) for the
// viewer. Render is chosen by the content sniff; Body is the (size-capped) bytes.
type ObjectResultMsg struct {
	Gen         int
	Key         string
	ContentType string
	Size        int64
	Render      ObjectRender
	Body        []byte
	Err         error
}

// PresignResultMsg delivers a presigned GET URL (local signing) for clipboard
// copy. No AWS state is created.
type PresignResultMsg struct {
	Gen int
	Key string
	URL string
	Err error
}
