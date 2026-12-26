package day3

import (
	"errors"
	"testing"
)

func TestValidateWeights(t *testing.T) {
	tests := []struct {
		name    string
		weights []int
		want    error
	}{
		{"valid", []int{5, 25, 50, 100}, nil},
		{"single full step", []int{100}, nil},
		{"empty", nil, ErrNoSteps},
		{"zero weight", []int{0, 100}, ErrOutOfRange},
		{"above 100", []int{5, 101}, ErrOutOfRange},
		{"goes down", []int{25, 5, 100}, ErrNotIncreasing},
		// TODO: add a case for a repeated weight.
		// TODO: add a case for steps that stop at 50.
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidateWeights(tt.weights); !errors.Is(got, tt.want) {
				t.Errorf("ValidateWeights(%v) = %v; want %v", tt.weights, got, tt.want)
			}
		})
	}
}
