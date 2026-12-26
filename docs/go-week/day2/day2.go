// Package day2: structs, slices and maps.
package day2

import "time"

// Step is one stage of a gradual release.
type Step struct {
	Weight int           // percentage of traffic sent to the new version
	Wait   time.Duration // how long to stay here before moving on
}

// NextStep returns the step after index current.
// It returns false when current is already the last step.
// Use current = -1 to ask for the first step.
func NextStep(steps []Step, current int) (Step, bool) {
	// TODO: check the index before you use it; Go panics on a bad index.
	return Step{}, false
}

// CountByVersion counts how many requests each version served.
// Example: ["stable", "canary", "stable"] gives stable=2, canary=1.
func CountByVersion(versions []string) map[string]int {
	// TODO: create the map with make before writing to it.
	return nil
}
