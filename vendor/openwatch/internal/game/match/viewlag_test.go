// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/world"
)

// The client poses the objects for a stepped frame at that frame's time less the view delay its command carries (lead and
// interpolation delay, ms), so the server's clock follows the command, not a constant; before a command it is the client's
// interpolation delay.
func TestTheObjectsAreSeenTheCommandsViewDelayBehindItsFrame(t *testing.T) {
	t.Parallel()
	m := &Match{tick: 500}
	m.viewLag = ReadRecordNumbers(clientconst.Default()).Interpolation
	if got, want := m.clock(), 500*world.TickSeconds-0.020; math.Abs(got-want) > 1e-12 {
		t.Fatalf("before a command the clock is %v, want the tick less the client's interpolation delay %v", got, want)
	}
	m.seeCommand(commands.Command{Frame: 498, Extra: 51}, 500)
	if got, want := m.clock(), 498*world.TickSeconds-0.051; math.Abs(got-want) > 1e-12 {
		t.Fatalf("after a command of frame 498 with a view delay of 51 ms the clock is %v, want %v", got, want)
	}
	m.seeCommand(commands.Command{Frame: 500, Extra: 20}, 500)
	if got, want := m.viewLag/world.TickSeconds, 1.25; math.Abs(got-want) > 1e-9 {
		t.Fatalf("a view delay of 20 ms is %v ticks of lag, want %v", got, want)
	}
}

// A graph-moved object is drawn between the two records around the view lag.
func TestAGraphMovedObjectIsPosedBetweenTheTwoRecordsAroundTheLag(t *testing.T) {
	t.Parallel()
	s := &solid{trail: []trailed{{at: [3]float64{0, 0, 0}}, {at: [3]float64{0, 1, 0}}, {at: [3]float64{0, 2, 0}}, {at: [3]float64{0, 3, 0}}}}
	for _, c := range []struct{ back, want float64 }{{0, 3}, {1.25, 1.75}, {2, 1}, {3.5, 0}, {9, 0}} {
		if got := s.sample(c.back).at[1]; math.Abs(got-c.want) > 1e-12 {
			t.Errorf("%v ticks back the object is at %v, want %v", c.back, got, c.want)
		}
	}
}
