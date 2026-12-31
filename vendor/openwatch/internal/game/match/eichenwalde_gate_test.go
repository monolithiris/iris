// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// The castle gate of Eichenwalde's last point is two objects: 0x20E4 (the low leaves, hinged at the ground) and 0x16B8 (the high
// leaves, hinged 7.15 m up), both opened by the 14 s clip of alias 0x11 when the payload reaches the gate. 0x16B8's body-only hulls
// (mask 0x98) hang on bones 140 and 141, which the model's skeleton chunk puts under the leaves 106 and 105: they must swing open
// with the leaves. Read as root bones they stood in the open gateway, and the server stopped the players the client let through.
const (
	eichenwaldeLowGate  = 0x04000000000020E4
	eichenwaldeHighGate = 0x04000000000016B8
)

// castleRun is a Hybrid match on Eichenwalde whose payload has been taken and follows its route.
type castleRun struct {
	*bench
	players []*Player
	cart    *mapobjs.Runner
	gates   []int // the leaves' solids
	high    *solid
}

// ride puts the attackers on the payload and the defenders out of reach above it, and steps.
func (g *castleRun) ride() {
	at, _, _ := g.cart.Pose()
	g.stand(at)
	g.step()
}

// stand puts the attackers on a place and the defenders out of reach above it.
func (g *castleRun) stand(at [3]float64) {
	attacking := expr.Int(modeVar(g.m.modePlay.mode, modeAttacking))
	for k, p := range g.players {
		if !p.hasBody {
			continue
		}
		pos := expr.Vec3{X: at[0] + 0.6*float64(k/2-1), Y: at[1] + 1, Z: at[2]}
		if p.team != attacking {
			pos.Y += 30
		}
		g.m.teleportOther(p.body, pos)
	}
}

// toTheGate plays a match of the card until its payload moves.
func toTheGate(t *testing.T, card uint64) *castleRun {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapEichenwalde, guidname.ModeHybrid, "", false, []int{3, 3})
	if !ok {
		t.Skip("no Eichenwalde Hybrid in the map data")
	}
	library := realMapLibrary(t, game.MapGUID, game.Name, game.ModeGUID)
	a := newBenchCard(t, game, card, serverOnly(func(d *Deps) { d.Collision = library }))
	var players []*Player
	for i := 0; i < 6; i++ {
		players = append(players, a.join(uint64(i+1), string(rune('a'+i)), i%2))
	}
	for _, p := range players {
		a.spawn(p)
	}
	heroes := []uint64{chargeHero, strikeHero, guidname.HeroTracer}
	for i, p := range players {
		a.pick(p, heroes[i/2])
	}
	// The first point falls to the clock: the attack reaches the escort.
	for i := 0; i < 240*62 && (a.m.modePlay.mode == nil || modeStage(a) != 3); i++ {
		a.step()
		if i%125 == 0 && a.m.modePlay.mode != nil && modeStage(a) < 3 {
			_, _ = a.m.SetRemainingTime(players[0], 1)
		}
	}
	r := a.m.modePlay.mode
	if r == nil || modeStage(a) != 3 {
		t.Fatalf("the match did not reach the escort (stage %d)", modeStage(a))
	}
	_, _ = a.m.SetRemainingTime(players[0], 900)
	var cart *mapobjs.Runner
	for _, o := range a.m.objects.Runners {
		for _, g := range o.Graphs {
			if g.Index == 0x1225 && o.Routed() && !o.Gone {
				cart = o
			}
		}
	}
	if cart == nil {
		t.Fatal("no payload")
	}
	var gates []int
	for i := range a.m.solids {
		if d := a.m.solids[i].object.Definition; d == eichenwaldeLowGate || d == eichenwaldeHighGate {
			gates = append(gates, i)
		}
	}
	if len(gates) != 2 {
		t.Fatalf("gate solids %v, want the two leaves' objects", gates)
	}
	high := &a.m.solids[gates[len(gates)-1]]
	if high.object.Definition != eichenwaldeHighGate {
		high = &a.m.solids[gates[0]]
	}
	g := &castleRun{bench: a, players: players, cart: cart, gates: gates, high: high}
	for i := 0; i < 62*120 && !cart.Following(); i++ {
		point, _ := modeVar(r, modePhaseEnd).(expr.Entity)
		var at [3]float64
		for _, o := range a.m.objects.Runners {
			if o.Entity() == point.ID {
				at, _, _ = o.Pose()
			}
		}
		g.stand(at)
		a.step()
	}
	if !cart.Following() {
		t.Fatal("the payload does not move")
	}
	return g
}

// TestEichenwaldeGateOpensForBodies drives a graph-run Hybrid match until the payload has opened the castle gate and checks the
// gate's own solids against rays at body heights through the doorway: all stopped while it is shut, none once its clip has ended.
// The rubble object (0x19D3) that rises behind the payload later is another solid and not checked here.
func TestEichenwaldeGateOpensForBodies(t *testing.T) {
	g := toTheGate(t, 0x6D)
	a, cart, gates := g.bench, g.cart, g.gates
	// The doorway: rays along the route (horizontal, 8 m from 3 m before the gate's line) across the opening between the hinges
	// (±3.8 m) at body heights above the floor (12.7).
	dx, dz := 1.3, 4.9
	n := math.Hypot(dx, dz)
	dx, dz = dx/n, dz/n
	doorway := func(each func(origin [3]float64, label string)) {
		for _, h := range []float64{0.3, 0.8, 1.4, 2.0} {
			for off := -3.0; off <= 3.01; off += 0.5 {
				origin := [3]float64{88.5 + dz*off - dx*3, 12.7 + h, -65.6 - dx*off - dz*3}
				each(origin, fmt.Sprintf("height %.1f across %+.1f", h, off))
			}
		}
	}
	gateStops := func(origin [3]float64) (uint64, bool) {
		for _, k := range gates {
			s := &a.m.solids[k]
			a.m.refresh(s, k)
			if _, _, hit := s.body.Ray(origin, [3]float64{dx, 0, dz}, 8, collision.Team0); hit {
				return s.object.Definition, true
			}
		}
		return 0, false
	}
	doorway(func(origin [3]float64, label string) {
		if _, hit := gateStops(origin); !hit {
			t.Errorf("the shut gate lets a body through at %s", label)
		}
	})
	opened := false
	for i := 0; i < 62*120 && !opened; i++ {
		g.ride()
		alias, elapsed, play, _, ok := nodes.PlayingLayer(g.high.runner.Comp)
		opened = ok && alias == 0x0C80000000000011 && play > 0 && elapsed >= play
	}
	if !opened {
		t.Fatalf("the gate did not open (payload at %.1f m)", cart.Distance())
	}
	doorway(func(origin [3]float64, label string) {
		if definition, hit := gateStops(origin); hit {
			t.Errorf("the open gate (%#x) stops a body at %s", definition, label)
		}
	})
}

// Catches (#754, live): the rubble that rises in the gate behind the payload stayed up for the server through a ranked match's
// second round, and stopped the payload's riders in the gate. Its graph 0xE41 lowers it by ending the Anim state that raised it.
func TestEichenwaldesGateRubbleIsDownAgainForTheSecondRound(t *testing.T) {
	g := toTheGate(t, guidname.CardCompetitiveSeason32)
	const definition = 0x04000000000019D3
	number := slices.IndexFunc(g.m.solids, func(s solid) bool { return s.object.Definition == definition })
	if number < 0 {
		t.Fatal("no rubble")
	}
	rubble := &g.m.solids[number]
	down := func() bool {
		g.m.refresh(rubble, number)
		return rubble.shut()
	}
	if !down() {
		t.Fatal("the rubble is up before the payload has passed the gate")
	}
	for i := 0; i < 62*120 && !(rubble.slide.built && rubble.slide.elapsed > 1); i++ {
		g.ride()
		g.m.refresh(rubble, number)
	}
	if down() {
		t.Fatalf("the rubble did not rise behind the payload (at %.1f m)", g.cart.Distance())
	}
	_, _ = g.m.SetRemainingTime(g.players[0], 1)
	for i := 0; i < 62*120 && modeStage(g.bench) != 1; i++ {
		g.step()
	}
	if modeStage(g.bench) != 1 {
		t.Fatalf("the second round did not come (stage %d)", modeStage(g.bench))
	}
	g.run(6) // the graph waits 4 s after the reset
	if !down() {
		t.Errorf("the rubble is still up in the second round: box %.2f to %.2f, want %.2f to %.2f", rubble.low, rubble.high, rubble.slide.restLow, rubble.slide.restHigh)
	}
}
