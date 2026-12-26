package metrics

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakePrometheus answers each kind of query with a fixed value. "" means no data.
func fakePrometheus(t *testing.T, up, requests, errors, p95 string) Prometheus {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.FormValue("query")
		value := requests
		switch {
		case strings.Contains(q, "up{"):
			value = up
		case strings.Contains(q, "histogram_quantile"):
			value = p95
		case strings.Contains(q, `class="5"`):
			value = errors
		}
		if !strings.Contains(q, "up{") && !strings.Contains(q, `"service/demo/app-canary/.*"`) {
			t.Errorf("query is not limited to the canary: %s", q)
		}
		if value == "" {
			_, _ = fmt.Fprint(w, `{"data":{"result":[]}}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"data":{"result":[{"value":[1,%q]}]}}`, value)
	}))
	t.Cleanup(server.Close)
	return Prometheus{URL: server.URL, HTTP: server.Client()}
}

func health(p Prometheus) (requests, errors, p95 float64, err error) {
	h, err := p.Health(context.Background(), "demo", "app-canary", time.Minute, time.Now())
	return h.Requests, h.Errors, h.P95Ms, err
}

func TestHealth(t *testing.T) {
	requests, errors, p95, err := health(fakePrometheus(t, "1", "200", "7", "42.5"))
	if err != nil || requests != 200 || errors != 7 || p95 != 42.5 {
		t.Errorf("Health = %v, %v, %v, %v; want 200, 7, 42.5, nil", requests, errors, p95, err)
	}
}

func TestHealthNoTraffic(t *testing.T) {
	requests, _, p95, err := health(fakePrometheus(t, "1", "0", "0", "NaN"))
	if err != nil || requests != 0 || !math.IsNaN(p95) {
		t.Errorf("Health = %v, p95 %v, %v; want no requests and no error", requests, p95, err)
	}
}

func TestHealthIsUnknownWhenEnvoyIsNotScraped(t *testing.T) {
	for _, up := range []string{"0", ""} {
		if _, _, _, err := health(fakePrometheus(t, up, "0", "0", "NaN")); err == nil {
			t.Errorf("up=%q: error = nil; want an error", up)
		}
	}
}

func TestHealthPrometheusDown(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	p := Prometheus{URL: server.URL, HTTP: server.Client()}
	if _, _, _, err := health(p); err == nil {
		t.Error("404: error = nil; want an error")
	}
	server.Close()
	if _, _, _, err := health(p); err == nil {
		t.Error("closed server: error = nil; want an error")
	}
}
