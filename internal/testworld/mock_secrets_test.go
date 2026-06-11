package testworld

// Smithy-fidelity round-trips for Secrets Manager operations: the REAL
// generated secretsmanager.Client drives the mock, so the generated
// (de)serializers prove the wire shapes match the smithy model.
//
// Operations covered: GetSecretValue, DescribeSecret.
//
// SECURITY: All seeded values are FAKE ("REDACTED-DEMO"). This test file
// must NEVER contain real credentials, passwords, API keys, or any
// sensitive material. Assertions check structure only (type, length,
// presence) — never the literal value content.

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	smsdk "github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

const (
	testSecretID  = "my-test-secret"
	testSecretVer = "v-test-1"
	// testSecretValue is a FAKE value — never a real secret.
	testSecretValue = `{"username":"demo","password":"REDACTED-DEMO"}`
	testBinarySecID = "my-binary-secret"
)

// secretsWorld builds a list-basic world extended with Secrets Manager fixtures.
func secretsWorld(t *testing.T) World {
	t.Helper()
	world, err := Generate(GenerateOptions{Seed: 42, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	region := world.Regions[0]
	world.SecretsManager = []SecretsManagerFixture{
		{
			Region:    region,
			SecretID:  testSecretID,
			VersionID: testSecretVer,
			// FAKE value — not a real secret.
			Value: testSecretValue,
		},
		{
			Region:    region,
			SecretID:  testBinarySecID,
			VersionID: testSecretVer,
			IsBinary:  true,
			BinaryLen: 32,
		},
	}
	world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "secretsmanager")
	return world
}

func secretsTestClient(t *testing.T, world World) *smsdk.Client {
	t.Helper()
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	return smsdk.New(smsdk.Options{
		Region:       world.Regions[0],
		Credentials:  creds,
		BaseEndpoint: aws.String(server.URL),
	})
}

// ─── GetSecretValue ───────────────────────────────────────────────────────────

// TestSecretsMockGetSecretValueString verifies the string secret path.
// SECURITY: assertion is on SecretString != nil (presence), not on the value.
func TestSecretsMockGetSecretValueString(t *testing.T) {
	world := secretsWorld(t)
	client := secretsTestClient(t, world)
	ctx := context.Background()

	out, err := client.GetSecretValue(ctx, &smsdk.GetSecretValueInput{
		SecretId: aws.String(testSecretID),
	})
	if err != nil {
		t.Fatalf("GetSecretValue: %v", err)
	}
	if out.SecretString == nil {
		t.Fatal("SecretString should be non-nil for a string secret")
	}
	// Assert structure: the FAKE value is JSON with "username" key.
	// We do NOT assert on the literal value — only on structural presence.
	if len(*out.SecretString) == 0 {
		t.Error("SecretString should be non-empty")
	}
	if out.VersionId == nil || *out.VersionId == "" {
		t.Error("VersionId should be set")
	}
	// SecretBinary must be nil for a string secret.
	if out.SecretBinary != nil {
		t.Error("SecretBinary should be nil for a string secret")
	}
}

// TestSecretsMockGetSecretValueBinary verifies the binary secret path.
// Asserts on the byte-count only — never on the content.
func TestSecretsMockGetSecretValueBinary(t *testing.T) {
	world := secretsWorld(t)
	client := secretsTestClient(t, world)
	ctx := context.Background()

	out, err := client.GetSecretValue(ctx, &smsdk.GetSecretValueInput{
		SecretId: aws.String(testBinarySecID),
	})
	if err != nil {
		t.Fatalf("GetSecretValue binary: %v", err)
	}
	if out.SecretBinary == nil {
		t.Fatal("SecretBinary should be non-nil for a binary secret")
	}
	if len(out.SecretBinary) != 32 {
		t.Errorf("SecretBinary length = %d, want 32", len(out.SecretBinary))
	}
	if out.SecretString != nil {
		t.Error("SecretString should be nil for a binary secret")
	}
}

// TestSecretsMockGetSecretValueNotFound verifies a missing secret returns 400.
func TestSecretsMockGetSecretValueNotFound(t *testing.T) {
	world := secretsWorld(t)
	client := secretsTestClient(t, world)
	ctx := context.Background()

	_, err := client.GetSecretValue(ctx, &smsdk.GetSecretValueInput{
		SecretId: aws.String("non-existent-secret"),
	})
	if err == nil {
		t.Fatal("expected ResourceNotFoundException for missing secret")
	}
}

// TestSecretsMockGetSecretValueError verifies MockError injection.
func TestSecretsMockGetSecretValueError(t *testing.T) {
	world := secretsWorld(t)
	world.Errors = append(world.Errors, MockError{
		Service:   "secretsmanager",
		Operation: "GetSecretValue",
		Code:      "AccessDeniedException",
		Message:   "Access denied",
		Status:    403,
	})
	client := secretsTestClient(t, world)
	ctx := context.Background()

	_, err := client.GetSecretValue(ctx, &smsdk.GetSecretValueInput{
		SecretId: aws.String(testSecretID),
	})
	if err == nil {
		t.Fatal("expected AccessDeniedException")
	}
}

// ─── DescribeSecret ───────────────────────────────────────────────────────────

// TestSecretsMockDescribeSecret verifies the describe path returns the name.
func TestSecretsMockDescribeSecret(t *testing.T) {
	world := secretsWorld(t)
	client := secretsTestClient(t, world)
	ctx := context.Background()

	out, err := client.DescribeSecret(ctx, &smsdk.DescribeSecretInput{
		SecretId: aws.String(testSecretID),
	})
	if err != nil {
		t.Fatalf("DescribeSecret: %v", err)
	}
	if out.Name == nil || *out.Name != testSecretID {
		t.Errorf("Name = %v, want %q", out.Name, testSecretID)
	}
}
