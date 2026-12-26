package day4

import (
	"errors"
	"testing"
)

func TestErrorRateIncrease(t *testing.T) {
	src := FakeSource{Data: map[string]Health{
		"stable": {Requests: 1000, Errors: 10},
		"canary": {Requests: 100, Errors: 10},
	}}
	got, err := ErrorRateIncrease(src)
	if err != nil || got != 9 {
		t.Errorf("ErrorRateIncrease = %v, %v; want 9, nil", got, err)
	}
}

func TestErrorRateIncreaseNoData(t *testing.T) {
	src := FakeSource{Data: map[string]Health{"stable": {Requests: 1000}}}
	if _, err := ErrorRateIncrease(src); !errors.Is(err, ErrNoData) {
		t.Errorf("error = %v; want ErrNoData", err)
	}
}

func TestErrorRateIncreaseSourceDown(t *testing.T) {
	down := errors.New("prometheus is down")
	if _, err := ErrorRateIncrease(FakeSource{Err: down}); !errors.Is(err, down) {
		t.Errorf("error = %v; want it to wrap %v", err, down)
	}
}
