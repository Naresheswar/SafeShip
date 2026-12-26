package day2

import "time"

type Step struct {
	Weight int
	Wait   time.Duration
}

func NextStep(steps []Step, current int) (Step, bool) {
	next := current + 1
	if next < 0 || next >= len(steps) {
		return Step{}, false
	}
	return steps[next], true
}

func CountByVersion(versions []string) map[string]int {
	counts := make(map[string]int)
	for _, v := range versions {
		counts[v]++
	}
	return counts
}
