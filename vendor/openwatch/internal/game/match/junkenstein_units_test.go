// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// moanStimulus is the stimulus of the criterion 0x21DA, which 0xCBF n1 asks of the unit's controller every 3 to 10 s. The lines are in
// the voice set of the unit's body (0x141), and the controller has none.
const moanStimulus = 0x0EE00000000006B4

// moans counts the moans of the entity the player's client was sent.
func (o *testBox) moans(entity uint32) int {
	n := 0
	for _, s := range o.sent {
		if s.id == messages.VoiceLineID && s.value["+0x78"].(jamcodec.Message)["+0x0"] == entity && s.value["+0x88"] == uint64(moanStimulus) {
			n++
		}
	}
	return n
}

// Catches: a unit of a wave that stands there at once and is mute. Its body graph 0xC89 plays the entrance (n16 -> n12 -> n11, the clip
// of the alias 0x451 in which it gets up, over 2.5 s) when the engine tells the body "spawned". Its moans are asked of its controller.
func TestJunkensteinsUnitsRiseAndMoan(t *testing.T) {
	const (
		makeZomnic, makeZombardier = 0x02400000000006D8, 0x02400000000006D9 // to 0xCB3 n105 -> n108 and n106 -> n110
		unitGraph, entranceState   = 0xC89, 3
	)
	game, ok := testDeps(t).Maps.Find(guidname.MapJunkensteinsRevenge, guidname.ModeJunkensteinsRevenge, "Junkenstein's Revenge", false, []int{4})
	if !ok {
		t.Fatal("Junkenstein's Revenge is unavailable")
	}
	lib := gameModels(t)
	lib.WorldWhenReady(game.MapGUID, game.Name, &game.ModeGUID)
	lib.Wait()
	if lib.NavigationNow(game.MapGUID) == nil { // a unit off the main path blows up at once (0xC87 n18)
		t.Skip("the map's navigation did not load")
	}
	a := newBenchCard(t, game, guidname.TypeCard|0x3C, func(d *Deps) { d.Collision, d.Rand = lib, expr.NewRand(1) })
	p := a.join(1, "Defender", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroSoldier76)
	client := viewOf(t, a, p)
	for i := 0; a.m.stage() < 2; i++ {
		if i > 120 {
			t.Fatal("the first wave does not begin")
		}
		liveAcked(a, 0.5, p)
	}
	at := expr.Vec3{X: expr.F32(p.mover.Position[0] + 6), Y: expr.F32(p.mover.Position[1]), Z: expr.F32(p.mover.Position[2])}
	for _, message := range []uint64{makeZomnic, makeZombardier} {
		a.m.modePlay.mode.Comp.SendMessage(message, &runtime.Params{ByID: map[int]expr.Value{0x3B3: at}}, GameModeEntity)
	}
	for range 24 {
		a.keepAlive([]*Player{p})
		liveAcked(a, 0.5, p)
	}
	checked := map[uint64]int{}
	for e := range a.m.made.Each() {
		if kind := e.Definition & 0xFFFF; kind != 0x16BE && kind != 0x171C || e.Died() {
			continue
		}
		first := client.Entity(e.ID).Applied[0].Tick
		if a.tick-first < 700 { // 11 s: a moan comes in the first 10
			continue
		}
		checked[e.Definition]++
		edges := client.Edges(e.ID, unitGraph, entranceState)
		if len(edges) != 2 || edges[0].Tick != first || edges[1].Tick-first < 150 || edges[1].Tick-first > 160 {
			t.Errorf("the client has the %s's entrance %v, first shown at tick %d; want it on from there for 2.5 s", e.Name(), edges, first)
		}
		if a.boxes[p].moans(e.ID) == 0 {
			t.Errorf("the %s does not moan in 11 s", e.Name())
		}
	}
	if len(checked) != 2 {
		t.Fatalf("%d kinds of unit lived 11 s, want a Zomnic and a Zombardier", len(checked))
	}
}

// Catches: a Zomnic of .hero, .bot or .pocket that is mute: its moan is asked of the player's own entity.
func TestAZomnicMoansHoweverItIsMade(t *testing.T) {
	t.Parallel()
	const zomnic = 0x02E0000000000175
	for _, kind := range []string{"hero", "bot", "pocket"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) }, sceneHero{"Alpha", strikeHero, 0})
			p := s.order[0]
			unit := p
			if kind == "hero" {
				s.a.m.SwitchHero(p, zomnic)
			} else {
				unit = spawnBotOf(t, s, p, zomnic, gamehost.BotOptions{Pocket: kind == "pocket", Passive: true})
			}
			ackedDrive(s, p)(12, nil)
			if s.a.boxes[p].moans(unit.body) == 0 {
				t.Errorf("the Zomnic %08X does not moan in 12 s", unit.body)
			}
		})
	}
}
