package config

import (
	"math"
	"testing"
	"time"

	"hegel.dev/go/hegel"
)

// drawFetchSettings draws an arbitrary FetchSettings. Integer fields span both
// the "unset/invalid" (<=0) and valid ranges so the defaulting logic is exercised
// on both sides; RatePerSecond is drawn finite (the NaN/Inf case is covered
// separately by TestFetchConfig_NoNaNOrInfLeak).
func drawFetchSettings(ht *hegel.T) FetchSettings {
	return FetchSettings{
		PageSize:       hegel.Draw(ht, hegel.Integers(-1000, 1000)),
		PrefetchPages:  hegel.Draw(ht, hegel.Integers(-1000, 1000)),
		DetailFetchers: hegel.Draw(ht, hegel.Integers(-1000, 1000)),
		Burst:          hegel.Draw(ht, hegel.Integers(-1000, 1000)),
		RatePerSecond:  hegel.Draw(ht, hegel.Floats[float64]().Min(-100).Max(1000)),
		PrefetchAhead:  hegel.Draw(ht, hegel.Integers(-1000, 1000)),
	}
}

// TestFetchConfig_Idempotent: resolving the defaults is a fixed point — feeding a
// resolved FetchConfig back in as settings resolves to the identical config.
func TestFetchConfig_Idempotent(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		cfg := Config{Fetch: drawFetchSettings(ht)}
		first := cfg.FetchConfig()

		// Round-trip the resolved config back through the persisted form.
		again := Config{Fetch: FetchSettings{
			PageSize:       first.PageSize,
			PrefetchPages:  first.PrefetchPages,
			DetailFetchers: first.DetailFetchers,
			Burst:          first.Burst,
			RatePerSecond:  first.RatePerSecond,
			PrefetchAhead:  first.PrefetchAhead,
		}}.FetchConfig()

		if again != first {
			ht.Fatalf("FetchConfig not idempotent: first=%#v again=%#v", first, again)
		}
	})
}

// TestFetchConfig_ResolvedFieldsValid: whatever the (finite) input, every resolved
// field lands in its usable range — positive rates/counts, non-negative prefetch.
func TestFetchConfig_ResolvedFieldsValid(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		got := Config{Fetch: drawFetchSettings(ht)}.FetchConfig()
		if got.PageSize <= 0 {
			ht.Fatalf("PageSize = %d, want > 0 (input %#v)", got.PageSize, got)
		}
		if got.DetailFetchers <= 0 {
			ht.Fatalf("DetailFetchers = %d, want > 0", got.DetailFetchers)
		}
		if got.Burst <= 0 {
			ht.Fatalf("Burst = %d, want > 0", got.Burst)
		}
		if got.RatePerSecond <= 0 {
			ht.Fatalf("RatePerSecond = %v, want > 0", got.RatePerSecond)
		}
		if got.PrefetchPages < 0 {
			ht.Fatalf("PrefetchPages = %d, want >= 0", got.PrefetchPages)
		}
		if got.PrefetchAhead <= 0 {
			ht.Fatalf("PrefetchAhead = %d, want > 0", got.PrefetchAhead)
		}
	})
}

// TestFetchConfig_NoNaNOrInfLeak documents the intended invariant that a resolved
// RatePerSecond is always a finite positive number, even when the persisted value
// is NaN or ±Inf. This is the adversarial case: the guard in FetchConfig() is
// `if cfg.RatePerSecond <= 0`, and `NaN <= 0` is false, so a NaN would slip
// through unreplaced. If this fails, it is a latent production bug (see report).
func TestFetchConfig_NoNaNOrInfLeak(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		rate := hegel.Draw(ht, hegel.Floats[float64]().AllowNaN(true).AllowInfinity(true))
		got := Config{Fetch: FetchSettings{RatePerSecond: rate}}.FetchConfig()
		if math.IsNaN(got.RatePerSecond) || math.IsInf(got.RatePerSecond, 0) {
			ht.Fatalf("resolved RatePerSecond is non-finite (%v) for input %v", got.RatePerSecond, rate)
		}
		if got.RatePerSecond <= 0 {
			ht.Fatalf("resolved RatePerSecond = %v, want > 0 (input %v)", got.RatePerSecond, rate)
		}
	})
}

// TestActiveScopeComplete_AllOrNothing: ActiveScopeComplete is true exactly
// when kind, ID, and resourceType are non-empty.
func TestActiveScopeComplete_AllOrNothing(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		mask := hegel.Draw(ht, hegel.Integers(0, 7))
		var cfg Config
		if mask&1 != 0 {
			cfg.ActiveScope.Kind = ScopeKindRegion
		}
		if mask&2 != 0 {
			cfg.ActiveScope.ID = "prod"
		}
		if mask&4 != 0 {
			cfg.ActiveScope.ResourceType = "type"
		}
		if got, want := cfg.ActiveScopeComplete(), mask == 7; got != want {
			ht.Fatalf("ActiveScopeComplete() = %v, want %v (mask=%03b)", got, want, mask)
		}
	})
}

// drawTokenCreds builds Creds with the non-time preconditions of a valid token
// satisfied (both tokens present), leaving expiry to the caller, so the time
// properties isolate the skew/clock logic.
func drawTokenCreds(expires time.Time) SSOCreds {
	return SSOCreds{
		AccessToken:  "a",
		RefreshToken: "r",
		TokenExpires: expires,
	}
}

// TestTokenValidAt_Monotonic: validity is monotonic in expiry. For a fixed clock,
// pushing the expiry later can never turn a valid token invalid.
func TestTokenValidAt_Monotonic(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		now := hegel.Draw(ht, hegel.Datetimes())
		secsA := hegel.Draw(ht, hegel.Integers[int64](-300, 300))
		secsB := hegel.Draw(ht, hegel.Integers[int64](-300, 300))
		eA := now.Add(time.Duration(secsA) * time.Second)
		eB := now.Add(time.Duration(secsB) * time.Second)
		if eA.After(eB) {
			eA, eB = eB, eA // ensure eA <= eB
		}
		if drawTokenCreds(eA).tokenValidAt(now) && !drawTokenCreds(eB).tokenValidAt(now) {
			ht.Fatalf("monotonicity broken: valid at expiry %v but invalid at later expiry %v (now=%v)", eA, eB, now)
		}
	})
}

// TestTokenValidAt_SkewBoundary: the skew cutoff is strict. A token expiring
// exactly at now+TokenSkew is invalid; one expiring a nanosecond later is valid.
func TestTokenValidAt_SkewBoundary(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		now := hegel.Draw(ht, hegel.Datetimes())
		if drawTokenCreds(now.Add(TokenSkew)).tokenValidAt(now) {
			ht.Fatalf("token expiring exactly at now+TokenSkew should be invalid (now=%v)", now)
		}
		if !drawTokenCreds(now.Add(TokenSkew + time.Nanosecond)).tokenValidAt(now) {
			ht.Fatalf("token expiring at now+TokenSkew+1ns should be valid (now=%v)", now)
		}
	})
}
