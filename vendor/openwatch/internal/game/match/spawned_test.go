// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/nodes"
)

// modeBodies is a match of the mode on the map with one player a team, each picked the hero and played until the controller's
// graph made both bodies.
func modeBodies(t *testing.T, mapGUID, modeGUID uint64, mode string, hero uint64) (*bench, *Player, *Player) {
	t.Helper()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(mapGUID, modeGUID, mode, false, []int{1, 1})
	if !ok {
		t.Skipf("no %s map %X in the map list", mode, mapGUID)
	}
	a := newBenchWith(t, game, nil)
	p, q := a.join(1, "blue", 0), a.join(2, "red", 1)
	a.spawn(p)
	a.spawn(q)
	a.pick(p, hero)
	a.pick(q, hero)
	for i := 0; i < 60*62 && !(p.hasBody && q.hasBody && p.hero.GUID == hero); i++ {
		a.step()
	}
	if !p.hasBody || !q.hasBody || p.controller == nil {
		t.Fatalf("no bodies from the controllers' graphs after a minute (%v %v)", p.hasBody, q.hasBody)
	}
	return a, p, q
}

// A respawned body's statescript is told the engine's "spawned" (game message 0x13), which its weapon and death graphs wait
// for; a living body that is not respawned is not.
func TestARespawnTellsTheNewBodySpawned(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name          string
		mapGUID, mode uint64
		modeName      string
		hero          uint64
	}{
		{"control-strike", guidname.MapIlios, guidname.ModeControl, "Control", strikeHero},
		{"assault-tracer", guidname.MapTempleOfAnubis, guidname.ModeAssault, "Assault", guidname.HeroTracer},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, p, q := modeBodies(t, c.mapGUID, c.mode, c.modeName, c.hero)
			a.run(1)
			if !a.m.combat.Kill(p, q) {
				t.Fatal("the kill did not kill")
			}
			old := p.body
			a.m.controllerRespawn(p, nodes.RespawnRequest{Controller: p.entity, Targets: []uint32{p.body}})
			if p.body == old || p.bodyScript == nil {
				t.Fatalf("the respawn made no new body with a script (body %08X, script %v)", p.body, p.bodyScript != nil)
			}
			// the respawn told it once; telling it again counts the nodes that wait for it
			if n := a.m.tellSpawned(p); n == 0 {
				t.Errorf("no node of the respawned %X body takes \"spawned\"", c.hero)
			}
			a.run(0.2)
			if a.m.combat.IsDead(p) || p.bodyScript == nil {
				t.Errorf("the respawned body died or lost its script after \"spawned\" (dead %v)", a.m.combat.IsDead(p))
			}
		})
	}
}
