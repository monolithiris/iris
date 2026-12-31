// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package replays

import (
	"crypto/rand"
	"math"
	"strings"
	"sync"
	"time"
)

// CodeLength is a link code's length: 6, which the client's Import box takes (MEASURED: a typed ABC123 arrived whole in
// 51904 +0x78). 30 letters, so about 29 bits: guessing is held off by the lookup limit (Lookups), not by the length alone.
const CodeLength = 6

// codeAlphabet omits 0/O, 1/I/L (folded by client input normalization) and Q (visually close to G in the UI font).
const codeAlphabet = "ABCDEFGHJKMNPRSTUVWXYZ23456789"

// NormalCode is a typed code as the client should get it back: trimmed, upper case.
func NormalCode(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }

// codeKey is how the store keys a code: NormalCode with the characters the alphabet leaves out folded to the letter they
// stand for or are misread as. A new code never holds them, so the folding cannot make two codes one.
func codeKey(code string) string { return lookalikes.Replace(NormalCode(code)) }

var lookalikes = strings.NewReplacer("Q", "G", "O", "D", "0", "D", "I", "L", "1", "L")

// newCode draws a code from the alphabet, each letter as likely as any other.
func newCode() (string, error) {
	out := make([]byte, 0, CodeLength)
	limit := 256 - 256%len(codeAlphabet)
	var b [16]byte
	for len(out) < CodeLength {
		if _, err := rand.Read(b[:]); err != nil {
			return "", err
		}
		for _, c := range b {
			if int(c) < limit && len(out) < CodeLength {
				out = append(out, codeAlphabet[int(c)%len(codeAlphabet)])
			}
		}
	}
	return string(out), nil
}

// The code lookup bounds: each account and each client address gets LookupsPerMinute lookups, and MissesPerHour misses in
// an hour block its lookups for the rest of that hour. With a thousand live codes a guesser at the bound finds one in about
// half a million tries; the miss block holds it to MissesPerHour an hour.
const (
	LookupsPerMinute = 10
	MissesPerHour    = 20
	// lookupKeys bounds the keys counted at once; past it a new key is refused until windows run out (count).
	lookupKeys = 4096
)

// Lookups bounds the code lookups of the Import box, per key (an account, a client address). The zero value is not ready:
// use NewLookups. Safe for use by several goroutines.
type Lookups struct {
	mu      sync.Mutex
	tries   map[string]window
	misses  map[string]window
	blocked map[string]time.Time
}

type window struct {
	start time.Time
	n     int
}

// NewLookups is a Lookups with no lookup counted.
func NewLookups() *Lookups {
	return &Lookups{tries: map[string]window{}, misses: map[string]window{}, blocked: map[string]time.Time{}}
}

// count adds one to key's window of length d in m and reports the count in it. A table full of windows still open takes no new
// key: that key counts as over every bound (full), so a flood of keys never wipes the counts a key already has.
func count(m map[string]window, key string, now time.Time, d time.Duration) int {
	w, held := m[key]
	if !held || now.Sub(w.start) >= d {
		if !held && len(m) >= lookupKeys {
			for k, old := range m {
				if now.Sub(old.start) >= d {
					delete(m, k)
				}
			}
			if len(m) >= lookupKeys {
				return full
			}
		}
		w = window{start: now}
	}
	w.n++
	m[key] = w
	return w.n
}

// full is count's answer for a key the table has no room for.
const full = math.MaxInt

// Refused counts a lookup of every key and tells why it may not be made now: "" when it may.
func (l *Lookups) Refused(keys []string, now time.Time) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		if until, ok := l.blocked[k]; ok {
			if now.Before(until) {
				return k + " is blocked after too many unknown codes"
			}
			delete(l.blocked, k)
		}
	}
	why := ""
	for _, k := range keys {
		if count(l.tries, k, now, time.Minute) > LookupsPerMinute && why == "" {
			why = k + " looked up more than the codes a minute it may"
		}
	}
	return why
}

// roomForBlock drops the blocks that have run out and reports whether a new one fits. A block in force is never given up for
// room: a key that finds the table full is not blocked, and stays held to LookupsPerMinute.
func (l *Lookups) roomForBlock(now time.Time) bool {
	if len(l.blocked) < lookupKeys {
		return true
	}
	for k, until := range l.blocked {
		if !now.Before(until) {
			delete(l.blocked, k)
		}
	}
	return len(l.blocked) < lookupKeys
}

// Missed counts a lookup of an unknown code against every key; a key past MissesPerHour is blocked for an hour. It returns
// the keys it blocked now.
func (l *Lookups) Missed(keys []string, now time.Time) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, k := range keys {
		if count(l.misses, k, now, time.Hour) > MissesPerHour {
			_, was := l.blocked[k]
			if !was && !l.roomForBlock(now) {
				continue
			}
			if !was {
				out = append(out, k)
			}
			l.blocked[k] = now.Add(time.Hour)
		}
	}
	return out
}
