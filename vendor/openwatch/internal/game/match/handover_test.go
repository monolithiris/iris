// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bodyscript"
)

// Catches: under OW174_HANDOVER=apply, D.Va's controls going to her mech when the server sends the 44 that names it, not when
// her client took it. Her client steps her pilot until the 44 arrives, so a switch at the send left it no prediction of the
// mech for a round trip (LATENCY 80 matrix 2026-11-19: no prediction from 2 frames after the send to the acknowledging
// datagram, 5 of 5 hand-overs). No own record goes while the 44 is in flight, and the controls go over with the first
// datagram after its acknowledgement.
func TestUnderTheHandoverSwitchDVaTakesHerMechWhenHerClientTookThe44(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	dva, sym := heroGUID(t, deps, "D.Va"), heroGUID(t, deps, "Symmetra")
	apply := bodyscript.NewSettings(func(name string) string {
		if name == bodyscript.EnvHandover {
			return "apply"
		}
		return ""
	})
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Settings.Body = apply }, sceneHero{"Alpha", sym, 0})
	a := s.order[0]
	box := s.a.boxes[a]
	acked, hold := 0, true
	var held []slotsArrived
	tick := func() (own bool) {
		s.drive(0.016, actor{a, steady(input{})})
		for _, u := range s.a.m.RemoteMovements(a) {
			own = own || u.Entity == a.body
		}
		for ; acked < len(box.entities); acked++ {
			u := box.entities[acked]
			if slots, ok := u.Stream.(slotsArrived); ok && hold {
				held = append(held, slots) // the 44 of the hand-over: its datagram is not acknowledged yet
				continue
			}
			if arrived, ok := u.Stream.(interface{ Arrived(int) }); ok && u.Stream != nil {
				arrived.Arrived(u.ChunkLast)
			}
		}
		return own
	}
	for range 30 {
		tick()
	}
	s.a.m.SwitchHero(a, dva)
	for i := 0; i < 200 && a.handover == nil; i++ {
		tick()
	}
	if a.handover == nil || a.handover.pet == nil {
		t.Fatal("no hand-over to her mech was sent")
	}
	for range 10 {
		if own := tick(); own || a.driven() != nil {
			t.Fatalf("before her client took the 44: driven %v, own record %v", a.driven() != nil, own)
		}
	}
	hold = false
	for _, h := range held {
		h.Arrived(0)
	}
	tick()
	if a.driven() == nil || a.handover != nil {
		t.Fatalf("after her client took the 44: driven %v, hand-over %v", a.driven() != nil, a.handover != nil)
	}
}
