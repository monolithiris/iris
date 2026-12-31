// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// TestAVenomMineKeepsItsOwnerAfterARespawn (live 2026-11-30, Rialto, 2 of 2): Widowmaker throws a Venom Mine, dies and
// comes back as the same hero. The server gives her a new body, but retail keeps the body (0xC90 RespawnInPlace), so the mine
// still names a live body. The poison 0x73 the old mine launched on a foe named the gone body as owner and instigator: her
// client could not find its team and drew the glow red-orange, and the server logged STUConfigVarGetTeam null at graph 0073.
// Catches: a respawn that leaves the made entities of the player naming the gone body. A hero change still ends the mine.
func TestAVenomMineKeepsItsOwnerAfterARespawn(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var lines []string
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) {
		d.Collision, d.Log = modelFloorLibrary(t, practice([2]int{1, 1})), recLog{parentRuleLog{t}, &mu, &lines}
	}, sceneHero{"Widow", heroNamed(t, "Widowmaker"), 0}, sceneHero{"Foe", heroNamed(t, "Widowmaker"), 1})
	w, foe := s.order[0], s.order[1]
	s.placeFrom(w, w, [3]float64{0, 0, 30})
	s.placeFrom(foe, w, [3]float64{8, 0, 0})
	look := input{pitch: 4000, held: true}
	throw := func() *entities.Entity {
		t.Helper()
		press := look
		press.buttons, press.held = zBtnE, false
		s.drive(0.05, actor{w, steady(press)}, actor{foe, steady(look)})
		s.drive(1, actor{w, steady(look)}, actor{foe, steady(look)})
		mines := s.madeOf(guidname.EntityVenomMine)
		if len(mines) != 1 {
			t.Fatalf("%d Venom Mines stand after the throw, want 1", len(mines))
		}
		return mines[0]
	}
	s.drive(0.3, actor{w, steady(look)}, actor{foe, steady(look)})
	mine := throw()

	old := w.body
	s.a.m.combat.Kill(w, foe)
	s.a.run(3)
	s.a.m.controllerRespawn(w, nodes.RespawnRequest{Controller: w.entity, Targets: []uint32{w.body}})
	s.drive(15, actor{w, steady(look)}, actor{foe, steady(look)})
	if w.body == old || s.a.m.combat.IsDead(w) {
		t.Fatalf("Widowmaker's body %08X (was %08X), dead %v: no respawn", w.body, old, s.a.m.combat.IsDead(w))
	}
	if mine.Gone() || mine.Died() {
		t.Fatal("the mine did not stand through her respawn")
	}

	here, _ := w.steered()
	s.placeFrom(foe, w, [3]float64{mine.Position.X - here.Position[0], 0, mine.Position.Z - here.Position[2]})
	s.drive(0.5, actor{w, steady(look)}, actor{foe, steady(look)})
	var poison *runtime.Instance
	for _, inst := range s.a.m.componentOf(foe.body).Instances() {
		if inst.Graph.Index == 0x73 {
			poison = inst
		}
	}
	if poison == nil {
		t.Fatal("the foe on the mine has no poison 0x73")
	}
	if poison.Owner != w.body || poison.Instigator != w.body || driver.WireOwner(poison) != w.body {
		t.Errorf("the poison names owner %08X, instigator %08X, wire owner %08X; want her live body %08X",
			poison.Owner, poison.Instigator, driver.WireOwner(poison), w.body)
	}
	mu.Lock()
	for _, l := range lines {
		if strings.Contains(l, "STUConfigVarGetTeam: the server has no answer") && strings.Contains(l, "graph 0073") {
			t.Errorf("the server logged %q", l)
		}
	}
	mu.Unlock()

	s.drive(16, actor{w, steady(look)}, actor{foe, steady(look)})
	s.placeFrom(w, w, [3]float64{0, 0, 30})
	s.drive(0.3, actor{w, steady(look)}, actor{foe, steady(look)})
	next := throw()
	if next.Maker != w.body {
		t.Errorf("the new mine's maker is %08X, want her body %08X", next.Maker, w.body)
	}
	ana, _ := s.a.m.deps.Heroes.Get(heroNamed(t, "Ana")) // a pick outside the spawn room is refused (refusedOutsideRoom)
	s.a.m.switchHero(w, ana)
	s.drive(2, actor{w, steady(look)}, actor{foe, steady(look)})
	if !next.Gone() && !next.Died() {
		t.Error("the mine stands after her hero change")
	}
}
