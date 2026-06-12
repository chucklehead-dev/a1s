package main

// Anti-drift guard for the single-sourced in-surface help rows (R5).
//
// The invariant: every key advertised by inSurfaceHelpRows for a given
// section is sourced from the same binding the component's dispatch actually
// matches — never a hand-written literal that can fall out of sync.
//
// These tests verify the mechanism: inSurfaceHelpRows delegates to the
// svc package's SurfaceHelpRows (for Kinesis/DynamoDB/SQS) or a local
// helper (S3, Step Functions), and the returned rows carry the live binding
// values (so a config rebind of e.g. "produce" is reflected correctly).

import (
	"testing"

	"charm.land/bubbles/v2/key"

	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	svcdynamo "github.com/chucklehead-dev/a1s/internal/app/svc/dynamodb"
	svckinesis "github.com/chucklehead-dev/a1s/internal/app/svc/kinesis"
	svcsqs "github.com/chucklehead-dev/a1s/internal/app/svc/sqs"
)

// TestInSurfaceHelpRowsDelegateToExports verifies that inSurfaceHelpRows for
// each section returns exactly the rows produced by the svc package's
// SurfaceHelpRows (or local helper). This is the anti-drift proof: if a
// component adds or renames a key, SurfaceHelpRows changes, and this test
// (plus the screen's consume path) immediately reflects the new key — no
// second copy to update.
func TestInSurfaceHelpRowsDelegateToExports(t *testing.T) {
	km := appkeys.Default()

	t.Run("Kinesis", func(t *testing.T) {
		want := svckinesis.SurfaceHelpRows(km)
		got := inSurfaceHelpRows("Kinesis", km)
		assertHelpRowsMatch(t, "Kinesis", want, got)
	})

	t.Run("DynamoDB", func(t *testing.T) {
		want := svcdynamo.SurfaceHelpRows(km)
		got := inSurfaceHelpRows("DynamoDB", km)
		assertHelpRowsMatch(t, "DynamoDB", want, got)
	})

	t.Run("SQS", func(t *testing.T) {
		want := svcsqs.SurfaceHelpRows(km)
		got := inSurfaceHelpRows("SQS", km)
		assertHelpRowsMatch(t, "SQS", want, got)
	})

	t.Run("S3", func(t *testing.T) {
		got := inSurfaceHelpRows("S3", km)
		if len(got) == 0 {
			t.Fatal("S3 inSurfaceHelpRows returned empty; expected rows")
		}
	})

	t.Run("StepFunctions", func(t *testing.T) {
		got := inSurfaceHelpRows("Step Functions", km)
		if len(got) == 0 {
			t.Fatal("Step Functions inSurfaceHelpRows returned empty; expected rows")
		}
	})
}

// TestInSurfaceHelpRowsProduceRebindFlowsThrough verifies that a config rebind
// of the "produce" action is reflected in all service in-surface rows that
// document the produce key — the core anti-drift guarantee for the unified
// produce verb.
func TestInSurfaceHelpRowsProduceRebindFlowsThrough(t *testing.T) {
	km := appkeys.Default()
	km.Produce = key.NewBinding(key.WithKeys("ctrl+p"), key.WithHelp("ctrl+p", "produce"))

	for _, section := range []string{"Kinesis", "DynamoDB", "SQS", "S3", "Step Functions"} {
		rows := inSurfaceHelpRows(section, km)
		var foundProduce bool
		for _, r := range rows {
			if r.key == "ctrl+p" {
				foundProduce = true
				break
			}
		}
		if !foundProduce {
			t.Errorf("section %q: produce key not found after rebind to ctrl+p; rows: %v", section, rows)
		}
	}
}

// assertHelpRowsMatch checks that the []helpRow returned by inSurfaceHelpRows
// matches the []keys.HelpRow from the svc package's SurfaceHelpRows.
func assertHelpRowsMatch(t *testing.T, section string, want []appkeys.HelpRow, got []helpRow) {
	t.Helper()
	if len(want) != len(got) {
		t.Fatalf("%s: row count want %d, got %d\nwant: %v\ngot:  %v", section, len(want), len(got), want, got)
	}
	for i := range want {
		if want[i].Key != got[i].key || want[i].Desc != got[i].desc || want[i].Note != got[i].note {
			t.Errorf("%s row[%d]: want {%q %q %q}, got {%q %q %q}",
				section, i, want[i].Key, want[i].Desc, want[i].Note,
				got[i].key, got[i].desc, got[i].note)
		}
	}
}
