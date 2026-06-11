// Package metrics owns the CloudWatch metrics pane's domain logic: the curated
// type -> preset-metrics catalog (embedded JSON), the batched GetMetricData
// query construction (dimension values derived from a row's identifier), and
// the series windowing that buckets returned points for the chart wrapper.
// It follows the cluster carve conventions: AWS reads go through
// internal/awsclient (awsclient.MetricsGetter), async results are stale-guarded
// by the pane's own generation, and app effects cross a small compile-asserted
// Host facade. UI shaping stays in cmd/a1s; rendering in internal/tui/chart.
package metrics

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

//go:embed catalog.json
var catalogJSON []byte

// TypeMetrics is one catalogued resource type's namespace and its preset
// metric list (up to four).
type TypeMetrics struct {
	Namespace string         `json:"namespace"`
	Metrics   []PresetMetric `json:"metrics"`
}

// PresetMetric is one preset chart: a human label, the CloudWatch metric name,
// the aggregation statistic, and the dimensions whose values are derived from
// the resource row's identifier.
type PresetMetric struct {
	Label      string          `json:"label"`
	MetricName string          `json:"metricName"`
	Stat       string          `json:"stat"`
	Dimensions []DimensionSpec `json:"dimensions"`
}

// DimensionSpec is one CloudWatch dimension whose Name is fixed and whose
// value is derived from the row identifier through the named Source recipe.
type DimensionSpec struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

// Dimension value derivation recipes. The value a CloudWatch dimension needs
// is usually the row identifier verbatim, but several types publish metrics
// against a transform of their CloudControl primary identifier — documented
// per recipe below. A recipe that cannot parse its input drops the whole
// metric from the batch (DeriveDimensions returns ok=false) rather than
// querying a bogus series.
const (
	// SourceIdentifier uses the row identifier verbatim. Lambda FunctionName,
	// DynamoDB TableName, EC2 InstanceId, RDS DBInstanceIdentifier, and Logs
	// LogGroupName are all the CloudControl primary identifier as-is.
	SourceIdentifier = "identifier"

	// SourceQueueName is the SQS QueueName: the last path segment of the queue
	// URL (the CloudControl identifier is the full https URL).
	SourceQueueName = "queue-name"

	// SourceARNFinalSegment is the last ':' or '/' segment of an ARN — SNS
	// TopicName from the topic ARN (arn:aws:sns:region:acct:topic-name).
	SourceARNFinalSegment = "arn-final-segment"

	// SourceECSCluster / SourceECSService derive the ECS ClusterName and
	// ServiceName from the service's CloudControl identifier, which is either
	// "cluster|service" or an ARN arn:aws:ecs:...:service/cluster/service.
	SourceECSCluster = "ecs-cluster"
	SourceECSService = "ecs-service"

	// SourceALBID is the ApplicationELB LoadBalancer dimension value:
	// "app/<name>/<id>" — the ARN resource part after "loadbalancer/".
	SourceALBID = "alb-id"
)

// catalog is the parsed lookup, populated once at package init. The embedded
// asset is committed, so a parse failure is a build defect: init panics
// rather than degrading silently (TestCatalogParses covers it).
var catalog map[string]TypeMetrics

func init() {
	if err := json.Unmarshal(catalogJSON, &catalog); err != nil {
		panic(fmt.Sprintf("metrics: embedded catalog.json is invalid: %v", err))
	}
	for typeName, tm := range catalog {
		if tm.Namespace == "" {
			panic(fmt.Sprintf("metrics: catalog entry %q has no namespace", typeName))
		}
		if len(tm.Metrics) == 0 || len(tm.Metrics) > 4 {
			panic(fmt.Sprintf("metrics: catalog entry %q has %d metrics (want 1..4)", typeName, len(tm.Metrics)))
		}
		for _, m := range tm.Metrics {
			if m.MetricName == "" || m.Stat == "" || len(m.Dimensions) == 0 {
				panic(fmt.Sprintf("metrics: catalog entry %q has an incomplete metric %q", typeName, m.Label))
			}
		}
	}
}

// ForType returns the catalogued metrics for a resource type and whether the
// type is in the catalog. Types absent from the catalog have no metrics pane
// (the `M` key is a no-op with a status note).
func ForType(typeName string) (TypeMetrics, bool) {
	tm, ok := catalog[typeName]
	return tm, ok
}

// HasType reports whether a resource type is catalogued (the `M` hotkey gate).
func HasType(typeName string) bool {
	_, ok := catalog[typeName]
	return ok
}

// Types is the catalogued type names, sorted (test/diagnostic use).
func Types() []string {
	names := make([]string, 0, len(catalog))
	for t := range catalog {
		names = append(names, t)
	}
	sort.Strings(names)
	return names
}

// DeriveDimensions resolves a preset metric's dimension specs into concrete
// CloudWatch dimensions for one resource identifier. ok=false when any
// dimension's recipe cannot parse the identifier — the caller drops that
// metric from the batch rather than querying a bogus series.
func DeriveDimensions(specs []DimensionSpec, identifier string) ([]awsclient.MetricDimension, bool) {
	dims := make([]awsclient.MetricDimension, 0, len(specs))
	for _, spec := range specs {
		value, ok := deriveValue(spec.Source, identifier)
		if !ok || value == "" {
			return nil, false
		}
		dims = append(dims, awsclient.MetricDimension{Name: spec.Name, Value: value})
	}
	return dims, true
}

// deriveValue applies one derivation recipe to the row identifier.
func deriveValue(source, identifier string) (string, bool) {
	switch source {
	case SourceIdentifier, "":
		return identifier, identifier != ""
	case SourceQueueName:
		// The SQS queue URL's last path segment is the QueueName.
		if i := strings.LastIndexByte(identifier, '/'); i >= 0 {
			return identifier[i+1:], identifier[i+1:] != ""
		}
		return identifier, identifier != ""
	case SourceARNFinalSegment:
		return arnFinalSegment(identifier)
	case SourceECSCluster:
		cluster, _, ok := ecsClusterService(identifier)
		return cluster, ok
	case SourceECSService:
		_, service, ok := ecsClusterService(identifier)
		return service, ok
	case SourceALBID:
		return albDimension(identifier)
	}
	return "", false
}

// arnFinalSegment returns the last ':' or '/' segment of an ARN's resource
// part. For "arn:aws:sns:us-east-1:123:my-topic" this is "my-topic".
func arnFinalSegment(value string) (string, bool) {
	if !strings.HasPrefix(value, "arn:") {
		// Not an ARN: the catalogued value may already be the bare name.
		return value, value != ""
	}
	parts := strings.SplitN(value, ":", 6)
	if len(parts) != 6 || parts[5] == "" {
		return "", false
	}
	resource := parts[5]
	cut := maxInt(strings.LastIndexByte(resource, '/'), strings.LastIndexByte(resource, ':'))
	segment := resource[cut+1:]
	return segment, segment != ""
}

// ecsClusterService splits an ECS service identifier into (cluster, service).
// CloudControl exposes the identifier either as "cluster|service" or as a
// service ARN "arn:aws:ecs:region:acct:service/cluster/service" (the older
// short form "arn:...:service/service" carries the default cluster).
func ecsClusterService(identifier string) (cluster, service string, ok bool) {
	if cluster, service, found := strings.Cut(identifier, "|"); found {
		return cluster, service, cluster != "" && service != ""
	}
	if strings.HasPrefix(identifier, "arn:") {
		parts := strings.SplitN(identifier, ":", 6)
		if len(parts) != 6 {
			return "", "", false
		}
		resource := strings.TrimPrefix(parts[5], "service/")
		segs := strings.Split(resource, "/")
		switch len(segs) {
		case 2:
			return segs[0], segs[1], segs[0] != "" && segs[1] != ""
		case 1:
			return "default", segs[0], segs[0] != ""
		}
	}
	return "", "", false
}

// albDimension returns the ApplicationELB LoadBalancer dimension value
// ("app/<name>/<id>") from a load-balancer ARN
// "arn:aws:elasticloadbalancing:region:acct:loadbalancer/app/<name>/<id>".
func albDimension(identifier string) (string, bool) {
	const marker = ":loadbalancer/"
	if i := strings.Index(identifier, marker); i >= 0 {
		v := identifier[i+len(marker):]
		return v, v != ""
	}
	// Already the bare "app/name/id" form.
	if strings.HasPrefix(identifier, "app/") || strings.HasPrefix(identifier, "net/") {
		return identifier, true
	}
	return "", false
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
