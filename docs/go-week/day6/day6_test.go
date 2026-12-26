package day6

import (
	"context"
	"testing"
	"time"
)

func TestWatchSendsResults(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	results := Watch(ctx, time.Millisecond, func() string { return "pass" })
	for range 3 {
		select {
		case got := <-results:
			if got != "pass" {
				t.Fatalf("result = %q; want pass", got)
			}
		case <-time.After(time.Second):
			t.Fatal("no result within 1 second")
		}
	}
}

func TestWatchStopsWhenNobodyReads(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	checked := make(chan struct{}, 1)
	results := Watch(ctx, time.Millisecond, func() string {
		select {
		case checked <- struct{}{}:
		default:
		}
		return "pass"
	})
	select {
	case <-checked:
	case <-time.After(time.Second):
		t.Fatal("check was not called within 1 second")
	}

	cancel()
	time.Sleep(100 * time.Millisecond) // give the goroutine time to stop

	select {
	case _, open := <-results:
		if open {
			t.Error("goroutine was still trying to send after cancel")
		}
	case <-time.After(time.Second):
		t.Error("channel was not closed after cancel")
	}
}
