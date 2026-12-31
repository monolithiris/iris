// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strings"
	"testing"

	"openwatch/internal/game/script/runtime"
)

// TestEveryScriptWorldKnowsTheHeroRoster: the client answers STUConfigVarGetHeroGameplayEntityDef (: the hero record's m_gameplayEntity at
// +0x28) and STUConfigVarGetAllPlaytestReadyHeroes for every entity's graphs alike, a hero body's, a bot's, a made entity's, the mode's. A world
// without the roster answered 94AED9DC with the fallback true, and true == an asset is true: 0x25B4 n3/n4 (the pets'
// "is Echo's entity" switch) took the duplicate side wherever it ran on such a world. The bodies (players and bots, one
// wiring) and the Workshop's world now hold it as the made entities and the map objects do.
func TestEveryScriptWorldKnowsTheHeroRoster(t *testing.T) {
	t.Parallel()
	var torb uint64
	var body uint64
	for _, h := range testDeps(t).Heroes.All() {
		if strings.HasPrefix(h.Name, "Torbj") {
			torb, body = h.GUID, h.Body
		}
	}
	if torb == 0 || body == 0 {
		t.Fatal("no Torbjorn record with a gameplay entity in the install")
	}
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", torb, 0}, sceneHero{"Bravo", tankHero, 1})
	for _, p := range s.order {
		w := p.bodyScript.World
		if got, known := w.HeroBody(torb); !known || got != body {
			t.Errorf("body %d world: HeroBody(Torbjorn) = %#x, %v; want %#x, true", p.body, got, known, body)
		}
		if list, known := w.RosterHeroes(); !known || len(list) == 0 {
			t.Errorf("body %d world: RosterHeroes known=%v (%d), want the playable roster", p.body, known, len(list))
		}
	}
	var _ runtime.HeroRoster = s.order[0].bodyScript.World
}

// TestEchosDuplicatedTurretWearsTheDuplicateLook: the other side of 0x25B4 n4. Echo who duplicates Torbjorn and throws his
// turret: the turret's pawn is Echo's copy (pawn IsClone, or STUConfigVarGetHeroGameplayEntityDef(HeroOf(pawn)) == Echo's entity 004:2593), so the
// switch takes the true side (s8 n12 / s10 n14, effect 030:3398 with the voxel material 026:3C3) as the client draws it.
// The roster answer must not lose that: a roster that answers every hero's record keeps Echo's.
func TestEchosDuplicatedTurretWearsTheDuplicateLook(t *testing.T) {
	t.Parallel()
	var echo, torb uint64
	for _, h := range testDeps(t).Heroes.All() {
		switch {
		case h.Name == "Echo":
			echo = h.GUID
		case strings.HasPrefix(h.Name, "Torbj"):
			torb = h.GUID
		}
	}
	lib := floorLibrary(t, practice([2]int{1, 1})) // a floor for the kit to land on (torbScene)
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = lib }, sceneHero{"Alpha", echo, 0}, sceneHero{"Bravo", torb, 1})
	s.acked = map[*Player]int{} // the copy's controls reach it once its create arrived (settlePossessions)
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.2, actor{a, steady(input{})}, actor{e, steady(input{})})
	s.drive(0.016, actor{a, steady(input{buttons: btnUltimate})}, actor{e, steady(input{})})
	s.drive(2.5, actor{a, steady(input{})}, actor{e, steady(input{})})
	look := input{pitch: 4000, held: true}
	press := look
	press.buttons = btnShift
	s.drive(0.05, actor{a, steady(press)}, actor{e, steady(input{})})
	s.drive(4, actor{a, steady(look)}, actor{e, steady(input{})})
	turret := torbTurretOf(s)
	if turret == nil {
		for _, m := range s.madeAll() {
			t.Logf("made %#x died %v", m.Definition, m.Died())
		}
		t.Fatalf("no turret 4 s after Echo pressed shift as the duplicate of Torbjorn (driving a copy: %v)", a.driven() != nil)
	}
	var mirrored bool
	for _, inst := range turret.Component().Instances() {
		if inst.Graph.Index != 0x25B4 {
			continue
		}
		for _, st := range inst.States() {
			if (st.Node.Pos == 12 || st.Node.Pos == 14) && st.Active {
				mirrored = true
			}
		}
	}
	if !mirrored {
		t.Error("the duplicated turret runs no 0x25B4 true side (n12/n14): Echo's copy's turret lost the duplicate look")
	}
}
