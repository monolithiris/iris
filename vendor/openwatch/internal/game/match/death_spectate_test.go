// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

func TestDeathSpectateCyclesBetweenLivingTeammates(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapEcopointAntarctica, guidname.ModeElimination, "", false, []int{3, 3})
	if !ok {
		t.Fatal("no Ecopoint: Antarctica Elimination")
	}
	a := newBenchWith(t, game, nil)
	dead, first, second, enemy := a.join(1, "Dead", 0), a.join(2, "First", 0), a.join(3, "Second", 0), a.join(4, "Enemy", 1)
	players := []*Player{dead, first, second, enemy}
	heroes := []uint64{guidname.HeroSoldier76, guidname.HeroTracer, guidname.HeroMercy, guidname.HeroReaper}
	view := viewOf(t, a, dead)
	for i, p := range players {
		a.spawn(p)
		a.pick(p, heroes[i])
	}
	for i := 0; i < 10*63 && (modeStage(a) != stageRound || !dead.hasBody || !first.hasBody || !second.hasBody || !enemy.hasBody); i++ {
		a.skipIdle(dead, 1, 2)
		a.step()
	}
	for _, p := range players {
		if !p.hasBody {
			t.Fatalf("%s did not spawn (stage %d)", p.name, modeStage(a))
		}
	}
	liveAcked(a, .3, players...)
	if !a.m.combat.Kill(dead, nil) {
		t.Fatal("the spectating player did not die")
	}
	const targetVar = 536
	target := func() uint32 {
		if inst := dead.bodyScript.Comp.Running(deathReelGraph); inst != nil {
			if v := inst.FindVar(expr.InstanceScope, targetVar, false); v != nil {
				return expr.ToEntity(v.Value())
			}
		}
		return 0
	}
	for i := 0; i < 8*63 && target() != first.body && target() != second.body; i++ {
		liveAcked(a, .016, players...)
	}
	from, to := first, second
	if target() == second.body {
		from, to = second, first
	}
	if target() != from.body {
		t.Fatalf("initial graph target = %08X, want %08X or %08X", target(), first.body, second.body)
	}
	box := a.boxes[dead]
	checkView := func(start int, want uint32) {
		t.Helper()
		var changes []uint32
		for _, u := range box.entities[start:] {
			if u.Entity != dead.entity || u.Op != world.OpUpdate || box.records[u] == nil {
				continue
			}
			components, err := servertest.ReadUpdate(box.records[u])
			if err != nil {
				t.Fatal(err)
			}
			if value, ok := components.Uint(44, 1); ok {
				changes = append(changes, uint32(value))
				control, _ := components.Uint(44, 0)
				primary, _ := components.Uint(44, 2)
				if control != uint64(dead.body) || primary != uint64(dead.body) {
					t.Errorf("camera switch changed control or primary body: %08X, %08X", control, primary)
				}
			}
		}
		if !slices.Equal(changes, []uint32{want}) {
			t.Errorf("view targets sent = %08X, want only [%08X]", changes, want)
		}
	}
	for _, step := range []struct {
		button int
		want   *Player
	}{{commands.Fire, to}, {commands.Fire, from}, {commands.Secondary, to}, {commands.Secondary, from}} {
		start := len(box.entities)
		dead.TakeCommands([]commands.Command{{Frame: commandsOf(dead) + 1, Buttons: step.button, Subframe: commands.NoSubframe}})
		liveAcked(a, .2, players...)
		if got := target(); got != step.want.body {
			t.Errorf("button %04X: graph target = %08X, want %s (%08X)", step.button, got, step.want.name, step.want.body)
		}
		if got := expr.ToEntity(view.Var(dead.body, deathReelGraph, targetVar)); got != step.want.body {
			t.Errorf("button %04X: replicated graph target = %08X, want %s (%08X)", step.button, got, step.want.name, step.want.body)
		}
		checkView(start, step.want.body)
		if got := a.m.viewTargetOf(dead); got != step.want.body {
			t.Errorf("button %04X: server view target = %08X, want %s (%08X)", step.button, got, step.want.name, step.want.body)
		}
	}
}
