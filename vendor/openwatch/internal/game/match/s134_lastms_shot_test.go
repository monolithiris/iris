// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// Catches: a shot fired at its frame's last ms (16F+15) whose made-entity write is in the owner's record of that frame. Echo's
// Sticky Bombs (1C36 n1: Wait n17 0.05 s, then six shots at 15 a second from 16(P+3)+2) fire their last bomb at 16(P+23)+15.
// The owner's client queues the bomb's write into #1752 at that clock, past that frame's last stop: its
// record P+23 still holds the fifth bomb and P+24 has the sixth (20261108-live_7cc6ed57, match 65460959: chunks K = 21328 21869
// 25092 26078 26906 carried the sixth). Combat's write of the shot's entity (madeEntityVar) is made after the frame and runs at
// the next frame's first stop, so the server's records agree on 9197fb2b4 (s134); the live server 7cc6ed57 predates s129.
func TestS134AShotAtItsFramesLastMsWritesItsEntityInTheNextFrame(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 2})) },
		sceneHero{"Echo", heroNamed(t, "Echo"), 0}, sceneHero{"A", tankHero, 1})
	echo, a := s.order[0], s.order[1]
	s.placeFrom(echo, echo, [3]float64{0, 0, 30})
	s.placeFrom(a, echo, [3]float64{0, 0, 8})
	idle := func(p *Player) actor { return actor{p, steady(input{held: true})} }
	s.a.ackDelay(echo, pingTrip, nil)
	for i := 0; i < 40; i++ {
		s.drive(0.016, idle(echo), idle(a))
	}
	var server *runtime.Instance
	press := -1
	sent := map[int]expr.Value{} // the owner's record of #1752 by frame after the press
	for i := 0; i < 40; i++ {
		in := input{held: true}
		if i == 0 {
			in.buttons = btnSecondary
		}
		s.drive(0.016, actor{echo, steady(in)}, idle(a))
		if press < 0 {
			press = echo.bodyScript.Frame
		}
		for _, inst := range echo.bodyScript.Comp.Instances() {
			if inst.Graph != nil && inst.Graph.Index == 0x1C36 {
				server = inst
			}
		}
		// the frame's own record, whether it goes as data or as an ack held in a landing's window (Stream.hold): which frame holds
		// the write is the script's, not the stream's phase (with the stream older than a round trip, frames P+20 and P+24 went as acks)
		snap := echo.bodyScript.Snapshot()
		for _, e := range snap.Vars.Flat() {
			if e.Key[0] != 0 && e.Key[1] == 1752 && snap.Instances[e.Key[0]].Graph == 0x1C36 {
				sent[snap.K-press] = e.Value.Value
			}
		}
	}
	if server == nil {
		t.Fatal("Echo runs no 1C36")
	}
	t.Logf("owner records of #1752 after the press: P+19 %v, P+20 %v, P+23 %v, P+24 %v", sent[19], sent[20], sent[23], sent[24])
	if sent[23] == nil || sent[24] == nil || sent[23] == sent[24] || sent[23] != sent[20] {
		t.Fatalf("#1752 in the owner's records P+20 %v, P+23 %v, P+24 %v: want the fifth bomb through P+23 and the sixth at P+24",
			sent[20], sent[23], sent[24])
	}
}
