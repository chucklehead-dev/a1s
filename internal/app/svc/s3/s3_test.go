package s3

import (
	"context"
	"io"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/aws/aws-sdk-go-v2/aws"
	s3sdk "github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// fakeS3 is an in-memory S3Client for the cluster's pure-logic tests. It serves
// a flat object map with "/"-delimited prefix listing semantics matching S3.
type fakeS3 struct {
	objects map[string][]byte // key -> body
	cts     map[string]string // key -> content-type
	deleted []string
	put     map[string][]byte
}

var _ awsclient.S3Client = (*fakeS3)(nil)

func newFakeS3() *fakeS3 {
	return &fakeS3{objects: map[string][]byte{}, cts: map[string]string{}, put: map[string][]byte{}}
}

func (f *fakeS3) add(key, body, contentType string) {
	f.objects[key] = []byte(body)
	if contentType != "" {
		f.cts[key] = contentType
	}
}

func (f *fakeS3) ListObjectsV2(_ context.Context, in *s3sdk.ListObjectsV2Input, _ ...func(*s3sdk.Options)) (*s3sdk.ListObjectsV2Output, error) {
	prefix := aws.ToString(in.Prefix)
	delim := aws.ToString(in.Delimiter)
	out := &s3sdk.ListObjectsV2Output{}
	seenPrefix := map[string]bool{}
	for key := range f.objects {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		rest := key[len(prefix):]
		if delim != "" {
			if i := strings.Index(rest, delim); i >= 0 {
				cp := prefix + rest[:i+len(delim)]
				if !seenPrefix[cp] {
					seenPrefix[cp] = true
					out.CommonPrefixes = append(out.CommonPrefixes, s3types.CommonPrefix{Prefix: aws.String(cp)})
				}
				continue
			}
		}
		out.Contents = append(out.Contents, s3types.Object{
			Key:          aws.String(key),
			Size:         aws.Int64(int64(len(f.objects[key]))),
			LastModified: aws.Time(time.Unix(0, 0).UTC()),
			StorageClass: s3types.ObjectStorageClassStandard,
			ETag:         aws.String(`"etag-` + key + `"`),
		})
	}
	return out, nil
}

func (f *fakeS3) HeadObject(_ context.Context, in *s3sdk.HeadObjectInput, _ ...func(*s3sdk.Options)) (*s3sdk.HeadObjectOutput, error) {
	key := aws.ToString(in.Key)
	body, ok := f.objects[key]
	if !ok {
		return nil, &s3types.NotFound{}
	}
	return &s3sdk.HeadObjectOutput{
		ContentLength: aws.Int64(int64(len(body))),
		ContentType:   aws.String(f.cts[key]),
		ETag:          aws.String(`"etag-` + key + `"`),
		StorageClass:  s3types.StorageClassStandard,
		Metadata:      map[string]string{"author": "test"},
	}, nil
}

func (f *fakeS3) GetObject(_ context.Context, in *s3sdk.GetObjectInput, _ ...func(*s3sdk.Options)) (*s3sdk.GetObjectOutput, error) {
	key := aws.ToString(in.Key)
	body, ok := f.objects[key]
	if !ok {
		return nil, &s3types.NoSuchKey{}
	}
	return &s3sdk.GetObjectOutput{
		Body:          io.NopCloser(strings.NewReader(string(body))),
		ContentLength: aws.Int64(int64(len(body))),
		ContentType:   aws.String(f.cts[key]),
	}, nil
}

func (f *fakeS3) PutObject(_ context.Context, in *s3sdk.PutObjectInput, _ ...func(*s3sdk.Options)) (*s3sdk.PutObjectOutput, error) {
	b, _ := io.ReadAll(in.Body)
	f.put[aws.ToString(in.Key)] = b
	f.objects[aws.ToString(in.Key)] = b
	return &s3sdk.PutObjectOutput{}, nil
}

func (f *fakeS3) DeleteObjects(_ context.Context, in *s3sdk.DeleteObjectsInput, _ ...func(*s3sdk.Options)) (*s3sdk.DeleteObjectsOutput, error) {
	for _, id := range in.Delete.Objects {
		key := aws.ToString(id.Key)
		f.deleted = append(f.deleted, key)
		delete(f.objects, key)
	}
	return &s3sdk.DeleteObjectsOutput{}, nil
}

func (f *fakeS3) CreateMultipartUpload(_ context.Context, _ *s3sdk.CreateMultipartUploadInput, _ ...func(*s3sdk.Options)) (*s3sdk.CreateMultipartUploadOutput, error) {
	return &s3sdk.CreateMultipartUploadOutput{UploadId: aws.String("upload-1")}, nil
}

func (f *fakeS3) UploadPart(_ context.Context, in *s3sdk.UploadPartInput, _ ...func(*s3sdk.Options)) (*s3sdk.UploadPartOutput, error) {
	return &s3sdk.UploadPartOutput{ETag: aws.String("part-etag")}, nil
}

func (f *fakeS3) CompleteMultipartUpload(_ context.Context, _ *s3sdk.CompleteMultipartUploadInput, _ ...func(*s3sdk.Options)) (*s3sdk.CompleteMultipartUploadOutput, error) {
	return &s3sdk.CompleteMultipartUploadOutput{}, nil
}

func (f *fakeS3) AbortMultipartUpload(_ context.Context, _ *s3sdk.AbortMultipartUploadInput, _ ...func(*s3sdk.Options)) (*s3sdk.AbortMultipartUploadOutput, error) {
	return &s3sdk.AbortMultipartUploadOutput{}, nil
}

func (f *fakeS3) PresignGetObject(_ context.Context, in *s3sdk.GetObjectInput, expires time.Duration) (string, error) {
	return "https://example.test/" + aws.ToString(in.Bucket) + "/" + aws.ToString(in.Key) + "?X-Amz-Expires=" + expires.String(), nil
}

// fakeHost is a no-op Host that records status/error/clipboard calls.
type fakeHost struct {
	status    string
	errTitle  string
	clipboard string
	closedBr  bool
	closedObj bool
}

var _ Host = (*fakeHost)(nil)

func (h *fakeHost) SetStatus(s string)   { h.status = s }
func (h *fakeHost) SetBusy(bool) tea.Cmd { return nil }
func (h *fakeHost) CloseS3Browser()      { h.closedBr = true }
func (h *fakeHost) CloseS3Object()       { h.closedObj = true }
func (h *fakeHost) ShowS3Error(title, _, _, _ string, _ error) {
	h.errTitle = title
}
func (h *fakeHost) CopyToClipboard(text string) tea.Cmd {
	h.clipboard = text
	return nil
}

func testComponent(maxView int64) Component {
	return New(Options{Keys: keys.Default(), Styles: theme.FromPalette(theme.Default), MaxViewBytes: maxView})
}
