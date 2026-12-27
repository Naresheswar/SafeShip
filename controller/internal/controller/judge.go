package controller

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"safeship.dev/controller/api/v1alpha1"
	"safeship.dev/controller/internal/analysis"
)

// judge applies the chosen method. An error means that metrics are unavailable.
func (r *SafeReleaseReconciler) judge(ctx context.Context, sr *v1alpha1.SafeRelease, stable *analysis.Health, canary analysis.Health, at time.Time) (analysis.Result, string, error) {
	a, st := sr.Spec.Analysis, &sr.Status
	var result analysis.Result
	var reason string

	switch {
	case a.Method == v1alpha1.MethodErrorBudget:
		slo, err := strconv.ParseFloat(a.SLOPercent, 64)
		if err != nil {
			return "", "", fmt.Errorf("reading sloPercent: %w", err)
		}
		// The recent window must also start after this release got traffic.
		short := min(max(a.Window.Duration/3, minWindow), at.Sub(st.TrafficStartedAt.Time))
		recent, err := r.Metrics.Health(ctx, sr.Namespace, canaryKey(sr).Name, short, at)
		if err != nil {
			return "", "", err
		}
		result, reason = analysis.DecideBudget(canary, recent, analysis.BudgetLimits{
			MinRequests: float64(a.MinRequests), SLOPercent: slo, MaxBurnRate: float64(a.MaxBurnRate)})

	case a.Method == v1alpha1.MethodStatistical && stable != nil:
		// Count everything since the step began. Overlapping windows would count
		// the same requests several times, which the test does not allow.
		sinceStep := at.Sub(st.StepStartedAt.Time)
		if sinceStep < minWindow {
			return analysis.NotEnoughData, "the step has just started", nil
		}
		c, err := r.Metrics.Health(ctx, sr.Namespace, canaryKey(sr).Name, sinceStep, at)
		if err != nil {
			return "", "", err
		}
		s, err := r.Metrics.Health(ctx, sr.Namespace, stableKey(sr).Name, sinceStep, at)
		if err != nil {
			return "", "", err
		}
		result, reason = analysis.DecideStatistical(s, c, int(st.StepChecks)+1, analysis.StatisticalLimits{
			MinRequests: float64(a.MinRequests), FalseAlarmRate: float64(a.FalseAlarmPercent) / 100, Tolerance: float64(a.MaxErrorRatio)})

	default: // also Statistical at 100%, where there is no stable traffic to compare with
		result, reason = analysis.Decide(stable, canary, limits(a))
		return result, reason, nil
	}

	if result != analysis.Pass {
		return result, reason, nil
	}
	// Errors are fine. Now check only the response time.
	timeOnly := limits(a)
	timeOnly.MaxErrorRatePercent, timeOnly.MaxErrorRateIncreasePoints = 100, 100
	if timeResult, timeReason := analysis.Decide(stable, canary, timeOnly); timeResult != analysis.Pass {
		return timeResult, timeReason, nil
	}
	return result, reason, nil
}
