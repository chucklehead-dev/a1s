package mutate

import (
	"testing"
	"time"
)

func TestDefaultExportPathIsTimestamped(t *testing.T) {
	ts := time.Date(2026, 6, 4, 15, 16, 17, 0, time.UTC)
	got := defaultExportPath("AWS::S3::Bucket", ts)
	want := "a1s-aws-s3-bucket-20260604-151617.jsonl"
	if got != want {
		t.Fatalf("defaultExportPath = %q, want %q", got, want)
	}
}
