package main

import (
	"reflect"
	"testing"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// TestColumnsForType_Default verifies that a type with no saved selection gets
// defaultColumns (a fresh copy, mutable by the caller), and that a saved
// selection takes precedence. This lives in cmd/a1s (not internal/config)
// because columnsForType/defaultColumns are model/screen-layer concerns.
func TestColumnsForType_Default(t *testing.T) {
	m := newTestModel(t)

	got := m.columnsForType("AWS::EC2::Instance")
	if !reflect.DeepEqual(got, defaultColumns) {
		t.Errorf("default columns = %v, want %v", got, defaultColumns)
	}
	// Returned slice must be a copy — mutating it must not corrupt the package
	// default that every other unconfigured type shares.
	got[0] = "MUTATED"
	if defaultColumns[0] == "MUTATED" {
		t.Error("columnsForType returned a slice aliasing defaultColumns")
	}

	m.cfg.Views = map[string]config.View{"AWS::S3::Bucket": {Columns: []string{"Arn", "DomainName"}}}
	if saved := m.columnsForType("AWS::S3::Bucket"); !reflect.DeepEqual(saved, []string{"Arn", "DomainName"}) {
		t.Errorf("saved columns = %v, want [Arn DomainName]", saved)
	}
}

func TestColumnsForActiveScope_GroupDefaultsToOriginMetadata(t *testing.T) {
	m := newTestModel(t)
	m.activeGroupScopeID = "both"

	got := m.columnsForActiveScope("AWS::EC2::Instance")
	want := []string{browse.ColumnAccountID, browse.ColumnRegion, "Tags"}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("group columns = %v, want %v", got, want)
	}
}

func TestColumnsForActiveScope_GroupUsesSavedColumnsExactly(t *testing.T) {
	m := newTestModel(t)
	m.activeGroupScopeID = "both"
	m.cfg.Views = map[string]config.View{
		"AWS::EC2::Instance": {
			Columns: []string{browse.ColumnRegion, "Arn", browse.ColumnAccountID},
		},
	}

	got := m.columnsForActiveScope("AWS::EC2::Instance")
	want := []string{browse.ColumnRegion, "Arn", browse.ColumnAccountID}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("group saved columns = %v, want %v", got, want)
	}
}
