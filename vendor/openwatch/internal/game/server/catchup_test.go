// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"openwatch/internal/logx"
)

// TestCatchUpTickRunsTheMissedTicks: after a stall, catchUpTick leaves the next tick in the past (the loop runs the missed ones
// back to back, so the mode graph's timers keep real time) and skips only what is past maxCatchUp; nextTickAfter skips them all.
func TestCatchUpTickRunsTheMissedTicks(t *testing.T) {
	iv := 16 * time.Millisecond
	due := time.Unix(1000, 0)
	now := due.Add(61*iv + iv/2) // a 0.98 s stall: 61 ticks fell behind
	skipNext, skipped := nextTickAfter(due, now, iv)
	if skipped != 61 || skipNext.Before(now) {
		t.Fatalf("nextTickAfter: next %v skipped %d", skipNext.Sub(due), skipped)
	}
	next, missed := catchUpTick(due, now, iv)
	if missed != 0 || next != due.Add(iv) {
		t.Fatalf("catchUpTick: next %v missed %d, want the tick after due and none skipped", next.Sub(due), missed)
	}
	// the loop: every turn runs one tick while next is not after now
	ran := 0
	for !now.Before(next) {
		ran++
		next, missed = catchUpTick(next, now, iv)
		if missed != 0 {
			t.Fatalf("turn %d skipped %d", ran, missed)
		}
	}
	if ran != 61 {
		t.Fatalf("ran %d ticks to catch up, want 61", ran)
	}
	// a stall past maxCatchUp skips the rest
	long := due.Add(time.Duration(maxCatchUp+40)*iv + iv/2)
	if _, missed := catchUpTick(due, long, iv); missed != 40 {
		t.Fatalf("a %d-tick stall skipped %d, want %d", maxCatchUp+40, missed, 40)
	}
}

// TestThePrioritySwitchSetsTheClassOnceAndPutsItBack: EnvPriority above sets the ABOVE_NORMAL class once, not every second; ""
// after it puts NORMAL back; a value it cannot read, or a system with no classes, is said in the log and not tried again.
func TestThePrioritySwitchSetsTheClassOnceAndPutsItBack(t *testing.T) {
	var out bytes.Buffer
	log := logx.New(&out)
	value, classes := "", []uint32{}
	set := func(c uint32) error { classes = append(classes, c); return nil }
	applied := ""
	for _, v := range []string{"", "above", "above", "", "", "fast", "fast", "high"} {
		value = v
		applied = applyPriority(func() string { return value }, applied, set, log)
	}
	if want := []uint32{0x8000, 0x20, 0x80}; !slices.Equal(classes, want) {
		t.Fatalf("classes set %#x, want %#x", classes, want)
	}
	if n := strings.Count(out.String(), "is not a priority"); n != 1 {
		t.Fatalf("the unreadable value was said %d times, want 1:\n%s", n, out.String())
	}
	if applyPriority(nil, "high", set, log) != "high" || len(classes) != 3 {
		t.Fatal("no switches (nil) changed the class")
	}
	if applyPriority(func() string { return "above" }, "", func(uint32) error { return errors.New("no") }, log) != "above" ||
		!strings.Contains(out.String(), "could not be set") {
		t.Fatal("a failed set was not said, or is tried again")
	}
}
