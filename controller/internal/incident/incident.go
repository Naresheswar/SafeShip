// Package incident collects what is known about a failed release and writes a
// short report. Missing evidence is named in the report and never stops it.
package incident

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"safeship.dev/controller/internal/analysis"
	"safeship.dev/controller/internal/metrics"
	"safeship.dev/controller/internal/notify"
)

const (
	maxLogLines  = 10
	maxTraces    = 5
	maxLineRunes = 300
)

// Collector reads the three kinds of evidence. LokiURL and TempoURL may be empty.
type Collector struct {
	Metrics  metrics.Source
	HTTP     *http.Client
	LokiURL  string
	TempoURL string
}

// Trace is one failed or slow request.
type Trace struct {
	ID         string
	Name       string
	DurationMs int
}

// Report is everything known about one failed release.
type Report struct {
	Message        notify.Message
	Canary, Stable *analysis.Health
	Logs           []string
	Traces         []Trace
	Missing        []string // evidence that could not be read, and why
}

// Collect gathers metrics from the time the new version had traffic, and logs and
// traces since the release began. Pods of an earlier release have the same labels.
func (c Collector) Collect(ctx context.Context, m notify.Message) (Report, error) {
	r := Report{Message: m}
	end, err := time.Parse(time.RFC3339, m.FinishedAt)
	if err != nil {
		return r, fmt.Errorf("finishedAt: %w", err)
	}
	created, err := time.Parse(time.RFC3339, m.CreatedAt)
	if err != nil {
		return r, fmt.Errorf("createdAt: %w", err)
	}
	if m.TrafficStartedAt == "" {
		r.Missing = append(r.Missing, "metrics: the new version never served a user")
	} else {
		start, err := time.Parse(time.RFC3339, m.TrafficStartedAt)
		if err != nil {
			return r, fmt.Errorf("trafficStartedAt: %w", err)
		}
		// Prometheus needs at least two samples, and the times are rounded to seconds.
		window := max(end.Sub(start), 15*time.Second)
		for _, side := range []struct {
			track string
			to    **analysis.Health
		}{{"canary", &r.Canary}, {"stable", &r.Stable}} {
			h, err := c.Metrics.Health(ctx, m.Namespace, m.App+"-"+side.track, window, end)
			if err != nil {
				r.Missing = append(r.Missing, fmt.Sprintf("metrics of %s: %v", side.track, err))
				continue
			}
			*side.to = &h
		}
	}
	if r.Logs, err = c.logs(ctx, m, created, end); err != nil {
		r.Missing = append(r.Missing, "logs: "+err.Error())
	}
	if r.Traces, err = c.traces(ctx, m, created, end); err != nil {
		r.Missing = append(r.Missing, "traces: "+err.Error())
	}
	return r, nil
}

func (c Collector) logs(ctx context.Context, m notify.Message, start, end time.Time) ([]string, error) {
	if c.LokiURL == "" {
		return nil, errors.New("Loki is not configured")
	}
	query := fmt.Sprintf(`{k8s_namespace_name=%q, k8s_deployment_name=%q} |~ "(?i)error|exception|fault"`, m.Namespace, m.App+"-canary")
	var body struct {
		Data struct {
			Result []struct {
				Values [][]any `json:"values"`
			} `json:"result"`
		} `json:"data"`
	}
	err := c.get(ctx, c.LokiURL+"/loki/api/v1/query_range", url.Values{
		"query": {query}, "limit": {strconv.Itoa(maxLogLines)},
		"start": {strconv.FormatInt(start.UnixNano(), 10)}, "end": {strconv.FormatInt(end.UnixNano(), 10)},
	}, &body)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, stream := range body.Data.Result {
		for _, v := range stream.Values {
			if len(v) < 2 || len(lines) == maxLogLines {
				continue
			}
			if text, ok := v[1].(string); ok {
				lines = append(lines, oneLine(text))
			}
		}
	}
	return lines, nil
}

func (c Collector) traces(ctx context.Context, m notify.Message, start, end time.Time) ([]Trace, error) {
	if c.TempoURL == "" {
		return nil, errors.New("Tempo is not configured")
	}
	query := fmt.Sprintf(`{ resource.k8s.namespace.name = %q && resource.k8s.deployment.name = %q && (status = error || duration > 250ms) }`,
		m.Namespace, m.App+"-canary")
	var body struct {
		Traces []struct {
			TraceID           string `json:"traceID"`
			RootTraceName     string `json:"rootTraceName"`
			DurationMs        int    `json:"durationMs"`
			StartTimeUnixNano string `json:"startTimeUnixNano"`
		} `json:"traces"`
	}
	err := c.get(ctx, c.TempoURL+"/api/search", url.Values{
		"q": {query}, "limit": {"100"},
		"start": {strconv.FormatInt(start.Unix(), 10)}, "end": {strconv.FormatInt(end.Unix()+1, 10)},
	}, &body)
	if err != nil {
		return nil, err
	}
	var traces []Trace
	for _, t := range body.Traces {
		// Tempo also returns recent traces from before the start time.
		began, err := strconv.ParseInt(t.StartTimeUnixNano, 10, 64)
		if err != nil || began < start.UnixNano() || len(traces) == maxTraces {
			continue
		}
		traces = append(traces, Trace{ID: oneLine(t.TraceID), Name: oneLine(t.RootTraceName), DurationMs: t.DurationMs})
	}
	return traces, nil
}

func (c Collector) get(ctx context.Context, address string, query url.Values, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"?"+query.Encode(), nil)
	if err != nil {
		return errors.New("the address is not valid")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err // without the long address
		}
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the server returned %s", resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 5<<20)).Decode(into)
}

// oneLine makes text from other programs safe to show in a report.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "`", "'")), " ")
	if runes := []rune(s); len(runes) > maxLineRunes {
		s = string(runes[:maxLineRunes]) + "…"
	}
	return s
}

// Summary has only numbers and the decision. It is safe for a public place,
// because log lines can contain private data and are left out.
func (r Report) Summary() string {
	var b strings.Builder
	m := r.Message
	fmt.Fprintf(&b, "**Why:** `%s`\n\n", oneLine(m.Reason))
	fmt.Fprintf(&b, "| | |\n|---|---|\n| Release | `%s` |\n| Rejected image | `%s` |\n| Running image | `%s` |\n",
		oneLine(m.Release), oneLine(m.Image), oneLine(m.StableImage))
	if m.TrafficStartedAt != "" {
		fmt.Fprintf(&b, "| First traffic | %s |\n", oneLine(m.TrafficStartedAt))
	}
	fmt.Fprintf(&b, "| Rollback finished | %s |\n", oneLine(m.FinishedAt))
	if r.Canary != nil && r.Stable != nil {
		fmt.Fprintf(&b, "\n| While both had traffic | New version | Running version |\n|---|---|---|\n")
		fmt.Fprintf(&b, "| Requests | %.0f | %.0f |\n| Errors | %.1f%% | %.1f%% |\n| p95 response time | %s | %s |\n",
			r.Canary.Requests, r.Stable.Requests, r.Canary.ErrorRatePercent(), r.Stable.ErrorRatePercent(), ms(r.Canary.P95Ms), ms(r.Stable.P95Ms))
	}
	return b.String()
}

func ms(v float64) string {
	if math.IsNaN(v) {
		return "no data"
	}
	return fmt.Sprintf("%.0f ms", v)
}

// Markdown is the full report, for people with access to the cluster.
func (r Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s was rolled back\n\n%s", oneLine(r.Message.App), r.Summary())
	if len(r.Logs) > 0 {
		fmt.Fprintf(&b, "\n## Log lines of the new version\n\n```\n%s\n```\n", strings.Join(r.Logs, "\n"))
	}
	if len(r.Traces) > 0 {
		b.WriteString("\n## Failed or slow requests\n\n| Trace | Request | Duration |\n|---|---|---|\n")
		for _, t := range r.Traces {
			fmt.Fprintf(&b, "| `%s` | `%s` | %d ms |\n", t.ID, t.Name, t.DurationMs)
		}
	}
	if len(r.Missing) > 0 {
		b.WriteString("\n## Not available\n\n")
		for _, line := range r.Missing {
			fmt.Fprintf(&b, "- %s\n", oneLine(line))
		}
	}
	return b.String()
}
