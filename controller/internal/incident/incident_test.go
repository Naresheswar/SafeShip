package incident

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"safeship.dev/controller/internal/analysis"
	"safeship.dev/controller/internal/notify"
)

type fakeMetrics struct {
	err    error
	window time.Duration
}

func (f *fakeMetrics) Health(_ context.Context, _, service string, window time.Duration, _ time.Time) (analysis.Health, error) {
	f.window = window
	if strings.HasSuffix(service, "-canary") {
		return analysis.Health{Requests: 200, Errors: 20, P95Ms: 31}, f.err
	}
	return analysis.Health{Requests: 3800, Errors: 19, P95Ms: 30}, f.err
}

var message = notify.Message{
	ID: "1", Release: "r1", App: "demo-app", Namespace: "demo", Outcome: "RolledBack", Reason: "errors `x`\n# not a heading",
	Image: "app@sha256:bad", StableImage: "app@sha256:good",
	CreatedAt: "2026-01-01T09:59:50Z", TrafficStartedAt: "2026-01-01T10:00:00Z", FinishedAt: "2026-01-01T10:00:50Z",
}

func TestReport(t *testing.T) {
	var logQuery, traceQuery, logStart string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/loki") {
			logQuery, logStart = r.URL.Query().Get("query"), r.URL.Query().Get("start")
			_, _ = w.Write([]byte(`{"data":{"result":[{"values":[["1","error: private@example.com ` + "```" + ` end"]]}]}}`))
			return
		}
		traceQuery = r.URL.Query().Get("q")
		_, _ = w.Write([]byte(`{"traces":[{"traceID":"old","startTimeUnixNano":"1000"},{"traceID":"abc","rootTraceName":"GET /","durationMs":320,"startTimeUnixNano":"1767261605000000000"}]}`))
	}))
	defer server.Close()
	source := &fakeMetrics{}
	report, err := Collector{Metrics: source, HTTP: server.Client(), LokiURL: server.URL, TempoURL: server.URL}.Collect(context.Background(), message)
	if err != nil {
		t.Fatal(err)
	}
	if source.window != 50*time.Second {
		t.Errorf("window = %s; want 50s", source.window)
	}
	// Anything older belongs to an earlier release.
	if created := time.Date(2026, 1, 1, 9, 59, 50, 0, time.UTC); logStart != strconv.FormatInt(created.UnixNano(), 10) {
		t.Errorf("logs are read from %s; want the start of the release", logStart)
	}
	for _, q := range []string{logQuery, traceQuery} {
		if !strings.Contains(q, `"demo-app-canary"`) || !strings.Contains(q, `"demo"`) {
			t.Errorf("query does not select the new version: %s", q)
		}
	}
	full := report.Markdown()
	for _, want := range []string{"| Errors | 10.0% | 0.5% |", "private@example.com", "`abc`", "320 ms", "sha256:good"} {
		if !strings.Contains(full, want) {
			t.Errorf("report misses %q:\n%s", want, full)
		}
	}
	if strings.Contains(full, "`old`") {
		t.Error("the report shows a trace of an earlier release")
	}
	if strings.Contains(full, "\n# not a heading") || strings.Count(full, "```") != 2 {
		t.Errorf("text from outside changed the layout:\n%s", full)
	}
	if strings.Contains(report.Summary(), "private@example.com") {
		t.Error("the public summary contains a log line")
	}
}

func TestMissingEvidenceIsNamed(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	c := Collector{Metrics: &fakeMetrics{err: errors.New("prometheus is down")}, HTTP: server.Client(), LokiURL: server.URL}
	report, err := c.Collect(context.Background(), message)
	if err != nil {
		t.Fatal(err)
	}
	full := report.Markdown()
	for _, want := range []string{"prometheus is down", "logs: the server returned 404", "traces: Tempo is not configured"} {
		if !strings.Contains(full, want) {
			t.Errorf("report misses %q:\n%s", want, full)
		}
	}
}

func TestVersionWithoutTraffic(t *testing.T) {
	m := message
	m.TrafficStartedAt = ""
	report, err := Collector{Metrics: &fakeMetrics{}, HTTP: http.DefaultClient}.Collect(context.Background(), m)
	if err != nil {
		t.Fatal(err)
	}
	if report.Canary != nil || !strings.Contains(report.Markdown(), "never served a user") {
		t.Errorf("unexpected report:\n%s", report.Markdown())
	}
}
