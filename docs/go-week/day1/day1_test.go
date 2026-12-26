package day1

import "testing"

func TestErrorRate(t *testing.T) {
	got, ok := ErrorRate(1, 8)
	if !ok || got != 12.5 {
		t.Errorf("ErrorRate(1, 8) = %v, %v; want 12.5, true", got, ok)
	}
}

func TestErrorRateNoErrors(t *testing.T) {
	got, ok := ErrorRate(0, 100)
	if !ok || got != 0 {
		t.Errorf("ErrorRate(0, 100) = %v, %v; want 0, true", got, ok)
	}
}

func TestErrorRateNoTraffic(t *testing.T) {
	if _, ok := ErrorRate(0, 0); ok {
		t.Error("ErrorRate(0, 0) reported ok; want false because there was no traffic")
	}
}
