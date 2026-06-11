package metrics

import (
	"testing"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// TestCatalogParses asserts the embedded asset loads and every entry obeys the
// init invariants (namespace present, 1..4 metrics, each metric complete).
func TestCatalogParses(t *testing.T) {
	if len(catalog) == 0 {
		t.Fatal("catalog is empty")
	}
	for _, typeName := range Types() {
		tm, ok := ForType(typeName)
		if !ok {
			t.Fatalf("ForType(%q) not found despite being listed", typeName)
		}
		if tm.Namespace == "" {
			t.Errorf("%s: empty namespace", typeName)
		}
		if n := len(tm.Metrics); n < 1 || n > 4 {
			t.Errorf("%s: %d metrics, want 1..4", typeName, n)
		}
		for _, m := range tm.Metrics {
			if m.MetricName == "" || m.Stat == "" || len(m.Dimensions) == 0 {
				t.Errorf("%s: incomplete metric %q", typeName, m.Label)
			}
		}
	}
}

// TestCatalogCoversExpectedTypes pins the shipped type set so a regression in
// the asset is loud.
func TestCatalogCoversExpectedTypes(t *testing.T) {
	want := []string{
		"AWS::Lambda::Function",
		"AWS::DynamoDB::Table",
		"AWS::SQS::Queue",
		"AWS::SNS::Topic",
		"AWS::EC2::Instance",
		"AWS::RDS::DBInstance",
		"AWS::ECS::Service",
		"AWS::ElasticLoadBalancingV2::LoadBalancer",
		"AWS::Logs::LogGroup",
	}
	for _, typeName := range want {
		if !HasType(typeName) {
			t.Errorf("catalog missing expected type %q", typeName)
		}
	}
}

func TestHasTypeAbsent(t *testing.T) {
	if HasType("AWS::Nonexistent::Type") {
		t.Error("HasType returned true for an uncatalogued type")
	}
	if _, ok := ForType("AWS::Nonexistent::Type"); ok {
		t.Error("ForType returned ok for an uncatalogued type")
	}
}

func TestDeriveDimensions(t *testing.T) {
	tests := []struct {
		name    string
		specs   []DimensionSpec
		id      string
		want    []awsclient.MetricDimension
		wantBad bool
	}{
		{
			name:  "identifier verbatim",
			specs: []DimensionSpec{{Name: "FunctionName", Source: SourceIdentifier}},
			id:    "my-func",
			want:  []awsclient.MetricDimension{{Name: "FunctionName", Value: "my-func"}},
		},
		{
			name:  "queue name from url",
			specs: []DimensionSpec{{Name: "QueueName", Source: SourceQueueName}},
			id:    "https://sqs.us-east-1.amazonaws.com/123456789012/my-queue",
			want:  []awsclient.MetricDimension{{Name: "QueueName", Value: "my-queue"}},
		},
		{
			name:  "sns topic name from arn",
			specs: []DimensionSpec{{Name: "TopicName", Source: SourceARNFinalSegment}},
			id:    "arn:aws:sns:us-east-1:123456789012:my-topic",
			want:  []awsclient.MetricDimension{{Name: "TopicName", Value: "my-topic"}},
		},
		{
			name:  "ecs cluster+service from pipe id",
			specs: []DimensionSpec{{Name: "ClusterName", Source: SourceECSCluster}, {Name: "ServiceName", Source: SourceECSService}},
			id:    "prod-cluster|web-service",
			want: []awsclient.MetricDimension{
				{Name: "ClusterName", Value: "prod-cluster"},
				{Name: "ServiceName", Value: "web-service"},
			},
		},
		{
			name:  "ecs cluster+service from arn",
			specs: []DimensionSpec{{Name: "ClusterName", Source: SourceECSCluster}, {Name: "ServiceName", Source: SourceECSService}},
			id:    "arn:aws:ecs:us-east-1:123456789012:service/prod-cluster/web-service",
			want: []awsclient.MetricDimension{
				{Name: "ClusterName", Value: "prod-cluster"},
				{Name: "ServiceName", Value: "web-service"},
			},
		},
		{
			name:  "alb id from arn",
			specs: []DimensionSpec{{Name: "LoadBalancer", Source: SourceALBID}},
			id:    "arn:aws:elasticloadbalancing:us-east-1:123456789012:loadbalancer/app/my-alb/50dc6c495c0c9188",
			want:  []awsclient.MetricDimension{{Name: "LoadBalancer", Value: "app/my-alb/50dc6c495c0c9188"}},
		},
		{
			name:    "alb recipe rejects non-arn non-app value",
			specs:   []DimensionSpec{{Name: "LoadBalancer", Source: SourceALBID}},
			id:      "not-an-arn",
			wantBad: true,
		},
		{
			name:  "arn-final-segment accepts a bare name verbatim",
			specs: []DimensionSpec{{Name: "TopicName", Source: SourceARNFinalSegment}},
			id:    "already-bare-topic",
			want:  []awsclient.MetricDimension{{Name: "TopicName", Value: "already-bare-topic"}},
		},
		{
			name:    "arn-final-segment rejects a malformed arn",
			specs:   []DimensionSpec{{Name: "TopicName", Source: SourceARNFinalSegment}},
			id:      "arn:aws:sns:incomplete",
			wantBad: true,
		},
		{
			name:    "empty identifier rejected",
			specs:   []DimensionSpec{{Name: "FunctionName", Source: SourceIdentifier}},
			id:      "",
			wantBad: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := DeriveDimensions(tt.specs, tt.id)
			if tt.wantBad {
				if ok {
					t.Fatalf("expected derivation to fail, got %#v", got)
				}
				return
			}
			if !ok {
				t.Fatal("derivation failed unexpectedly")
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d dims, want %d: %#v", len(got), len(tt.want), got)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("dim %d = %#v, want %#v", i, got[i], tt.want[i])
				}
			}
		})
	}
}
