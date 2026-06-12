package testworld

// Smithy-fidelity round-trips for the EKS operation: the REAL generated
// eks.Client drives the mock, so the generated restJson1 (de)serializers
// prove the wire shapes (GET /clusters/{name} path binding, camelCase JSON
// response) match the Smithy model.
//
// Operations covered: DescribeCluster.
//
// NOT modeled (the untestable-headless boundary, per the design):
//   - The Kubernetes API channel and the k9s handoff (fake-binary coverage in
//     the integration tier; live testing DELIBERATELY OMITTED by maintainer
//     decision).

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	ekssdk "github.com/aws/aws-sdk-go-v2/service/eks"
	ekstypes "github.com/aws/aws-sdk-go-v2/service/eks/types"
)

const (
	testEKSCluster  = "prod-cluster"
	testEKSRegion   = "us-east-1"
	testEKSEndpoint = "https://ABCDEF1234567890.gr7.us-east-1.eks.amazonaws.com"
	testEKSCAData   = "dGVzdC1jYS1kYXRh" // base64("test-ca-data"); a stand-in, never a real cert
)

// eksWorld builds a list-basic world extended with a deterministic EKS
// cluster fixture.
func eksWorld(t *testing.T) World {
	t.Helper()
	world, err := Generate(GenerateOptions{Seed: 83, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	world.EKSClusters = []EKSClusterFixture{
		{
			Region:                   testEKSRegion,
			Name:                     testEKSCluster,
			Endpoint:                 testEKSEndpoint,
			CertificateAuthorityData: testEKSCAData,
			Status:                   "ACTIVE",
			Version:                  "1.32",
		},
		{
			Region: testEKSRegion,
			Name:   "staging-cluster",
			Status: "CREATING", // not ready for traffic; sparse fields derive deterministically
		},
	}
	world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "eks")
	return world
}

func eksTestClient(t *testing.T, world World) *ekssdk.Client {
	t.Helper()
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	return ekssdk.New(ekssdk.Options{
		Region:       world.Regions[0],
		Credentials:  creds,
		BaseEndpoint: aws.String(server.URL),
	})
}

// ─── DescribeCluster ─────────────────────────────────────────────────────────

func TestEKSMockDescribeCluster_ReturnsConnectionMaterial(t *testing.T) {
	world := eksWorld(t)
	client := eksTestClient(t, world)
	ctx := context.Background()

	out, err := client.DescribeCluster(ctx, &ekssdk.DescribeClusterInput{Name: aws.String(testEKSCluster)})
	if err != nil {
		t.Fatalf("DescribeCluster: %v", err)
	}
	if out.Cluster == nil {
		t.Fatal("DescribeCluster returned nil cluster")
	}
	c := out.Cluster
	if aws.ToString(c.Name) != testEKSCluster {
		t.Errorf("Name = %q, want %s", aws.ToString(c.Name), testEKSCluster)
	}
	if aws.ToString(c.Endpoint) != testEKSEndpoint {
		t.Errorf("Endpoint = %q, want %s", aws.ToString(c.Endpoint), testEKSEndpoint)
	}
	if c.CertificateAuthority == nil || aws.ToString(c.CertificateAuthority.Data) != testEKSCAData {
		t.Errorf("CertificateAuthority = %+v, want data %s", c.CertificateAuthority, testEKSCAData)
	}
	if c.Status != ekstypes.ClusterStatusActive {
		t.Errorf("Status = %q, want ACTIVE (generated enum)", c.Status)
	}
	if aws.ToString(c.Version) != "1.32" {
		t.Errorf("Version = %q, want 1.32", aws.ToString(c.Version))
	}
	if aws.ToString(c.Arn) == "" {
		t.Error("Arn is empty; want a deterministic derived ARN")
	}
}

func TestEKSMockDescribeCluster_SparseFixtureDerivesDeterministically(t *testing.T) {
	world := eksWorld(t)
	client := eksTestClient(t, world)
	ctx := context.Background()

	out1, err := client.DescribeCluster(ctx, &ekssdk.DescribeClusterInput{Name: aws.String("staging-cluster")})
	if err != nil {
		t.Fatalf("DescribeCluster: %v", err)
	}
	out2, err := client.DescribeCluster(ctx, &ekssdk.DescribeClusterInput{Name: aws.String("staging-cluster")})
	if err != nil {
		t.Fatalf("DescribeCluster (2nd): %v", err)
	}
	if out1.Cluster.Status != ekstypes.ClusterStatusCreating {
		t.Errorf("Status = %q, want CREATING", out1.Cluster.Status)
	}
	for _, field := range []struct {
		name     string
		a, b     string
		nonEmpty bool
	}{
		{"Endpoint", aws.ToString(out1.Cluster.Endpoint), aws.ToString(out2.Cluster.Endpoint), true},
		{"Arn", aws.ToString(out1.Cluster.Arn), aws.ToString(out2.Cluster.Arn), true},
	} {
		if field.nonEmpty && field.a == "" {
			t.Errorf("%s is empty; want a derived value", field.name)
		}
		if field.a != field.b {
			t.Errorf("non-deterministic %s: %q then %q", field.name, field.a, field.b)
		}
	}
	if out1.Cluster.CertificateAuthority == nil || aws.ToString(out1.Cluster.CertificateAuthority.Data) == "" {
		t.Error("sparse fixture has no derived CA data")
	}
}

func TestEKSMockDescribeCluster_UnknownClusterReturnsNotFound(t *testing.T) {
	world := eksWorld(t)
	client := eksTestClient(t, world)
	ctx := context.Background()

	_, err := client.DescribeCluster(ctx, &ekssdk.DescribeClusterInput{Name: aws.String("nope")})
	if err == nil {
		t.Fatal("DescribeCluster on an unknown cluster should return an error")
	}
	var notFound *ekstypes.ResourceNotFoundException
	if !errors.As(err, &notFound) {
		t.Fatalf("error = %v, want the generated ResourceNotFoundException", err)
	}
}

func TestEKSMockDescribeCluster_ErrorFixtureMatches(t *testing.T) {
	world := eksWorld(t)
	world.Errors = append(world.Errors, MockError{
		Service:   "eks",
		Operation: "DescribeCluster",
		Code:      "AccessDeniedException",
		Message:   "not authorized",
		Status:    403,
	})
	client := eksTestClient(t, world)
	ctx := context.Background()

	_, err := client.DescribeCluster(ctx, &ekssdk.DescribeClusterInput{Name: aws.String(testEKSCluster)})
	if err == nil {
		t.Fatal("DescribeCluster should surface the fixture error")
	}
}
