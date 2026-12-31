// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/modescript"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
)

// A player waits dead for the seconds the mode's graph tells the bodies: the Practice Range's 3, a mode graph's constant 10 or
// 12, and the fallback for a mode whose graph sends the wait as a variable (0x14, graph 0xF4A) or a mode the data does not hold.
func TestTheRespawnWaitIsTheModeGraphs(t *testing.T) {
	t.Parallel()
	store, names := gamedatatest.Graphs(t), scripttest.Names()
	_, _, fallback := names.RespawnTime()
	for _, c := range []struct {
		mode uint64
		want float64
	}{{guidname.ModePracticeRange, 3}, {guidname.ModeControl, 10}, {guidname.ModeCaptureTheFlag, 12}, {guidname.ModeAssault, fallback},
		{0x0230000000000FFF, fallback}} {
		if got := respawnSecondsOf(store, names, c.mode); got != c.want {
			t.Errorf("mode %#x waits %v s, want %v", c.mode, got, c.want)
		}
	}
}

// Assault Test 0x29A6 n512 writes the duration held by n34 as 0x06FD param 0xB7.
func TestTheHostRespawnUsesTheActiveAssaultTestDuration(t *testing.T) {
	t.Parallel()
	const mode = guidname.ModeAssaultTest
	store, names := gamedatatest.Graphs(t), scripttest.Names()
	r, err := modescript.Start(modescript.Config{Graphs: store, Names: names, Mode: mode, Entity: GameModeEntity})
	if err != nil {
		t.Fatal(err)
	}
	m := &Match{deps: &Deps{Names: names}, respawn: respawnSecondsOf(store, names, mode), modePlay: modePlay{mode: r}}
	a := arena{m}
	message, _, fallback := names.RespawnTime()
	if got := a.RespawnSeconds(); got != fallback {
		t.Errorf("before the graph starts, respawn = %v s, want %v", got, fallback)
	}
	r.Step(1)
	if !r.Raised(message) {
		t.Fatal("Assault Test did not raise its respawn signal")
	}
	if got := a.RespawnSeconds(); got != 7 {
		t.Errorf("when the graph holds its respawn signal, respawn = %v s, want 7", got)
	}
	r.Inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 20680}, true, 6.5)
	r.Step(2)
	if got := a.RespawnSeconds(); got != 6.5 {
		t.Errorf("after the graph refreshes its respawn signal, respawn = %v s, want 6.5", got)
	}
	m.custom.On = true
	if got := a.RespawnSeconds(); got != fallback {
		t.Errorf("with custom rules, respawn = %v s, want %v", got, fallback)
	}
	m.custom.On = false
	m.waves = &waveRun{}
	if got := a.RespawnSeconds(); got != fallback {
		t.Errorf("in a mission, respawn = %v s, want %v", got, fallback)
	}
	m.waves = nil
	r.Comp.Stop(r.Inst)
	if got := a.RespawnSeconds(); got != fallback {
		t.Errorf("after the respawn signal ends, respawn = %v s, want %v", got, fallback)
	}
	m.modePlay.mode = nil
	if got := a.RespawnSeconds(); got != fallback {
		t.Errorf("with no runner, respawn = %v s, want %v", got, fallback)
	}
}

// Yeti Hunter 0x112A n62 holds 10 s while waiting. The running hunt holds 12 s from n170.
func TestTheHostRespawnUsesTheActiveYetiHuntDuration(t *testing.T) {
	a, _, _ := yetiDuel(t)
	m := a.m
	message, param, _ := m.deps.Names.RespawnTime()
	signal, ok := m.modePlay.mode.BestHeld(message)
	if !ok {
		t.Fatal("the active hunt does not hold a respawn time")
	}
	value, _ := signal.Params.ByIDOK(param)
	if expr.ToFloat(value, -1) != 12 {
		t.Fatalf("the active hunt's graph holds respawn time %v, want 12", value)
	}
	if got := (arena{m}).RespawnSeconds(); got != 12 {
		t.Fatalf("host respawn during the active hunt = %v s, want 12", got)
	}
}
