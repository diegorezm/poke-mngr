package pokeidle

import (
	"context"
	"sync"
	"time"
)

const (
	wsMaxPerMinute = 45
	wsMinSpacing   = 350 * time.Millisecond
)

// wsRateLimiter enforces the PokéIdle server's ~45 msgs/min shared budget per account
// with 350ms pacing for regular automation frames, while letting urgent frames
// (sniper buys, captures, user bridge actions) bypass pacing and only record their slot.
type wsRateLimiter struct {
	mu        sync.Mutex
	sends     []time.Time
	lastSend  time.Time
	slowUntil time.Time
}

func newWSRateLimiter() *wsRateLimiter {
	return &wsRateLimiter{
		sends: make([]time.Time, 0, wsMaxPerMinute+8),
	}
}

func (rl *wsRateLimiter) pruneLocked(now time.Time) {
	cutoff := now.Add(-60 * time.Second)
	i := 0
	for i < len(rl.sends) && rl.sends[i].Before(cutoff) {
		i++
	}
	if i > 0 {
		rl.sends = append(rl.sends[:0], rl.sends[i:]...)
	}
}

// RecordUrgent registers an immediate send (bridge / sniper / ball.throw) so regular
// automation messages accurately account for the shared 45/min budget.
func (rl *wsRateLimiter) RecordUrgent() {
	now := time.Now()
	rl.mu.Lock()
	rl.pruneLocked(now)
	rl.sends = append(rl.sends, now)
	rl.lastSend = now
	rl.mu.Unlock()
}

// NotifyThrottle backs off regular automation frames briefly when the server warns about bursts.
func (rl *wsRateLimiter) NotifyThrottle(d time.Duration) {
	if d <= 0 {
		d = 5 * time.Second
	}
	until := time.Now().Add(d)
	rl.mu.Lock()
	if until.After(rl.slowUntil) {
		rl.slowUntil = until
	}
	rl.mu.Unlock()
}

// Wait blocks until a regular automation frame can be sent within the 45/min + 350ms limits.
func (rl *wsRateLimiter) Wait(ctx context.Context) error {
	for {
		now := time.Now()
		rl.mu.Lock()
		rl.pruneLocked(now)

		var wait time.Duration
		if now.Before(rl.slowUntil) {
			wait = rl.slowUntil.Sub(now)
		} else if len(rl.sends) >= wsMaxPerMinute {
			wait = rl.sends[0].Add(60500 * time.Millisecond).Sub(now)
			if wait < 400*time.Millisecond {
				wait = 400 * time.Millisecond
			}
		} else if !rl.lastSend.IsZero() {
			since := now.Sub(rl.lastSend)
			if since < wsMinSpacing {
				wait = wsMinSpacing - since
			}
		}

		if wait <= 0 {
			rl.sends = append(rl.sends, now)
			rl.lastSend = now
			rl.mu.Unlock()
			return nil
		}
		rl.mu.Unlock()

		if wait > 3*time.Second {
			wait = 3 * time.Second
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// Reset clears throttle state on reconnect.
func (rl *wsRateLimiter) Reset() {
	rl.mu.Lock()
	rl.sends = rl.sends[:0]
	rl.lastSend = time.Time{}
	rl.slowUntil = time.Time{}
	rl.mu.Unlock()
}
