package day4

import (
	"errors"
	"fmt"
)

var ErrNoData = errors.New("no requests in the window")

type Health struct {
	Requests int
	Errors   int
}

type MetricsSource interface {
	Health(version string) (Health, error)
}

type FakeSource struct {
	Data map[string]Health
	Err  error
}

var _ MetricsSource = FakeSource{}

func (f FakeSource) Health(version string) (Health, error) {
	if f.Err != nil {
		return Health{}, f.Err
	}
	return f.Data[version], nil
}

func errorRate(src MetricsSource, version string) (float64, error) {
	h, err := src.Health(version)
	if err != nil {
		return 0, fmt.Errorf("reading %s health: %w", version, err)
	}
	if h.Requests == 0 {
		return 0, fmt.Errorf("%s: %w", version, ErrNoData)
	}
	return float64(h.Errors) * 100 / float64(h.Requests), nil
}

func ErrorRateIncrease(src MetricsSource) (float64, error) {
	stable, err := errorRate(src, "stable")
	if err != nil {
		return 0, err
	}
	canary, err := errorRate(src, "canary")
	if err != nil {
		return 0, err
	}
	return canary - stable, nil
}
