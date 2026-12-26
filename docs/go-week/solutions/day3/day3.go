package day3

import (
	"errors"
	"fmt"
)

var (
	ErrNoSteps       = errors.New("at least one step is required")
	ErrOutOfRange    = errors.New("weight must be between 1 and 100")
	ErrNotIncreasing = errors.New("weights must increase")
	ErrMustEndAt100  = errors.New("last weight must be 100")
)

func ValidateWeights(weights []int) error {
	if len(weights) == 0 {
		return ErrNoSteps
	}
	previous := 0
	for i, w := range weights {
		if w < 1 || w > 100 {
			return fmt.Errorf("step %d: %w", i, ErrOutOfRange)
		}
		if w <= previous {
			return fmt.Errorf("step %d: %w", i, ErrNotIncreasing)
		}
		previous = w
	}
	if previous != 100 {
		return ErrMustEndAt100
	}
	return nil
}
