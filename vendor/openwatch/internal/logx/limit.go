// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package logx

import "sync"

// limiterKeys is how many different things a Limiter counts at once; a new one past that starts every count again.
const limiterKeys = 256

// Limiter lets a line that a peer can repeat without end through the first time and then at each power of two,
// counted by what repeats, so that the repeats cannot fill the log. The zero Limiter is ready for use.
type Limiter struct {
	mu     sync.Mutex
	counts map[string]uint64
}

// Hit counts one more of key and returns the count when a line is due (1, 2, 4, 8, ...), else 0.
func (l *Limiter) Hit(key string) uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.counts[key]; !ok && (l.counts == nil || len(l.counts) >= limiterKeys) {
		l.counts = map[string]uint64{}
	}
	l.counts[key]++
	n := l.counts[key]
	if n&(n-1) != 0 {
		return 0
	}
	return n
}
