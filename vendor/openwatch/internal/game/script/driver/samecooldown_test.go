// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"
	"testing"
)

// The client's re-base moves cur and last at every update and leaves the end where it was: an Ability payload after
// a re-base step is the same cooldown as before it, so no owner delta carries it again; a new rate, new flags or another end
// is a change.
func TestSameCooldownIsTheClientsEndNotItsReBasedValues(t *testing.T) {
	payload := func(cur float64, flags, last int, rate float64) []PayloadItem {
		return []PayloadItem{{Name: "cur", Value: cur}, {Name: "flags", Value: flags}, {Name: "last", Value: last}, {Name: "rate", Value: rate}}
	}
	// the re-base of one 16 ms step at rate 1 (cur in seconds), in float32 as the client does it
	rebased := func(cur float64, ms int, rate float64) float64 {
		return math.Max(0, float64(float32(cur-float64(float32(float32(float32(ms)*0.001)*float32(rate))))))
	}
	start := payload(6, 0, 1000, 1)
	cur, last := 6.0, 1000
	for step := 0; step < 400 && cur > 0; step++ {
		ms := min(16, max(1, 7000-last)) // the end timer falls on the end (round(left / rate * 1000) ms, at least 1): a few ulps left go 1 ms later
		cur, last = rebased(cur, ms, 1), last+ms
		if !SameCooldown(start, payload(cur, 0, last, 1)) {
			t.Fatalf("step %d: cur %v last %d differs from the cooldown it re-based", step, cur, last)
		}
	}
	if cur != 0 {
		t.Fatalf("the cooldown did not run out: %v left", cur)
	}
	cases := []struct {
		name string
		b    []PayloadItem
		same bool
	}{
		{"the end moved by 2 ms", payload(6, 0, 1002, 1), false},
		{"another rate", payload(3, 0, 4000, 2), false},
		{"other flags", payload(6, 1, 1000, 1), false},
		{"ran out at another time", payload(0, 0, 5000, 1), false},
		{"ran out at the end", payload(0, 0, 7000, 1), true},
	}
	for _, c := range cases {
		if got := SameCooldown(start, c.b); got != c.same {
			t.Errorf("%s: same %v, want %v", c.name, got, c.same)
		}
	}
	if !SameCooldown(payload(0, 0, 10, 1), payload(0, 0, 900, 3)) {
		t.Error("two payloads with no cooldown left differ")
	}
	still := payload(2, 0, 1000, 0)
	if SameCooldown(still, payload(2, 0, 1500, 0)) != true || SameCooldown(still, payload(1.5, 0, 1000, 0)) {
		t.Error("a cooldown standing still (rate 0) is not compared by cur")
	}
	if !sameState(&StateInfo{Class: abilityClass, Active: true, Payload: start}, &StateInfo{Class: abilityClass, Active: true, Payload: payload(5, 0, 2000, 1)}) {
		t.Error("sameState compares an Ability by value")
	}
}
