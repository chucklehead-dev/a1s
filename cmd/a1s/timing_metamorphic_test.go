package main

// Metamorphic fetch-timing property: the architecture's central claim is
// that async results can land in ANY order and the view converges — stale
// guards, the fetch cache, and row patching make rendering a pure function
// of the result SET, not the delivery SCHEDULE. This makes that claim
// falsifiable: a fixed set of page and detail messages is delivered in many
// valid interleavings (pages keep their relative order, as pagination
// chains tokens; details land anywhere — even before their row's page,
// which must converge through the fetch cache when the row appears), and
// the final frame and identifier order must be byte-identical to the
// canonical pages-then-details ordering.

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"hegel.dev/go/hegel"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

const timingRows = 6

// newTimingModel builds a browsing model the same way the resource-list
// property machine does, plus the fixed message set under test.
func newTimingModel(t *testing.T) (model, []browse.PageMsg, []browse.DetailReadyMsg) {
	t.Helper()
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fg := newFakeGetter()
	// Never closed: background prefetches block instead of completing with
	// empty JSON on their own goroutines. Without this, a prefetch's Store
	// races the test's scheduled DetailReadyMsg for the same cache key, and
	// the frame stops being a pure function of the delivered messages — the
	// property then fails or passes by goroutine timing, which hegel's
	// nondeterminism health check rightly rejects.
	fg.release = make(chan struct{})
	p := providers{
		types:     func(*awsSession) typeLister { return &fakeTypeLister{} },
		resources: func(*awsSession) resourceLister { return &fakeResourceLister{} },
		schema:    func(*awsSession) schemaDescriber { return &fakeSchemaDescriber{} },
		detail:    func(*awsSession) fetch.DetailGetter { return fg },
	}
	m := withSession(newModelWithProviders(st, config.Config{}, config.Creds{}, p))
	m = step(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	mm := &m
	mm.aws.roleName = "ReadOnly"
	mm.aws.typeName = "AWS::IAM::ManagedPolicy"
	mm.gen = 1
	mm.fetch.Reset(mm.gen, fg, mm.browseScopeKey(), mm.aws.typeName)
	mm.state = screenResourceList
	mm.overlay = overlayNone
	mm.browse.List.Cols = slices.Clone(resourceListColumns[:2])
	mm.browse.List.Reset()
	mm.browse.List.Loading = false
	mm.browse.Session.SchemaCols[mm.schemaKey(mm.aws.typeName)] = slices.Clone(resourceListColumns)
	mm.propagateSize()

	var pages []browse.PageMsg
	var details []browse.DetailReadyMsg
	for page := 0; page < timingRows/2; page++ {
		ids := make([]string, 0, 2)
		raw := make([]string, 0, 2)
		for j := 0; j < 2; j++ {
			n := page*2 + j + 1
			id := "policy-" + strconv.Itoa(n)
			ids = append(ids, id)
			raw = append(raw, resourceListRaw(id, n))
			// The detail changes a rendered cell so converging on detail
			// data (not just list props) is observable in the frame.
			details = append(details, browse.DetailReadyMsg{
				Stamp:      browseStamp{Gen: mm.gen},
				Identifier: id,
				JSON:       resourceListRaw(id, n+1),
			})
		}
		pages = append(pages, browse.PageMsg{
			Stamp:    mm.currentStamp(),
			RowScope: mm.browseScope(),
			IDs:      ids,
			Props:    raw,
		})
	}
	return m, pages, details
}

func deliverAll(m model, msgs []tea.Msg) model {
	for _, msg := range msgs {
		m = step(m, msg)
	}
	return m
}

// timingActivityRE matches the footer activity gauge — optional spinner
// glyph (braille block; absent before the first tick) plus the in-flight
// counter text. The gauge counts background prefetches in flight — a
// transient, schedule-dependent quantity by definition — so the convergence
// property compares frames with it scrubbed.
var timingActivityRE = regexp.MustCompile(`[\x{2800}-\x{28FF}]?\s*fetching details:.*`)

func stableFrame(m model) string {
	scrubbed := timingActivityRE.ReplaceAllString(frame(m), "")
	// The gauge is right-aligned, so scrubbing it leaves order-dependent
	// padding; trailing whitespace is not content.
	lines := strings.Split(scrubbed, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n")
}

func TestResourceListConvergesRegardlessOfFetchOrder(t *testing.T) {
	// Canonical schedule: every page in order, then every detail in order.
	base, pages, details := newTimingModel(t)
	canonical := make([]tea.Msg, 0, len(pages)+len(details))
	for _, p := range pages {
		canonical = append(canonical, p)
	}
	for _, d := range details {
		canonical = append(canonical, d)
	}
	base = deliverAll(base, canonical)
	wantFrame := stableFrame(base)
	wantIDs := slices.Clone(base.browse.List.IDs)
	if len(wantIDs) != timingRows {
		t.Fatalf("canonical run loaded %d rows, want %d", len(wantIDs), timingRows)
	}

	hegel.Test(t, func(ht *hegel.T) {
		m, pages, details := newTimingModel(t)
		remainingDetails := slices.Clone(details)
		nextPage := 0
		// Draw one valid interleaving: pages keep relative order, details
		// go anywhere — including ahead of their row's page.
		for nextPage < len(pages) || len(remainingDetails) > 0 {
			pickDetail := len(remainingDetails) > 0 &&
				(nextPage >= len(pages) || hegel.Draw(ht, hegel.Booleans()))
			if pickDetail {
				idx := hegel.Draw(ht, hegel.Integers(0, len(remainingDetails)-1))
				m = step(m, remainingDetails[idx])
				remainingDetails = slices.Delete(remainingDetails, idx, idx+1)
				continue
			}
			m = step(m, pages[nextPage])
			nextPage++
		}
		if got := stableFrame(m); got != wantFrame {
			ht.Errorf("frame depends on delivery order:\n--- canonical ---\n%s\n--- permuted ---\n%s", wantFrame, got)
		}
		if !slices.Equal(m.browse.List.IDs, wantIDs) {
			ht.Errorf("identifier order depends on delivery order: %v != %v", m.browse.List.IDs, wantIDs)
		}
	}, hegel.WithTestCases(60))
}
