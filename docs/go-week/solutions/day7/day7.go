package day7

import "fmt"

type Result string

const (
	Pass          Result = "Pass"
	Fail          Result = "Fail"
	NotEnoughData Result = "NotEnoughData"
)

type Health struct {
	Requests int
	Errors   int
	P95Ms    float64
}

type Limits struct {
	MinRequests          int
	MaxErrorRate         float64
	MaxErrorRateIncrease float64
	MaxP95Ms             float64
	MaxP95Ratio          float64
}

// errorRate must only be called when Requests is above zero.
func (h Health) errorRate() float64 {
	return float64(h.Errors) * 100 / float64(h.Requests)
}

func Decide(stable *Health, canary Health, limits Limits) (Result, string) {
	minimum := max(limits.MinRequests, 1) // avoids dividing by zero
	if canary.Requests < minimum {
		return NotEnoughData, fmt.Sprintf("canary served %d of %d required requests", canary.Requests, minimum)
	}
	if stable != nil && stable.Requests < minimum {
		return NotEnoughData, fmt.Sprintf("stable served %d of %d required requests", stable.Requests, minimum)
	}

	rate := canary.errorRate()
	if rate > limits.MaxErrorRate {
		return Fail, fmt.Sprintf("canary error rate %.1f%% is above %.1f%%", rate, limits.MaxErrorRate)
	}
	if canary.P95Ms > limits.MaxP95Ms {
		return Fail, fmt.Sprintf("canary p95 %.0f ms is above %.0f ms", canary.P95Ms, limits.MaxP95Ms)
	}
	if stable == nil {
		return Pass, "canary is within the absolute limits"
	}

	if increase := rate - stable.errorRate(); increase > limits.MaxErrorRateIncrease {
		return Fail, fmt.Sprintf("canary error rate is %.1f points above stable", increase)
	}
	if canary.P95Ms > stable.P95Ms*limits.MaxP95Ratio {
		return Fail, fmt.Sprintf("canary p95 %.0f ms is more than %.1f times stable (%.0f ms)", canary.P95Ms, limits.MaxP95Ratio, stable.P95Ms)
	}
	return Pass, "canary is within all limits"
}

type Outcome struct {
	Promoted   bool
	LastWeight int
	Reason     string
}

type Observe func(weight, attempt int) (stable *Health, canary Health)

func Simulate(weights []int, observe Observe, limits Limits, maxAttempts int) Outcome {
	var last Outcome
	for _, weight := range weights {
		passed := false
		for attempt := 1; attempt <= maxAttempts && !passed; attempt++ {
			stable, canary := observe(weight, attempt)
			result, reason := Decide(stable, canary, limits)
			last = Outcome{LastWeight: weight, Reason: reason}
			if result == Fail {
				return last
			}
			passed = result == Pass
		}
		if !passed {
			return last
		}
	}
	last.Promoted = len(weights) > 0
	return last
}
