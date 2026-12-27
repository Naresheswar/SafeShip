// Package metrics reads the health of each version from Prometheus.
package metrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"safeship.dev/controller/internal/analysis"
)

// Source reports the health of one Service in the window ending at "at".
// An error means that health is unknown, never that it is good.
type Source interface {
	Health(ctx context.Context, namespace, service string, window time.Duration, at time.Time) (analysis.Health, error)
}

// MirrorSource also reports the health of copied requests. Envoy counts them
// separately, so they never mix with the requests of users.
type MirrorSource interface {
	Source
	Mirrored(ctx context.Context, namespace, route string, window time.Duration, at time.Time) (analysis.Health, error)
}

// Prometheus reads the metrics that Envoy records for each Service.
// Measuring at Envoy also counts requests that a crashed app never answered.
type Prometheus struct {
	URL  string
	HTTP *http.Client
}

var _ MirrorSource = Prometheus{}

const envoyUp = `max(up{job="monitoring/envoy-proxy"})`

func (p Prometheus) Health(ctx context.Context, namespace, service string, window time.Duration, at time.Time) (analysis.Health, error) {
	return p.cluster(ctx, fmt.Sprintf("service/%s/%s/.*", namespace, service), window, at)
}

func (p Prometheus) Mirrored(ctx context.Context, namespace, route string, window time.Duration, at time.Time) (analysis.Health, error) {
	return p.cluster(ctx, fmt.Sprintf("httproute/%s/%s/rule/.*-mirror-.*", namespace, route), window, at)
}

// cluster reads one group of requests. The name is a regular expression.
func (p Prometheus) cluster(ctx context.Context, name string, window time.Duration, at time.Time) (analysis.Health, error) {
	// Without this check, a broken Envoy scrape would look like "no traffic".
	up, err := p.query(ctx, envoyUp, at)
	if err != nil {
		return analysis.Health{}, err
	}
	if up != 1 { // also true for NaN, which means no data
		return analysis.Health{}, errors.New("prometheus is not receiving Envoy metrics")
	}

	cluster := fmt.Sprintf(`envoy_cluster_name=~%q`, name)
	seconds := int(window.Seconds())
	queries := []string{
		fmt.Sprintf(`sum(increase(envoy_cluster_upstream_rq_xx{%s}[%ds])) or vector(0)`, cluster, seconds),
		fmt.Sprintf(`sum(increase(envoy_cluster_upstream_rq_xx{%s,envoy_response_code_class="5"}[%ds])) or vector(0)`, cluster, seconds),
		fmt.Sprintf(`histogram_quantile(0.95, sum by (le) (rate(envoy_cluster_upstream_rq_time_bucket{%s}[%ds])))`, cluster, seconds),
	}
	values := make([]float64, len(queries))
	for i, q := range queries {
		if values[i], err = p.query(ctx, q, at); err != nil {
			return analysis.Health{}, err
		}
	}
	return analysis.Health{Requests: values[0], Errors: values[1], P95Ms: values[2]}, nil
}

// query returns NaN when Prometheus works but has no value.
func (p Prometheus) query(ctx context.Context, promQL string, at time.Time) (float64, error) {
	form := url.Values{"query": {promQL}, "time": {strconv.FormatFloat(float64(at.UnixMilli())/1000, 'f', 3, 64)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.URL+"/api/v1/query", strings.NewReader(form.Encode()))
	if err != nil {
		return 0, fmt.Errorf("building the Prometheus request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := p.HTTP.Do(req)
	if err != nil {
		return 0, fmt.Errorf("prometheus is unavailable: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("prometheus returned %s", resp.Status)
	}
	var body struct {
		Data struct {
			Result []struct {
				Value [2]any `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return 0, fmt.Errorf("reading the Prometheus response: %w", err)
	}
	if len(body.Data.Result) == 0 {
		return math.NaN(), nil
	}
	text, _ := body.Data.Result[0].Value[1].(string)
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, fmt.Errorf("prometheus returned an invalid number: %w", err)
	}
	return value, nil
}
