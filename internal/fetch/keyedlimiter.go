package fetch

// KeyedLimiter is the exported sibling of the worker pool's private limiter
// map: one token bucket per normalized RateKey, for callers that pace AWS
// calls outside the detail pool (the CloudTrail LookupEvents 2 TPS hard cap
// used by the event-stream sources and the scope change watch). It reuses
// the pool's RateKey normalization so production buckets are keyed per
// resolved credential+region exactly like detail-fetch buckets.

import (
	"context"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

type KeyedLimiter struct {
	mu       sync.Mutex
	rate     float64
	burst    int
	limiters map[RateKey]*rate.Limiter
}

// NewKeyedLimiter builds a registry whose buckets admit perSecond requests
// with the given burst.
func NewKeyedLimiter(perSecond float64, burst int) *KeyedLimiter {
	if burst < 1 {
		burst = 1
	}
	return &KeyedLimiter{
		rate:     perSecond,
		burst:    burst,
		limiters: make(map[RateKey]*rate.Limiter),
	}
}

// Wait blocks until key's bucket admits one request or ctx is done.
func (l *KeyedLimiter) Wait(ctx context.Context, key RateKey) error {
	return l.limiterFor(key).Wait(ctx)
}

func (l *KeyedLimiter) limiterFor(key RateKey) *rate.Limiter {
	l.mu.Lock()
	defer l.mu.Unlock()
	normalized := key.normalized("")
	if limiter := l.limiters[normalized]; limiter != nil {
		return limiter
	}
	limiter := rate.NewLimiter(rate.Limit(l.rate), l.burst)
	l.limiters[normalized] = limiter
	return limiter
}

// reserveDelay reports how long the next request on key's bucket would wait,
// consuming one token (test introspection without wall-clock sleeps).
func (l *KeyedLimiter) reserveDelay(key RateKey) time.Duration {
	return l.limiterFor(key).Reserve().Delay()
}
