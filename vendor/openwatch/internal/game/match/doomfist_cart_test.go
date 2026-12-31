// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/testutil"
)

// doradoRide is Dorado in Escort at the match's stage with two attackers on the payload cart: Doomfist and a second hero, who
// keeps the cart moving while Meteor Strike phases Doomfist out (a phased-out hero does not push it). Skipped where the game is not.
func doradoRide(t *testing.T) (*bench, *Player, *Player, *mapobjs.Runner) {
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
	var cart *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if _, runs := r.Runs(0x1225); runs {
			cart = r
		}
	}
	if cart == nil {
		t.Fatal("Dorado has no cart")
	}
	p := a.join(1, "Doom", 1) // an attacker
	a.spawn(p)
	a.pickBody(p, guidname.HeroDoomfist)
	q := a.join(2, "Pusher", 1)
	a.spawn(q)
	a.pickBody(q, guidname.HeroReinhardt)
	a.run(a.m.assembleEnds.Get() - a.now + 2)
	a.run(48)
	if modeStage(a) != 3 {
		t.Fatalf("stage %d after the setup", modeStage(a))
	}
	at, _, _ := cart.Pose()
	p.mover.Relocate([3]float64{at[0], at[1] + 4, at[2]})
	q.mover.Relocate([3]float64{at[0] - 1.5, at[1] + 4, at[2]})
	for range 120 {
		rideTick(a, []*Player{p, q}, 0, 0, 0, 0)
	}
	if p.mover.Parent() != cart.Entity() {
		t.Fatalf("dropped onto the cart at %v the body stands at %v with parent %#x, want the cart %#x", at, p.mover.Position, p.mover.Parent(), cart.Entity())
	}
	return a, p, q, cart
}

// rideTick sends each player one command (the first player the buttons and the forward throttle, all aimed at yaw and pitch)
// and runs a tick.
func rideTick(a *bench, ps []*Player, buttons, forward, yaw, pitch int) {
	for i, p := range ps {
		frame := uint32(a.tick)
		if p.lastCommand != nil {
			frame = p.lastCommand.Frame
		}
		c := commands.Command{Frame: frame + 1, Yaw: yaw, Pitch: pitch, Subframe: commands.NoSubframe}
		if i == 0 {
			c.Buttons, c.Forward = buttons, forward
		}
		p.TakeCommands([]commands.Command{c})
	}
	a.run(0.016)
}

// graphVar is the value of variable id in the body's instance of graph (global: the entity's).
func graphVar(p *Player, graph, id int, global bool) any {
	g := 0
	if global {
		g = 1
	}
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index == graph {
			return inst.Evaluate(map[string]any{"$": "STUConfigVarDynamic", "m_identifier": id, "m_global": g}, nil)
		}
	}
	return nil
}

// With the game installed: Seismic Slam onto Dorado's moving cart (testers: "no slam VFX on moving platforms sometimes").
// Ground slams from the street behind the cart and air slams from 11 m over it: every one that lands on the cart reaches
// the impact (0xB27 #59 = 3, the switch n20's case n150) and begins the wave (s44, n95's Shockwave, its effect 0x1DD9) on
// the server, as one on the street does. What the client does not draw there is the deferred decals (KNOWN-GAPS.md,
// gap-decals-on-entities), which no server data reaches.
func TestDoomfistsSlamsOntoTheMovingCartBeginTheirImpact(t *testing.T) {
	a, p, q, cart := doradoRide(t)
	onCart := 0
	slam := func(label string, at [3]float64, pitch int) {
		p.mover.Relocate(at)
		start := p.mover.Position
		impact, wave, parent := -1, -1, uint32(0)
		for i := 0; i < 120; i++ {
			b := 0
			if i >= 1 && i < 4 {
				b = 0x10
			}
			rideTick(a, []*Player{p, q}, b, 0, 16384, pitch)
			if impact < 0 && graphVar(p, 0xB27, 59, false) == 3 {
				impact = i
			}
			if impact >= 0 && i == impact+3 {
				parent = p.mover.Parent()
			}
			if wave < 0 && activeStates(p)["gB27:n95:StateShockwave"] {
				wave = i
			}
		}
		if parent == cart.Entity() {
			onCart++
		}
		if impact < 0 || wave < 0 || wave-impact > 10 {
			t.Errorf("%s from %v: the impact (#59 = 3) at tick %d and the wave (s44) at tick %d; want both, the wave within 10 ticks",
				label, start, impact, wave)
		}
		for range 400 { // the cooldown
			rideTick(a, []*Player{p, q}, 0, 0, 16384, 0)
		}
	}
	for _, back := range []float64{3, 5.5, 7, 8.5} {
		at, _, _ := cart.Pose()
		slam("ground slam", [3]float64{at[0] - back, at[1] + 1.5, at[2]}, 0)
	}
	for range 4 {
		at, _, _ := cart.Pose()
		p.mover.Relocate([3]float64{at[0], at[1] + 4, at[2]})
		for range 60 {
			rideTick(a, []*Player{p, q}, 0, 0, 16384, 0)
		}
		at, _, _ = cart.Pose()
		slam("air slam", [3]float64{at[0] - 1.5, at[1] + 11, at[2]}, 16000)
	}
	if onCart < 4 {
		t.Fatalf("only %d of the 8 slams ended on the cart: the test does not show slams onto it", onCart)
	}
}

// With the game installed: Meteor Strike onto Dorado's moving cart (testers: "ult cam sent above the sky box when trying to
// land on moving platforms"). From the cart and from 3, 6 and 9 m behind it, walking onto it during the aim, low and high
// (the column's button, 0xC51 n63 #10906): the body stays within the column's reach (n70 m_maxColumnHeight #10966 10 m
// or #10967 20 m) of the roofs by the route and every record that names the cart keeps a place in the cart's frame. After the landing
// the cart carries the body away from #431, the world point the landing casts found at the press (n124, n123, n125), and
// the switch n87 (distance(owner, #431) > 0.5, polled) begins WaitForServer n180 and the teleport n9 to #431 again: the
// graph's own way, which the client runs alike (INFERRED: no retail capture).
func TestMeteorStrikeOntoTheMovingCartKeepsTheBodyInTheMap(t *testing.T) {
	a, p, q, cart := doradoRide(t)
	for k := 0; k < 8; k++ {
		high, back := k%2 == 1, float64(k/2)*3
		at, _, _ := cart.Pose()
		p.mover.Relocate([3]float64{at[0] - back, at[1] + 4, at[2]})
		for range 30 {
			rideTick(a, []*Player{p, q}, 0, 0, 16384, 0)
		}
		if _, err := a.m.FillUltimate(p, 1); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 230; i++ {
			b, f := 0, 0
			switch {
			case i < 3:
				b = btnUltimate
			case i >= 120 && i < 123:
				b = btnPrimary // land
			}
			if high && i >= 30 && i < 120 {
				b |= 0x02
			}
			if back > 0 && i >= 30 && i < 115 {
				f = 127
			}
			rideTick(a, []*Player{p, q}, b, f, 16384, 0)
			if c, _, _ := cart.Pose(); p.mover.Position[1] > c[1]+35 { // the highest column (20 m + 1) over Dorado's roofs by the route
				t.Errorf("k %d tick %d: the body is at %v, the cart at %v", k, i, p.mover.Position, c)
			}
			for _, s := range p.mover.History() {
				if s.Parent != 0 && math.Abs(s.Local[0])+math.Abs(s.Local[1])+math.Abs(s.Local[2]) > 8 {
					t.Errorf("k %d tick %d: the record of frame %d names parent %#x with the place %v (world %v)", k, i, s.Frame, s.Parent, s.Local, s.Position)
				}
			}
		}
		for range 60 {
			rideTick(a, []*Player{p, q}, 0, 0, 16384, 0)
		}
	}
}
