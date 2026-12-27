package analysis

import (
	"fmt"
	"math"
)

// BudgetLimits describe a Service Level Objective (SLO) and how fast its error
// budget may be used. An SLO of 99.5% allows 0.5% of requests to fail. A burn
// rate of 1 uses exactly that budget; 6 uses it six times too fast.
type BudgetLimits struct {
	MinRequests float64
	SLOPercent  float64
	MaxBurnRate float64
}

// BurnRate says how fast h uses the error budget.
func BurnRate(h Health, sloPercent float64) float64 {
	return h.ErrorRatePercent() / (100 - sloPercent)
}

// DecideBudget fails only when the budget burns too fast over the whole window
// and also over its most recent part. The long window ignores short spikes. The
// recent one stops a problem that is already over from causing a rollback.
func DecideBudget(whole, recent Health, limits BudgetLimits) (Result, string) {
	if whole.Requests < limits.MinRequests || recent.Requests < 1 {
		return NotEnoughData, fmt.Sprintf("canary served %.0f of %.0f required requests", whole.Requests, limits.MinRequests)
	}
	w, r := BurnRate(whole, limits.SLOPercent), BurnRate(recent, limits.SLOPercent)
	if w > limits.MaxBurnRate && r > limits.MaxBurnRate {
		return Fail, fmt.Sprintf("the error budget burns %.1f times too fast (limit %.1f)", w, limits.MaxBurnRate)
	}
	return Pass, fmt.Sprintf("error budget burn rate is %.1f", w)
}

// StatisticalLimits configure the statistical check.
type StatisticalLimits struct {
	MinRequests float64 // needed to pass, but not to fail
	// FalseAlarmRate is the highest accepted chance of rejecting a good release,
	// over all checks together. 0.05 means 5%.
	FalseAlarmRate float64
	// Tolerance is how many times the stable error rate is still acceptable.
	Tolerance float64
}

// DecideStatistical asks: if the canary were no worse than the tolerance allows,
// how surprising would its number of errors be?
//
// Mix the errors of both versions together. If the versions are equally good and
// the canary served 10% of the requests, it should own about 10% of the errors.
// The binomial distribution gives the exact chance that it owns this many or
// more, also for small samples. A tiny chance means that luck is no explanation.
//
// Looking many times gives luck many chances. So check number n (from 1) may only
// use a share of the false alarm rate, and all shares add up to the full rate.
func DecideStatistical(stable, canary Health, check int, limits StatisticalLimits) (Result, string) {
	if canary.Requests < 1 || stable.Requests < 1 {
		return NotEnoughData, "one version has no requests yet"
	}
	weight := limits.Tolerance * canary.Requests
	chance := binomialTail(round(canary.Errors), round(canary.Errors)+round(stable.Errors), weight/(weight+stable.Requests))
	allowed := limits.FalseAlarmRate * 6 / (math.Pi * math.Pi * float64(check) * float64(check))
	if chance < allowed {
		return Fail, fmt.Sprintf("error rate %.1f%% against %.1f%% for stable is not explained by luck (chance %.2g)",
			canary.ErrorRatePercent(), stable.ErrorRatePercent(), chance)
	}
	if canary.Requests < limits.MinRequests {
		return NotEnoughData, fmt.Sprintf("canary served %.0f of %.0f required requests", canary.Requests, limits.MinRequests)
	}
	return Pass, fmt.Sprintf("no sign of a worse error rate (chance %.2g)", chance)
}

func round(x float64) int { return int(math.Round(x)) }

// binomialTail is the chance of k or more successes in n tries.
func binomialTail(k, n int, p float64) float64 {
	if k <= 0 {
		return 1
	}
	logFactorial := func(x int) float64 { v, _ := math.Lgamma(float64(x) + 1); return v }
	sum := 0.0
	for i := k; i <= n; i++ {
		sum += math.Exp(logFactorial(n) - logFactorial(i) - logFactorial(n-i) + float64(i)*math.Log(p) + float64(n-i)*math.Log1p(-p))
	}
	return min(sum, 1)
}
