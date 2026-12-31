// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"testing"
)

func TestConfiguredMissionHeroBodyTakesPlayerWeaponDamage(t *testing.T) {
	a, p := uprisingBench(t)
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	if !p.hasBody || a.m.stage() != 2 {
		t.Fatal("mission never reached play")
	}
	at := p.mover.Position
	id, known := a.m.madeSet().MakeEntity(nodes.Making{Definition: 0x0400000000001498, Controller: 0x040000000000196C, Maker: GameModeEntity, Position: expr.Vec3{X: at[0], Y: at[1], Z: at[2] + 6}, HasTeam: true, Team: 1})
	if !known {
		t.Fatal("original Orisa prototype/controller missing")
	}
	e := a.m.made.Get(id)
	a.run(0.1)
	before := e.PoolsNow()
	for i := 0; i < 60; i++ {
		position := e.Mover().Position
		data, _ := a.m.deps.Movers.Find(e.Definition, nil)
		dx, dy, dz := position[0]-p.mover.Position[0], position[1]+data.StandHeight/2-p.mover.Position[1]-eyeHeight(p), position[2]-p.mover.Position[2]
		p.TakeCommands([]commands.Command{{Frame: p.lastCommand.Frame + 1, Subframe: commands.NoSubframe, Buttons: commands.Fire, Yaw: int(math.Round(math.Atan2(dx, dz) * 65536 / (2 * math.Pi))), Pitch: int(math.Round(-math.Atan2(dy, math.Hypot(dx, dz)) * 65536 / (2 * math.Pi)))}})
		a.run(0.016)
	}
	after := e.PoolsNow()
	if after[0]+after[1]+after[2] >= before[0]+before[1]+before[2] {
		t.Fatalf("mode-owned hero body ignored actual player fire: before%v after%v", before, after)
	}
	if !a.m.combat.ScriptHealth(id, -10000) {
		t.Fatal("script damage did not find the configured hero body")
	}
	a.run(0.032)
	if !e.Died() {
		t.Fatal("the configured hero did not die through its combat pools")
	}
	if facts, known := a.m.filterFacts(nil, id); !known || facts.Word&mapobjs.DeadBit == 0 {
		t.Fatalf("dead mission pawn still passes alive wave filters: known%v word%X", known, facts.Word)
	}
}
