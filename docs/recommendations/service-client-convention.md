# Service-Client Accessor Convention (Slice 1 Addendum)

This document pins the **append-only fencing contract** every service-wave
slice (slices 2–7) must follow for AWS client construction. It supplements
§2.6 of `service-wave-design.md` with the precise file-level and
package-level rules that prevent merge collisions between parallel slices.

---

## The convention in one sentence

Each service slice owns its own AWS client interface + SDK adapter in
`internal/awsclient/<svc>.go`, and its own lazy origin-scope accessor on
`*awsSession` in `cmd/a1s/aws_<svc>.go`. Neither file is shared with any
other slice.

---

## File-level ownership (per slice, no shared edits)

| What | File | Owner |
|------|------|-------|
| Narrow AWS interface + SDK adapter for service `X` | `internal/awsclient/<svc>.go` | slice N only |
| Lazy `*awsSession` accessor(s) for service `X` | `cmd/a1s/aws_<svc>.go` | slice N only |
| `*awsSession` struct field declarations for service `X` | `cmd/a1s/aws.go` — **extend by appending a comment-delimited block** | slice N only (append, never edit existing lines) |
| Testworld mock operations for service `X` | `internal/testworld/mock_<svc>.go` | slice N only |

Slices MUST NOT edit each other's files. Each slice appends to `aws.go`
in a clearly delimited block; no slice touches another slice's block.

---

## `internal/awsclient/<svc>.go` — interface + adapter

Follow the existing pattern (`ResourceLister`, `ResourceMutator`,
`SchemaDescriber` in `awsclient.go`):

```go
// internal/awsclient/s3.go  (example for S3 slice)

package awsclient

import (
    "context"
    s3sdk "github.com/aws/aws-sdk-go-v2/service/s3"
)

// S3ObjectLister lists objects within a prefix of an S3 bucket.
// The interface is scoped to the operations the svc/s3 cluster needs;
// it must not grow to encompass operations another cluster owns.
type S3ObjectLister interface {
    ListObjectsV2(ctx context.Context, ...) (*s3sdk.ListObjectsV2Output, error)
}

// S3Lister is the SDK-backed adapter. It wraps *s3sdk.Client and satisfies
// S3ObjectLister. Construction is app-side (awsSession.s3Client()); this
// type is in internal/awsclient so testworld can use the same interface.
type S3Lister struct{ Client *s3sdk.Client }

func (a S3Lister) ListObjectsV2(ctx context.Context, ...) (*s3sdk.ListObjectsV2Output, error) {
    return a.Client.ListObjectsV2(ctx, ...)
}
```

Rules:
- One file per service. Add only the interfaces and adapters your slice
  needs. Do not add operations for another service's slice.
- Interface names follow the `<Svc><Capability>` convention
  (`S3ObjectLister`, `KinesisShardLister`, `DynamoQueryRunner`, …).
- SDK adapter structs are named `<Svc><Role>` (`S3Lister`, `S3Writer`, …).
- Interfaces are narrow: one per logical capability, not one per service.

---

## `cmd/a1s/aws_<svc>.go` — lazy origin-scope accessor(s)

Each slice creates `cmd/a1s/aws_<svc>.go` (e.g. `aws_s3.go`) containing
the lazy accessor(s) on `*awsSession`. The pattern is identical to the
existing `ccClient()`, `cwlClient()`, etc. in `aws.go`:

```go
// cmd/a1s/aws_s3.go  (example for S3 slice)

package main

import (
    "github.com/chucklehead-dev/a1s/internal/awsclient"
    s3sdk "github.com/aws/aws-sdk-go-v2/service/s3"
)

// s3Client returns the S3 client for the current (creds, region),
// rebuilding + memoizing it only when those inputs change.
func (s *awsSession) s3Client() *s3sdk.Client {
    key := newClientKey(s.creds, s.region)
    if s.s3 == nil || s.s3Key != key {
        opts := s3sdk.Options{
            Region:      s.region,
            Credentials: s.creds,
            RetryMode:   aws.RetryModeAdaptive,
        }
        applyBaseEndpoint(&opts.BaseEndpoint, "S3")
        s.s3 = s3sdk.New(opts)
        s.s3Key = key
    }
    return s.s3
}

// s3ObjectLister builds the production S3 object lister for the current scope.
func (s *awsSession) s3ObjectLister() awsclient.S3ObjectLister {
    return awsclient.S3Lister{Client: s.s3Client()}
}
```

The matching struct fields (`s3 *s3sdk.Client` and `s3Key clientKey`) live in
a comment-delimited block at the **end** of the `awsSession` struct in
`cmd/a1s/aws.go`:

```go
// --- S3 (slice 2) ---
s3    *s3sdk.Client
s3Key clientKey
// --- end S3 ---
```

Each slice appends its own block, never editing another's.

---

## `cmd/a1s/aws.go` — append-only struct extension

The `awsSession` struct in `cmd/a1s/aws.go` must only be extended by
**appending** new field blocks, each delimited with `// --- <Svc> (slice N) ---`
/ `// --- end <Svc> ---` comment markers. No existing field or comment may be
moved or deleted. This lets parallel slices land without merge conflicts on
this shared file.

---

## `internal/testworld/mock_<svc>.go` — Smithy-gated mock operations

Testworld mock additions follow the existing pattern in `mock.go` /
`mock_cloudwatch.go` etc.:

```go
// internal/testworld/mock_s3.go  (example)

package testworld

// S3 mock operations: ListObjectsV2, HeadObject, GetObject, PutObject,
// DeleteObjects, CreateMultipartUpload, UploadPart, CompleteMultipartUpload.
// Each is derived from generated aws-sdk-go-v2 Output structs (never invented
// fields) and round-tripped through the real SDK client in mock_s3_test.go.
```

Rules:
- One file per service. Never add another service's operations to an existing
  mock file.
- Route operations through the existing dispatch path (restJson1, restXml, or
  query-protocol as appropriate for the service).
- Round-trip all operations through the real generated SDK client in
  `mock_<svc>_test.go` — this is the Smithy fidelity gate.
- World fixtures for the service (buckets/objects, tables/items, queues/messages,
  etc.) live in the same file and carry Oracle entries for integration
  assertions.

---

## How origin-scope client resolution works (recap)

The cluster package (`internal/app/svc/<svc>`) receives the resolved interface
from its `Session`, constructed app-side in the `ServiceAction.Factory` from
`ctx.OriginScope`. The Factory calls the appropriate `*awsSession` accessor on
`m.aws` — or builds a temporary `awsSession` scoped to the origin scope if the
row's origin differs from the active scope. The cluster **never** holds the
`*awsSession` directly, only the interface it needs.

This is the origin-scope discipline from §2.7 of `service-wave-design.md`:
a row from `us-west-2` is always serviced through a `us-west-2` client, never
through the active browser scope's client.

---

## Summary checklist per slice

Before opening a PR for slice N:

- [ ] `internal/awsclient/<svc>.go` exists with the service's narrow interfaces
      and SDK adapters.
- [ ] `cmd/a1s/aws_<svc>.go` exists with lazy `*awsSession` accessor(s).
- [ ] `cmd/a1s/aws.go` has an appended `// --- <Svc> (slice N) ---` block
      with the struct fields. No existing lines modified.
- [ ] `internal/testworld/mock_<svc>.go` exists and the Smithy fidelity gate
      (mock_test.go round-trips) passes.
- [ ] No service-slice file has been modified — only files in the slice's
      own ownership set.
