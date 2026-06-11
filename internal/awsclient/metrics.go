package awsclient

// Metrics read seam: CloudWatch GetMetricData. One batched call returns every
// preset metric series for a resource row in a single request; the
// internal/app/metrics catalog builds the per-metric queries and windows the
// returned points. All aws-sdk-go-v2 usage stays here per the layering rules
// in docs/ARCHITECTURE.md.
//
// The cloudwatch SDK is pinned to v1.52.0 (awsQuery/XML wire protocol);
// v1.55+ switched GetMetricData to smithy rpc-v2-cbor, which the testworld
// mock does not model. The pin keeps the mock on the same XML envelope as the
// other modeled services (cloudformation, cloudtrail, sts) and still proves
// wire fidelity through the real generated client round-trip in mock_test.go.

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
)

// MetricDimension is one CloudWatch dimension name/value pair selecting the
// series for a resource.
type MetricDimension struct {
	Name  string
	Value string
}

// MetricQuery is one entry in a batched GetMetricData call: a short id tying
// the request to its result, the metric coordinates (namespace/name/stat/
// dimensions), and the aggregation period in seconds.
type MetricQuery struct {
	ID         string // unique within one batch; first char must be a lowercase letter
	Namespace  string
	MetricName string
	Stat       string
	Dimensions []MetricDimension
	PeriodSecs int32
}

// MetricPoint is one (timestamp, value) sample.
type MetricPoint struct {
	Timestamp time.Time
	Value     float64
}

// MetricSeries is one query's returned points, correlated back by ID. Points
// are returned newest-first by the service; callers sort as needed.
type MetricSeries struct {
	ID     string
	Label  string
	Points []MetricPoint
}

// MetricsGetter reads metric series for a bounded window in one batched call.
// The whole pane load is exactly one GetMetricData request.
type MetricsGetter interface {
	GetMetricData(ctx context.Context, queries []MetricQuery, start, end time.Time) ([]MetricSeries, error)
}

// CWMetricsGetter is the production MetricsGetter over a CloudWatch client.
type CWMetricsGetter struct{ CW *cloudwatch.Client }

func (g CWMetricsGetter) GetMetricData(ctx context.Context, queries []MetricQuery, start, end time.Time) ([]MetricSeries, error) {
	dataQueries := make([]cwtypes.MetricDataQuery, 0, len(queries))
	for _, q := range queries {
		dims := make([]cwtypes.Dimension, 0, len(q.Dimensions))
		for _, d := range q.Dimensions {
			dims = append(dims, cwtypes.Dimension{
				Name:  aws.String(d.Name),
				Value: aws.String(d.Value),
			})
		}
		dataQueries = append(dataQueries, cwtypes.MetricDataQuery{
			Id: aws.String(q.ID),
			MetricStat: &cwtypes.MetricStat{
				Metric: &cwtypes.Metric{
					Namespace:  aws.String(q.Namespace),
					MetricName: aws.String(q.MetricName),
					Dimensions: dims,
				},
				Period: aws.Int32(q.PeriodSecs),
				Stat:   aws.String(q.Stat),
			},
			ReturnData: aws.Bool(true),
		})
	}
	out, err := g.CW.GetMetricData(ctx, &cloudwatch.GetMetricDataInput{
		StartTime:         aws.Time(start),
		EndTime:           aws.Time(end),
		MetricDataQueries: dataQueries,
		ScanBy:            cwtypes.ScanByTimestampDescending,
	})
	if err != nil {
		return nil, fmt.Errorf("get metric data: %w", err)
	}
	series := make([]MetricSeries, 0, len(out.MetricDataResults))
	for _, r := range out.MetricDataResults {
		points := make([]MetricPoint, 0, len(r.Timestamps))
		// Timestamps[x] pairs with Values[x] (the wire contract); guard
		// against a malformed response with mismatched lengths.
		n := len(r.Timestamps)
		if len(r.Values) < n {
			n = len(r.Values)
		}
		for i := 0; i < n; i++ {
			points = append(points, MetricPoint{
				Timestamp: r.Timestamps[i].UTC(),
				Value:     r.Values[i],
			})
		}
		series = append(series, MetricSeries{
			ID:     aws.ToString(r.Id),
			Label:  aws.ToString(r.Label),
			Points: points,
		})
	}
	return series, nil
}
