// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: D.Va's pilot held on her mech (the Attach 0x26A n83, which n84's end begins) while that end was still in flight
// to her client. Her client hangs the type-8 modifier only when it applies the end's chunk, so it steps her free until then;
// the server's hold sent +0x360 the mech and flag 0x100000 against none (live kit runs 2026-11-14, 2-3 move_mismatch rows an
// entry). Here the mech is called again after a Self-Destruct, and the pilot's chunks are not acknowledged.
func TestDVasPilotIsNotHeldOnHerMechBeforeHerClientAppliedTheEndThatAttachesHer(t *testing.T) {
	t.Parallel()
	dva := heroGUID(t, testDeps(t), "D.Va")
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", dva, 0})
	a := s.order[0]
	s.acked = map[*Player]int{}
	idle := actor{a, steady(input{})}
	s.drive(0.5, idle)
	if a.driven() == nil {
		t.Fatal("not in the mech 0.5 s after the pick")
	}
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.05, actor{a, steady(input{buttons: btnUltimate})}) // Self-Destruct: she ejects
	s.drive(4, idle)
	if a.driven() != nil {
		t.Fatal("still in the mech 4 s after the Self-Destruct")
	}
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	box := s.a.boxes[a]
	acked := s.acked[a]
	s.acked = nil
	ack := func(pilot bool) { // the other entities' chunks arrive at once, the pilot's from the first one held
		var held []int
		for ; acked < len(box.entities); acked++ {
			u := box.entities[acked]
			if u.Stream == nil {
				continue
			}
			if u.Entity == a.body && !pilot {
				held = append(held, acked)
				continue
			}
			if arrived, ok := u.Stream.(interface{ Arrived(int) }); ok {
				arrived.Arrived(u.ChunkLast)
			}
		}
		if len(held) > 0 {
			acked = held[0]
		}
	}
	attached, waited, heldAfter := -1, 0, false
	for i := 0; i < 300 && !heldAfter; i++ {
		in := input{}
		if i < 3 {
			in.buttons = btnUltimate // Call Mech
		}
		s.drive(0.016, actor{a, steady(in)})
		if attached < 0 {
			if _, _, _, parent, ok := s.a.m.attachment(a.bodyScript.Comp); ok && parent != a.body {
				attached = i
			}
		}
		release := attached >= 0 && i >= attached+10
		inFlight := a.bodyScript.EndInFlight()
		h := a.mover.History()
		st := h[len(h)-1]
		switch {
		case attached >= 0 && !release && inFlight:
			waited++
			if st.Parent != 0 {
				t.Fatalf("tick %d: the pilot's state names %08X while the end that attaches her is in flight", i, st.Parent)
			}
		case release && st.Parent != 0:
			heldAfter = true
		}
		ack(release)
	}
	if attached < 0 || waited == 0 {
		t.Fatalf("no Attach with an end in flight (attached at tick %d, %d ticks in flight)", attached, waited)
	}
	if !heldAfter {
		t.Fatal("the pilot was never held on her mech after her client applied her chunks")
	}
}
