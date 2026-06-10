package browse

import (
	"testing"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func TestScopeCacheKeyIsIsolated(t *testing.T) {
	opaque := OpaqueScope("east")
	east := RegionScope(config.RegionScopeID("east"))
	west := RegionScope(config.RegionScopeID("west"))
	group := GroupScope(config.GroupScopeID("east"))

	if opaque.CacheKey() == east.CacheKey() {
		t.Fatalf("opaque scope and RegionScopeID scope collided at %q", opaque.CacheKey())
	}
	if east.CacheKey() == west.CacheKey() {
		t.Fatalf("distinct RegionScopeIDs collided at %q", east.CacheKey())
	}
	if east.CacheKey() == group.CacheKey() {
		t.Fatalf("RegionScopeID and GroupScopeID scopes collided at %q", east.CacheKey())
	}

	roundTrip := ScopeFromCacheKey(east.CacheKey())
	if roundTrip.RegionID != "east" {
		t.Fatalf("round-trip RegionID = %q, want east", roundTrip.RegionID)
	}
	groupRoundTrip := ScopeFromCacheKey(group.CacheKey())
	if groupRoundTrip.GroupID != "east" {
		t.Fatalf("round-trip GroupID = %q, want east", groupRoundTrip.GroupID)
	}
}

func TestScopeFallbackAndMatches(t *testing.T) {
	east := RegionScope("east")
	if got := (Scope{}).WithFallback(east); !got.Matches(east) {
		t.Fatalf("empty scope did not fall back: %+v", got)
	}
	if got := RegionScope("west").WithFallback(east); !got.Matches(RegionScope("west")) {
		t.Fatalf("non-empty scope was replaced by fallback: %+v", got)
	}
	ref := Ref{Identifier: "id-1"}.WithScopeFallback(east)
	if !ref.Scope.Matches(east) || ref.Identifier != "id-1" {
		t.Fatalf("ref fallback wrong: %+v", ref)
	}
}

// TestStampStaleFor pins the three-clause guard: gen always checked; TypeName
// checked only when stamped (and a typed stamp with no live session is stale);
// Scope checked only when stamped.
func TestStampStaleFor(t *testing.T) {
	east, west := RegionScope("east"), RegionScope("west")
	live := Snapshot{Gen: 2, HasSession: true, TypeName: "AWS::S3::Bucket", Scope: east}

	cases := []struct {
		name  string
		stamp Stamp
		snap  Snapshot
		want  bool
	}{
		{"matching full stamp", Stamp{Gen: 2, TypeName: "AWS::S3::Bucket", Scope: east}, live, false},
		{"gen mismatch", Stamp{Gen: 1, TypeName: "AWS::S3::Bucket", Scope: east}, live, true},
		{"type mismatch", Stamp{Gen: 2, TypeName: "AWS::EC2::Instance", Scope: east}, live, true},
		{"scope mismatch", Stamp{Gen: 2, TypeName: "AWS::S3::Bucket", Scope: west}, live, true},
		{"empty type skips type check", Stamp{Gen: 2, Scope: east}, live, false},
		{"empty scope skips scope check", Stamp{Gen: 2, TypeName: "AWS::S3::Bucket"}, live, false},
		{"typed stamp with no session is stale", Stamp{Gen: 2, TypeName: "AWS::S3::Bucket"}, Snapshot{Gen: 2}, true},
		{"untyped unscoped stamp checks gen only", Stamp{Gen: 2}, Snapshot{Gen: 2}, false},
	}
	for _, tc := range cases {
		if got := tc.stamp.StaleFor(tc.snap); got != tc.want {
			t.Errorf("%s: StaleFor = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestStampTargetScopeFallsBack(t *testing.T) {
	east, west := RegionScope("east"), RegionScope("west")
	snap := Snapshot{Scope: east}
	if got := (Stamp{Scope: west}).TargetScope(snap); !got.Matches(west) {
		t.Fatalf("stamped scope ignored: %+v", got)
	}
	if got := (Stamp{}).TargetScope(snap); !got.Matches(east) {
		t.Fatalf("empty stamp did not fall back to snapshot scope: %+v", got)
	}
}
