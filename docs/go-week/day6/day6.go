// Package day6: goroutines, channels and select.
package day6

import (
	"context"
	"time"
)

// Watch starts a goroutine that calls check once per interval and sends
// each result on the returned channel. When ctx is cancelled, the
// goroutine stops and closes the channel, even if nobody is reading.
func Watch(ctx context.Context, interval time.Duration, check func() string) <-chan string {
	// TODO:
	// 1. Make the channel and start the goroutine.
	// 2. Inside it, defer close(channel). Create a time.NewTicker and stop it.
	// 3. Loop: select on ctx.Done() and ticker.C.
	// 4. Sending can block forever, so it needs its own select on ctx.Done().
	return nil
}
