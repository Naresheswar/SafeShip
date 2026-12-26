// Package analysis decides whether a new version is healthy.
// It has no Kubernetes or network code, so every rule is easy to test.
package analysis

import (
	"fmt"
	"math"
)

// Result is the outcome of one check.
type Result string

const (
	Pass          Result = "Pass"
	Fail          Result = "Fail"
	NotEnoughData Result = "NotEnoughData"
)

// Health is what was measured for one version in a time window.
type Health struct {
	Requests float64
	Errors   float64
	P95Ms    float64
}

// ErrorRatePercent returns 0 when there were no requests.
func (h Health) ErrorRatePercent() float64 {
	if h.Requests <= 0 {
		return 0
	}
	return 100 * h.Errors / h.Requests
}

// Limits says what counts as healthy. A value equal to a limit is allowed.
type Limits struct {
	MinRequests                float64
	MaxErrorRatePercent        float64
	MaxErrorRateIncreasePoints float64
	MaxP95Ms                   float64
	MaxP95IncreasePercent      float64
}

// Decide compares the canary with stable. stable is nil at the 100% step,
// where stable gets no traffic, so only the absolute limits apply.
func Decide(stable *Health, canary Health, limits Limits) (Result, string) {
	if canary.Requests < limits.MinRequests {
		return NotEnoughData, fmt.Sprintf("canary served %.0f of %.0f required requests", canary.Requests, limits.MinRequests)
	}
	if stable != nil && stable.Requests < limits.MinRequests {
		return NotEnoughData, fmt.Sprintf("stable served %.0f of %.0f required requests", stable.Requests, limits.MinRequests)
	}
	if math.IsNaN(canary.P95Ms) || stable != nil && math.IsNaN(stable.P95Ms) {
		return NotEnoughData, "response times are not available yet"
	}

	rate := canary.ErrorRatePercent()
	if rate > limits.MaxErrorRatePercent {
		return Fail, fmt.Sprintf("error rate %.1f%% is above the limit of %.1f%%", rate, limits.MaxErrorRatePercent)
	}
	if canary.P95Ms > limits.MaxP95Ms {
		return Fail, fmt.Sprintf("p95 %.0f ms is above the limit of %.0f ms", canary.P95Ms, limits.MaxP95Ms)
	}
	if stable == nil {
		return Pass, "within the absolute limits"
	}

	if stableRate := stable.ErrorRatePercent(); rate-stableRate > limits.MaxErrorRateIncreasePoints {
		return Fail, fmt.Sprintf("error rate %.1f%% is more than %.1f points above stable (%.1f%%)",
			rate, limits.MaxErrorRateIncreasePoints, stableRate)
	}
	if canary.P95Ms > stable.P95Ms*(1+limits.MaxP95IncreasePercent/100) {
		return Fail, fmt.Sprintf("p95 %.0f ms is more than %.0f%% above stable (%.0f ms)",
			canary.P95Ms, limits.MaxP95IncreasePercent, stable.P95Ms)
	}
	return Pass, "within all limits"
}
