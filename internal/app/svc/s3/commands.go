package s3

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/aws/aws-sdk-go-v2/aws"
	s3sdk "github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// CallTimeout bounds a single S3 API call (list/head/put/delete). GetObject for
// a viewer is capped by MaxViewBytes, not time.
const CallTimeout = 30 * time.Second

// PresignExpiry is how long a copied presigned GET URL stays valid.
const PresignExpiry = 15 * time.Minute

// MultipartPartSize is the part size for multipart uploads. Objects at or below
// it use a single PutObject; larger ones use the CreateMultipartUpload family.
const MultipartPartSize = 5 << 20 // 5 MiB — S3's minimum non-final part size.

// ListCmd issues ListObjectsV2 for (bucket, prefix) with the folder delimiter,
// mapping the SDK output to a Page. Gen attributes the result to the live
// browser; stale results are dropped by the handler.
func ListCmd(client awsclient.S3ObjectLister, gen int, bucket, prefix, token string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		in := &s3sdk.ListObjectsV2Input{
			Bucket:    aws.String(bucket),
			Prefix:    aws.String(prefix),
			Delimiter: aws.String(Delimiter),
		}
		if token != "" {
			in.ContinuationToken = aws.String(token)
		}
		out, err := client.ListObjectsV2(ctx, in)
		if err != nil {
			return ListResultMsg{Gen: gen, Err: err}
		}
		return ListResultMsg{Gen: gen, Page: pageFromOutput(prefix, out)}
	}
}

// pageFromOutput maps a ListObjectsV2Output to a Page: CommonPrefixes first (as
// IsPrefix entries), then the objects directly under the prefix.
func pageFromOutput(prefix string, out *s3sdk.ListObjectsV2Output) Page {
	p := Page{Prefix: prefix}
	for _, cp := range out.CommonPrefixes {
		p.Entries = append(p.Entries, Entry{Key: aws.ToString(cp.Prefix), IsPrefix: true})
	}
	for _, obj := range out.Contents {
		key := aws.ToString(obj.Key)
		// S3 lists the prefix's own placeholder key (the folder marker) as a
		// zero-byte object equal to the prefix; skip it so it does not shadow the
		// CommonPrefixes folder row.
		if key == prefix {
			continue
		}
		p.Entries = append(p.Entries, Entry{
			Key:          key,
			Size:         aws.ToInt64(obj.Size),
			LastModified: aws.ToTime(obj.LastModified),
			StorageClass: string(obj.StorageClass),
			ETag:         aws.ToString(obj.ETag),
		})
	}
	if aws.ToBool(out.IsTruncated) {
		p.NextToken = aws.ToString(out.NextContinuationToken)
	}
	return p
}

// ObjectMetadata is the HeadObject result the props detail renders.
type ObjectMetadata struct {
	ContentType          string
	ContentLength        int64
	ETag                 string
	StorageClass         string
	ServerSideEncryption string
	LastModified         time.Time
	UserMetadata         map[string]string
}

// HeadResultMsg delivers an object's HeadObject metadata for the props detail.
type HeadResultMsg struct {
	Gen      int
	Key      string
	Metadata ObjectMetadata
	Err      error
}

// HeadCmd issues HeadObject for the object's props/metadata detail (the `y`
// action), mapping the output to ObjectMetadata.
func HeadCmd(client awsclient.S3ObjectReader, gen int, bucket, key string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		out, err := client.HeadObject(ctx, &s3sdk.HeadObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
		})
		if err != nil {
			return HeadResultMsg{Gen: gen, Key: key, Err: err}
		}
		return HeadResultMsg{Gen: gen, Key: key, Metadata: metadataFromHead(out)}
	}
}

// metadataFromHead maps a HeadObjectOutput to ObjectMetadata.
func metadataFromHead(out *s3sdk.HeadObjectOutput) ObjectMetadata {
	return ObjectMetadata{
		ContentType:          aws.ToString(out.ContentType),
		ContentLength:        aws.ToInt64(out.ContentLength),
		ETag:                 aws.ToString(out.ETag),
		StorageClass:         string(out.StorageClass),
		ServerSideEncryption: string(out.ServerSideEncryption),
		LastModified:         aws.ToTime(out.LastModified),
		UserMetadata:         out.Metadata,
	}
}

// OpenObjectCmd HEADs the object for its size + content-type, applies the size
// cap (refuse above maxViewBytes), then GETs the (capped) body and chooses the
// render mode by sniffing the content type + magic bytes. A single command so
// the viewer opens with one round-trip pair and no intermediate UI state.
func OpenObjectCmd(client awsclient.S3ObjectReader, gen int, bucket, key string, maxViewBytes int64) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()

		head, err := client.HeadObject(ctx, &s3sdk.HeadObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
		})
		if err != nil {
			return ObjectResultMsg{Gen: gen, Key: key, Err: err}
		}
		size := aws.ToInt64(head.ContentLength)
		contentType := aws.ToString(head.ContentType)
		if size > maxViewBytes {
			return ObjectResultMsg{
				Gen:         gen,
				Key:         key,
				ContentType: contentType,
				Size:        size,
				Render:      RenderRefused,
			}
		}

		out, err := client.GetObject(ctx, &s3sdk.GetObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
		})
		if err != nil {
			return ObjectResultMsg{Gen: gen, Key: key, Err: err}
		}
		body, err := awsclient.DrainBody(out.Body)
		if err != nil {
			return ObjectResultMsg{Gen: gen, Key: key, Err: err}
		}
		render := sniffRender(contentType, body)
		return ObjectResultMsg{
			Gen:         gen,
			Key:         key,
			ContentType: contentType,
			Size:        size,
			Render:      render,
			Body:        body,
		}
	}
}

// PresignCmd signs a GET for the object (local; no AWS call) and returns the URL
// for clipboard copy.
func PresignCmd(client awsclient.S3Presigner, gen int, bucket, key string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		url, err := client.PresignGetObject(ctx, &s3sdk.GetObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
		}, PresignExpiry)
		if err != nil {
			return PresignResultMsg{Gen: gen, Key: key, Err: err}
		}
		return PresignResultMsg{Gen: gen, Key: key, URL: url}
	}
}

// WriteResultMsg reports the outcome of a put/upload/delete write.
type WriteResultMsg struct {
	Gen    int
	Op     WriteOp
	Bucket string
	N      int // objects affected (delete count / 1 for put/upload)
	Err    error
}

// WriteOp identifies an S3 mutation for status + refresh routing.
type WriteOp int

const (
	OpPutObject WriteOp = iota
	OpUpload
	OpDeleteMarked
)

// PutObjectCmd writes body to (bucket, key) via PutObject (small new objects via
// the `+` editor flow).
func PutObjectCmd(client awsclient.S3ObjectWriter, gen int, bucket, key string, body []byte) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		_, err := client.PutObject(ctx, &s3sdk.PutObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
			Body:   bytes.NewReader(body),
		})
		return WriteResultMsg{Gen: gen, Op: OpPutObject, Bucket: bucket, N: 1, Err: err}
	}
}

// DeleteMarkedCmd deletes keys via a single DeleteObjects batch. Partial failures
// surface as an aggregated error so the operator sees which keys failed.
func DeleteMarkedCmd(client awsclient.S3ObjectWriter, gen int, bucket string, keys []string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		ids := make([]s3types.ObjectIdentifier, 0, len(keys))
		for _, k := range keys {
			ids = append(ids, s3types.ObjectIdentifier{Key: aws.String(k)})
		}
		out, err := client.DeleteObjects(ctx, &s3sdk.DeleteObjectsInput{
			Bucket: aws.String(bucket),
			Delete: &s3types.Delete{Objects: ids, Quiet: aws.Bool(true)},
		})
		if err != nil {
			return WriteResultMsg{Gen: gen, Op: OpDeleteMarked, Bucket: bucket, Err: err}
		}
		if len(out.Errors) > 0 {
			return WriteResultMsg{Gen: gen, Op: OpDeleteMarked, Bucket: bucket, Err: deleteErrors(out.Errors)}
		}
		return WriteResultMsg{Gen: gen, Op: OpDeleteMarked, Bucket: bucket, N: len(keys)}
	}
}

// ExportResultMsg reports a single-object export (download to a local path).
type ExportResultMsg struct {
	Gen   int
	Key   string
	Dest  string
	Count int
	Err   error
}

// ExportObjectCmd downloads one object to a local path (the single-marked export
// flow; the typed filename wins). It refuses to overwrite an existing file
// (O_EXCL), mirroring the export engine's ownership caution.
func ExportObjectCmd(client awsclient.S3ObjectReader, gen int, bucket, key, dest string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		out, err := client.GetObject(ctx, &s3sdk.GetObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
		})
		if err != nil {
			return ExportResultMsg{Gen: gen, Key: key, Dest: dest, Err: err}
		}
		body, err := awsclient.DrainBody(out.Body)
		if err != nil {
			return ExportResultMsg{Gen: gen, Key: key, Dest: dest, Err: err}
		}
		f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return ExportResultMsg{Gen: gen, Key: key, Dest: dest, Err: err}
		}
		defer f.Close()
		if _, err := f.Write(body); err != nil {
			return ExportResultMsg{Gen: gen, Key: key, Dest: dest, Err: err}
		}
		return ExportResultMsg{Gen: gen, Key: key, Dest: dest, Count: 1}
	}
}

func deleteErrors(errs []s3types.Error) error {
	parts := make([]error, 0, len(errs))
	for _, e := range errs {
		parts = append(parts, fmt.Errorf("%s: %s (%s)", aws.ToString(e.Key), aws.ToString(e.Message), aws.ToString(e.Code)))
	}
	return errors.Join(parts...)
}
