// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package sendpace spreads large sends over time. The game datagrams of every match leave through the same connection as
// they do: a megabyte handed over at once waits in the buffers on the way out, and every player's ping jumps with it (#647).
package sendpace

import (
	"context"
	"sync"
	"time"
)

// Slice is the most to write in one turn.
const Slice = 16 << 10

// least is the shortest wait taken: a shorter one is sent early and made up for in the next, as a timer is not that fine.
const least = 5 * time.Millisecond

// Pace is a rate that several senders share. A sender reserves its bytes and waits for its turn, so the senders with
// something to send take turns.
type Pace struct {
	rate float64 // bytes a second
	mu   sync.Mutex
	free time.Time // when the bytes reserved so far have gone
}

// New is a pace of rate bytes a second.
func New(rate float64) *Pace { return &Pace{rate: rate} }

// Wait takes n bytes and waits until they may go, or until ctx ends.
func (p *Pace) Wait(ctx context.Context, n int) {
	wait := p.reserve(n, time.Now())
	if wait < least {
		return
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
	}
}

// reserve takes n bytes at now and returns how long to wait before sending them.
func (p *Pace) reserve(n int, now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.free.Before(now) {
		p.free = now
	}
	wait := p.free.Sub(now)
	p.free = p.free.Add(time.Duration(float64(n) / p.rate * float64(time.Second)))
	return wait
}
