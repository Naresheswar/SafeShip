// Package day5: HTTP, JSON and context.
package day5

import (
	"context"
	"errors"
	"net/http"
)

// ErrNoData means Prometheus answered, but had no usable number.
var ErrNoData = errors.New("prometheus returned no data")

// Client talks to a Prometheus server.
type Client struct {
	BaseURL string // for example http://localhost:9090
	HTTP    *http.Client
}

// Query runs an instant query and returns the first result.
//
// Prometheus answers GET /api/v1/query?query=... with:
//
//	{"status":"success","data":{"resultType":"vector",
//	 "result":[{"metric":{},"value":[1700000000,"0.25"]}]}}
//
// Note that the number is a string inside a mixed array.
func (c Client) Query(ctx context.Context, promQL string) (float64, error) {
	// TODO:
	// 1. Escape promQL with url.QueryEscape.
	// 2. Build the request with http.NewRequestWithContext.
	// 3. Send it, then defer resp.Body.Close().
	// 4. Return an error if the status code is not 200.
	// 5. Decode the JSON and convert the string with strconv.ParseFloat.
	// 6. Return ErrNoData for an empty result or NaN (0/0 gives NaN).
	return 0, errors.New("not implemented")
}
