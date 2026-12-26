// Package day4: interfaces and fakes.
package day4

import "errors"

// ErrNoData means a version served no requests.
var ErrNoData = errors.New("no requests in the window")

// Health describes one version over a time window.
type Health struct {
	Requests int
	Errors   int
}

// MetricsSource is anything that can report health. Phase 4 will have a
// real Prometheus version; tests use FakeSource.
type MetricsSource interface {
	Health(version string) (Health, error)
}

// FakeSource returns prepared data. If Err is set, it always returns Err.
type FakeSource struct {
	Data map[string]Health
	Err  error
}

// This line makes the compiler check that FakeSource fits the interface.
var _ MetricsSource = FakeSource{}

// Health returns the prepared data for version.
func (f FakeSource) Health(version string) (Health, error) {
	// TODO
	return Health{}, nil
}

// ErrorRateIncrease returns the canary error rate minus the stable error
// rate, in percentage points. It returns an error if the source fails,
// and ErrNoData if either version served no requests.
func ErrorRateIncrease(src MetricsSource) (float64, error) {
	// TODO: ask src for "stable" and "canary". Never ignore an error.
	return 0, nil
}
