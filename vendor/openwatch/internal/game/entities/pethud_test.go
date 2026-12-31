// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
)

// A pet's health (#253e) reaches the clients: Torbjorn's HUD widget "TURRET" (16C5 n39, UI 0D8:2EA3) shows slot 612F =
// #679e.id(253), the turret's own #253 read through the PetTurret entity (#679), a member read in the MASTER's graph that no
// client-only node of the turret's own graphs makes. Catches: the turret's #253 kept back as a variable "the client derives"
// (tt19/dl1: the widget read TURRET 0/250 with the turret at 250).
func TestAPetsHealthIsSentForItsMastersHUD(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	h := &host{health: map[uint32][3]float64{}}
	set := entities.New(entities.Config{Names: scripttest.Names(), Graphs: store, Host: h, FrameMS: 16}, 0)
	id, ok := set.MakeEntity(nodes.Making{Maker: body, Definition: guidname.EntityTorbjornTurret, Position: expr.Vec3{Z: -5.3}, Unshown: true})
	if !ok {
		t.Fatal("turret 28B7 not made")
	}
	for f := 1; f <= 120; f++ {
		set.Step(f)
	}
	e := set.Get(id)
	if e == nil || e.Script() == nil {
		t.Fatal("the turret has no statescript")
	}
	if e.Script().NotSent(253) {
		t.Error("the turret's #253 (its health) is kept back: its master's HUD widget reads it (16C5 n39 slot 612F)")
	}
	if v := e.Component().EntityVar(253, false); v == nil || expr.Float(v.Value()) <= 0 {
		t.Errorf("the turret's #253 is %v: want its health", v)
	}
}
