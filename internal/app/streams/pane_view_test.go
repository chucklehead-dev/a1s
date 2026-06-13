package streams

import (
	"testing"
	"time"
)

func TestPaneRebuildRowsClearsStaleRowsBeforeColumnCountChange(t *testing.T) {
	t0 := time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)
	p := NewPaneScreen()
	p.SetSize(100, 20)

	p.Kind = KindAlarms
	p.Events = []StreamEvent{{
		ID:        "alarm",
		Timestamp: t0,
		Actor:     "lambda-s3-processor-errors",
		Summary:   "Alarm updated from OK to ALARM",
	}}
	p.rebuildRows()

	p.Kind = KindLogs
	p.Events = []StreamEvent{{
		ID:        "log",
		Timestamp: t0,
		Summary:   "AccessDenied: s3:PutObject",
		Detail:    "AccessDenied: s3:PutObject",
	}}
	p.rebuildRows()
}
