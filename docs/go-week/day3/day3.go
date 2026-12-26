// Package day3: errors and table tests.
package day3

import "errors"

// Callers can test for these with errors.Is.
var (
	ErrNoSteps       = errors.New("at least one step is required")
	ErrOutOfRange    = errors.New("weight must be between 1 and 100")
	ErrNotIncreasing = errors.New("weights must increase")
	ErrMustEndAt100  = errors.New("last weight must be 100")
)

// ValidateWeights checks the traffic steps of a release.
// Check in this order: empty, then each weight (range before
// increasing), then the final weight.
func ValidateWeights(weights []int) error {
	// TODO: return the matching error. Wrap it to say which step is wrong:
	// fmt.Errorf("step %d: %w", i, ErrOutOfRange)
	return nil
}
