// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"sync"
	"time"
)

// maxKeys is how many keys the counters hold at most (a source's or a name's starts, failures and lock). An exchange
// is let in only with room for its two start keys and the four keys a failed proof of it may add (reserve), besides what
// the exchanges under way may add: so a failed proof is always counted and locks, and the counters never pass maxKeys.
// Near it they drop the keys with nothing in the window, and while there is still no room every start is refused.
const maxKeys = 4096

// reserve is the keys a failed proof may add: the failures and the locks of its source and of its name.
const reserve = 4

// sourceFailureShare is how many times a name's failures a source may have before it is locked: a tunnel or a NAT brings
// multiple players in from one source address, so locking the source at a single account's failure threshold would lock
// out unrelated players and sign-ups sharing that address. A name still locks at failuresToLock, so one account's guesses
// stop there.
const sourceFailureShare = 5

// limits counts sign-in starts per source address and per account name in a sliding window, exchanges in progress
// per source, and failed proofs per source and per name; too many failures lock that source or name out for a while.
// Unknown names are counted exactly like known ones.
type limits struct {
	mu                  sync.Mutex
	now                 func() time.Time
	window              time.Duration
	startsPerSource     int
	startsPerAccount    int
	inProgressPerSource int
	failuresToLock      int
	lockout             time.Duration

	starts   map[string][]time.Time // keys "s " + source and "a " + name
	failures map[string][]time.Time
	locked   map[string]time.Time
	running  map[string]int // by source
	inFlight int            // exchanges let in and not done
}

func newLimits(c Config) *limits {
	return &limits{
		now: c.Now, window: c.Window, startsPerSource: c.StartsPerSource, startsPerAccount: c.StartsPerAccount,
		inProgressPerSource: c.InProgressPerSource, failuresToLock: c.FailuresToLock, lockout: c.Lockout,
		starts: map[string][]time.Time{}, failures: map[string][]time.Time{}, locked: map[string]time.Time{},
		running: map[string]int{},
	}
}

// recent drops the times outside the window and returns what is left.
func (l *limits) recent(m map[string][]time.Time, key string, now time.Time) []time.Time {
	times := m[key]
	keep := times[:0]
	for _, t := range times {
		if now.Sub(t) < l.window {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(m, key)
		return nil
	}
	m[key] = keep
	return keep
}

func (l *limits) sweep(now time.Time) {
	if l.room() {
		return
	}
	for key := range l.starts {
		l.recent(l.starts, key, now)
	}
	for key := range l.failures {
		l.recent(l.failures, key, now)
	}
	for key, until := range l.locked {
		if !now.Before(until) {
			delete(l.locked, key)
		}
	}
	// If still full under a flood of distinct sources or usernames, evict the oldest start buckets first (and then
	// oldest failure buckets / soonest-expiring locks if needed) so legitimate players are never locked out globally.
	for !l.room() && len(l.starts) > 0 {
		l.evictOldest(l.starts)
	}
	for !l.room() && len(l.failures) > 0 {
		l.evictOldest(l.failures)
	}
	for !l.room() && len(l.locked) > maxKeys/2 {
		var soonestKey string
		var soonest time.Time
		for k, until := range l.locked {
			if soonestKey == "" || until.Before(soonest) {
				soonestKey, soonest = k, until
			}
		}
		if soonestKey == "" {
			break
		}
		delete(l.locked, soonestKey)
	}
}

func (l *limits) evictOldest(m map[string][]time.Time) {
	var oldestKey string
	var oldest time.Time
	for k, times := range m {
		var latest time.Time
		if len(times) > 0 {
			latest = times[len(times)-1]
		}
		if oldestKey == "" || latest.Before(oldest) {
			oldestKey, oldest = k, latest
		}
	}
	if oldestKey != "" {
		delete(m, oldestKey)
	}
}

func (l *limits) isLocked(key string, now time.Time) bool {
	until, ok := l.locked[key]
	if ok && !now.Before(until) {
		delete(l.locked, key)
		return false
	}
	return ok
}

// start counts the start of an exchange; false, with the reason for the log, when the source or the name is locked out
// or over its limits, or the counters have no room for it. The source's limits are met before the name is counted, so a
// source over its limits adds no name to the counters. A start that returns true must be followed by done.
func (l *limits) start(source, name string) (bool, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	s, a := "s "+source, "a "+name
	switch {
	case l.isLocked(s, now):
		return false, "the source is locked out"
	case l.running[source] >= l.inProgressPerSource:
		return false, "too many sign-ins in progress from the source"
	case !l.room():
		return false, "the counters are full"
	}
	sourceStarts := l.recent(l.starts, s, now)
	l.starts[s] = keepLast(append(sourceStarts, now), l.startsPerSource+1)
	if len(sourceStarts) >= l.startsPerSource {
		return false, "too many sign-ins from the source"
	}
	if l.isLocked(a, now) {
		return false, "the account is locked out"
	}
	accountStarts := l.recent(l.starts, a, now)
	l.starts[a] = keepLast(append(accountStarts, now), l.startsPerAccount+1)
	if len(accountStarts) >= l.startsPerAccount {
		return false, "too many sign-ins of the account"
	}
	l.running[source]++
	l.inFlight++
	return true, ""
}

// room reports whether the counters can take one more exchange: its two start keys and its reserve, with the reserve of
// each exchange under way.
func (l *limits) room() bool {
	return len(l.starts)+len(l.failures)+len(l.locked)+2+reserve*(l.inFlight+1) <= maxKeys
}

func (l *limits) done(source string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running[source] <= 0 {
		return
	}
	l.inFlight--
	if l.running[source]--; l.running[source] <= 0 {
		delete(l.running, source)
	}
}

// failed counts a failed proof and returns how many the source or the name (whichever has more) has had in the window;
// at its limit each is locked out: the name at failuresToLock, the source at sourceFailureShare times that.
func (l *limits) failed(source, name string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	worst := 0
	for _, k := range []struct {
		key   string
		limit int
	}{{"s " + source, l.failuresToLock * sourceFailureShare}, {"a " + name, l.failuresToLock}} {
		times := keepLast(append(l.recent(l.failures, k.key, now), now), k.limit+1)
		l.failures[k.key] = times
		if len(times) >= k.limit {
			l.locked[k.key] = now.Add(l.lockout)
		}
		worst = max(worst, len(times))
	}
	return worst
}

// succeeded forgets a name's failures.
func (l *limits) succeeded(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.failures, "a "+name)
}

// keepLast keeps the last n times: a key past its limit stays past it with no more than that.
func keepLast(times []time.Time, n int) []time.Time {
	if len(times) > n {
		return append(times[:0:0], times[len(times)-n:]...)
	}
	return times
}

// failureDelay is how long a refused proof waits before its answer: 250 ms after the first failure in the window,
// doubling with each one after it, at most 4 s.
func failureDelay(failures int) time.Duration {
	d := 250 * time.Millisecond
	for i := 1; i < failures && d < 4*time.Second; i++ {
		d *= 2
	}
	return min(d, 4*time.Second)
}
