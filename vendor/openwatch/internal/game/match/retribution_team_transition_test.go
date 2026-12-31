// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/guidname"
	"os"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// This is an isolated original-objective fixture, not a claimed whole-mission
// run: its starting phase is arranged, then only normal graph conditions run.
func TestRetributionRendezvousDoesNotAbandonALaggingTeammate(t *testing.T) {
	game := os.Getenv("OPENWATCH_TEST_GAME")
	if game == "" {
		t.Skip("set OPENWATCH_TEST_GAME for original team transition")
	}
	t.Setenv("OW_CLIENT_EXE", game)
	a, p := collisionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "Lagging", 0)
	a.spawn(q)
	a.runToPlay()
	a.jumpToPhase(archives.PhaseRendezvous)
	p.mover.Relocate(archives.Rendezvous)
	lagging := q.feet()
	for end := a.now + 3; a.now < end; {
		for _, player := range []*Player{p, q} {
			player.TakeCommands([]commands.Command{{Frame: commandsOf(player) + 1, Subframe: commands.NoSubframe}})
		}
		a.run(0.016)
	}
	phase := a.m.objectivePhase(a.m.waves)
	if phase != archives.PhaseRendezvous {
		t.Fatalf("phase %d advanced while the lagging teammate stayed behind: %v -> %v", phase, lagging, q.feet())
	}
	if inst := a.m.mode.Comp.Running(0x14DA); inst != nil {
		for _, id := range []int{7566, 10088, 375} {
			if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
				t.Logf("original rendezvous #%d = %v", id, v.Value())
			}
		}
	}
}

func TestRetributionOriginalCatchUpZoneMovesEveryLaggingBody(t *testing.T) {
	game := os.Getenv("OPENWATCH_TEST_GAME")
	if game == "" {
		t.Skip("set OPENWATCH_TEST_GAME for original catch-up zone")
	}
	t.Setenv("OW_CLIENT_EXE", game)
	a, p := collisionBench(t, guidname.CardRetributionStoryNormal)
	q, r := a.join(2, "Lagging A", 0), a.join(3, "Lagging B", 0)
	a.spawn(q)
	a.spawn(r)
	a.runToPlay()
	p.mover.Relocate(archives.Rendezvous)
	var zone *runtime.Component
	for _, object := range a.m.objects.Runners {
		if object.Comp.Running(0x14D4) != nil {
			zone = object.Comp
			break
		}
	}
	if zone == nil {
		t.Fatal("the original catch-up zone was not hosted")
	}
	source := runtime.SourceKey{Entity: GameModeEntity}
	zone.HoldMessage(runtime.Delivery{From: source, Sender: GameModeEntity, Message: 0x0240000000000A79, Held: true})
	for end := a.now + 0.8; a.now < end; {
		for _, player := range []*Player{p, q, r} {
			player.TakeCommands([]commands.Command{{Frame: commandsOf(player) + 1, Subframe: commands.NoSubframe}})
		}
		a.run(0.016)
	}
	zone.DropFrom(0x0240000000000A79, source)
	for _, player := range []*Player{q, r} {
		if across(player.feet(), archives.Rendezvous) > 3 || !player.teleported {
			t.Errorf("the original zone abandoned %s at %v", player.name, player.feet())
		}
	}
	// A downed body can also be the explicit target of an authored map move.
	a.m.combat.Kill(q, nil)
	if !(objectHost{a.m}).MoveTo(q.body, archives.Rendezvous) || !a.m.combat.IsDead(q) {
		t.Fatal("an explicit graph move refused the downed body or resurrected it")
	}
}
