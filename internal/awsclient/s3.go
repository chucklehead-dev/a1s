package awsclient

// S3 object-browser client surface for the svc/s3 cluster (service-wave slice 2).
// Each interface is one narrow capability the cluster needs; SDK-backed adapters
// wrap *s3sdk.Client and live here so internal/testworld can satisfy the same
// interfaces against the mock world. Construction is app-side
// (cmd/a1s/aws_s3.go awsSession.s3*()), keyed on the row's origin scope.
//
// Presigning is client-side signing (no network call); it is modeled as its own
// capability so the cluster can copy a presigned GET URL without any AWS
// round-trip. The presign adapter wraps *s3sdk.PresignClient.

import (
	"context"
	"io"
	"time"

	s3sdk "github.com/aws/aws-sdk-go-v2/service/s3"
)

// S3ObjectLister lists objects within a prefix of an S3 bucket. With a "/"
// delimiter ListObjectsV2 returns CommonPrefixes ("folders") alongside the
// objects directly under the prefix.
type S3ObjectLister interface {
	ListObjectsV2(ctx context.Context, in *s3sdk.ListObjectsV2Input, opts ...func(*s3sdk.Options)) (*s3sdk.ListObjectsV2Output, error)
}

// S3ObjectReader heads and gets a single object. HeadObject backs the props
// detail and the size guard; GetObject (optionally Range-limited) backs the
// object viewer.
type S3ObjectReader interface {
	HeadObject(ctx context.Context, in *s3sdk.HeadObjectInput, opts ...func(*s3sdk.Options)) (*s3sdk.HeadObjectOutput, error)
	GetObject(ctx context.Context, in *s3sdk.GetObjectInput, opts ...func(*s3sdk.Options)) (*s3sdk.GetObjectOutput, error)
}

// S3ObjectWriter puts and deletes objects, and exposes the multipart family for
// large uploads driven by the upload manager.
type S3ObjectWriter interface {
	PutObject(ctx context.Context, in *s3sdk.PutObjectInput, opts ...func(*s3sdk.Options)) (*s3sdk.PutObjectOutput, error)
	DeleteObjects(ctx context.Context, in *s3sdk.DeleteObjectsInput, opts ...func(*s3sdk.Options)) (*s3sdk.DeleteObjectsOutput, error)
	CreateMultipartUpload(ctx context.Context, in *s3sdk.CreateMultipartUploadInput, opts ...func(*s3sdk.Options)) (*s3sdk.CreateMultipartUploadOutput, error)
	UploadPart(ctx context.Context, in *s3sdk.UploadPartInput, opts ...func(*s3sdk.Options)) (*s3sdk.UploadPartOutput, error)
	CompleteMultipartUpload(ctx context.Context, in *s3sdk.CompleteMultipartUploadInput, opts ...func(*s3sdk.Options)) (*s3sdk.CompleteMultipartUploadOutput, error)
	AbortMultipartUpload(ctx context.Context, in *s3sdk.AbortMultipartUploadInput, opts ...func(*s3sdk.Options)) (*s3sdk.AbortMultipartUploadOutput, error)
}

// S3Presigner produces a presigned GET URL for an object. Signing is local; no
// request reaches AWS, so this is safe off the read-only gate.
type S3Presigner interface {
	PresignGetObject(ctx context.Context, in *s3sdk.GetObjectInput, expires time.Duration) (string, error)
}

// S3Client is the full surface the svc/s3 cluster consumes, composed from the
// narrow capabilities. The cluster Session holds this; tests can supply a fake
// implementing only the methods a given test exercises by embedding a stub.
type S3Client interface {
	S3ObjectLister
	S3ObjectReader
	S3ObjectWriter
	S3Presigner
}

// S3Adapter is the SDK-backed adapter satisfying S3Client. It wraps the
// generated *s3sdk.Client (for the modeled operations) and a *s3sdk.PresignClient
// (for local GET-URL signing).
type S3Adapter struct {
	Client  *s3sdk.Client
	Presign *s3sdk.PresignClient
}

var _ S3Client = S3Adapter{}

func (a S3Adapter) ListObjectsV2(ctx context.Context, in *s3sdk.ListObjectsV2Input, opts ...func(*s3sdk.Options)) (*s3sdk.ListObjectsV2Output, error) {
	return a.Client.ListObjectsV2(ctx, in, opts...)
}

func (a S3Adapter) HeadObject(ctx context.Context, in *s3sdk.HeadObjectInput, opts ...func(*s3sdk.Options)) (*s3sdk.HeadObjectOutput, error) {
	return a.Client.HeadObject(ctx, in, opts...)
}

func (a S3Adapter) GetObject(ctx context.Context, in *s3sdk.GetObjectInput, opts ...func(*s3sdk.Options)) (*s3sdk.GetObjectOutput, error) {
	return a.Client.GetObject(ctx, in, opts...)
}

func (a S3Adapter) PutObject(ctx context.Context, in *s3sdk.PutObjectInput, opts ...func(*s3sdk.Options)) (*s3sdk.PutObjectOutput, error) {
	return a.Client.PutObject(ctx, in, opts...)
}

func (a S3Adapter) DeleteObjects(ctx context.Context, in *s3sdk.DeleteObjectsInput, opts ...func(*s3sdk.Options)) (*s3sdk.DeleteObjectsOutput, error) {
	return a.Client.DeleteObjects(ctx, in, opts...)
}

func (a S3Adapter) CreateMultipartUpload(ctx context.Context, in *s3sdk.CreateMultipartUploadInput, opts ...func(*s3sdk.Options)) (*s3sdk.CreateMultipartUploadOutput, error) {
	return a.Client.CreateMultipartUpload(ctx, in, opts...)
}

func (a S3Adapter) UploadPart(ctx context.Context, in *s3sdk.UploadPartInput, opts ...func(*s3sdk.Options)) (*s3sdk.UploadPartOutput, error) {
	return a.Client.UploadPart(ctx, in, opts...)
}

func (a S3Adapter) CompleteMultipartUpload(ctx context.Context, in *s3sdk.CompleteMultipartUploadInput, opts ...func(*s3sdk.Options)) (*s3sdk.CompleteMultipartUploadOutput, error) {
	return a.Client.CompleteMultipartUpload(ctx, in, opts...)
}

func (a S3Adapter) AbortMultipartUpload(ctx context.Context, in *s3sdk.AbortMultipartUploadInput, opts ...func(*s3sdk.Options)) (*s3sdk.AbortMultipartUploadOutput, error) {
	return a.Client.AbortMultipartUpload(ctx, in, opts...)
}

// PresignGetObject signs a GET for the object and returns the URL. The signature
// is valid for expires; no request is sent.
func (a S3Adapter) PresignGetObject(ctx context.Context, in *s3sdk.GetObjectInput, expires time.Duration) (string, error) {
	req, err := a.Presign.PresignGetObject(ctx, in, s3sdk.WithPresignExpires(expires))
	if err != nil {
		return "", err
	}
	return req.URL, nil
}

// drainBody fully reads and closes an io.ReadCloser, returning the bytes read.
// Used by the cluster commands to slurp a (size-capped) GetObject body; kept
// here so the SDK io plumbing stays out of the cluster package.
func drainBody(rc io.ReadCloser) ([]byte, error) {
	if rc == nil {
		return nil, nil
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// DrainBody is the exported reader the svc/s3 commands use to consume a
// GetObject body. It lives in awsclient so the cluster never imports the SDK io
// surface directly.
func DrainBody(rc io.ReadCloser) ([]byte, error) { return drainBody(rc) }
