// Package progress tracks a multi-item async load for status display.
package progress

import "fmt"

type Tracker struct {
	pending int
	total   int
	loading bool
}

func (p *Tracker) Reset() {
	*p = Tracker{}
}

func (p *Tracker) Begin(n int) {
	if n <= 0 {
		return
	}
	p.pending += n
	p.total += n
	p.loading = true
}

func (p *Tracker) Finish() {
	if p.pending > 0 {
		p.pending--
	}
	if p.pending <= 0 {
		p.pending = 0
		p.loading = false
	}
}

func (p Tracker) Active() bool {
	return p.loading || p.pending > 0
}

func (p Tracker) Pending() int {
	if p.pending < 0 {
		return 0
	}
	return p.pending
}

func (p Tracker) Done() int {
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

func (p Tracker) Summary(label string) string {
	return fmt.Sprintf("%s: %d complete, %d pending", label, p.Done(), p.Pending())
}
