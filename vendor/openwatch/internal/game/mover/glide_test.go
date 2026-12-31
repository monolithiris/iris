// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"
)

// Echo's glide (0x1DFC n11, on while #465 and the jump stack hold: StateMovementMod with index 13 set 4 and index 0 add 0.5)
// is generic mover data: the terminal velocity slot (13) becomes 4 m/s and the air phase's drag pulls
// the fall to it, with the run speeds x1.5. No glide-specific code: this pins that the modded values and the drag give it.
func TestEchosGlideFallsAtItsModdedTerminalVelocity(t *testing.T) {
	t.Parallel()
	m := testMover()
	m.values = m.r.modded(m.data, []*Mod{{Index: modTerminal, Op: OpSet, Value: 4}, {Index: modSpeed, Op: OpAdd, Value: 0.5}})
	if m.values.TerminalVelocity != 4 || math.Abs(m.values.RunForward-f32(m.data.RunForward*1.5)) > 1e-6 {
		t.Fatalf("modded terminal %v run %v, want 4 and 1.5 x %v", m.values.TerminalVelocity, m.values.RunForward, m.data.RunForward)
	}
	m.flags |= fellFlag
	m.Velocity = [3]float64{0, -10, 0}
	s := tickState{dt: 0.016, axes: [2]float64{0, 1}}
	for range 250 { // 4 s
		m.velocityPhase(&s)
	}
	if math.Abs(m.Velocity[1]+4) > 0.05 {
		t.Fatalf("fall speed after 4 s %v, want -4 (the glide's terminal velocity)", m.Velocity[1])
	}
	t.Logf("glide fall %.3f m/s (unmodded terminal %.1f)", m.Velocity[1], m.data.TerminalVelocity)
}
