// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/script/expr"
)

// Catches (user 2026-11-09: Accretion "launches at the speed of light", "stun is very short", "does less damage than it should"):
// what the server does with Sigma's rock against the data. DATA (0x1BBB): n22..n27 and n45 set, before the volley n9 (st3),
// #6368 = 37 (m_projectileSpeed), #7389 = 18 (its gravity motion), #476 = 30 (the impact's ModifyHealth), #11863 = 40 (the
// explosion's, rings 1.5 m x1 and 2.5 m x0.3); the hit's message 0x12 (n17) plays the knock-down 0x224E on the target with
// #215 = 0.8 (n18; 0x224E n0's animation time is #215). n20's #13550 = max(0.75, min(3, 0.07 * distance)) is read by no graph
// of the install. The four variables are presence vars of 0x1BBB (m_syncVars, instance scope) and in the volley's
// m_remoteSyncVars_Dynamic, so the clients evaluate the copy's flight from them: both clients must hold them.
func TestAccretionFliesAtItsDataSpeedHurtsSeventyAndKnocksDownForItsTime(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := &scene{t: t, a: newBenchWith(t, practice(sizes), func(d *Deps) {
		d.Bots = &bots.Table{}
		d.Collision = floorLibrary(t, practice(sizes))
	}), frames: map[*Player]uint32{}}
	s.order = append(s.order, s.a.join(1, "Alpha", 0), s.a.join(2, "Bravo", 1))
	own, other := viewOf(t, s.a, s.order[0]), viewOf(t, s.a, s.order[1])
	for _, p := range s.order {
		s.a.spawn(p)
	}
	s.a.pick(s.order[0], heroNamed(t, "Sigma"))
	s.a.pick(s.order[1], tankHero)
	s.a.run(1)
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 20})
	at := foe.mover.Position
	at[1] += 1.0
	yaw, pitch, _ := toward(a, at)
	look := input{yaw: yaw, pitch: pitch, held: true}
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	before := healthOf(s, foe)
	acked := map[*Player]int{}
	var path [][3]float64
	hitTick, downFrom, downTo := -1, -1, -1
	for i := 0; i < 200; i++ {
		in := look
		if i < 3 {
			in.buttons = zBtnE
		}
		s.drive(0.016, actor{a, steady(in)}, actor{foe, steady(input{})})
		for _, p := range s.order {
			box := s.a.boxes[p]
			for ; acked[p] < len(box.entities); acked[p]++ {
				if u := box.entities[acked[p]]; u.Stream != nil {
					if ar, ok := u.Stream.(interface{ Arrived(int) }); ok {
						ar.Arrived(u.ChunkLast)
					}
				}
			}
		}
		if hitTick < 0 {
			for _, e := range s.madeAll() {
				if e.Definition&0xFFFF == 0x18B7 {
					path = append(path, [3]float64{e.Position.X, e.Position.Y, e.Position.Z})
				}
			}
			if healthOf(s, foe) < before {
				hitTick = i
			}
		}
		if serverRuns(foe, knockedDown) {
			if downFrom < 0 {
				downFrom = i
			}
			downTo = i
		}
	}
	if len(path) < 4 || hitTick < 0 {
		t.Fatalf("the rock flew %d ticks and hit at tick %d, want a flight to the foe 20 m out", len(path), hitTick)
	}
	// along the ground over the first ticks of the flight: 37 m/s on an aim this level
	speed := math.Hypot(path[3][0]-path[0][0], path[3][2]-path[0][2]) / (3 * 0.016)
	if math.Abs(speed-37) > 1 {
		t.Errorf("the rock flies at %.2f m/s on the server, want #6368 = 37", speed)
	}
	if lost := before - healthOf(s, foe); math.Abs(lost-70) > 0.5 {
		t.Errorf("a direct hit took %.1f, want 30 (impact) + 40 (explosion, inner ring)", lost)
	}
	if down := float64(downTo-downFrom+1) * 0.016; downFrom < 0 || math.Abs(down-0.8) > 0.1 {
		t.Errorf("the foe was knocked down %.3f s (from tick %d), want #215 = 0.8 s", down, downFrom)
	}
	want := map[int]float64{6368: 37, 7389: 18, 476: 30, 11863: 40}
	for name, view := range map[string]*clientview.Client{"Sigma's": own, "the foe's": other} {
		for id, v := range want {
			if got := expr.ToFloat(view.Var(a.body, 0x1BBB, id), -1); math.Abs(got-v) > 1e-3 {
				t.Errorf("%s client holds 0x1BBB #%d = %v, want %v", name, id, view.Var(a.body, 0x1BBB, id), v)
			}
		}
	}
}
