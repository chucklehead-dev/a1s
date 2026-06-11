package s3

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/aws/aws-sdk-go-v2/aws"
	s3sdk "github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// UploadTimeout bounds an entire multipart upload (all parts). It is generous
// relative to CallTimeout because a large object can take many round-trips.
const UploadTimeout = 10 * time.Minute

// UploadCmd uploads a local file to (bucket, key). Files at or below
// MultipartPartSize use a single PutObject; larger ones use the
// CreateMultipartUpload / UploadPart / CompleteMultipartUpload family, aborting
// the upload on any part failure so no half-finished upload is left behind.
func UploadCmd(client awsclient.S3ObjectWriter, gen int, bucket, key, localPath string) tea.Cmd {
	return func() tea.Msg {
		info, err := os.Stat(localPath)
		if err != nil {
			return WriteResultMsg{Gen: gen, Op: OpUpload, Bucket: bucket, Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), UploadTimeout)
		defer cancel()

		if info.Size() <= MultipartPartSize {
			err = putWholeFile(ctx, client, bucket, key, localPath)
		} else {
			err = uploadMultipart(ctx, client, bucket, key, localPath)
		}
		return WriteResultMsg{Gen: gen, Op: OpUpload, Bucket: bucket, N: 1, Err: err}
	}
}

// putWholeFile reads the file fully and writes it with a single PutObject.
func putWholeFile(ctx context.Context, client awsclient.S3ObjectWriter, bucket, key, localPath string) error {
	body, err := os.ReadFile(localPath) //nolint:gosec // operator-chosen upload path
	if err != nil {
		return err
	}
	_, err = client.PutObject(ctx, &s3sdk.PutObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
		Body:   bytes.NewReader(body),
	})
	return err
}

// uploadMultipart streams the file to S3 in MultipartPartSize chunks. On any
// failure it aborts the upload (best-effort) so S3 retains no orphaned parts.
func uploadMultipart(ctx context.Context, client awsclient.S3ObjectWriter, bucket, key, localPath string) (err error) {
	f, err := os.Open(localPath) //nolint:gosec // operator-chosen upload path
	if err != nil {
		return err
	}
	defer f.Close()

	create, err := client.CreateMultipartUpload(ctx, &s3sdk.CreateMultipartUploadInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return err
	}
	uploadID := aws.ToString(create.UploadId)

	// Abort the upload on any error after creation so no orphaned parts linger.
	defer func() {
		if err != nil {
			abortCtx, abortCancel := context.WithTimeout(context.Background(), CallTimeout)
			defer abortCancel()
			_, _ = client.AbortMultipartUpload(abortCtx, &s3sdk.AbortMultipartUploadInput{
				Bucket:   aws.String(bucket),
				Key:      aws.String(key),
				UploadId: aws.String(uploadID),
			})
		}
	}()

	var completed []s3types.CompletedPart
	buf := make([]byte, MultipartPartSize)
	for partNum := int32(1); ; partNum++ {
		n, readErr := io.ReadFull(f, buf)
		if n > 0 {
			up, upErr := client.UploadPart(ctx, &s3sdk.UploadPartInput{
				Bucket:     aws.String(bucket),
				Key:        aws.String(key),
				UploadId:   aws.String(uploadID),
				PartNumber: aws.Int32(partNum),
				Body:       bytes.NewReader(buf[:n]),
			})
			if upErr != nil {
				err = upErr
				return err
			}
			completed = append(completed, s3types.CompletedPart{
				ETag:       up.ETag,
				PartNumber: aws.Int32(partNum),
			})
		}
		if readErr == io.EOF || readErr == io.ErrUnexpectedEOF {
			break
		}
		if readErr != nil {
			err = readErr
			return err
		}
	}
	if len(completed) == 0 {
		err = fmt.Errorf("upload produced no parts")
		return err
	}

	_, err = client.CompleteMultipartUpload(ctx, &s3sdk.CompleteMultipartUploadInput{
		Bucket:          aws.String(bucket),
		Key:             aws.String(key),
		UploadId:        aws.String(uploadID),
		MultipartUpload: &s3types.CompletedMultipartUpload{Parts: completed},
	})
	return err
}
