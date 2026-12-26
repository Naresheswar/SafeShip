// Package day7: a small SafeShip without Kubernetes.
package day7

// Result is the outcome of one health decision.
type Result string

const (
	Pass          Result = "Pass"
	Fail          Result = "Fail"
	NotEnoughData Result = "NotEnoughData"
)

// Health describes one version over a time window.
type Health struct {
	Requests int
	Errors   int
	P95Ms    float64
}

// Limits says what counts as healthy. A value equal to a limit is allowed.
type Limits struct {
	MinRequests          int
	MaxErrorRate         float64 // percent
	MaxErrorRateIncrease float64 // percentage points above stable
	MaxP95Ms             float64
	MaxP95Ratio          float64 // canary p95 divided by stable p95
}

// Decide compares the canary with stable. stable is nil at the 100% step,
// where it gets no traffic, so only the absolute limits apply there.
//
// Return NotEnoughData first if either version is below MinRequests.
// Always give a reason that a person can understand.
func Decide(stable *Health, canary Health, limits Limits) (Result, string) {
	// TODO
	return "", ""
}

// Outcome is how a simulated release ended.
type Outcome struct {
	Promoted   bool
	LastWeight int // canary weight when the release ended
	Reason     string
}

// Observe returns health for a canary weight. attempt starts at 1.
type Observe func(weight, attempt int) (stable *Health, canary Health)

// Simulate walks through weights and decides at each one.
// Pass moves on, Fail stops the release, and NotEnoughData tries again
// up to maxAttempts times and then stops the release.
func Simulate(weights []int, observe Observe, limits Limits, maxAttempts int) Outcome {
	// TODO
	return Outcome{}
}
