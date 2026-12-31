// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: D.Va's controls reaching the mech before her client stepped the pilot once with her riding state's movement mods
// (0x26A n5: character collision 0). The client rebuilds a body's physics filter in its own move, and it no longer moves the
// pilot once the controls are on the mech, so her filter kept the characters and the mech's own client met her as a friendly
// body every frame (live kit sweep 2026-11-13: 607 touch-flag mismatches in one row, possessorApplied). The mech's create
// and script arrive at once here; the pilot's chunks wait, and so do the controls, until the client has applied them and
// sent a command after.
func TestDVasControlsWaitForHerClientToApplyThePilotsRidingState(t *testing.T) {
	t.Parallel()
	dva := heroGUID(t, testDeps(t), "D.Va")
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", dva, 0})
	a := s.order[0]
	box := s.a.boxes[a]
	acked := 0
	ack := func(pilotToo bool) {
		var held []int
		for ; acked < len(box.entities); acked++ {
			u := box.entities[acked]
			if u.Stream == nil {
				continue
			}
			if u.Entity == a.body && !pilotToo {
				held = append(held, acked)
				continue
			}
			if arrived, ok := u.Stream.(interface{ Arrived(int) }); ok {
				arrived.Arrived(u.ChunkLast)
			}
		}
		if len(held) > 0 {
			acked = held[0] // the pilot's chunks arrive later, from the first one held
		}
	}
	tick := func() {
		s.drive(0.016, actor{a, steady(input{})})
	}
	for i := 0; i < 30; i++ {
		tick()
		ack(false)
	}
	if a.driven() != nil {
		t.Fatal("the controls reached the mech while the pilot's chunks were not acknowledged")
	}
	if a.pending == nil {
		t.Fatal("no control state named the mech")
	}
	for i := 0; i < 8 && a.driven() == nil; i++ { // the hold waits 2 frames past the apply, then one command after it
		ack(true)
		tick()
	}
	if a.driven() == nil {
		t.Fatalf("the controls never reached the mech after the pilot's chunks arrived (pending %v)", a.pending != nil)
	}
}

// Catches: the pilot's state naming the new mech as its parent before her client has the mech's create (live 2026-11-18
// DVa_ultimate_2 77962/43992: her client took the unknown parent as none and the place in the mech's frame, (0, 0, 0), as a
// world place, a 13.5 m put-back two frames before the hand-over).
func TestDVasPilotNamesNoParentHerClientLacks(t *testing.T) {
	t.Parallel()
	dva := heroGUID(t, testDeps(t), "D.Va")
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", dva, 0})
	a := s.order[0]
	box := s.a.boxes[a]
	acked, lacking := 0, 0
	for i := 0; i < 60 && a.driven() == nil; i++ {
		s.drive(0.016, actor{a, steady(input{})})
		if a.pending != nil && a.seen.has(a.pending.ID) {
			// her client has the mech's create queued, not arrived, through the hand-over (its 5th tick here)
			lacking++
			a.seen.add(a.pending.ID, lacking > 6)
		}
		if h := a.mover.History(); len(h) > 0 && h[len(h)-1].Parent != 0 { // the newest state, as the record sends it
			if parent := h[len(h)-1].Parent; !s.a.m.clientHasEntity(a, parent) {
				t.Fatalf("tick %d: the pilot names the parent %08X her client has no create of", i, parent)
			}
		}
		for ; acked < len(box.entities); acked++ {
			if arrived, ok := box.entities[acked].Stream.(interface{ Arrived(int) }); ok {
				arrived.Arrived(box.entities[acked].ChunkLast)
			}
		}
	}
	if a.driven() == nil {
		t.Fatal("the controls never reached the mech")
	}
	if lacking == 0 {
		t.Fatal("the mech was never seen by her client: the test held nothing back")
	}
}
