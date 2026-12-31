// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/world"
)

// Catches: the controls leaving the mech in the command of the Self-Destruct's press with no owner frame of that command, so
// the mech's next chunk was a plain delta read at the CmFD before the press and the client undid its own record of the press
// (kit_dva 2026-11-13: 0xB2F state 9 and #342 = 0 at CmFD 39546 for the press at 39547, one real row each run); and that
// plain delta covering the owner frame, which the client's enqueue then deletes.
func TestDVasEjectSendsTheMechsOwnerFrameOfThePress(t *testing.T) {
	t.Parallel()
	dva := heroGUID(t, testDeps(t), "D.Va")
	sizes := [2]int{1, 1}
	s := &scene{t: t, a: newBenchWith(t, practice(sizes), func(d *Deps) {
		d.Bots, d.Collision = &bots.Table{}, floorLibrary(t, practice(sizes))
	}), frames: map[*Player]uint32{}, acked: map[*Player]int{}}
	a, foe := s.a.join(1, "Alpha", 0), s.a.join(2, "Bravo", 1)
	s.order = []*Player{a, foe}
	s.a.spawn(a)
	s.a.spawn(foe)
	s.a.pick(a, dva)
	s.a.pick(foe, tankHero)
	s.a.run(1)
	for i := 0; i < 20 && a.handingOver(); i++ {
		s.drive(0.1, actor{a, steady(input{})})
	}
	d := a.driven()
	if d == nil {
		t.Fatal("D.Va's controls never reached the mech")
	}
	mech := d.pet
	s.placeFrom(foe, a, [3]float64{40, 0, 40})
	s.drive(0.5, actor{a, steady(input{})})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	box := s.a.boxes[a]
	for tick := range 10 {
		read := len(box.entities)
		s.drive(0.016, actor{a, steady(input{buttons: btnUltimate})})
		if a.driving != nil {
			continue
		}
		if a.lastCommand.Buttons&btnUltimate == 0 {
			t.Fatalf("the eject came at tick %d, in a command with no press", tick)
		}
		if got, want := mech.Script().Stream.CMFD(), int(a.lastCommand.Frame); got != want {
			t.Fatalf("the mech's last owner frame answers command %d, not the press's %d that ejected her", got, want)
		}
		owner, control := -1, -1
		var chunks []*world.EntityUpdate
		for i, u := range box.entities[read:] {
			switch {
			case u.Entity == mech.ID && u.Chunk != nil:
				if owner < 0 {
					owner = i
				}
				for _, c := range chunks {
					if u.ChunkFirst <= c.ChunkFirst {
						t.Errorf("the mech's chunk %d..%d covers its chunk %d..%d of the same tick", u.ChunkFirst, u.ChunkLast, c.ChunkFirst, c.ChunkLast)
					}
				}
				chunks = append(chunks, u)
			case u.Entity == a.entity && u.Build != nil:
				if r, err := u.Build(0); err == nil && slices.Equal(r.Declared, []int{44}) {
					control = i
				}
			}
		}
		if owner < 0 || control < owner {
			t.Errorf("the 44 that hands the controls back went at %d, the mech's owner frame at %d", control, owner)
		}
		return
	}
	t.Fatal("the Self-Destruct never ejected her")
}

// Catches: D.Va's Micro Missiles going on through her Self-Destruct on her own client, and the mech of a mid-air
// Self-Destruct dropping 4 m in one tick (live 0ff59499, s83: "the ult does not drop down, the rockets remain active").
// The ult's 0xB2F n34 holds 842 on the mech, which ends the missiles' ability (1128 m_continueCondition) and so their volley on the
// server; the observers told every client the volley on still, held as a server-run made entity's (HoldVolleys), and the
// eject makes the mech remote to its owner again, whose copy kept firing. The released mech's mover took the set's frames
// after the player's, and ran the frames between at once. Cases: on the floor, 6 m up, boosting, boosting 6 m up (s149: the
// Boosters' free flight stayed hung on the released mech's mover, which flew on level instead of falling).
func TestDVasSelfDestructEndsHerMissilesAndDropsTheMech(t *testing.T) {
	t.Parallel()
	dva := heroGUID(t, testDeps(t), "D.Va")
	for _, c := range []struct {
		name  string
		up    float64
		boost bool
	}{{"floor", 0, false}, {"mid-air", 6, false}, {"boosting", 0, true}, {"boosting mid-air", 6, true}} {
		t.Run(c.name, func(t *testing.T) {
			sizes := [2]int{1, 1}
			s := &scene{t: t, a: newBenchWith(t, practice(sizes), func(d *Deps) {
				d.Bots, d.Collision = &bots.Table{}, floorLibrary(t, practice(sizes))
			}), frames: map[*Player]uint32{}, acked: map[*Player]int{}}
			a, foe := s.a.join(1, "Alpha", 0), s.a.join(2, "Bravo", 1)
			s.order = []*Player{a, foe}
			view := viewOf(t, s.a, a) // her own client's copy of the mech
			s.a.spawn(a)
			s.a.spawn(foe)
			s.a.pick(a, dva)
			s.a.pick(foe, tankHero)
			s.a.run(1)
			for i := 0; i < 20 && a.handingOver(); i++ {
				s.drive(0.1, actor{a, steady(input{})})
			}
			d := a.driven()
			if d == nil {
				t.Fatal("D.Va's controls never reached the mech")
			}
			mech := d.pet
			s.placeFrom(foe, a, [3]float64{40, 0, 40})
			s.drive(0.5, actor{a, steady(input{})})
			if _, err := s.a.m.FillUltimate(a, 1); err != nil {
				t.Fatal(err)
			}
			if c.up > 0 {
				s.placeFrom(a, a, [3]float64{0, c.up, 0})
			}
			volleyOn := func() (server, client bool) {
				for _, inst := range mech.Script().Comp.Instances() {
					if inst.Graph.Index != 0x1128 {
						continue
					}
					for _, st := range inst.States() {
						if st.Node.Class == "STUStatescriptStateWeaponVolley" {
							server = server || st.Active
							client = client || view.State(mech.ID, 0x1128, st.Index)
						}
					}
				}
				return
			}
			const ult = 20
			fired, ejected, gone := false, -1, -1
			lastY := mech.Mover().Position[1]
			ejectY, flightOn, shown := 0.0, -1, map[*Player]float64{} // the mech's height at the eject; each client's last record of it
			for tick := range 300 {
				in := input{}
				switch {
				case tick < 10:
					in.buttons, in.held = zBtnE, true
				case tick >= ult && tick < ult+3:
					in.buttons = btnUltimate
				}
				if c.boost && tick < ult {
					in.buttons |= btnShift
					in.held, in.forward = true, 127
				}
				s.drive(0.016, actor{a, steady(in)})
				server, client := volleyOn()
				if tick < ult && client {
					fired = true
				}
				if ejected < 0 && a.driving == nil {
					ejected, ejectY = tick, mech.Mover().Position[1]
				}
				for _, p := range s.order { // the records her client (the mech remote again) and the other's are sent
					for _, u := range s.a.m.RemoteMovements(p) {
						if u.Entity == mech.ID && u.Movement != nil {
							shown[p] = u.Movement.Position[1]
						}
					}
				}
				if mech.Gone() {
					if gone < 0 {
						gone = tick
					}
					continue
				}
				y := mech.Mover().Position[1]
				if lastY-y > 0.5 {
					t.Errorf("tick %d: the mech fell %.2f m in one tick", tick, lastY-y)
				}
				lastY = y
				// s149: the released mech's mover flies only while its script's free-flight state (the Boosters' 0x47E n62) is on.
				// 842 only bars a new start of the Boosters (n4 m_startCondition; no m_continueCondition), so a boost goes on to its own end and the
				// mech then keeps the speed the flight left and falls (the client's flight modifier writes nothing at its end)
				if _, on := mech.Script().FreeFlight(); on {
					flightOn = tick
				} else if ejected >= 0 && tick > flightOn+2 && mech.Mover().Flying() {
					t.Fatalf("tick %d, %d after the eject: the released mech flies, its script's flight off since tick %d (y %.2f)",
						tick, tick-ejected, flightOn, y)
				}
				if ejected >= 0 && !c.boost && tick == ejected+40 && c.up > 0 && y > ejectY-0.5 {
					t.Errorf("0.64 s after the eject the mech is at y %.2f, the eject's %.2f: it does not fall", y, ejectY)
				}
				if ejected >= 0 && tick > ejected+3 && (server || client) {
					t.Fatalf("tick %d, %d after the eject: the missiles' volley is on (server %v, her client %v)", tick, tick-ejected, server, client)
				}
			}
			if !fired {
				t.Fatal("her client never had the Micro Missiles on before the ult")
			}
			if ejected < 0 || ejected > ult+3 {
				t.Fatalf("the Self-Destruct ejected her at tick %d (pressed at %d)", ejected, ult)
			}
			for _, p := range s.order {
				if y, ok := shown[p]; !ok || math.Abs(y-1) > 0.05 {
					t.Errorf("%s's client last had the mech at y %.2f (sent %v), not on the floor (1)", p.name, y, ok)
				}
			}
			if math.Abs(lastY-1) > 0.05 {
				t.Errorf("the mech ended at y %.2f, not on the floor (1)", lastY)
			}
			// the explosion's wait 0xD7 (3 s), then 0.3 s, then the mech is removed. The bench measures 3.09 s (2.88 mid-air): the
			// released mech's script runs on the set's frames, not the player's command frames it ran on (KNOWN-GAPS, s83)
			if secs := float64(gone-ejected) * 0.016; gone < 0 || secs < 2.8 || secs > 3.6 {
				t.Errorf("the mech went %.2f s after the eject (gone at tick %d), want 3 to 3.3", secs, gone)
			}
			if p := a.mover.Position; p[1] > 1.05 {
				t.Errorf("the ejected pilot is at y %.2f, not on the floor", p[1])
			}
		})
	}
}
