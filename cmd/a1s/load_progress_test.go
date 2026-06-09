package main

import "testing"

func TestLoadProgressTracksPendingDoneAndSummary(t *testing.T) {
	var p loadProgress

	if p.Active() {
		t.Fatal("zero progress should be inactive")
	}
	if got := p.Summary("regions"); got != "regions: 0 complete, 0 pending" {
		t.Fatalf("zero summary = %q", got)
	}

	p.Begin(2)
	if !p.Active() || p.Done() != 0 || p.Pending() != 2 {
		t.Fatalf("after begin: active=%v done=%d pending=%d", p.Active(), p.Done(), p.Pending())
	}
	if got := p.Summary("regions"); got != "regions: 0 complete, 2 pending" {
		t.Fatalf("initial summary = %q", got)
	}

	p.Finish()
	if !p.Active() || p.Done() != 1 || p.Pending() != 1 {
		t.Fatalf("after first finish: active=%v done=%d pending=%d", p.Active(), p.Done(), p.Pending())
	}

	p.Finish()
	if p.Active() || p.Done() != 2 || p.Pending() != 0 {
		t.Fatalf("after final finish: active=%v done=%d pending=%d", p.Active(), p.Done(), p.Pending())
	}
	if got := p.Summary("regions"); got != "regions: 2 complete, 0 pending" {
		t.Fatalf("done summary = %q", got)
	}
}
