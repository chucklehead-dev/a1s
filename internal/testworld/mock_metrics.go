package testworld

// CloudWatch metrics: GetMetricData. The cloudwatch SDK is pinned to v1.52.0,
// whose GetMetricData speaks awsQuery — POST application/x-www-form-urlencoded
// request, XML response — the same envelope as cloudformation/cloudtrail/sts.
// (v1.55+ switched to smithy rpc-v2-cbor, which this harness does not model;
// internal/awsclient/metrics.go documents the pin.)
//
// The mock echoes one MetricDataResult per requested MetricDataQuery id, with a
// deterministic series derived from the id + metric name so goldens are stable.
// Every response key is derived from the generated cloudwatch/types
// MetricDataResult; the real-SDK-client round-trip in mock_test.go is the
// fidelity gate.

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	smithytime "github.com/aws/smithy-go/time"
)

// metricPointsCap bounds the points returned per series so a wide window with a
// fine period cannot produce an unbounded response.
const metricPointsCap = 200

// metricQueryRequest is one parsed MetricDataQuery member: its id and the
// metric name (used only to vary the deterministic series across charts).
type metricQueryRequest struct {
	id         string
	metricName string
}

// getMetricData serves cloudwatch.GetMetricData: one MetricDataResult per
// requested query id, each carrying a deterministic series over [StartTime,
// EndTime] at the request's period. Points are returned newest-first
// (the app requests ScanBy=TimestampDescending).
func (s *MockServer) getMetricData(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("cloudwatch", "GetMetricData", scopeID(region), region, ""); ok {
		writeAWSErrorXML(w, errFixture.Status, errFixture.Code, errFixture.Message)
		// Modeled fixture error — matched; see listResources.
		return errFixture.Status, ""
	}
	start, okStart := metricTime(params, "StartTime")
	end, okEnd := metricTime(params, "EndTime")
	if !okStart || !okEnd || !end.After(start) {
		writeAWSErrorXML(w, http.StatusBadRequest, "InvalidParameterValue", "StartTime/EndTime missing or inverted")
		return http.StatusBadRequest, "bad metric window"
	}
	period := metricPeriod(params)
	queries := parseMetricQueries(params)
	if len(queries) == 0 {
		writeAWSErrorXML(w, http.StatusBadRequest, "MissingParameter", "no MetricDataQueries")
		return http.StatusBadRequest, "no metric queries"
	}

	var results strings.Builder
	for _, q := range queries {
		points := metricSeries(q, start, end, period)
		// Newest-first: the app passes ScanBy=TimestampDescending.
		sort.SliceStable(points, func(i, j int) bool { return points[i].ts.After(points[j].ts) })
		results.WriteString(metricResultXML(q, points))
	}
	body := fmt.Sprintf(`<GetMetricDataResponse xmlns="http://monitoring.amazonaws.com/doc/2010-08-01/"><GetMetricDataResult><MetricDataResults>%s</MetricDataResults><Messages/></GetMetricDataResult><ResponseMetadata><RequestId>mock-request</RequestId></ResponseMetadata></GetMetricDataResponse>`, results.String())
	writeXML(w, body)
	return http.StatusOK, ""
}

// metricPoint is one (timestamp, value) sample the mock returns.
type metricPoint struct {
	ts    time.Time
	value float64
}

// metricResultXML renders one MetricDataResult member. Keys derive from
// cloudwatch/types.MetricDataResult (Id, Label, Timestamps, Values, StatusCode);
// Timestamps serialize as ISO8601, Values as plain decimals — the awsQuery XML
// contract the generated deserializer reads.
func metricResultXML(q metricQueryRequest, points []metricPoint) string {
	var ts, vals strings.Builder
	for _, p := range points {
		fmt.Fprintf(&ts, `<member>%s</member>`, smithytime.FormatDateTime(p.ts))
		fmt.Fprintf(&vals, `<member>%s</member>`, strconvFloat(p.value))
	}
	return fmt.Sprintf(`<member><Id>%s</Id><Label>%s</Label><Timestamps>%s</Timestamps><Values>%s</Values><StatusCode>Complete</StatusCode></member>`,
		xmlEscape(q.id), xmlEscape(metricLabel(q)), ts.String(), vals.String())
}

// metricLabel is the human-readable series label (the metric name when known).
func metricLabel(q metricQueryRequest) string {
	if q.metricName != "" {
		return q.metricName
	}
	return q.id
}

// metricSeries produces a deterministic series for one query over the window:
// one point per period step (capped), each value a stable function of the
// query id, metric name, and the point's offset — so a fixed world + window
// yields byte-identical charts.
func metricSeries(q metricQueryRequest, start, end time.Time, period time.Duration) []metricPoint {
	if period <= 0 {
		period = time.Minute
	}
	seed := metricSeed(q.id + "|" + q.metricName)
	var points []metricPoint
	for i, t := 0, start; !t.After(end) && i < metricPointsCap; i, t = i+1, t.Add(period) {
		// A bounded, monotone-varying value: deterministic, never negative.
		v := float64((seed+uint32(i)*7919)%1000) + float64(seed%100)/100.0
		points = append(points, metricPoint{ts: t, value: v})
	}
	return points
}

// metricSeed hashes a string to a stable 32-bit seed (FNV-1a).
func metricSeed(s string) uint32 {
	var h uint32 = 2166136261
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return h
}

// parseMetricQueries extracts the requested MetricDataQuery members from the
// flattened awsQuery params: "MetricDataQueries.member.<n>.Id" and
// "MetricDataQueries.member.<n>.MetricStat.Metric.MetricName".
func parseMetricQueries(params map[string]any) []metricQueryRequest {
	byIndex := map[string]*metricQueryRequest{}
	order := []string{}
	const prefix = "MetricDataQueries.member."
	for key := range params {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		rest := key[len(prefix):]
		idx, field, ok := strings.Cut(rest, ".")
		if !ok {
			continue
		}
		q := byIndex[idx]
		if q == nil {
			q = &metricQueryRequest{}
			byIndex[idx] = q
			order = append(order, idx)
		}
		switch field {
		case "Id":
			q.id = valueString(params, key)
		case "MetricStat.Metric.MetricName":
			q.metricName = valueString(params, key)
		}
	}
	// Stable order: numeric member index ascending.
	sort.SliceStable(order, func(i, j int) bool { return metricIndexLess(order[i], order[j]) })
	out := make([]metricQueryRequest, 0, len(order))
	for _, idx := range order {
		q := byIndex[idx]
		if q.id != "" {
			out = append(out, *q)
		}
	}
	return out
}

// metricIndexLess orders awsQuery member indexes numerically ("2" < "10").
func metricIndexLess(a, b string) bool {
	ai, aok := parseUint(a)
	bi, bok := parseUint(b)
	if aok && bok {
		return ai < bi
	}
	return a < b
}

// strconvFloat renders a metric value as a plain decimal (no exponent) for the
// awsQuery XML response.
func strconvFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// parseUint parses a non-negative integer member index.
func parseUint(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// metricTime reads an ISO8601 metric timestamp parameter.
func metricTime(params map[string]any, key string) (time.Time, bool) {
	v := valueString(params, key)
	if v == "" {
		return time.Time{}, false
	}
	t, err := smithytime.ParseDateTime(v)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

// metricPeriod reads the request's first member period (seconds); defaults to
// 60s. All a1s queries in one batch share the range's period.
func metricPeriod(params map[string]any) time.Duration {
	for key := range params {
		if strings.HasSuffix(key, ".MetricStat.Period") {
			if secs, ok := valueInt64(params, key); ok && secs > 0 {
				return time.Duration(secs) * time.Second
			}
		}
	}
	return time.Minute
}
