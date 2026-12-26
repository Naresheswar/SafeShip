package day7

import "testing"

var limits = Limits{
	MinRequests:          100,
	MaxErrorRate:         5,
	MaxErrorRateIncrease: 2,
	MaxP95Ms:             500,
	MaxP95Ratio:          1.5,
}

func TestDecide(t *testing.T) {
	stable := &Health{Requests: 1000, Errors: 0, P95Ms: 100}
	tests := []struct {
		name   string
		stable *Health
		canary Health
		want   Result
	}{
		{"healthy", stable, Health{100, 0, 110}, Pass},
		{"exactly at the limits", stable, Health{100, 2, 150}, Pass},
		{"10% errors", stable, Health{100, 10, 100}, Fail},
		{"errors too far above stable", stable, Health{100, 4, 100}, Fail},
		{"much slower than stable", stable, Health{100, 0, 200}, Fail},
		{"slower than the absolute limit", &Health{1000, 0, 450}, Health{100, 0, 600}, Fail},
		{"too few canary requests", stable, Health{99, 99, 100}, NotEnoughData},
		{"too few stable requests", &Health{5, 0, 100}, Health{100, 0, 100}, NotEnoughData},
		{"100% step, healthy", nil, Health{100, 4, 400}, Pass},
		{"100% step, errors", nil, Health{100, 10, 100}, Fail},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, reason := Decide(tt.stable, tt.canary, limits)
			if got != tt.want {
				t.Errorf("Decide = %q (%s); want %q", got, reason, tt.want)
			}
			if reason == "" {
				t.Error("reason is empty")
			}
		})
	}
}

var weights = []int{5, 25, 50, 100}

// observeWith builds an Observe where stable is always healthy.
func observeWith(canary func(weight, attempt int) Health) Observe {
	return func(weight, attempt int) (*Health, Health) {
		if weight == 100 {
			return nil, canary(weight, attempt)
		}
		return &Health{1000, 0, 100}, canary(weight, attempt)
	}
}

func TestSimulateHealthy(t *testing.T) {
	got := Simulate(weights, observeWith(func(_, _ int) Health {
		return Health{200, 0, 100}
	}), limits, 3)
	if !got.Promoted || got.LastWeight != 100 {
		t.Errorf("Simulate = %+v; want promoted at 100", got)
	}
}

func TestSimulateFaultUnderLoad(t *testing.T) {
	got := Simulate(weights, observeWith(func(weight, _ int) Health {
		if weight >= 50 {
			return Health{200, 40, 100}
		}
		return Health{200, 0, 100}
	}), limits, 3)
	if got.Promoted || got.LastWeight != 50 || got.Reason == "" {
		t.Errorf("Simulate = %+v; want stopped at 50 with a reason", got)
	}
}

func TestSimulateWaitsForData(t *testing.T) {
	got := Simulate(weights, observeWith(func(_, attempt int) Health {
		return Health{attempt * 50, 0, 100} // enough on the second attempt
	}), limits, 3)
	if !got.Promoted {
		t.Errorf("Simulate = %+v; want promoted after waiting", got)
	}
}

func TestSimulateNeverEnoughData(t *testing.T) {
	calls := 0
	got := Simulate(weights, observeWith(func(_, _ int) Health {
		calls++
		return Health{1, 0, 100}
	}), limits, 3)
	if got.Promoted || got.LastWeight != 5 || calls != 3 {
		t.Errorf("Simulate = %+v after %d checks; want stopped at 5 after 3", got, calls)
	}
}
