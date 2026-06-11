package fetch

import "testing"

// Same normalized key shares one bucket: with burst 1 at 2/s, the second
// reservation must wait ~half a second. Asserted via reservation delays, not
// wall-clock sleeps.
func TestKeyedLimiterSharesBucketPerKey(t *testing.T) {
	l := NewKeyedLimiter(2, 1)
	key := RateKey{Credential: "sdk", Region: "us-east-1"}
	if d := l.reserveDelay(key); d != 0 {
		t.Fatalf("first reservation delayed %v, want immediate", d)
	}
	if d := l.reserveDelay(key); d <= 0 {
		t.Fatalf("second same-key reservation delayed %v, want > 0 (2 TPS cap)", d)
	}
}

func TestKeyedLimiterIndependentBucketsPerCredentialRegion(t *testing.T) {
	l := NewKeyedLimiter(2, 1)
	east := RateKey{Credential: "sdk", Region: "us-east-1"}
	west := RateKey{Credential: "sdk", Region: "us-west-2"}
	if d := l.reserveDelay(east); d != 0 {
		t.Fatalf("east first reservation delayed %v", d)
	}
	if d := l.reserveDelay(west); d != 0 {
		t.Fatalf("west bucket throttled by east's spend: delayed %v, want independent buckets", d)
	}
}

// Keys normalize exactly like the worker pool's: credential+region wins and
// drops Scope, so a caller passing the scope key too cannot split one
// credential+region pair into two buckets.
func TestKeyedLimiterNormalizesKeys(t *testing.T) {
	l := NewKeyedLimiter(2, 1)
	withScope := RateKey{Credential: "sdk", Region: "us-east-1", Scope: "resourceContext:east"}
	bare := RateKey{Credential: "sdk", Region: "us-east-1"}
	if d := l.reserveDelay(withScope); d != 0 {
		t.Fatalf("first reservation delayed %v", d)
	}
	if d := l.reserveDelay(bare); d <= 0 {
		t.Fatal("scope-bearing and bare keys for the same credential+region landed in different buckets")
	}
	// An empty key falls back to the shared default bucket rather than panicking.
	if d := l.reserveDelay(RateKey{}); d < 0 {
		t.Fatalf("default-bucket reservation delayed %v", d)
	}
}

func TestKeyedLimiterBurstFloor(t *testing.T) {
	l := NewKeyedLimiter(2, 0)
	if d := l.reserveDelay(RateKey{Scope: "s"}); d != 0 {
		t.Fatalf("burst floor of 1 not applied: first reservation delayed %v", d)
	}
}
