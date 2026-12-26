package day5

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// newClient starts a fake Prometheus that runs handler for each request.
func newClient(t *testing.T, handler http.HandlerFunc) Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return Client{BaseURL: server.URL, HTTP: server.Client()}
}

const oneResult = `{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1700000000,%q]}]}}`

func TestQuery(t *testing.T) {
	const promQL = `sum(rate(requests_total{version="canary"}[1m]))`
	client := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" {
			t.Errorf("path = %q; want /api/v1/query", r.URL.Path)
		}
		if got := r.URL.Query().Get("query"); got != promQL {
			t.Errorf("query = %q; want %q", got, promQL)
		}
		fmt.Fprintf(w, oneResult, "0.25")
	})
	got, err := client.Query(context.Background(), promQL)
	if err != nil || got != 0.25 {
		t.Errorf("Query = %v, %v; want 0.25, nil", got, err)
	}
}

func TestQueryNoData(t *testing.T) {
	bodies := map[string]string{
		"empty": `{"status":"success","data":{"resultType":"vector","result":[]}}`,
		"NaN":   fmt.Sprintf(oneResult, "NaN"),
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			client := newClient(t, func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, body)
			})
			if _, err := client.Query(context.Background(), "up"); !errors.Is(err, ErrNoData) {
				t.Errorf("error = %v; want ErrNoData", err)
			}
		})
	}
}

func TestQueryServerError(t *testing.T) {
	client := newClient(t, func(w http.ResponseWriter, _ *http.Request) {
		// The body looks healthy, so only the status code reveals the problem.
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintf(w, oneResult, "0")
	})
	if _, err := client.Query(context.Background(), "up"); err == nil {
		t.Error("error = nil for a 503 response; want an error")
	}
}

func TestQueryTimeout(t *testing.T) {
	client := newClient(t, func(_ http.ResponseWriter, r *http.Request) {
		select { // answer slowly, but stop when the client gives up
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := client.Query(ctx, "up"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v; want context.DeadlineExceeded", err)
	}
}
