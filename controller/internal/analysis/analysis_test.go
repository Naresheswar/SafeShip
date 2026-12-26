package analysis

import (
	"math"
	"testing"
)

func TestDecide(t *testing.T) {
	limits := Limits{MinRequests: 100, MaxErrorRatePercent: 5, MaxErrorRateIncreasePoints: 3, MaxP95Ms: 500, MaxP95IncreasePercent: 50}
	stable := &Health{Requests: 1000, Errors: 0, P95Ms: 100}
	tests := []struct {
		name   string
		stable *Health
		canary Health
		want   Result
	}{
		{"healthy", stable, Health{100, 0, 100}, Pass},
		{"exactly at the limits", stable, Health{100, 3, 150}, Pass},
		{"10% errors", stable, Health{100, 10, 100}, Fail},
		{"too far above stable", stable, Health{100, 4, 100}, Fail},
		{"stable has the same errors", &Health{1000, 40, 100}, Health{100, 4, 100}, Pass},
		{"slower than stable", stable, Health{100, 0, 151}, Fail},
		{"above the absolute time limit", &Health{1000, 0, 450}, Health{100, 0, 501}, Fail},
		{"few canary requests, all failing", stable, Health{99, 99, 100}, NotEnoughData},
		{"no canary requests", stable, Health{0, 0, math.NaN()}, NotEnoughData},
		{"few stable requests", &Health{99, 0, 100}, Health{100, 0, 100}, NotEnoughData},
		{"no canary p95", stable, Health{100, 0, math.NaN()}, NotEnoughData},
		{"no stable p95", &Health{1000, 0, math.NaN()}, Health{100, 0, 100}, NotEnoughData},
		{"full traffic, healthy", nil, Health{100, 5, 500}, Pass},
		{"full traffic, errors", nil, Health{100, 6, 100}, Fail},
		{"full traffic, slow", nil, Health{100, 0, 501}, Fail},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, reason := Decide(tt.stable, tt.canary, limits)
			if got != tt.want {
				t.Errorf("Decide = %s (%s); want %s", got, reason, tt.want)
			}
			if reason == "" {
				t.Error("reason is empty")
			}
		})
	}
}
