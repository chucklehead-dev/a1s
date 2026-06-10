package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"testing"

	"github.com/chucklehead-dev/a1s/internal/prefetchstate"
)

func TestPrefetchNeeded(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		cols []string
		want bool
	}{
		{"sparse id-only needs prefetch", `{"InstanceId":"i-1"}`, []string{"Arn"}, true},
		{"sparse id-only even with no columns", `{"InstanceId":"i-1"}`, nil, true},
		{"rich, all columns present", `{"Arn":"a","State":"running"}`, []string{"Arn", "State"}, false},
		{"rich, a column missing from ListResources", `{"Arn":"a","State":"running"}`, []string{"Arn", "VpcId"}, true},
		{"rich, no columns selected", `{"Arn":"a","State":"running"}`, nil, false},
		{"rich, metadata columns do not need detail", `{"Arn":"a","State":"running"}`, []string{browse.ColumnAccountID, browse.ColumnRegion}, false},
		{"sparse, metadata columns do not need detail", `{"InstanceId":"i-1"}`, []string{browse.ColumnAccountID, browse.ColumnRegion}, false},
		{"metadata ignored when property column is present", `{"Arn":"a","State":"running"}`, []string{browse.ColumnAccountID, browse.ColumnRegion, "Arn"}, false},
		{"column found case-insensitively / nested", `{"Detail":{"Arn":"a"},"State":"x"}`, []string{"Arn"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := browse.PrefetchNeeded(tc.raw, tc.cols); got != tc.want {
				t.Errorf("browse.PrefetchNeeded(%q, %v) = %v, want %v", tc.raw, tc.cols, got, tc.want)
			}
		})
	}
}

func TestShouldPrefetchDefaultsToAllWithoutStore(t *testing.T) {
	m := newTestModel(t)
	if !m.shouldPrefetchDetails("AWS::S3::Bucket") {
		t.Error("with no prefetch-state store, every type should prefetch (original behaviour)")
	}
}

// classifyPrefetch records the right eligibility from the sampled row + columns,
// and re-classification (the custom-column case) flips it — exactly the two
// triggers: ListResources sparseness and a column ListResources doesn't return.
func TestClassifyPrefetchRecordsAndReclassifies(t *testing.T) {
	m := browsingWithRows(t)
	dir := t.TempDir()
	ps, err := prefetchstate.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.browse.Session.Prefetch = ps
	typ := m.aws.typeName

	// Sparse row → needs prefetch.
	m.resourceList.listProps = []string{`{"InstanceId":"i-1"}`}
	m.resourceList.cols = []string{"Arn"}
	m.classifyPrefetch()
	if !m.shouldPrefetchDetails(typ) {
		t.Error("sparse type should be recorded as needing prefetch")
	}

	// Rich row whose columns are all in the page → reclassified to NOT needed.
	m.resourceList.listProps = []string{`{"Arn":"a","State":"running"}`}
	m.resourceList.cols = []string{"Arn", "State"}
	m.classifyPrefetch()
	if m.shouldPrefetchDetails(typ) {
		t.Error("rich type with satisfiable columns should be reclassified to not-needed")
	}

	// User selects a column ListResources doesn't return → re-added to prefetch.
	m.resourceList.cols = []string{"Arn", "VpcId"}
	m.classifyPrefetch()
	if !m.shouldPrefetchDetails(typ) {
		t.Error("a custom column absent from ListResources should re-add the type to the prefetch set")
	}

	// The change persisted to disk.
	if reloaded, _ := prefetchstate.Open(dir); !reloaded.Needs(typ) {
		t.Error("classification should persist to the YAML state file")
	}
}

func TestShouldPrefetchDetailsAppliesToGroupedBrowsing(t *testing.T) {
	m := browsingWithRows(t)
	dir := t.TempDir()
	ps, err := prefetchstate.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.browse.Session.Prefetch = ps
	m.activeGroupScopeID = "group"
	typ := m.aws.typeName

	m.resourceList.listProps = []string{`{"Arn":"a","State":"running"}`}
	m.resourceList.cols = browse.WithMetadataColumns([]string{"Arn", "State"})
	m.classifyPrefetch()
	if m.shouldPrefetchDetails(typ) {
		t.Fatal("grouped rich rows with selected columns present should not need detail prefetch")
	}

	m.resourceList.listProps = []string{`{"Arn":"a","State":"running"}`}
	m.resourceList.cols = browse.WithMetadataColumns([]string{"Arn", "VpcId"})
	m.classifyPrefetch()
	if !m.shouldPrefetchDetails(typ) {
		t.Fatal("grouped rows should need detail prefetch when a selected property column is missing")
	}
}
