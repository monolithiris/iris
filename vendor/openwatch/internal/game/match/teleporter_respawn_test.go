// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

func TestSymmetraCanDismantleAndReplaceHerTeleporterAfterRespawn(t *testing.T) {
	t.Parallel()
	a, p, other, _ := placedTeleporter(t)
	view := viewOf(t, a, p)
	entrance, exit := madeOf(a, symEntrance)[0], madeOf(a, symExit)[0]
	old := p.body
	a.m.combat.Kill(p, other)
	a.run(3)
	a.m.controllerRespawn(p, nodes.RespawnRequest{Controller: p.entity, Targets: []uint32{old}})
	outOfSpawnRoom(p)
	for range 180 {
		symStep(a, p, 0, other, 0, 0)
	}
	if p.body == old || a.m.combat.IsDead(p) {
		t.Fatal("no respawn")
	}
	if expr.ToEntity(view.Var(p.body, 0, 1624)) != exit.ID || expr.ToEntity(view.Var(p.body, 0, 1625)) != entrance.ID {
		t.Errorf("the respawned body lost its pads: %v %v", view.Var(p.body, 0, 1624), view.Var(p.body, 0, 1625))
	}
	// The HUD (0x1571 n68) reads #699 from n103. The ability (n46) checks #10473.
	if !expr.Truthy(clientVar(view, p.body, 0x1571, expr.InstanceScope, 699)) || !expr.Truthy(graphVar(p, 0x1571, 10473, true)) {
		t.Error("the active teleporter did not lock placement and light the HUD")
	}
	symStep(a, p, zBtnE, other, 0, 0)
	for range 60 {
		symStep(a, p, 0, other, 0, 0)
	}
	if len(madeOf(a, symExit)) != 0 || len(madeOf(a, symEntrance)) != 0 {
		t.Fatal("E did not dismantle both pads")
	}
	for range 625 {
		symStep(a, p, 0, other, 0, 0)
	}
	placeTeleporter(a, p, other)
	if len(madeOf(a, symExit)) != 1 || len(madeOf(a, symEntrance)) != 1 || !expr.Truthy(symVar(p.bodyScript.Comp, 0x1571, 699)) {
		t.Fatal("no active teleporter after the cooldown")
	}
}

func TestSymmetraDoesNotRecoverPadsDismantledWhileDead(t *testing.T) {
	t.Parallel()
	a, p, other, _ := placedTeleporter(t)
	a.m.combat.Kill(p, other)
	for range 30 {
		symStep(a, p, 0, other, 0, 0)
	}
	symStep(a, p, zBtnE, other, 0, 0)
	for range 120 {
		symStep(a, p, 0, other, 0, 0)
	}
	if len(madeOf(a, symExit)) != 0 || len(madeOf(a, symEntrance)) != 0 {
		t.Fatal("E while dead did not dismantle both pads")
	}
	a.m.controllerRespawn(p, nodes.RespawnRequest{Controller: p.entity, Targets: []uint32{p.body}})
	outOfSpawnRoom(p)
	for range 60 {
		symStep(a, p, 0, other, 0, 0)
	}
	if expr.ToEntity(graphVar(p, 0x1571, 1624, true)) != 0 || expr.ToEntity(graphVar(p, 0x1571, 1625, true)) != 0 {
		t.Error("the respawned body kept a destroyed pad")
	}
	placeTeleporter(a, p, other)
	if len(madeOf(a, symExit)) != 1 || len(madeOf(a, symEntrance)) != 1 {
		t.Fatal("cannot place a new pair after respawn")
	}
}
