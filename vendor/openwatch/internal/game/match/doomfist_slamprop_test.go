// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/testutil"
)

// With the game installed: an air Seismic Slam aimed onto one of Dorado's planters (definition 0x1233; user: "slam cancels over
// breakable objects"). The finder (0xB27 n15) puts #431 on the planter's top and the dive's PhysicsExplosion (n145) breaks the
// planter before the dive's MoveTo (n18) comes there. By default the flight goes on to the point, as the client's flight
// does, and the impact (#59 = 3) plays in the air at the planter's top (the user, 2026-12-07: "it shouldnt stop
// when the prop breaks"). Under bodyscript.EnvFlightLostGround `on` the flight stops when its destination loses its ground
// (mover.StopOnLostGround), the MoveTo takes its abort (n127: the dive goes on) and the impact plays where the body lands, on
// the street.
func TestAnAirSlamOntoADoradoPlanterLandsOnTheStreet(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(map[bool]string{false: "client", true: "lost-ground"}[stop], func(t *testing.T) { slamOntoPlanter(t, stop) })
	}
}

// slamOntoPlanter is the slam of TestAnAirSlamOntoADoradoPlanterLandsOnTheStreet, with the switch on when stop is set.
func slamOntoPlanter(t *testing.T, stop bool) {
	game := installedGamePathFile(t)
	lib, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), game, testDeps(t).Graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	const dorado, escort = guidname.MapDorado, guidname.ModeEscort
	found, ok := testDeps(t).Maps.Find(dorado, escort, "", false, []int{6, 6})
	mode := uint64(escort)
	if !ok || lib.WorldFor(dorado, found.Name, true, &mode) == nil {
		t.Skip("the game's files cannot be read here")
	}
	a := newBenchWith(t, found, func(d *Deps) {
		d.Collision = lib
		if stop {
			d.Settings.Body = bodyscript.NewSettings(func(name string) string {
				if name == bodyscript.EnvFlightLostGround {
					return "on"
				}
				return ""
			})
		}
	})
	p := a.join(1, "Doom", 1)
	a.spawn(p)
	a.pickBody(p, guidname.HeroDoomfist)
	a.run(a.m.assembleEnds.Get() - a.now + 2)
	a.run(5)
	const x, z = -19.68, -3.94 // over the planter at -20.82..-18.53, -5.10..-2.77
	var planter *solid
	for i := range a.m.solids {
		s := &a.m.solids[i]
		a.m.refresh(s, i)
		if s.prop && s.object.Definition == 0x0400000000001233 && s.low[0] < x && x < s.high[0] && s.low[2] < z && z < s.high[2] {
			planter = s
		}
	}
	if planter == nil {
		t.Fatal("no planter under the slam")
	}
	p.mover.Relocate([3]float64{x, planter.high[1] + 10, z})
	rideTick(a, []*Player{p}, 0, 0, 16384, 15000)
	impact, air := -1, false
	var at [3]float64
	for i := 0; i < 200; i++ {
		b := 0
		if i >= 1 && i < 4 {
			b = 0x10
		}
		rideTick(a, []*Player{p}, b, 0, 16384, 15000)
		if impact < 0 && graphVar(p, 0xB27, 59, false) == 3 {
			impact, at, air = i, p.mover.Position, p.mover.Airborne()
		}
	}
	t.Logf("impact at tick %d at %.2f (in the air %v), the planter %.2f..%.2f broken %v; the body now at %.2f", impact, at, air,
		planter.low[1], planter.high[1], planter.broken, p.mover.Position)
	if impact < 0 {
		t.Fatal("the slam made no impact (#59 = 3)")
	}
	if !planter.broken {
		t.Fatal("the dive's blast left the planter whole: the case is not the one this test is for")
	}
	switch {
	case stop && (air || at[1] > planter.low[1]):
		t.Errorf("the impact at %.2f (in the air %v): want it on the ground under the planter's foot (%.2f)", at, air, planter.low[1])
	case !stop && (!air || at[1] < planter.low[1]+0.5):
		t.Errorf("the impact at %.2f (in the air %v): want it in the air over the planter's foot (%.2f), where the client's flight ends",
			at, air, planter.low[1])
	}
}

// With the game installed: a blast takes a breakable prop by the distance to the closest point of its shapes, as the client's
// explosion form measures it to each zone's body, not by the box round the prop. Catches: the air slam's
// dive blast (0xB27 n145: radius 2, prop damage 30) breaking Dorado's planter from 1.23 m over the corner of its box, where its
// shapes are more than 2 m away (MEASURED in TestAnAirSlamOntoADoradoPlanterLandsOnTheStreet), so the planter broke before the dive
// came to its rim and the impact played in the air.
func TestABlastBreaksAPropByItsShapesNotItsBox(t *testing.T) {
	a, planter := doradoPlanter(t)
	blast := func(at expr.Vec3) {
		a.m.blastProps(nodes.Explosion{Position: at, Radius: 2, Strength: 30, PropDamage: -1, Level: 1})
	}
	blast(expr.Vec3{X: -18.46, Y: 4.88, Z: -4.25}) // the dive's blast that broke it: 1.23 m from the box, over 2 m from the shapes
	if planter.broken {
		t.Fatal("a blast 1.23 m from the planter's box and over 2 m from its shapes broke it")
	}
	blast(expr.Vec3{X: -18.46, Y: 3.2, Z: -4.25}) // over the rim the dive comes to
	if !planter.broken {
		t.Fatalf("a blast over the planter's rim left it whole (health %v)", a.m.props.Zones[planter.object.Placeable].Health)
	}
}

// doradoPlanter is a bench on Dorado (escort) with the game installed and the planter under the air slam of
// TestAnAirSlamOntoADoradoPlanterLandsOnTheStreet.
func doradoPlanter(t *testing.T) (*bench, *solid) {
	game := installedGamePathFile(t)
	lib, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), game, testDeps(t).Graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	const dorado, escort = guidname.MapDorado, guidname.ModeEscort
	found, ok := testDeps(t).Maps.Find(dorado, escort, "", false, []int{6, 6})
	mode := uint64(escort)
	if !ok || lib.WorldFor(dorado, found.Name, true, &mode) == nil {
		t.Skip("the game's files cannot be read here")
	}
	a := newBenchWith(t, found, func(d *Deps) { d.Collision = lib })
	a.run(1)
	const x, z = -19.68, -3.94
	for i := range a.m.solids {
		s := &a.m.solids[i]
		a.m.refresh(s, i)
		if s.prop && s.object.Definition == 0x0400000000001233 && s.low[0] < x && x < s.high[0] && s.low[2] < z && z < s.high[2] {
			return a, s
		}
	}
	t.Fatal("no planter at the slam's place")
	return nil, nil
}
