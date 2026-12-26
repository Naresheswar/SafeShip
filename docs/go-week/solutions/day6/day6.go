package day6

import (
	"context"
	"time"
)

func Watch(ctx context.Context, interval time.Duration, check func() string) <-chan string {
	results := make(chan string)
	go func() {
		defer close(results)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			select {
			case <-ctx.Done():
				return
			case results <- check():
			}
		}
	}()
	return results
}
