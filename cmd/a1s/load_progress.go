package main

import "fmt"

type loadProgress struct {
	pending int
	total   int
	loading bool
}

func (p *loadProgress) Reset() {
	*p = loadProgress{}
}

func (p *loadProgress) Begin(n int) {
	if n <= 0 {
		return
	}
	p.pending += n
	p.total += n
	p.loading = true
}

func (p *loadProgress) Finish() {
	if p.pending > 0 {
		p.pending--
	}
	if p.pending <= 0 {
		p.pending = 0
		p.loading = false
	}
}

func (p loadProgress) Active() bool {
	return p.loading || p.pending > 0
}

func (p loadProgress) Pending() int {
	if p.pending < 0 {
		return 0
	}
	return p.pending
}

func (p loadProgress) Done() int {
	total := p.total
	if total <= 0 {
		total = p.pending
	}
	done := total - p.pending
	if done < 0 {
		return 0
	}
	return done
}

func (p loadProgress) Summary(label string) string {
	return fmt.Sprintf("%s: %d complete, %d pending", label, p.Done(), p.Pending())
}
