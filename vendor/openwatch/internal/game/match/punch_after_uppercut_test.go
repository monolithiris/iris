// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// punchAfterUppercut drives Rising Uppercut (0xDD8, ticks 1-3) and holds secondary over [from, to); it returns the last
// tick the Uppercut's n4 ran and the first tick Rocket Punch's n5 (0xD06) ran, -1 when it never did.
func punchAfterUppercut(t *testing.T, from, to int) (uppercutTo, punchAt int) {
	t.Helper()
	const doomfist = guidname.HeroDoomfist
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = testDeps(t).Bots, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "Doom", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	drive := ackedDrive(s, p)
	s.a.pick(p, doomfist)
	drive(1, nil)
	uppercutTo, punchAt = -1, -1
	for i := 0; i < 120 && punchAt < 0; i++ {
		in := &input{}
		if i >= 1 && i < 4 {
			in.buttons = btnShift
		}
		if i >= from && i < to {
			in.buttons |= btnSecondary
		}
		drive(0.016, in)
		for _, inst := range p.bodyScript.Comp.Instances() {
			for _, st := range inst.States() {
				switch {
				case inst.Graph.Index == 0xDD8 && st.Node.Pos == 4 && st.Active:
					uppercutTo = i
				case inst.Graph.Index == 0xD06 && st.Node.Pos == 5 && st.Active && punchAt < 0:
					punchAt = i
				}
			}
		}
	}
	return uppercutTo, punchAt
}

// TestRocketPunchPressedDuringUppercutStartsWhenItLeaves (df1, user playtest 2026-11-01 server frames 30668/30700: "punch
// cancelled almost instantly"): Rising Uppercut and Rocket Punch both push onto #33 at priority 0x0C40000000000001. The
// client's start check asks the stack for the priority to set m_stackPriorityToSet too, fails while the
// Uppercut holds the top and puts the press back, so the punch starts when the Uppercut leaves; the server took
// the press, lost the push and latched, so it never ran the punch and rolled the client's back. A press after the
// Uppercut still starts at once. Client proof: autotest df1_punch_press_in_uppercut (runs 20261101-125834 fixed: punch
// cooldown read twice, no differing rows; 20261101-125957 base: no punch, a real 0xD06 rollback).
func TestRocketPunchPressedDuringUppercutStartsWhenItLeaves(t *testing.T) {
	t.Parallel()
	up, at := punchAfterUppercut(t, 33, 76)
	if at <= up || at > up+3 {
		t.Errorf("Rocket Punch pressed at tick 33 began at tick %d; want just after the Uppercut leaves #33 (tick %d)", at, up)
	}
	up, at = punchAfterUppercut(t, 50, 90)
	if at != 50 {
		t.Errorf("Rocket Punch pressed at tick 50 (Uppercut to %d) began at tick %d; want 50", up, at)
	}
}
