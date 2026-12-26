package day2

import (
	"testing"
	"time"
)

var steps = []Step{{5, time.Minute}, {25, time.Minute}, {100, time.Minute}}

func TestNextStep(t *testing.T) {
	for current, want := range map[int]int{-1: 5, 0: 25, 1: 100} {
		got, ok := NextStep(steps, current)
		if !ok || got.Weight != want {
			t.Errorf("NextStep(steps, %d) = %+v, %v; want weight %d", current, got, ok, want)
		}
	}
}

func TestNextStepAtEnd(t *testing.T) {
	if got, ok := NextStep(steps, 2); ok {
		t.Errorf("NextStep after the last step = %+v, true; want false", got)
	}
	if _, ok := NextStep(nil, -1); ok {
		t.Error("NextStep with no steps returned true; want false")
	}
}

func TestCountByVersion(t *testing.T) {
	got := CountByVersion([]string{"stable", "canary", "stable"})
	if len(got) != 2 || got["stable"] != 2 || got["canary"] != 1 {
		t.Errorf("CountByVersion = %v; want map[canary:1 stable:2]", got)
	}
}
