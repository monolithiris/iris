// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import "testing"

// Catches: a soft limit under the live heap once many heroes' graphs are loaded (w158: GC 200+ times/10 s, ticks 5 -> 270 ms).
func TestGCLimitSitsAboveAllHeroesLoaded(t *testing.T) {
	const base, perHero, heroes = 700 << 20, 20 << 20, 45
	if gameMemoryLimit < 2*(base+perHero*heroes) {
		t.Fatalf("limit %d MiB under twice the heap with every hero loaded", gameMemoryLimit>>20)
	}
}

// A choice over the machine's memory is told apart, a machine reporting a little under its size counting as that size.
func TestAChoiceOverTheMachineIsTold(t *testing.T) {
	const gb = 1 << 30
	cases := []struct {
		chosen   int
		physical uint64
		want     bool
	}{
		{0, 8 * gb, false},      // automatic
		{8, 8 * gb, false},      // all of it
		{8, 8*gb - gb/5, false}, // a machine of 8 reporting 7.8
		{9, 8*gb - gb/5, true},  // over that
		{64, 8 * gb, true},      // far over
		{64, 0, false},          // not known
	}
	for _, c := range cases {
		if got := overMachine(c.chosen, c.physical); got != c.want {
			t.Errorf("--max-ram %d on %d bytes: %v, want %v", c.chosen, c.physical, got, c.want)
		}
	}
}

// The limit is what the host chose, whatever the machine has, or half of the machine's within its bounds, or nine tenths of a
// container's limit when that is less.
func TestTheMemoryLimitFollowsTheHostOrTheMachine(t *testing.T) {
	const gb = 1 << 30
	cases := []struct {
		chosen              int
		physical, container uint64
		want                int64
	}{
		{0, 0, 0, 8 * gb},        // not known
		{0, 2 * gb, 0, 2 * gb},   // little: the least
		{0, 4 * gb, 0, 2 * gb},   // half
		{0, 8 * gb, 0, 4 * gb},   // half
		{0, 16 * gb, 0, 8 * gb},  // half
		{0, 64 * gb, 0, 32 * gb}, // half
		{32, 64 * gb, 0, 32 * gb},
		{6, 8 * gb, 0, 6 * gb},
		{0, 64 * gb, 10 * gb, 9 * gb},  // a container's: nine tenths
		{0, 64 * gb, 60 * gb, 32 * gb}, // a container over half the machine: half the machine
		{0, 0, 10 * gb, 9 * gb},        // only the container's known
		{0, 64 * gb, 1 * gb, 2 * gb},   // a tiny container: the least
		{12, 64 * gb, 4 * gb, 12 * gb}, // the host's choice
	}
	for _, c := range cases {
		if got := memoryLimit(c.chosen, c.physical, c.container); got != c.want {
			t.Errorf("--max-ram %d on %d GB, container %d GB: %v GB, want %v", c.chosen, c.physical/gb, c.container/gb, float64(got)/gb, float64(c.want)/gb)
		}
	}
}
