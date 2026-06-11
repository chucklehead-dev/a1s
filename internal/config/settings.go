package config

// This file owns the persisted-settings resolution methods: each turns the
// zero-tolerant persisted form into the consumed form, filling unset fields
// from the built-in fallbacks.

import (
	"math"

	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// defaultFetchConfig is the fallback tuning used when config + flags leave a
// field unset. Conservative enough to stay well clear of CloudControl throttles.
func defaultFetchConfig() fetch.Config {
	return fetch.Config{
		PageSize:       25,
		PrefetchPages:  1,
		DetailFetchers: 8,
		Burst:          10,
		RatePerSecond:  10,
		PrefetchAhead:  100,
	}
}

// FetchConfig resolves the effective tuning: each unset (zero) field in the
// persisted settings is filled from defaultFetchConfig.
func (c Config) FetchConfig() fetch.Config {
	d := defaultFetchConfig()
	cfg := fetch.Config{
		PageSize:       c.Fetch.PageSize,
		PrefetchPages:  c.Fetch.PrefetchPages,
		DetailFetchers: c.Fetch.DetailFetchers,
		Burst:          c.Fetch.Burst,
		RatePerSecond:  c.Fetch.RatePerSecond,
		PrefetchAhead:  c.Fetch.PrefetchAhead,
	}
	if cfg.PageSize <= 0 {
		cfg.PageSize = d.PageSize
	}
	if cfg.PrefetchAhead <= 0 {
		cfg.PrefetchAhead = d.PrefetchAhead
	}
	if cfg.PrefetchPages < 0 {
		cfg.PrefetchPages = d.PrefetchPages
	}
	if cfg.DetailFetchers <= 0 {
		cfg.DetailFetchers = d.DetailFetchers
	}
	if cfg.Burst <= 0 {
		cfg.Burst = d.Burst
	}
	// Default anything that isn't a finite positive rate. Plain `<= 0` misses NaN
	// and +Inf (both `NaN <= 0` and `+Inf <= 0` are false), which would otherwise
	// leak straight into rate.NewLimiter — a NaN or unbounded rate silently defeats
	// the throttle avoidance the limiter exists for.
	if cfg.RatePerSecond <= 0 || math.IsNaN(cfg.RatePerSecond) || math.IsInf(cfg.RatePerSecond, 0) {
		cfg.RatePerSecond = d.RatePerSecond
	}
	return cfg
}

const (
	DefaultDeleteParallelChunkSize        = 5
	DefaultBulkWarningInitialThreshold    = 1000
	DefaultBulkWarningThresholdMultiplier = 10
	maxChainedAssumeRoleDurationSeconds   = int32(3600)
	// DefaultS3MaxViewBytes is the object-view size cap when s3.maxViewBytes is
	// unset: 5 MiB (clarification C-5). The `o` viewer refuses objects above it.
	DefaultS3MaxViewBytes int64 = 5 << 20
)

// S3Config resolves the S3 object-browser tuning: a non-positive maxViewBytes
// falls back to the 5 MiB default so the cap is always usable.
func (c Config) S3Config() S3Config {
	cfg := S3Config{MaxViewBytes: c.S3.MaxViewBytes}
	if cfg.MaxViewBytes <= 0 {
		cfg.MaxViewBytes = DefaultS3MaxViewBytes
	}
	return cfg
}

func defaultDeleteConfig() DeleteConfig {
	return DeleteConfig{
		ParallelChunkSize:          DefaultDeleteParallelChunkSize,
		IgnoreFurtherErrorsDefault: false,
	}
}

// DeleteConfig resolves delete-batch defaults. The ignore-further-errors default
// is intentionally copied as-is because both false and true are meaningful user
// choices; only a non-positive chunk size falls back to the built-in default.
func (c Config) DeleteConfig() DeleteConfig {
	d := defaultDeleteConfig()
	cfg := DeleteConfig{
		ParallelChunkSize:          c.Delete.ParallelChunkSize,
		IgnoreFurtherErrorsDefault: c.Delete.IgnoreFurtherErrorsDefault,
	}
	if cfg.ParallelChunkSize <= 0 {
		cfg.ParallelChunkSize = d.ParallelChunkSize
	}
	return cfg
}

func defaultBulkWarningConfig() BulkWarningConfig {
	return BulkWarningConfig{
		DismissedDefault:    false,
		InitialThreshold:    DefaultBulkWarningInitialThreshold,
		ThresholdMultiplier: DefaultBulkWarningThresholdMultiplier,
	}
}

// BulkWarningConfig resolves the initial prompt thresholds for each prefetch or
// export batch. DismissedDefault is copied as-is because false is meaningful.
func (c Config) BulkWarningConfig() BulkWarningConfig {
	d := defaultBulkWarningConfig()
	cfg := BulkWarningConfig{
		DismissedDefault:    c.BulkWarnings.DismissedDefault,
		InitialThreshold:    c.BulkWarnings.InitialThreshold,
		ThresholdMultiplier: c.BulkWarnings.ThresholdMultiplier,
	}
	if cfg.InitialThreshold <= 0 {
		cfg.InitialThreshold = d.InitialThreshold
	}
	if cfg.ThresholdMultiplier <= 1 {
		cfg.ThresholdMultiplier = d.ThresholdMultiplier
	}
	return cfg
}
