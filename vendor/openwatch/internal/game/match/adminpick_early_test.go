// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// An admin pick that comes after the player's entity went out but before its controller's graph runs (the autotest's pick
// right after a relaunched client spawned, live 2026-10-31 04:07:29: "plays Brigitte" made by the server, then "controller runs
// from its graph") is held for that graph, which makes the body; a body made by the server instead was one the graph never asked
// for, and every later pick was stored by the graph without a body ("admin: hero done", the game stayed Brigitte).
func TestAnAdminPickBeforeTheControllerRunsIsTheGraphs(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := newBenchWith(t, game, nil)
	p, q := a.join(1, "blue", 0), a.join(2, "red", 1)
	a.spawn(q)
	a.pick(q, chargeHero)
	a.m.MapLoaded(p, a.now)
	for i := 0; i < 5*62 && p.stepsDone < 3; i++ {
		a.step()
	}
	if p.stepsDone != 3 || p.controller != nil || !a.m.controllerFromGraph() {
		t.Fatalf("want the player spawned with its graph controller still to start: steps %d, controller %v", p.stepsDone, p.controller != nil)
	}
	a.m.SwitchHero(p, chargeHero)
	for i := 0; i < 60*62 && (!p.hasBody || p.hero.GUID != chargeHero || p.controller == nil); i++ {
		a.step()
	}
	if !p.hasBody || p.hero.GUID != chargeHero || p.controller == nil {
		t.Fatalf("the early pick: body %v hero %X controller %v; want %X from the graph", p.hasBody, p.hero.GUID, p.controller != nil, chargeHero)
	}
	a.run(2)
	a.m.SwitchHero(p, strikeHero)
	for i := 0; i < 20*62 && p.hero.GUID != strikeHero; i++ {
		a.step()
	}
	if p.hero.GUID != strikeHero || !p.hasBody {
		t.Fatalf("the pick after the early one was not made: hero %X body %v, want %X", p.hero.GUID, p.hasBody, strikeHero)
	}
}
