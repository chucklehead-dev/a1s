package s3

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	s3sdk "github.com/aws/aws-sdk-go-v2/service/s3"
)

// recordingWriter wraps fakeS3 to count multipart-family calls so a test can
// assert which upload path a given file size took.
type recordingWriter struct {
	*fakeS3
	mu        sync.Mutex
	parts     int
	creates   int
	completes int
	puts      int
}

func (w *recordingWriter) CreateMultipartUpload(ctx context.Context, in *s3sdk.CreateMultipartUploadInput, o ...func(*s3sdk.Options)) (*s3sdk.CreateMultipartUploadOutput, error) {
	w.mu.Lock()
	w.creates++
	w.mu.Unlock()
	return w.fakeS3.CreateMultipartUpload(ctx, in, o...)
}

func (w *recordingWriter) UploadPart(ctx context.Context, in *s3sdk.UploadPartInput, o ...func(*s3sdk.Options)) (*s3sdk.UploadPartOutput, error) {
	w.mu.Lock()
	w.parts++
	w.mu.Unlock()
	return w.fakeS3.UploadPart(ctx, in, o...)
}

func (w *recordingWriter) CompleteMultipartUpload(ctx context.Context, in *s3sdk.CompleteMultipartUploadInput, o ...func(*s3sdk.Options)) (*s3sdk.CompleteMultipartUploadOutput, error) {
	w.mu.Lock()
	w.completes++
	w.mu.Unlock()
	return w.fakeS3.CompleteMultipartUpload(ctx, in, o...)
}

func (w *recordingWriter) PutObject(ctx context.Context, in *s3sdk.PutObjectInput, o ...func(*s3sdk.Options)) (*s3sdk.PutObjectOutput, error) {
	w.mu.Lock()
	w.puts++
	w.mu.Unlock()
	return w.fakeS3.PutObject(ctx, in, o...)
}

func writeTempFile(t *testing.T, size int) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "upload.bin")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", size)), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUploadSmallFileUsesPutObject(t *testing.T) {
	w := &recordingWriter{fakeS3: newFakeS3()}
	path := writeTempFile(t, 1024) // well under the part size
	msg := UploadCmd(w, 1, "demo-bucket", "small.bin", path)()
	res, ok := msg.(WriteResultMsg)
	if !ok || res.Err != nil {
		t.Fatalf("upload result: %+v", msg)
	}
	if w.puts != 1 || w.creates != 0 {
		t.Fatalf("small file should use PutObject, got puts=%d creates=%d", w.puts, w.creates)
	}
}

func TestUploadLargeFileUsesMultipart(t *testing.T) {
	w := &recordingWriter{fakeS3: newFakeS3()}
	// Two-and-a-bit parts so there is more than one UploadPart and a final part.
	path := writeTempFile(t, int(MultipartPartSize*2+1024))
	msg := UploadCmd(w, 1, "demo-bucket", "large.bin", path)()
	res, ok := msg.(WriteResultMsg)
	if !ok || res.Err != nil {
		t.Fatalf("upload result: %+v", msg)
	}
	if w.creates != 1 || w.completes != 1 {
		t.Fatalf("large file should create+complete a multipart upload, got creates=%d completes=%d", w.creates, w.completes)
	}
	if w.parts < 3 {
		t.Fatalf("expected at least 3 parts for a 2-and-a-bit-part file, got %d", w.parts)
	}
}

func TestPutObjectWritesBody(t *testing.T) {
	fake := newFakeS3()
	msg := PutObjectCmd(fake, 1, "demo-bucket", "new.txt", []byte("contents"))()
	res, ok := msg.(WriteResultMsg)
	if !ok || res.Err != nil {
		t.Fatalf("put result: %+v", msg)
	}
	if got := string(fake.put["new.txt"]); got != "contents" {
		t.Fatalf("put body: want contents, got %q", got)
	}
}

// abortingWriter fails on the second UploadPart to exercise the abort path.
type abortingWriter struct {
	*recordingWriter
	aborted bool
}

func (w *abortingWriter) UploadPart(ctx context.Context, in *s3sdk.UploadPartInput, o ...func(*s3sdk.Options)) (*s3sdk.UploadPartOutput, error) {
	if aws.ToInt32(in.PartNumber) == 2 {
		return nil, errFailPart
	}
	return w.recordingWriter.UploadPart(ctx, in, o...)
}

func (w *abortingWriter) AbortMultipartUpload(ctx context.Context, in *s3sdk.AbortMultipartUploadInput, o ...func(*s3sdk.Options)) (*s3sdk.AbortMultipartUploadOutput, error) {
	w.aborted = true
	return w.recordingWriter.AbortMultipartUpload(ctx, in, o...)
}

func TestMultipartUploadAbortsOnPartFailure(t *testing.T) {
	w := &abortingWriter{recordingWriter: &recordingWriter{fakeS3: newFakeS3()}}
	path := writeTempFile(t, int(MultipartPartSize*2+1024))
	msg := UploadCmd(w, 1, "demo-bucket", "fail.bin", path)()
	res := msg.(WriteResultMsg)
	if res.Err == nil {
		t.Fatalf("expected an upload error when a part fails")
	}
	if !w.aborted {
		t.Fatalf("a failed multipart upload should abort to avoid orphaned parts")
	}
}

var errFailPart = &mockErr{"part 2 failed"}

type mockErr struct{ s string }

func (e *mockErr) Error() string { return e.s }
