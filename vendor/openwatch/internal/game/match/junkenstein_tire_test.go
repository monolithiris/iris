// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/jamcodec"
)

// The Shock-Tire of Junkenstein's Revenge: its body (hero 0x176) and the controller the body names.
const (
	shockTire      = 0x04000000000016D6
	shockTireBrain = 0x04000000000016D7
)

func junkensteinGame(t *testing.T) catalog.GameMap {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapJunkensteinsRevenge, guidname.ModeJunkensteinsRevenge, "Junkenstein's Revenge", false, []int{4})
	if !ok {
		t.Fatal("Junkenstein's Revenge is unavailable")
	}
	return game
}

// The fourth wave (0xCB3 n134) sends a tire from each of the three points 0x315, 0x314 and 0x313, 5, 20 and 35 s in. Each runs to
// the castle door (0xC88) and takes 180 of it at Legendary (0xC89 n62). Catches: the out-of-world solids round the spawn walls
// killing the units that come out through them.
func TestJunkensteinShockTiresBlowUpAtTheGate(t *testing.T) {
	const gateHint = 0x0D800000000020B5
	game := junkensteinGame(t)
	lib := gameModels(t)
	lib.WorldWhenReady(game.MapGUID, game.Name, &game.ModeGUID)
	lib.Wait()
	lib.NavigationNow(game.MapGUID)
	a := newBenchCard(t, game, guidname.TypeCard|0x3E, serverOnly(func(d *Deps) { d.Collision, d.Rand = lib, expr.NewRand(1) }))
	if a.m.baseWorld() == nil || a.m.navigation() == nil {
		t.Skip("the map's collision did not load")
	}
	var gate [3]float64
	for _, p := range a.m.deps.Graphs.Placeables(game.MapGUID) {
		if data.GUID(p.Instance("STUECHintPointInstanceData")["m_identifier"]) == gateHint {
			gate = p.Position
		}
	}
	p := a.join(1, "Defender", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroSoldier76)
	for waited := 0.0; a.m.stage() < 2 && waited < 45; waited += 0.5 {
		a.run(0.5)
	}
	a.run(0.5)
	for range 3 { // the end of a wave (0x6C5) begins the next
		a.m.modeMessage(guidname.TypeMessage|0x6C5, nil, GameModeEntity)
		a.run(0.1)
	}
	var taken []float64
	blown := map[uint32]float64{}
	runtime.RanHook = func(inst *runtime.Instance, n *graph.Node) {
		switch {
		case inst.Graph.Index == 0xCA7 && n.Pos == 32: // the door takes a hit
			taken = append(taken, expr.Float(inst.FindVar(expr.InstanceScope, 476, true).Value()))
		case inst.Graph.Index == 0xC89 && n.Pos == 45:
			if e := a.m.made.Get(inst.Comp.Entity); e != nil && e.Definition == shockTire {
				blown[e.ID] = math.Hypot(e.Position.X-gate[0], e.Position.Z-gate[2])
			}
		}
	}
	t.Cleanup(func() { runtime.RanHook = nil })
	tires := map[uint32]expr.Vec3{}
	for end := a.now + 46; a.now < end && len(taken) < 3 && !a.m.over(); {
		a.keepAlive([]*Player{p})
		a.run(0.064)
		for _, e := range a.m.made.Entities() {
			if !e.Body || a.m.madeTeam(e) != 1 || e.Died() {
				continue
			}
			if e.Definition != shockTire {
				a.takeUnit(e)
			} else if _, seen := tires[e.ID]; !seen {
				tires[e.ID] = e.Position
			}
		}
	}
	if len(tires) != 3 || len(blown) != 3 {
		t.Fatalf("%d of the wave's 3 tires came and %d blew up: %v", len(tires), len(blown), tires)
	}
	for id, d := range blown {
		if d > 3 {
			t.Errorf("the tire from %v blew up %.1f m from the door's hint", tires[id], d)
		}
	}
	if len(taken) != 3 || taken[0] != 180 || taken[1] != 180 || taken[2] != 180 {
		t.Errorf("the door took %v, want 180 of each tire", taken)
	}
}

// Dr. Junkenstein calls out half a second after a tire is made: 0xC93 n3 asks the criterion 0xAD4 of the map's voice over the castle
// (0x36DA, tag 0x929), a map object. Catches: an object with a voice set saying nothing.
func TestJunkensteinCallsOutAShockTire(t *testing.T) {
	const voice, fireInTheHole = 0x04000000000036DA, 0x0D80000000000AD4
	a := newBenchCard(t, junkensteinGame(t), guidname.TypeCard|0x3C, serverOnly(nil))
	p := a.join(1, "Defender", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroSoldier76)
	for waited := 0.0; a.m.stage() < 2 && waited < 45; waited += 0.5 {
		a.run(0.5)
	}
	var speaker uint32
	for _, r := range a.m.objects.Runners {
		if r.Definition == voice {
			speaker = r.Entity()
		}
	}
	at := p.feet()
	if _, ok := a.m.madeSet().MakeEntity(nodes.Making{Maker: GameModeEntity, Definition: shockTire, Controller: shockTireBrain, HasTeam: true, Team: 1,
		Position: expr.Vec3{X: at[0] + 20, Y: at[1], Z: at[2]}}); !ok || speaker == 0 {
		t.Fatalf("made the tire %v, the map's voice is %X", ok, speaker)
	}
	box := a.boxes[p]
	sent := len(box.sent)
	a.run(1)
	for _, m := range box.sent[sent:] {
		if m.id == messages.VoiceLineID && uint32(jamcodec.UintAt(jamcodec.MessageAt(m.value, "+0x78"), "+0x0")) == speaker &&
			slices.Contains(a.m.deps.Comms.Named(fireInTheHole), jamcodec.UintAt(m.value, "+0x88")) {
			return
		}
	}
	t.Fatalf("the voice %X said nothing for the tire", speaker)
}
