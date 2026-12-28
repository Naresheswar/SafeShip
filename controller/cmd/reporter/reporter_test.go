package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"safeship.dev/controller/internal/analysis"
	"safeship.dev/controller/internal/incident"
)

type noMetrics struct{}

func (noMetrics) Health(context.Context, string, string, time.Duration, time.Time) (analysis.Health, error) {
	return analysis.Health{Requests: 100, Errors: 10}, nil
}

func post(h http.Handler, body string) int {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
	return w.Code
}

func TestReporter(t *testing.T) {
	calls := 0
	r := newReporter(slog.New(slog.DiscardHandler), incident.Collector{Metrics: noMetrics{}, HTTP: http.DefaultClient},
		func(_ context.Context, release, bad, good, _ string) (string, error) {
			calls++
			if release != "r1" || bad != "bad" || good != "good" {
				t.Errorf("proposed %s: %s to %s", release, bad, good)
			}
			if calls == 1 {
				return "", errors.New("GitHub is down")
			}
			return "https://pull/1", nil
		})
	h := r.handler()
	rolledBack := `{"id":"1","release":"r1","app":"a","namespace":"demo","outcome":"RolledBack","image":"bad","stableImage":"good","createdAt":"2026-01-01T09:59:00Z","finishedAt":"2026-01-01T10:00:00Z"}`

	if got := post(h, "{}"); got != http.StatusBadRequest {
		t.Errorf("an empty message returned %d", got)
	}
	if got := post(h, strings.Replace(rolledBack, "RolledBack", "Succeeded", 1)); got != http.StatusNoContent || calls != 0 {
		t.Errorf("a good release returned %d and made %d proposals", got, calls)
	}
	// The controller repeats a message until it is accepted. More copies change nothing.
	for i, want := range []int{http.StatusBadGateway, http.StatusNoContent, http.StatusNoContent} {
		if got := post(h, rolledBack); got != want {
			t.Errorf("try %d returned %d; want %d", i+1, got, want)
		}
	}
	if calls != 2 {
		t.Errorf("%d proposals; want 2", calls)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/reports/r1", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "https://pull/1") {
		t.Errorf("report returned %d:\n%s", w.Code, w.Body)
	}
}
