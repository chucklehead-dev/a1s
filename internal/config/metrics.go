package config

// This file owns the persisted `metrics:` config section: the type definitions
// and the embedded built-in catalog. The section is the user-extensible form of
// the metrics pane's preset views. Merge, validation, and template compilation
// are NOT here — they live in internal/app/metrics (the consuming package), so
// this stays a leaf with no metrics logic. See
// docs/recommendations/metrics-config-design.md.

import (
	_ "embed"
	"fmt"

	"gopkg.in/yaml.v3"
)

// MetricsSettings is the persisted `metrics:` section. Its zero value means
// "built-ins only" — the section never needs to exist. Two sub-maps:
// Views are per-CloudFormation-type named views that override/extend the
// built-ins, and Custom are free-standing named CloudWatch views opened from
// the command palette.
type MetricsSettings struct {
	// Views maps a CloudFormation type name (e.g. "AWS::Lambda::Function") to
	// its list of named views. A user view whose name matches a built-in
	// replaces it wholly; a new name appends; `charts: []` suppresses.
	Views map[string][]MetricView `yaml:"views,omitempty"`
	// Custom maps a free-standing view name to its definition. Custom views are
	// not tied to a resource type; they open against the active region scope.
	Custom map[string]MetricView `yaml:"custom,omitempty"`
}

// MetricView is one named metric view: a default namespace, an optional opening
// range rung, and 1..4 charts. Under Views the Name field is the merge key;
// under Custom the map key names it (Name is ignored there).
type MetricView struct {
	Name      string        `yaml:"name,omitempty"`      // merge key under views:; ignored under custom:
	Namespace string        `yaml:"namespace,omitempty"` // view-level default namespace
	Range     string        `yaml:"range,omitempty"`     // "1h"|"3h"|"24h"|"7d"; opens at this rung
	Charts    []MetricChart `yaml:"charts"`              // 1..4 entries ([] suppresses under views:)
}

// MetricChart is one chart in a view: a CloudWatch metric with its stat,
// optional per-chart namespace/period overrides, and a dimension map whose
// values are literal-with-{token} templates.
type MetricChart struct {
	Label      string            `yaml:"label,omitempty"`     // defaults to Metric
	Namespace  string            `yaml:"namespace,omitempty"` // overrides the view default
	Metric     string            `yaml:"metric"`              // CloudWatch MetricName
	Stat       string            `yaml:"stat"`                // Average|Sum|...|pNN(.N)|tmNN(.N)
	Period     int32             `yaml:"period,omitempty"`    // seconds; pins the period across ranges
	Dimensions map[string]string `yaml:"dimensions,omitempty"`
}

//go:embed defaults/metrics.yaml
var defaultMetricsYAML []byte

// DefaultMetrics returns the embedded built-in metric catalog parsed into a
// MetricsSettings (every type carrying one view named "default"). It is the
// input to (a) DefaultConfig() seeding and (b) the runtime merge in
// internal/app/metrics. A parse failure is a build defect — the embedded asset
// is committed — so this panics, the same posture as the former init() in
// internal/app/metrics. A unit test pins the embed to parse and resolve
// warning-free.
func DefaultMetrics() MetricsSettings {
	settings, err := ParseMetricsSettings(defaultMetricsYAML)
	if err != nil {
		panic(fmt.Sprintf("config: embedded defaults/metrics.yaml is invalid: %v", err))
	}
	return settings
}

// ParseMetricsSettings decodes a `metrics:` section document (the embedded
// defaults or a slice of a user config). Unknown keys are ignored, so a newer
// asset can only widen, not break, an older binary.
func ParseMetricsSettings(data []byte) (MetricsSettings, error) {
	var doc struct {
		Metrics MetricsSettings `yaml:"metrics"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return MetricsSettings{}, fmt.Errorf("parse metrics settings: %w", err)
	}
	return doc.Metrics, nil
}
