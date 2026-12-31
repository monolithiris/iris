// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/testutil"
)

// Catches: a reel whose window starts after Sigma threw his Experimental Barrier drew the barrier where it was made (at Sigma's
// spawn, under him: its create's place) until its next standing record, up to a second into the replay (user 2026-11-09: in a
// Play of the Game the barrier was drawn on Sigma). The pet 0x2D25 is made when Sigma spawns and held on him (records against
// parent Sigma) until the throw; after it stops it gets a record once a second (madeMovements). A reel's first frame creates it
// with the create the viewer was told (its movement state then) and can carry no movement part in that frame, so
// the frame after the snapshot must give it the last record the viewer had: at the stopped place, with no parent. Control: a
// window that starts while it is held gives the record against Sigma. Both for the enemy's views and Sigma's own.
func TestAReelThatStartsAfterSigmasThrowPlacesTheBarrierWhereItStands(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) {
		d.Collision = floorLibrary(t, practice([2]int{1, 1}))
		d.Messages = codec
	}, sceneHero{"Alpha", heroNamed(t, "Sigma"), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.acked = map[*Player]int{}
	s.a.onTick = func() {
		for _, p := range s.order {
			s.a.m.RemoteMovements(p)
		}
	}
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{30, 0, 0})
	s.drive(1, actor{a, steady(input{})}, actor{foe, steady(input{})})
	tick := func(n int, in input) {
		for i := 0; i < n; i++ {
			s.drive(0.016, actor{a, steady(in)}, actor{foe, steady(input{})})
		}
	}
	held := s.a.m.tick
	tick(30, input{buttons: btnSecondary, held: true})
	tick(5, input{})
	thrown := s.a.m.tick
	tick(150, input{})
	var barrier uint32
	var stands [3]float64
	for _, e := range s.madeAll() {
		if e.Definition&0xFFFF == 0x2D25 && !e.Gone() {
			barrier, stands = e.ID, [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
		}
	}
	if barrier == 0 {
		t.Fatal("no barrier pet 0x2D25")
	}
	sigma, _ := s.a.m.entityPlace(a.body)
	if math.Hypot(stands[0]-sigma[0], stands[2]-sigma[2]) < 3 {
		t.Fatalf("the barrier stands %v, at Sigma %v: not thrown", stands, sigma)
	}
	for _, viewer := range []*Player{foe, a} {
		for _, c := range []struct {
			from   int
			parent bool // the window starts while Sigma holds it
		}{{held - 10, true}, {thrown + 60, false}} {
			data, err := s.a.m.cutReel(viewer, viewer.entity, c.from, s.a.m.tick, codec)
			if err != nil || data == nil {
				t.Fatalf("reel: %v", err)
			}
			r, err := servertest.ReadReelWith(data, codec)
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Frames) < 2 {
				t.Fatalf("%d frames", len(r.Frames))
			}
			lead := r.Frames[1]
			found := false
			for _, e := range lead.Records {
				if e.Entity != barrier || e.Movement == nil {
					continue
				}
				found = true
				p := e.Movement.Position
				switch {
				case lead.Tick != r.Frames[0].Tick:
					t.Errorf("%s from %d: the lead-in frame is at tick %d, the snapshot's %d", viewer.Name(), c.from, lead.Tick, r.Frames[0].Tick)
				case c.parent && (e.Movement.Parent == nil || e.Movement.Parent.Entity != a.body):
					t.Errorf("%s from %d (held): the barrier's first record has parent %+v, want Sigma's body %08X", viewer.Name(), c.from, e.Movement.Parent, a.body)
				case !c.parent && (e.Movement.Parent != nil || math.Hypot(p[0]-stands[0], p[2]-stands[2]) > 0.05):
					t.Errorf("%s from %d (thrown): the barrier's first record is at %v parent %+v, want %v with none", viewer.Name(), c.from, p, e.Movement.Parent, stands)
				}
			}
			if !found {
				t.Errorf("%s from %d: no movement record of the barrier in the frame after the snapshot", viewer.Name(), c.from)
			}
		}
	}
}
