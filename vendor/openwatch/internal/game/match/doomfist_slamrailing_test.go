// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/placement"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/testutil"
	"openwatch/internal/vec"
)

// With the game installed: an air Seismic Slam over Rialto's first canal, aimed over the breakable railing on the far quay
// (definition 0x1F31, bit 176; user, 2026-12-07: "it's when ur on the same level as the fence it cancels when it shouldnt",
// "rialto first point. i slammed and it cancels itself"). The client's finder passes the railing and finds the
// terrace behind it: MEASURED, autotest 20261207-120859-sf5 with OW174_CASTPROBE logged found=1 at
// (76.58, 3.77, -11.49) every frame from this pose with the railing standing, and no entity decision on the railing in any of
// the finder's casts. The server's view sweep met the railing's top rail, every lowered try found nothing, and the release
// cancelled the slam (n157). Now the view sweep passes the standing breakable props (placement.Cast.PassProps), finds the
// terrace and the dive goes.
func TestAnAirSlamOverRialtosCanalRailingFindsTheTerraceBehindIt(t *testing.T) {
	game := installedGamePathFile(t)
	lib, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), game, testDeps(t).Graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	mode := uint64(guidname.ModeEscort)
	found, ok := testDeps(t).Maps.Find(guidname.MapRialto, mode, "", false, []int{6, 6})
	if !ok || lib.WorldFor(guidname.MapRialto, found.Name, true, &mode) == nil {
		t.Skip("the game's files cannot be read here")
	}
	a := newBenchWith(t, found, func(d *Deps) { d.Collision = lib })
	p := a.join(1, "Doom", 2)
	a.spawn(p)
	a.pickBody(p, guidname.HeroDoomfist)
	a.run(a.m.assembleEnds.Get() - a.now + 2)
	a.run(3)
	railing := false
	for i := range a.m.solids {
		s := &a.m.solids[i]
		if s.prop && s.bit == 176 && s.object.Definition == 0x0400000000001F31 && !s.broken {
			railing = true
		}
	}
	if !railing {
		t.Fatal("no standing railing 0x1F31 (bit 176) on the quay")
	}
	const yaw, pitch = 2938, 1640 // the user's aim at frame 8589 of run 20261207-113546-sf4
	p.mover.Relocate([3]float64{72.77, 4.44, -24.79})
	rideTick(a, []*Player{p}, 0, 0, yaw, pitch)
	var point expr.Vec3
	foundPoint := false
	for n := 0; n < 14; n++ {
		b := 0
		if n < 11 {
			b = 0x10
		}
		rideTick(a, []*Player{p}, b, 0, yaw, pitch)
		if v, ok := graphVar(p, 0xB27, 431, false).(expr.Vec3); ok && graphVar(p, 0xB27, 1627, false) == true {
			point, foundPoint = v, true
		}
	}
	if !foundPoint {
		t.Fatal("the finder found nothing: the slam cancels at the release")
	}
	t.Logf("#431 %.2f", point)
	if point.Z < -17 || point.Y < 3.5 || point.Y > 4.1 {
		t.Errorf("#431 %.2f, want the terrace behind the railing (y 3.77, z past -17.3; the client's 76.58, 3.77, -11.49)", point)
	}
	if mode := graphVar(p, 0xB27, 59, false); mode == 0 || mode == float64(0) {
		t.Errorf("#59 %v after the release, want the dive (not 0, the cancel)", mode)
	}
}

// With the game installed: an air Seismic Slam aimed at the top of a breakable railing piece on Rialto's balcony (0x1F2F,
// bit 43) from 6 m away and 3 m over it. MEASURED, autotest 20261208-174848-sl2 (r2): the client found the balcony floor at
// the railing's foot and dived (its rows 5388..5390 carry the pull block), while the server's sight rays and candidates met the
// railing, found nothing and the release cancelled the slam (user, 2026-12-08: "doomfist still can't slam into breakable it
// cancels his slam"). The finder's casts that rule a floor out pass the standing props now (placement passProps).
func TestAnAirSlamAtABalconyRailingFindsTheFloorAtItsFoot(t *testing.T) {
	game := installedGamePathFile(t)
	lib, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), game, testDeps(t).Graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	mode := uint64(guidname.ModeEscort)
	found, ok := testDeps(t).Maps.Find(guidname.MapRialto, mode, "", false, []int{6, 6})
	if !ok || lib.WorldFor(guidname.MapRialto, found.Name, true, &mode) == nil {
		t.Skip("the game's files cannot be read here")
	}
	a := newBenchWith(t, found, func(d *Deps) { d.Collision = lib })
	p := a.join(1, "Doom", 2)
	a.spawn(p)
	a.pickBody(p, guidname.HeroDoomfist)
	a.run(a.m.assembleEnds.Get() - a.now + 2)
	a.run(3)
	railing := false
	for i := range a.m.solids {
		s := &a.m.solids[i]
		if s.prop && s.bit == 43 && s.object.Definition == 0x0400000000001F2F && !s.broken && s.low[0] < 78.5 && 78.5 < s.high[0] && s.low[2] < -24.08 && -24.08 < s.high[2] {
			railing = true
		}
	}
	if !railing {
		t.Fatal("no standing railing 0x1F2F (bit 43) under the aim at (78.50, -24.08)")
	}
	const yaw, pitch = 16384, 6824 // the run's aim: at the railing's top (78.50, 4.88, -24.08)
	p.mover.Relocate([3]float64{72.50, 7.88, -24.08})
	rideTick(a, []*Player{p}, 0, 0, yaw, pitch)
	var point expr.Vec3
	foundPoint := false
	for n := 0; n < 14; n++ {
		b := 0
		if n < 11 {
			b = 0x10
		}
		rideTick(a, []*Player{p}, b, 0, yaw, pitch)
		if v, ok := graphVar(p, 0xB27, 431, false).(expr.Vec3); ok && graphVar(p, 0xB27, 1627, false) == true {
			point, foundPoint = v, true
		}
	}
	if !foundPoint {
		t.Fatal("the finder found nothing: the slam cancels at the release")
	}
	t.Logf("#431 %.2f", point)
	if point.Y < 3.5 || point.Y > 4.2 || math.Hypot(point.X-78.5, point.Z+24.08) > 2 {
		t.Errorf("#431 %.2f, want the balcony floor at the railing's foot (the client's ring there; the railing stands 3.63..4.88)", point)
	}
	if mode := graphVar(p, 0xB27, 59, false); mode == nil || expr.Float(mode) == 0 {
		t.Errorf("#59 %v after the release, want the dive (not unset or 0, the cancel)", mode)
	}
}

// A body outside a match (HarnessCollision, the agreement harness) has no map objects: the placement scene's rays that pass the
// standing props run on the map alone and do not reach for a match's objects.
func TestAHarnessPlacementSceneCastsARayThatPassesProps(t *testing.T) {
	floor := collision.FlatWorld(0, 50)
	scene := HarnessCollision(floor).(driver.TeamSweptCollision).PlacementSceneAs(0)
	if _, met := scene.Ray(placement.Cast{Start: placement.Vec{0, 5, 0}, End: placement.Vec{0, -5, 0}, PassProps: true}); !met {
		t.Error("a ray down through the harness floor met nothing")
	}
}

// With the game installed: no air Seismic Slam aims onto the top edge of a railing. In the live match DBBC (2026-12-23, tick 150425)
// the finder's drop met the top of Rialto's railing 0x1F2F (placeable 1011, 4.63..5.88): the dive ended there, the impact played in the
// air at y 5.79 and he fell a metre (players: "slam into props he sometimes instead of phasing lands on top"). The railing's shapes have
// no scene category, so the drops pass it as the finder's other casts do; Dorado's planter has it, and its top still counts
// (TestAnAirSlamOntoADoradoPlanterLandsOnTheStreet).
func TestNoAirSlamAimsOntoARailingsTopEdge(t *testing.T) {
	game := installedGamePathFile(t)
	lib, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), game, testDeps(t).Graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	mode := uint64(guidname.ModeEscort)
	found, ok := testDeps(t).Maps.Find(guidname.MapRialto, mode, "", false, []int{6, 6})
	if !ok || lib.WorldFor(guidname.MapRialto, found.Name, true, &mode) == nil {
		t.Skip("the game's files cannot be read here")
	}
	a := newBenchWith(t, found, func(d *Deps) { d.Collision = lib })
	p := a.join(1, "Doom", 2)
	a.spawn(p)
	a.pickBody(p, guidname.HeroDoomfist)
	a.run(a.m.assembleEnds.Get() - a.now + 2)
	a.run(3)
	var rail *solid
	for i := range a.m.solids {
		if s := &a.m.solids[i]; s.prop && s.object.Placeable == 1011 && s.object.Definition == 0x0400000000001F2F {
			rail = s
		}
	}
	if rail == nil {
		t.Fatal("no railing 0x1F2F at placeable 1011")
	}
	scene := driverCollision{a.m.raysWorld(), a.m}.PlacementSceneAs(0)
	x, y, z := (rail.low[0]+rail.high[0])/2, rail.high[1], (rail.low[2]+rail.high[2])/2
	aims, onTop := 0, 0
	for _, side := range []float64{-1, 1} { // the railing runs along x
		for _, away := range []float64{4, 6, 9} {
			for _, over := range []float64{2, 4, 6} {
				for _, past := range []float64{-0.6, 0, 0.6} { // short of the top edge, at it, past it
					way := vec.Sub([3]float64{x, y, z - side*past}, [3]float64{x, y + over, z + side*away})
					size := math.Sqrt(vec.Dot(way, way))
					answer := placement.FindAim(scene, placement.AimQuery{ // 0xB27 n15's numbers, within a slam's reach
						Eye:  placement.Vec{float32(x), float32(y + over), float32(z + side*away)},
						View: placement.Vec{float32(way[0] / size), float32(way[1] / size), float32(way[2] / size)}, Reach: 20,
						Radius: 0.1, Lift: 0.5, Spacing: 3, DepthCone: 0.15, FitHeight: 1.5, FitWidth: 0.8, SightLow: 1, HasSightLow: true})
					if !answer.Found {
						continue
					}
					aims++
					if at := answer.Point; float64(at[1]) > rail.low[1]+0.6 && math.Abs(float64(at[2])-z) < 0.5 {
						onTop++
					}
				}
			}
		}
	}
	if aims < 10 {
		t.Fatalf("only %d aims found a floor", aims)
	}
	if onTop > 0 {
		t.Errorf("%d of %d aims land on the railing's top edge", onTop, aims)
	}
	// The rays (the finder's drop and sight) pass it as the sweeps do.
	drop := placement.Cast{Start: placement.Vec{float32(x), float32(y + 1), float32(z)}, End: placement.Vec{float32(x), float32(y - 3), float32(z)}}
	if hit, met := scene.Ray(drop); !met || math.Abs(float64(hit.Point[1])-y) > 0.3 {
		t.Fatalf("a ray down onto the top edge (y %.2f) met %v at %.2f", y, met, hit.Point)
	}
	drop.PassUnscened = true
	if hit, met := scene.Ray(drop); met && float64(hit.Point[1]) > rail.low[1]+0.6 {
		t.Errorf("a ray that passes such a prop met it at %.2f", hit.Point)
	}
	spy := &raySpy{Scene: scene}
	placement.FindAim(spy, placement.AimQuery{Eye: drop.Start, View: placement.Vec{0, -1, 0}, Reach: 20, Radius: 0.1, Lift: 0.5,
		Spacing: 3, DepthCone: 0.15, FitHeight: 1.5, FitWidth: 0.8, SightLow: 1, HasSightLow: true})
	if spy.rays == 0 || spy.met > 0 {
		t.Errorf("%d of the finder's %d rays would meet such a prop", spy.met, spy.rays)
	}
}

// raySpy counts the rays cast on a scene, and those that do not pass the props of no scene category (placement.Cast.PassUnscened).
type raySpy struct {
	placement.Scene
	rays, met int
}

func (s *raySpy) Ray(c placement.Cast) (placement.Hit, bool) {
	s.rays++
	if !c.PassUnscened && !c.PassProps {
		s.met++
	}
	return s.Scene.Ray(c)
}
