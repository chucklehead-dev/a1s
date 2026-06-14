package testworld

import (
	"bytes"
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/cloudcontrol"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	lambdatypes "github.com/aws/aws-sdk-go-v2/service/lambda/types"
	s3sdk "github.com/aws/aws-sdk-go-v2/service/s3"
)

func TestIngestDemoStoryProducesProcessedObjectAfterPolicyFix(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 1, DemoStory: DemoStoryIngest})
	if err != nil {
		t.Fatal(err)
	}
	if world.SwarmProfile != ProfileDemo {
		t.Fatalf("profile = %q, want %q", world.SwarmProfile, ProfileDemo)
	}
	if world.DemoStory != DemoStoryIngest {
		t.Fatalf("demo story = %q, want %q", world.DemoStory, DemoStoryIngest)
	}
	if world.Oracle.ActiveScope != "dev-ro" {
		t.Fatalf("active scope = %q, want dev-ro", world.Oracle.ActiveScope)
	}
	if len(world.Alarms) == 0 {
		t.Fatal("ingest story should seed an alarm")
	}

	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	region := world.Regions[0]
	ctx := context.Background()

	s3Client := s3sdk.New(s3sdk.Options{
		Region:       region,
		Credentials:  creds,
		BaseEndpoint: aws.String(server.URL),
		UsePathStyle: true,
	})
	lambdaClient := lambda.New(lambda.Options{
		Region:       region,
		Credentials:  creds,
		BaseEndpoint: aws.String(server.URL),
	})
	ccClient := cloudcontrol.New(cloudcontrol.Options{
		Region:       region,
		Credentials:  creds,
		BaseEndpoint: aws.String(server.URL),
	})

	assertProcessedCount := func(want int) {
		t.Helper()
		out, err := s3Client.ListObjectsV2(ctx, &s3sdk.ListObjectsV2Input{
			Bucket: aws.String(ingestBucketName),
			Prefix: aws.String("processed/"),
		})
		if err != nil {
			t.Fatalf("ListObjectsV2 processed/: %v", err)
		}
		got := 0
		for _, obj := range out.Contents {
			if aws.ToString(obj.Key) == "processed/" {
				continue
			}
			got++
		}
		if got != want {
			t.Fatalf("processed objects = %d, want %d", got, want)
		}
	}
	assertRootProcessedPrefix := func() {
		t.Helper()
		out, err := s3Client.ListObjectsV2(ctx, &s3sdk.ListObjectsV2Input{
			Bucket:    aws.String(ingestBucketName),
			Delimiter: aws.String("/"),
		})
		if err != nil {
			t.Fatalf("ListObjectsV2 root: %v", err)
		}
		hasPrefix := false
		for _, prefix := range out.CommonPrefixes {
			if aws.ToString(prefix.Prefix) == "processed/" {
				hasPrefix = true
			}
		}
		if !hasPrefix {
			t.Fatal("root listing missing processed/ common prefix")
		}
		for _, obj := range out.Contents {
			if aws.ToString(obj.Key) == "processed/" {
				t.Fatal("root listing should expose processed/ as a common prefix, not as an object")
			}
		}
	}

	assertProcessedCount(0)
	assertRootProcessedPrefix()

	_, err = lambdaClient.Invoke(ctx, &lambda.InvokeInput{
		FunctionName:   aws.String(ingestFunctionName),
		Payload:        []byte(`{"bucket":"customer-ingest-dev","key":"incoming/order-042.json"}`),
		InvocationType: lambdatypes.InvocationTypeRequestResponse,
	})
	if err != nil {
		t.Fatalf("Invoke before policy fix: %v", err)
	}
	assertProcessedCount(0)

	patch := `[{"op":"add","path":"/PolicyDocument/Statement/0/Action/-","value":"s3:PutObject"}]`
	_, err = ccClient.UpdateResource(ctx, &cloudcontrol.UpdateResourceInput{
		TypeName:      aws.String(ingestPolicyType),
		Identifier:    aws.String(ingestPolicyName),
		PatchDocument: aws.String(patch),
	})
	if err != nil {
		t.Fatalf("UpdateResource policy: %v", err)
	}

	_, err = lambdaClient.Invoke(ctx, &lambda.InvokeInput{
		FunctionName:   aws.String(ingestFunctionName),
		Payload:        []byte(`{"bucket":"customer-ingest-dev","key":"incoming/order-042.json"}`),
		InvocationType: lambdatypes.InvocationTypeRequestResponse,
	})
	if err != nil {
		t.Fatalf("Invoke after policy fix: %v", err)
	}
	assertProcessedCount(1)
	assertRootProcessedPrefix()

	get, err := s3Client.GetObject(ctx, &s3sdk.GetObjectInput{
		Bucket: aws.String(ingestBucketName),
		Key:    aws.String(ingestProcessedKey),
	})
	if err != nil {
		t.Fatalf("GetObject processed output: %v", err)
	}
	defer get.Body.Close()
	buf := new(bytes.Buffer)
	if _, err := buf.ReadFrom(get.Body); err != nil {
		t.Fatalf("read processed output: %v", err)
	}
	if got := buf.String(); got != `{"orderId":"order-042","status":"processed"}` {
		t.Fatalf("processed body = %q", got)
	}
}
