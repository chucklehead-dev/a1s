package testworld

// Smithy-fidelity round-trips for the S3 object-browser operations: the REAL
// generated s3 client drives the mock, so the generated restXml deserializers
// prove the wire shapes (path/query routing, XML element grammar, headers) match
// the smithy model. Presigning is client-side and reaches no server, so it is
// covered by the svc/s3 package tests, not here.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	s3sdk "github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// s3World is a list-basic world extended with an S3 bucket fixture carrying
// nested prefixes and objects.
func s3World(t *testing.T) (World, string) {
	t.Helper()
	world, err := Generate(GenerateOptions{Seed: 11, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	region := world.Regions[0]
	world.S3Buckets = []S3BucketFixture{
		{
			Region: region,
			Name:   "demo-bucket",
			Objects: []S3ObjectFixture{
				{Key: "readme.txt", Body: "hello world", ContentType: "text/plain"},
				{Key: "config.json", Body: `{"a":1,"b":[2,3]}`, ContentType: "application/json"},
				{Key: "logs/2024/jan.log", Body: "log line", ContentType: "text/plain"},
				{Key: "logs/2024/feb.log", Body: "log line 2", ContentType: "text/plain"},
				{Key: "data/big.bin", Body: "\x00\x01\x02binary", ContentType: "application/octet-stream"},
			},
		},
	}
	return world, region
}

func s3TestClient(t *testing.T, world World, region string) *s3sdk.Client {
	t.Helper()
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	return s3sdk.New(s3sdk.Options{
		Region:       region,
		Credentials:  creds,
		BaseEndpoint: aws.String(server.URL),
		UsePathStyle: true,
	})
}

func TestMockServerModelsS3ListObjectsV2(t *testing.T) {
	world, region := s3World(t)
	client := s3TestClient(t, world, region)
	ctx := context.Background()

	out, err := client.ListObjectsV2(ctx, &s3sdk.ListObjectsV2Input{
		Bucket:    aws.String("demo-bucket"),
		Prefix:    aws.String(""),
		Delimiter: aws.String("/"),
	})
	if err != nil {
		t.Fatalf("ListObjectsV2: %v", err)
	}
	// Root: data/ and logs/ folders + readme.txt + config.json objects.
	var prefixes []string
	for _, cp := range out.CommonPrefixes {
		prefixes = append(prefixes, aws.ToString(cp.Prefix))
	}
	if len(prefixes) != 2 {
		t.Fatalf("root CommonPrefixes = %v, want [data/ logs/]", prefixes)
	}
	if len(out.Contents) != 2 {
		t.Fatalf("root Contents = %d, want 2 (readme.txt, config.json)", len(out.Contents))
	}
	// An object carries size + storage class deserialized off the XML.
	var readme *s3types.Object
	for i := range out.Contents {
		if aws.ToString(out.Contents[i].Key) == "readme.txt" {
			readme = &out.Contents[i]
		}
	}
	if readme == nil {
		t.Fatal("readme.txt not listed at root")
	}
	if aws.ToInt64(readme.Size) != int64(len("hello world")) {
		t.Errorf("readme.txt Size = %d, want %d", aws.ToInt64(readme.Size), len("hello world"))
	}
	if readme.StorageClass != s3types.ObjectStorageClassStandard {
		t.Errorf("readme.txt StorageClass = %q, want STANDARD", readme.StorageClass)
	}
}

func TestMockServerModelsS3ListObjectsV2PrefixScoped(t *testing.T) {
	world, region := s3World(t)
	client := s3TestClient(t, world, region)
	ctx := context.Background()

	out, err := client.ListObjectsV2(ctx, &s3sdk.ListObjectsV2Input{
		Bucket:    aws.String("demo-bucket"),
		Prefix:    aws.String("logs/2024/"),
		Delimiter: aws.String("/"),
	})
	if err != nil {
		t.Fatalf("ListObjectsV2 prefix: %v", err)
	}
	if len(out.CommonPrefixes) != 0 {
		t.Errorf("logs/2024/ should have no sub-folders, got %d", len(out.CommonPrefixes))
	}
	if len(out.Contents) != 2 {
		t.Fatalf("logs/2024/ should list 2 objects, got %d", len(out.Contents))
	}
}

func TestMockServerModelsS3HeadAndGetObject(t *testing.T) {
	world, region := s3World(t)
	client := s3TestClient(t, world, region)
	ctx := context.Background()

	head, err := client.HeadObject(ctx, &s3sdk.HeadObjectInput{
		Bucket: aws.String("demo-bucket"),
		Key:    aws.String("config.json"),
	})
	if err != nil {
		t.Fatalf("HeadObject: %v", err)
	}
	if aws.ToString(head.ContentType) != "application/json" {
		t.Errorf("HeadObject ContentType = %q, want application/json", aws.ToString(head.ContentType))
	}
	if aws.ToInt64(head.ContentLength) != int64(len(`{"a":1,"b":[2,3]}`)) {
		t.Errorf("HeadObject ContentLength = %d", aws.ToInt64(head.ContentLength))
	}
	if head.Metadata["author"] != "testworld" {
		t.Errorf("HeadObject user metadata author = %q, want testworld", head.Metadata["author"])
	}

	get, err := client.GetObject(ctx, &s3sdk.GetObjectInput{
		Bucket: aws.String("demo-bucket"),
		Key:    aws.String("config.json"),
	})
	if err != nil {
		t.Fatalf("GetObject: %v", err)
	}
	body, _ := io.ReadAll(get.Body)
	get.Body.Close()
	if string(body) != `{"a":1,"b":[2,3]}` {
		t.Errorf("GetObject body = %q", body)
	}
}

func TestMockServerModelsS3GetObjectUnknownKey(t *testing.T) {
	world, region := s3World(t)
	client := s3TestClient(t, world, region)

	_, err := client.GetObject(context.Background(), &s3sdk.GetObjectInput{
		Bucket: aws.String("demo-bucket"),
		Key:    aws.String("no-such-key"),
	})
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) || apiErr.ErrorCode() != "NoSuchKey" {
		t.Fatalf("unknown key error = %v, want NoSuchKey", err)
	}
}

func TestMockServerModelsS3PutObject(t *testing.T) {
	world, region := s3World(t)
	client := s3TestClient(t, world, region)

	out, err := client.PutObject(context.Background(), &s3sdk.PutObjectInput{
		Bucket: aws.String("demo-bucket"),
		Key:    aws.String("new/object.txt"),
		Body:   bytes.NewReader([]byte("fresh contents")),
	})
	if err != nil {
		t.Fatalf("PutObject: %v", err)
	}
	if aws.ToString(out.ETag) == "" {
		t.Error("PutObject should return an ETag")
	}
}

func TestMockServerModelsS3DeleteObjects(t *testing.T) {
	world, region := s3World(t)
	client := s3TestClient(t, world, region)

	out, err := client.DeleteObjects(context.Background(), &s3sdk.DeleteObjectsInput{
		Bucket: aws.String("demo-bucket"),
		Delete: &s3types.Delete{
			Objects: []s3types.ObjectIdentifier{
				{Key: aws.String("readme.txt")},
				{Key: aws.String("config.json")},
			},
		},
	})
	if err != nil {
		t.Fatalf("DeleteObjects: %v", err)
	}
	if len(out.Errors) != 0 {
		t.Errorf("DeleteObjects returned errors: %+v", out.Errors)
	}
	if len(out.Deleted) != 2 {
		t.Errorf("DeleteObjects Deleted = %d, want 2", len(out.Deleted))
	}
}

func TestMockServerModelsS3MultipartUpload(t *testing.T) {
	world, region := s3World(t)
	client := s3TestClient(t, world, region)
	ctx := context.Background()

	create, err := client.CreateMultipartUpload(ctx, &s3sdk.CreateMultipartUploadInput{
		Bucket: aws.String("demo-bucket"),
		Key:    aws.String("big/upload.bin"),
	})
	if err != nil {
		t.Fatalf("CreateMultipartUpload: %v", err)
	}
	uploadID := aws.ToString(create.UploadId)
	if uploadID == "" {
		t.Fatal("CreateMultipartUpload returned empty UploadId")
	}

	part, err := client.UploadPart(ctx, &s3sdk.UploadPartInput{
		Bucket:     aws.String("demo-bucket"),
		Key:        aws.String("big/upload.bin"),
		UploadId:   aws.String(uploadID),
		PartNumber: aws.Int32(1),
		Body:       bytes.NewReader(make([]byte, 5<<20)),
	})
	if err != nil {
		t.Fatalf("UploadPart: %v", err)
	}
	if aws.ToString(part.ETag) == "" {
		t.Error("UploadPart should return a part ETag")
	}

	_, err = client.CompleteMultipartUpload(ctx, &s3sdk.CompleteMultipartUploadInput{
		Bucket:   aws.String("demo-bucket"),
		Key:      aws.String("big/upload.bin"),
		UploadId: aws.String(uploadID),
		MultipartUpload: &s3types.CompletedMultipartUpload{
			Parts: []s3types.CompletedPart{{ETag: part.ETag, PartNumber: aws.Int32(1)}},
		},
	})
	if err != nil {
		t.Fatalf("CompleteMultipartUpload: %v", err)
	}

	// Abort is also modeled (used on a part failure).
	_, err = client.AbortMultipartUpload(ctx, &s3sdk.AbortMultipartUploadInput{
		Bucket:   aws.String("demo-bucket"),
		Key:      aws.String("big/upload.bin"),
		UploadId: aws.String(uploadID),
	})
	if err != nil {
		t.Fatalf("AbortMultipartUpload: %v", err)
	}
}
