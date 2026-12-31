// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"strings"
	"testing"

	"openwatch/internal/game/observers"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// sweepRow is the sweep's row of a made entity, "" for none.
func sweepRow(rows []string, entity string) string {
	for _, r := range rows {
		if strings.HasPrefix(r, entity+",") {
			return r
		}
	}
	return ""
}

// TestAFlightEndMakesTheDragons: Dragonstrike's arrow 034F (volley 0x0101 n52: no stick, explosion or bounce, range 10) has one
// way into its graph, 0BA6 n5 on message.flight_ended; it makes the dragons 02BA, which run 0132, and removes itself.
func TestAFlightEndMakesTheDragons(t *testing.T) {
	t.Parallel()
	rows := me5Run(t, heroGUID(t, testDeps(t), "Hanzo"), btnUltimate, true)
	if r := sweepRow(rows, "02BA"); !strings.Contains(r, "begun[0132]") {
		t.Fatalf("dragons: %q in %v", r, rows)
	}
	if r := sweepRow(rows, "034F"); !strings.Contains(r, "removed@") || strings.Contains(r, stuname.STUConfigVarGetEntityFacingVector) {
		t.Fatalf("arrow: %q", r)
	}
}

// TestAFlightEndStartsTheBlizzard: the drone 0946's storm starts from 065E n11 on message.flight_ended, on the stick that ends its
// flight (fuse 0), and it hurts the foe in it, then ends itself.
func TestAFlightEndStartsTheBlizzard(t *testing.T) {
	t.Parallel()
	r := sweepRow(me5Run(t, heroGUID(t, testDeps(t), "Mei"), btnUltimate, true), "0946")
	if !strings.Contains(r, "removed@") || strings.Contains(r, "foe_loss=0,") {
		t.Fatalf("blizzard: %q", r)
	}
}

// TestAnExplodedFlightLeavesItsEntityToItsGraph: Accretion's rock 18B7 has no stick and 1EB9 n0 takes only the flight's end (Wait 3,
// then it removes itself): it outlives its explosion by its own states and no more.
func TestAnExplodedFlightLeavesItsEntityToItsGraph(t *testing.T) {
	t.Parallel()
	r := sweepRow(me5Run(t, heroGUID(t, testDeps(t), "Sigma"), zBtnE, false), "18B7")
	if !strings.Contains(r, "removed@3.") {
		t.Fatalf("rock: %q", r)
	}
}

// dragonsAt runs Dragonstrike along Hanzo's level aim at a foe 25 m out and one 20 m to its side, with what tune builds, and gives
// what each lost and whether the dragons were made.
func dragonsAt(t *testing.T, tune func(d *Deps, sizes [2]int, at [3]float64)) (onLost, offLost float64, dragons bool) {
	t.Helper()
	sizes := [2]int{1, 2}
	hero := heroGUID(t, testDeps(t), "Hanzo")
	var at [3]float64
	probe := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", hero, 0}, sceneHero{"Bravo", tankHero, 1}, sceneHero{"Carol", tankHero, 1})
	probe.placeFrom(probe.order[0], probe.order[0], [3]float64{0, 0, 30})
	at = probe.order[0].mover.Position
	s := newSceneTuned(t, sizes, func(d *Deps) { tune(d, sizes, at) },
		sceneHero{"Alpha", hero, 0}, sceneHero{"Bravo", tankHero, 1}, sceneHero{"Carol", tankHero, 1})
	a, on, off := s.order[0], s.order[1], s.order[2]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(on, a, [3]float64{0, 0, 25})
	s.placeFrom(off, a, [3]float64{20, 0, 25})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	look := input{held: true}
	still, other := actor{on, steady(input{})}, actor{off, steady(input{})}
	s.drive(0.3, actor{a, steady(look)}, still, other)
	onHealth, offHealth := healthOf(s, on), healthOf(s, off)
	for i := 0; i < 400; i++ {
		in := look
		if i < 3 {
			in.buttons = btnUltimate
		}
		s.drive(0.016, actor{a, steady(in)}, still, other)
		for _, e := range s.madeAll() {
			dragons = dragons || e.Definition&0xFFFF == 0x02BA
		}
	}
	return onHealth - healthOf(s, on), offHealth - healthOf(s, off), dragons
}

// TestTheDragonsTravelAndHurtAFoeOnTheirLine: the arrow ends 10 m out at Hanzo's level aim; the dragons start there along its way
// (0132 #433 from its facing): the foe on the line dies, the one off it loses nothing.
func TestTheDragonsTravelAndHurtAFoeOnTheirLine(t *testing.T) {
	t.Parallel()
	on, off, dragons := dragonsAt(t, func(d *Deps, sizes [2]int, _ [3]float64) { d.Collision = floorLibrary(t, practice(sizes)) })
	if !dragons || on <= 0 || off != 0 {
		t.Fatalf("dragons %v, on the line lost %.0f, off it %.0f", dragons, on, off)
	}
}

// TestTheDragonsPassAWall: a wall 5 m out ends the arrow there; the dragons start at it and go through (0132's TrackTargets have no
// sight test in their data): the foe behind the wall is hurt.
func TestTheDragonsPassAWall(t *testing.T) {
	t.Parallel()
	on, _, dragons := dragonsAt(t, func(d *Deps, sizes [2]int, at [3]float64) {
		d.Collision = solidLibrary(t, practice(sizes), wallPlane([3]float64{at[0], at[1], at[2] + 5}, 0))
	})
	if !dragons || on <= 0 {
		t.Fatalf("dragons %v, behind the wall lost %.0f", dragons, on)
	}
}

// TestTheDragonsEntityStaysInWorldSpaceAndTheFramesCarryItsWay: 02BA is made at the world's origin with no turn whatever way Hanzo aims
// (its space is the world for 0132's #432); its chase is told once and the frames give #432 bound to it, the value under it standing while the variable moves.
func TestTheDragonsEntityStaysInWorldSpaceAndTheFramesCarryItsWay(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroGUID(t, testDeps(t), "Hanzo"), 0}, sceneHero{"Bravo", tankHero, 1})
	a, f := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(f, a, [3]float64{-20, 0, 0})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	look := input{held: true, yaw: 7000}
	s.drive(0.3, actor{a, steady(look)}, actor{f, steady(input{})})
	var told, sentValues []expr.Value
	var join runtime.Payload
	rep := observers.NewReplica(s.a.m.deps.Graphs, s.a.m.deps.Encoder)
	for i := 0; i < 180; i++ {
		in := look
		if i < 3 {
			in.buttons = btnUltimate
		}
		s.drive(0.016, actor{a, steady(in)}, actor{f, steady(input{})})
		for _, e := range s.madeAll() {
			if e.Definition&0xFFFF != 0x02BA {
				continue
			}
			if e.Rotation() != [4]float32{0, 0, 0, 1} || e.Position.X != 0 || e.Position.Z != 0 {
				t.Fatalf("02BA at %v turned %v", e.Position, e.Rotation())
			}
			if v := e.Component().EntityVar(432, false); v != nil {
				sent, ok := rep.Snapshot(e.Script().Source(), false).Vars.Get(driver.VarKey{0, 432})
				if !ok || len(sent.Bindings) != 1 {
					t.Fatalf("#432 in the frames: %+v, %v", sent, ok)
				}
				sentValues = append(sentValues, sent.Value)
				told = append(told, v.Value())
				for _, link := range v.Links {
					if h, ok := link.State.H.(runtime.RemotePayloader); ok && link.State.Active {
						join = runtime.Payload{}
						for _, item := range h.JoinItems() {
							join[item.Name] = item.Value
						}
					}
				}
			}
		}
	}
	if len(told) < 2 {
		t.Fatalf("#432 seen %d times", len(told))
	}
	if left, _ := join["remaining"].(int); join == nil || left >= 20000 {
		t.Fatalf("a client that joins the chase late is told %v", join)
	}
	if !expr.Same(sentValues[0], sentValues[len(sentValues)-1]) {
		t.Fatalf("the frames gave #432 %v, then %v", sentValues[0], sentValues[len(sentValues)-1])
	}
	first, last := told[0].(expr.Vec3), told[len(told)-1].(expr.Vec3)
	if d := math.Hypot(last.X-first.X, last.Z-first.Z); d < 12*0.016*float64(len(told)-1)*0.9 {
		t.Fatalf("#432 went %.2f m over %d frames: %v to %v", d, len(told), first, last)
	}
}

// TestTheDragonsGoWhenTheirHeroIsSwapped: 02BA's pet flag m_deathGeneratesCombatEvent is clear and 0132 runs 20 s; its master's change of hero takes it away at once (petSwapped).
func TestTheDragonsGoWhenTheirHeroIsSwapped(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroGUID(t, testDeps(t), "Hanzo"), 0}, sceneHero{"Bravo", tankHero, 1})
	a, f := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(f, a, [3]float64{-20, 0, 0})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	look := input{held: true, yaw: 7000}
	s.drive(0.3, actor{a, steady(look)}, actor{f, steady(input{})})
	dragons := func() int {
		n := 0
		for _, e := range s.madeAll() {
			if e.Definition&0xFFFF == 0x02BA {
				n++
			}
		}
		return n
	}
	for i := 0; i < 180 && dragons() == 0; i++ {
		in := look
		if i < 3 {
			in.buttons = btnUltimate
		}
		s.drive(0.016, actor{a, steady(in)}, actor{f, steady(input{})})
	}
	if dragons() == 0 {
		t.Fatal("no dragons")
	}
	a.hero.GUID = heroGUID(t, testDeps(t), "Mei")
	s.drive(0.1, actor{a, steady(look)}, actor{f, steady(input{})})
	if n := dragons(); n != 0 {
		t.Fatalf("%d dragons stand after the swap", n)
	}
}

// TestTheDragonsTravelTwelveMetresASecondAlongTheShot: 0132 n3 #215 = 20 s, n4 #681 = 12, n5 #1179 = #1175 + #215 * #681 * #433: n31 chases
// #432 from the arrow's end #1175 along the arrow's way #433, 240 m in 20 s, in equal steps (the client's is a plain lerp by step /
// remaining when node +0x100 reads false, n31's bool fields are all 0).
func TestTheDragonsTravelTwelveMetresASecondAlongTheShot(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroGUID(t, testDeps(t), "Hanzo"), 0}, sceneHero{"Bravo", tankHero, 1})
	a, f := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(f, a, [3]float64{-20, 0, 0})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	look := input{held: true, yaw: 7000}
	s.drive(0.3, actor{a, steady(look)}, actor{f, steady(input{})})
	var first expr.Vec3
	firstFrame, last, lastFrame, steps := 0, expr.Vec3{}, 0, 0.0
	for i := 0; i < 500; i++ {
		in := look
		if i < 3 {
			in.buttons = btnUltimate
		}
		s.drive(0.016, actor{a, steady(in)}, actor{f, steady(input{})})
		for _, e := range s.madeAll() {
			if e.Definition&0xFFFF != 0x02BA {
				continue
			}
			v := e.Component().EntityVar(432, false)
			if v == nil {
				continue
			}
			at, ok := v.Value().(expr.Vec3)
			if !ok {
				t.Fatalf("#432 = %v", v.Value())
			}
			frame := s.a.m.made.Frame()
			switch {
			case firstFrame == 0:
				first, firstFrame = at, frame
			case frame > lastFrame && lastFrame != 0:
				d := math.Hypot(at.X-last.X, at.Z-last.Z)
				if want := 12 * 0.016 * float64(frame-lastFrame); math.Abs(d-want) > 0.01*want {
					t.Fatalf("frame %d: a step of %.4f m, want %.4f", frame, d, want)
				}
				steps++
			}
			last, lastFrame = at, frame
		}
	}
	if steps < 100 {
		t.Fatalf("%v steps seen", steps)
	}
	speed := math.Hypot(last.X-first.X, last.Z-first.Z) / (0.016 * float64(lastFrame-firstFrame))
	t.Logf("%.3f m/s over %d frames from %v to %v", speed, lastFrame-firstFrame, first, last)
	if math.Abs(speed-12) > 0.12 {
		t.Fatalf("%.3f m/s", speed)
	}
}
