package fetch

// This file owns rate-bucket selection: how a request's RateKey normalizes
// into the token bucket that throttles it.

import (
	"strings"

	"golang.org/x/time/rate"
)

// RateKey selects the proactive token bucket for one detail request. Production
// callers should fill Credential and Region so every resolved credential+region
// pair gets an independent bucket. Scope is a fallback for tests and opaque
// callers that cannot supply both fields.
type RateKey struct {
	Credential string
	Region     string
	Scope      string
}

func (k RateKey) normalized(fallbackScope string) RateKey {
	k.Credential = strings.TrimSpace(k.Credential)
	k.Region = strings.TrimSpace(k.Region)
	k.Scope = strings.TrimSpace(k.Scope)
	if k.Credential != "" && k.Region != "" {
		return RateKey{Credential: k.Credential, Region: k.Region}
	}
	if k.Scope != "" {
		return RateKey{Scope: k.Scope}
	}
	if fallbackScope != "" {
		return RateKey{Scope: fallbackScope}
	}
	return RateKey{Scope: "default"}
}

func (f *Fetcher) limiterForLocked(key RateKey) *rate.Limiter {
	if limiter := f.limiters[key]; limiter != nil {
		return limiter
	}
	limiter := rate.NewLimiter(rate.Limit(f.cfg.RatePerSecond), f.cfg.Burst)
	f.limiters[key] = limiter
	return limiter
}
