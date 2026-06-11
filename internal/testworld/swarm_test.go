package testworld

// Tests for the swarm feature-vector mode: vector determinism and diversity,
// constraint normalization, and that each feature actually manifests in the
// generated world (pagination chains, transient consumption in the mock,
// permanent errors sparing the active type, the multi-region group).

import (
	"encoding/json"
	"fmt"
	"testing"
)

func swarmWorld(t *testing.T, seed int64, features *SwarmFeatures) World {
	t.Helper()
	world, err := Generate(GenerateOptions{
		Seed:      seed,
		Profile:   ProfileSwarm,
		CorpusDir: writeMiniCorpus(t),
		Features:  features,
	})
	if err != nil {
		t.Fatal(err)
	}
	assertWorldWellFormed(t, world)
	return world
}

func TestSwarmGenerationIsDeterministicPerSeed(t *testing.T) {
	a := swarmWorld(t, 42, nil)
	b := swarmWorld(t, 42, nil)
	aj, _ := json.Marshal(a)
	bj, _ := json.Marshal(b)
	if string(aj) != string(bj) {
		t.Fatal("same seed must generate identical worlds")
	}
	if a.Features == nil {
		t.Fatal("swarm worlds must record their feature vector")
	}

	vectors := map[string]bool{}
	for seed := int64(1); seed <= 16; seed++ {
		w := swarmWorld(t, seed, nil)
		vj, _ := json.Marshal(w.Features)
		vectors[string(vj)] = true
	}
	if len(vectors) < 2 {
		t.Fatalf("16 seeds drew %d distinct feature vectors, want diversity", len(vectors))
	}
}

func TestSwarmFeatureNormalization(t *testing.T) {
	w := swarmWorld(t, 1, &SwarmFeatures{EmptyFinalPage: true})
	if !w.Features.Paginate {
		t.Error("EmptyFinalPage must imply Paginate")
	}

	w = swarmWorld(t, 1, &SwarmFeatures{PermanentError: true})
	if w.Features.PermanentError {
		t.Error("PermanentError without a second surface must be dropped")
	}
	if len(w.Errors) != 0 {
		t.Errorf("normalized-away feature must not emit errors, got %v", w.Errors)
	}
}

func TestSwarmPaginationChainsTokens(t *testing.T) {
	w := swarmWorld(t, 1, &SwarmFeatures{Paginate: true, EmptyFinalPage: true})

	var pages []ListPage
	for _, page := range w.ListResources {
		if page.TypeName == w.Oracle.ActiveType && page.Region == w.Regions[0] {
			pages = append(pages, page)
		}
	}
	if len(pages) != 3 {
		t.Fatalf("3 rows at page size 2 plus an empty final page = 3 pages, got %d", len(pages))
	}
	total := 0
	for i, page := range pages {
		wantToken := ""
		if i > 0 {
			wantToken = fmt.Sprintf("page-%d", i)
		}
		if page.PageToken != wantToken {
			t.Errorf("page %d token = %q, want %q", i, page.PageToken, wantToken)
		}
		if i < len(pages)-1 && page.NextPageToken != fmt.Sprintf("page-%d", i+1) {
			t.Errorf("page %d next = %q, want chain to page-%d", i, page.NextPageToken, i+1)
		}
		total += len(page.Resources)
	}
	last := pages[len(pages)-1]
	if len(last.Resources) != 0 || last.NextPageToken != "" {
		t.Errorf("final page = %+v, want empty terminal page", last)
	}
	if total != len(w.Oracle.IdentifiersByKey[scopeID(w.Regions[0])]) {
		t.Errorf("paged rows = %d, want every oracle identifier exactly once", total)
	}
}

func TestSwarmTransientErrorConsumesOnce(t *testing.T) {
	w := swarmWorld(t, 1, &SwarmFeatures{TransientErrors: true})
	if len(w.Errors) != 2 {
		t.Fatalf("errors = %d, want throttles for ListResources and GetResource", len(w.Errors))
	}
	s := &MockServer{world: w}
	region := w.Regions[0]
	scope := scopeID(region)

	first, ok := s.mockError("cloudcontrol", "ListResources", scope, region, w.Oracle.ActiveType)
	if !ok || first.Code != "ThrottlingException" || first.Times != 1 {
		t.Fatalf("first call = (%+v, %v), want one throttle", first, ok)
	}
	if _, ok := s.mockError("cloudcontrol", "ListResources", scope, region, w.Oracle.ActiveType); ok {
		t.Error("second call must succeed: the transient error is consumed")
	}
	// The GetResource throttle is tracked independently.
	if _, ok := s.mockError("cloudcontrol", "GetResource", scope, region, w.Oracle.ActiveType); !ok {
		t.Error("GetResource throttle should still be armed")
	}
	if _, ok := s.mockError("cloudcontrol", "GetResource", scope, region, w.Oracle.ActiveType); ok {
		t.Error("GetResource throttle must also consume after one hit")
	}
}

func TestSwarmPermanentErrorSparesActiveType(t *testing.T) {
	w := swarmWorld(t, 1, &SwarmFeatures{PermanentError: true, ManyTypes: true})

	if len(w.Errors) != 1 {
		t.Fatalf("errors = %d, want one permanent denial", len(w.Errors))
	}
	victim := w.Errors[0]
	if victim.Code != "AccessDeniedException" || victim.Status != 403 || victim.Times != 0 {
		t.Errorf("denial = %+v, want a permanent 403", victim)
	}
	if victim.TypeName == w.Oracle.ActiveType {
		t.Fatal("the permanent denial must never hit the active type")
	}
	activePages := 0
	for _, page := range w.ListResources {
		if page.TypeName == w.Oracle.ActiveType {
			activePages++
		}
		if page.TypeName == victim.TypeName && page.Region == victim.Region {
			t.Errorf("denied listing must have no pages, got %+v", page)
		}
	}
	if activePages == 0 {
		t.Error("active type must stay listable")
	}
}

func TestSwarmMultiRegionBuildsGroup(t *testing.T) {
	w := swarmWorld(t, 1, &SwarmFeatures{MultiRegion: true})

	if len(w.Regions) != 2 {
		t.Fatalf("regions = %v, want two", w.Regions)
	}
	if w.Oracle.ActiveScopeKind != "group" || w.Oracle.ActiveScope != "mock-group" {
		t.Errorf("oracle scope = %s/%s, want the mock group", w.Oracle.ActiveScopeKind, w.Oracle.ActiveScope)
	}
	for _, region := range w.Regions {
		if len(w.Oracle.IdentifiersByKey[scopeID(region)]) == 0 {
			t.Errorf("region %s should contribute rows", region)
		}
	}
}

func TestSwarmManyTypesAndRows(t *testing.T) {
	w := swarmWorld(t, 1, &SwarmFeatures{ManyTypes: true, ManyRows: true})

	if len(w.ResourceTypes) != 3 {
		t.Errorf("types = %d, want 3", len(w.ResourceTypes))
	}
	if rows := len(w.Oracle.IdentifiersByKey[scopeID(w.Regions[0])]); rows != 12 {
		t.Errorf("active-type rows = %d, want 12", rows)
	}
}
