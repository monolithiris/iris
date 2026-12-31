// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: Echo's controls and view going to her copy a round trip and more after Duplicate handed them over (0x19EB n3), with the
// copy's body drawn around her camera all that time (live 2026-12-21, 60 ms round trip: the copy made at .053, n3 at .164, the 44
// sent at .334; the inside of Reinhardt filled her screen for four frames 60 ms apart). Her body's collision goes off with the
// copy's create (n8), 0.1 s before n3, and her Attach begins only after the view went over, so nothing is left to wait for: the
// 44 goes in the tick n3 begins once her client has the copy and has applied that chunk. And the controls going over before that chunk
// is in, when only her own body's are late (possessorApplied).
func TestEchoTakesHerCopyWhenDuplicateHandsItOver(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		delay    int  // ticks until her client's acknowledgement
		bodyOnly bool // of her own body's chunks alone, the copy's come at once
	}{{0, false}, {4, false}, {12, true}} {
		delay := c.delay
		s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroNamed(t, "Echo"), 0}, sceneHero{"Bravo", tankHero, 1})
		a, e := s.order[0], s.order[1]
		box := s.a.boxes[a]
		acked := 0
		var sent []int
		type ack struct {
			stream interface{ Arrived(int) }
			last   int
			frame  int // the body's frame it was sent in
			at     int // the tick it arrives in
		}
		var own []ack
		applied := -1 // the newest frame of her own body whose chunk arrived
		tick := func(in input) {
			s.drive(0.016, actor{a, steady(in)}, actor{e, steady(input{})})
			sent = append(sent, len(box.entities))
			if c.bodyOnly {
				for ; acked < len(box.entities); acked++ {
					u := box.entities[acked]
					arrived, ok := u.Stream.(interface{ Arrived(int) })
					if !ok || u.Stream == nil {
						continue
					}
					if u.Entity == a.body {
						own = append(own, ack{arrived, u.ChunkLast, a.bodyScript.Frame, len(sent) + delay})
						continue
					}
					arrived.Arrived(u.ChunkLast)
				}
				for ; len(own) > 0 && own[0].at <= len(sent); own = own[1:] {
					own[0].stream.Arrived(own[0].last)
					applied = own[0].frame
				}
				return
			}
			if len(sent) <= delay {
				return
			}
			for ; acked < sent[len(sent)-1-delay]; acked++ {
				u := box.entities[acked]
				if arrived, ok := u.Stream.(interface{ Arrived(int) }); ok && u.Stream != nil {
					arrived.Arrived(u.ChunkLast)
				}
			}
		}
		s.placeFrom(a, a, [3]float64{0, 0, 30})
		s.placeFrom(e, a, [3]float64{0, 0, 10})
		if _, err := s.a.m.FillUltimate(a, 1); err != nil {
			t.Fatal(err)
		}
		for range 30 {
			tick(input{})
		}
		tick(input{buttons: btnUltimate})
		for i := 0; i < 200 && a.pending == nil && a.handover == nil; i++ {
			tick(input{})
		}
		if a.pending == nil && a.handover == nil {
			t.Fatal("Duplicate never handed her a copy")
		}
		from, off := a.mover.UncollidedFrom()
		if !off {
			t.Fatal("Duplicate did not turn her body's character collision off")
		}
		waited, late, held, had := 0, 0, 0, applied
		for ; waited < 60 && a.handover == nil && a.driven() == nil; waited++ {
			if s.a.m.petThere(a, a.pending) {
				late++ // her client had the copy and its script, and the 44 did not go
				if applied < from-1 {
					held++ // but not the chunk that turned her collision off
				}
			}
			had = applied
			tick(input{})
		}
		t.Logf("acknowledgements %d ticks late: the 44 went %d ticks after the control state began", delay, waited)
		if c.bodyOnly {
			if held == 0 {
				t.Error("her client never had the copy without the chunk that turned her collision off: the case tests no wait")
			}
			if had < from-1 {
				t.Errorf("the 44 went with her body's chunks in up to frame %d, her collision went off with frame %d", had, from-1)
			}
		} else if late > 1 { // the acknowledgement here comes after the tick that would have sent it
			t.Errorf("acknowledgements %d ticks late: the controls waited %d ticks more once her client had the copy", delay, late)
		}
		if h := a.mover.Values().CharacterCollision; h != 0 {
			t.Errorf("the controls left her body with its character collision on (%d)", h)
		}
		for i := 0; i < 60 && a.driven() == nil; i++ {
			tick(input{})
		}
		if a.driven() == nil {
			t.Fatal("she never drove the copy")
		}
	}
}

// Catches: the mech an Echo's copy of D.Va calls taking her controls in the tick its control state begins, before her client has the
// chunk that turns the copy pilot's collision off (0x26A n5): the mod that turned Echo's own body's off for the Duplicate stands on
// her parked body, and was taken for the pilot's. Her eject skipped its wait the same way. The controls wait as a D.Va's do, longer the
// later her client acknowledges.
func TestEchosCopyOfDVaWaitsForTheMechItCalls(t *testing.T) {
	t.Parallel()
	eject, call := map[int]int{}, map[int]int{}
	for _, delay := range []int{0, 4} { // ticks until her client's acknowledgement
		x := dkNew(t, "Echo", "D.Va")
		yaw, pitch := x.aim(x.foe)
		charge := func() {
			if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
				t.Fatal(err)
			}
			x.idle(0.2)
		}
		// waits presses the ultimate and answers how many ticks the controls stay with the pet they are on once the next one's control
		// state began.
		waits := func(what string) int {
			from := x.me.driven().pet.ID
			charge()
			sent := map[*Player][]int{}
			began, waited := false, 0
			for i := 0; i < 400; i++ {
				in := input{yaw: yaw, pitch: pitch}
				if i < 3 {
					in.buttons = btnUltimate
				}
				x.drive(0.016, actor{x.me, steady(in)}, actor{x.ally, steady(input{})}, actor{x.foe, steady(input{yaw: 32768})})
				if d := x.me.driven(); x.me.handover != nil || d != nil && d.pet.ID != from {
					t.Logf("%s, acknowledgements %d ticks late: the controls went %d ticks after the control state began", what, delay, waited)
					return waited
				}
				if began = began || x.me.pending != nil; began {
					waited++
				}
				x.ackAfter(sent, delay)
			}
			t.Fatalf("%s: the controls never went over", what)
			return 0
		}
		charge() // Duplicate: the copy's mech
		x.play(0.05, input{buttons: btnUltimate, yaw: yaw, pitch: pitch})
		x.play(3.1, input{yaw: yaw, pitch: pitch})
		mech := x.me.driven()
		if mech == nil {
			t.Fatal("Echo drives no copy of D.Va's mech")
		}
		pilot := mech.pet.Maker
		eject[delay] = waits("Self-Destruct")
		x.play(4, input{yaw: yaw, pitch: pitch})
		if d := x.me.driven(); d == nil || d.pet.ID != pilot {
			t.Fatal("after Self-Destruct Echo does not drive the copy's pilot")
		}
		call[delay] = waits("Call Mech")
	}
	for what, waited := range map[string]map[int]int{"Self-Destruct": eject, "Call Mech": call} {
		if waited[0] == 0 || waited[4] < waited[0]+3 {
			t.Errorf("%s: the controls waited %d ticks with acknowledgements at once and %d with them 4 ticks late, want the wait to follow them",
				what, waited[0], waited[4])
		}
	}
}
