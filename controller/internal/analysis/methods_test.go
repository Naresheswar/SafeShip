package analysis

import (
	"math"
	"math/rand/v2"
	"testing"
)

func TestDecideBudget(t *testing.T) {
	limits := BudgetLimits{MinRequests: 100, SLOPercent: 99.5, MaxBurnRate: 6}
	tests := []struct {
		name          string
		whole, recent Health
		want          Result
	}{
		{"within budget", Health{1000, 5, 0}, Health{300, 1, 0}, Pass},
		{"burning fast", Health{1000, 100, 0}, Health{300, 30, 0}, Fail},
		{"problem is over", Health{1000, 100, 0}, Health{300, 0, 0}, Pass},
		{"short spike", Health{1000, 10, 0}, Health{100, 10, 0}, Pass},
		{"few requests", Health{99, 99, 0}, Health{30, 30, 0}, NotEnoughData},
		{"traffic stopped", Health{1000, 100, 0}, Health{0, 0, 0}, NotEnoughData},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, reason := DecideBudget(tt.whole, tt.recent, limits); got != tt.want {
				t.Errorf("got %s (%s); want %s", got, reason, tt.want)
			}
		})
	}
}

var statistical = StatisticalLimits{MinRequests: 100, FalseAlarmRate: 0.05, Tolerance: 2}

func TestDecideStatistical(t *testing.T) {
	tests := []struct {
		name           string
		stable, canary Health
		want           Result
	}{
		{"same rate", Health{1900, 10, 0}, Health{100, 1, 0}, Pass},
		{"clearly worse", Health{1900, 10, 0}, Health{100, 10, 0}, Fail},
		{"clearly worse, small sample", Health{950, 5, 0}, Health{50, 6, 0}, Fail},
		{"one unlucky error", Health{950, 5, 0}, Health{20, 1, 0}, NotEnoughData},
		{"no errors at all", Health{1900, 0, 0}, Health{100, 0, 0}, Pass},
		{"no canary traffic", Health{1900, 0, 0}, Health{0, 0, 0}, NotEnoughData},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, reason := DecideStatistical(tt.stable, tt.canary, 1, statistical); got != tt.want {
				t.Errorf("got %s (%s); want %s", got, reason, tt.want)
			}
		})
	}
}

func TestBinomialTail(t *testing.T) {
	// Three or more heads in four fair coin flips: 5 of 16 outcomes.
	if got := binomialTail(3, 4, 0.5); math.Abs(got-5.0/16) > 1e-12 {
		t.Errorf("got %v; want %v", got, 5.0/16)
	}
	if got := binomialTail(0, 0, 0.5); got != 1 {
		t.Errorf("got %v; want 1", got)
	}
}

// simulate runs one step with 24 checks, 10 seconds apart, and reports after how
// many checks the release failed, or 0. The canary gets 5% of 50 requests per second.
func simulate(r *rand.Rand, canaryRate float64) int {
	var stable, canary Health
	add := func(h *Health, n int, rate float64) {
		for range n {
			h.Requests++
			if r.Float64() < rate {
				h.Errors++
			}
		}
	}
	for check := 1; check <= 24; check++ {
		add(&stable, 475, 0.005)
		add(&canary, 25, canaryRate)
		if result, _ := DecideStatistical(stable, canary, check, statistical); result == Fail {
			return check
		}
	}
	return 0
}

func TestStatisticalFalseAlarmsStayWithinTheLimit(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	const runs = 4000
	equal, atLimit, caught, checks := 0, 0, 0, 0
	for range runs {
		if simulate(r, 0.005) > 0 {
			equal++
		}
		if simulate(r, 0.010) > 0 { // the worst rate that is still tolerated
			atLimit++
		}
		if n := simulate(r, 0.10); n > 0 {
			caught++
			checks += n
		}
	}
	t.Logf("false alarms: %.2f%% at the same rate, %.2f%% at the tolerance; 10%% errors caught in %.1f%% of runs after %.1f checks on average",
		100*float64(equal)/runs, 100*float64(atLimit)/runs, 100*float64(caught)/runs, float64(checks)/float64(max(caught, 1)))
	if float64(atLimit)/runs > 0.05 {
		t.Error("more than 5% false alarms")
	}
	if float64(caught)/runs < 0.99 {
		t.Error("10% errors were missed too often")
	}
}
