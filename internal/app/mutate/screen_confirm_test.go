package mutate

// Package-boundary tests for the shared confirm overlay's rendering: the
// delete single/batch layouts with height clamping, the create summary, the
// update view's immutable warning, diff, and patch blocks, and the per-kind
// help bindings. The screen is display-only, so View(h) needs only the
// fakeHost's session styles. Confirmation *flow* coverage lives in
// delete_batch_test.go and the cmd/a1s workflow tests.

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
)

func confirmTarget(id, ctx, region string) DeleteTarget {
	return DeleteTarget{
		Ref:          browse.Ref{Identifier: id},
		TypeName:     "AWS::S3::Bucket",
		ContextAlias: ctx,
		Region:       region,
	}
}

func TestConfirmViewDeleteSingleTarget(t *testing.T) {
	h := newFakeHost()
	var s ConfirmScreen
	s.OpenDeleteBatch("AWS::S3::Bucket", []DeleteTarget{confirmTarget("my-bucket", "prod", "us-east-1")})

	view := s.View(h)

	for _, want := range []string{
		"⚠ Delete AWS::S3::Bucket",
		"identifier:",
		"my-bucket",
		"scope: prod us-east-1",
		"This permanently deletes the resource and cannot be undone.",
		"y/enter confirm · n/esc cancel",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("delete view missing %q:\n%s", want, view)
		}
	}
	if s.Identifier != "my-bucket" {
		t.Errorf("single-target identifier = %q, want my-bucket", s.Identifier)
	}
}

func TestConfirmViewDeleteBatchClampsTargetsToHeight(t *testing.T) {
	h := newFakeHost()
	targets := make([]DeleteTarget, 10)
	for i := range targets {
		targets[i] = confirmTarget("id-"+string(rune('a'+i)), "prod", "us-east-1")
	}
	var s ConfirmScreen
	s.OpenDeleteBatch("AWS::S3::Bucket", targets)
	s.SetSize(80, 10) // maxTargets = h-6 = 4

	view := s.View(h)

	if !strings.Contains(view, "10 marked resources:") {
		t.Errorf("batch view missing count header:\n%s", view)
	}
	if !strings.Contains(view, "id-d") {
		t.Errorf("batch view should show the 4th target:\n%s", view)
	}
	if strings.Contains(view, "id-e") {
		t.Errorf("batch view should clamp the 5th target:\n%s", view)
	}
	if !strings.Contains(view, "… 6 more target(s)") {
		t.Errorf("batch view missing overflow notice:\n%s", view)
	}
	if s.Identifier != "" {
		t.Errorf("batch identifier = %q, want empty", s.Identifier)
	}
}

func TestConfirmViewCreateSummary(t *testing.T) {
	h := newFakeHost()
	var s ConfirmScreen
	s.OpenCreate("AWS::S3::Bucket", "BucketName: my-bucket\nVersioning: Enabled\n")
	s.SetSize(80, 20)

	view := s.View(h)

	for _, want := range []string{
		"Create AWS::S3::Bucket",
		"BucketName: my-bucket",
		"Versioning: Enabled",
		"Submit this resource for creation?",
		"y/enter submit · e edit again · n/esc cancel",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("create view missing %q:\n%s", want, view)
		}
	}
}

func TestConfirmViewCreateEmptySummary(t *testing.T) {
	h := newFakeHost()
	var s ConfirmScreen
	s.OpenCreate("AWS::S3::Bucket", "  \n")

	if view := s.View(h); !strings.Contains(view, "(no properties set)") {
		t.Errorf("empty create view missing placeholder:\n%s", view)
	}
}

func TestConfirmViewCreateSummaryClampsToHeight(t *testing.T) {
	h := newFakeHost()
	var s ConfirmScreen
	s.OpenCreate("AWS::S3::Bucket", "a: 1\nb: 2\nc: 3\nd: 4\n")
	s.SetSize(80, 8) // maxLines = h-6 = 2

	view := s.View(h)

	if !strings.Contains(view, "b: 2") {
		t.Errorf("clamped summary should keep line 2:\n%s", view)
	}
	if strings.Contains(view, "c: 3") {
		t.Errorf("clamped summary should drop line 3:\n%s", view)
	}
	if !strings.Contains(view, "… 2 more line(s)") {
		t.Errorf("clamped summary missing overflow notice:\n%s", view)
	}
}

func TestConfirmViewUpdateRendersDiffAndPatch(t *testing.T) {
	h := newFakeHost()
	var s ConfirmScreen
	s.OpenUpdate("AWS::S3::Bucket", "my-bucket",
		"Name: alpha\n", "Name: beta\n",
		`[{"op":"replace","path":"/Name","value":"beta"}]`, false)
	s.SetSize(100, 40)

	view := s.View(h)

	for _, want := range []string{
		"Update AWS::S3::Bucket",
		"identifier: my-bucket",
		"changes (- current, + desired):",
		"- Name: alpha",
		"+ Name: beta",
		"JSON Patch:",
		`"op": "replace"`,
		"y/enter submit · e edit again · n/esc cancel",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("update view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "IMMUTABLE") {
		t.Errorf("mutable update must not warn:\n%s", view)
	}
}

func TestConfirmViewUpdateImmutableWarns(t *testing.T) {
	h := newFakeHost()
	var s ConfirmScreen
	s.OpenUpdate("AWS::S3::Bucket", "my-bucket", "a\n", "b\n", "[]", true)
	s.SetSize(100, 40)

	if view := s.View(h); !strings.Contains(view, "⚠ IMMUTABLE type: applying changes DELETES and RECREATES the resource.") {
		t.Errorf("immutable update missing warning:\n%s", view)
	}
}

func TestConfirmViewUpdateIdenticalStatesShowContextOnly(t *testing.T) {
	h := newFakeHost()
	var s ConfirmScreen
	s.OpenUpdate("AWS::S3::Bucket", "my-bucket", "same\n", "same\n", "[]", false)
	s.SetSize(100, 40)

	view := s.View(h)
	if !strings.Contains(view, "same") {
		t.Errorf("identical states should render as context:\n%s", view)
	}
	if strings.Contains(view, "- same") || strings.Contains(view, "+ same") {
		t.Errorf("identical states must not render diff markers:\n%s", view)
	}
}

func TestConfirmViewUpdateEmptyStatesShowPlaceholder(t *testing.T) {
	h := newFakeHost()
	var s ConfirmScreen
	s.OpenUpdate("AWS::S3::Bucket", "my-bucket", "", "", "[]", false)
	s.SetSize(100, 40)

	if view := s.View(h); !strings.Contains(view, "(no textual difference)") {
		t.Errorf("empty diff missing placeholder:\n%s", view)
	}
}

func TestConfirmHelpBindingsByKind(t *testing.T) {
	h := newFakeHost()
	var s ConfirmScreen

	s.OpenDeleteBatch("AWS::S3::Bucket", []DeleteTarget{confirmTarget("id", "", "")})
	descs := bindingDescs(s.HelpBindings(h))
	if len(descs) != 2 || descs[0] != "confirm" || descs[1] != "cancel" {
		t.Errorf("delete help = %v, want [confirm cancel]", descs)
	}

	s.OpenCreate("AWS::S3::Bucket", "")
	descs = bindingDescs(s.HelpBindings(h))
	if len(descs) != 3 || descs[0] != "submit" || descs[1] != "edit again" {
		t.Errorf("create help = %v, want [submit, edit again, cancel]", descs)
	}
}

func bindingDescs(bindings []key.Binding) []string {
	out := make([]string, 0, len(bindings))
	for _, b := range bindings {
		out = append(out, b.Help().Desc)
	}
	return out
}
