// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

type testAFKWorld struct {
	runtime.BaseWorld
	boots    [][2]uint32
	resets   []uint32
	warns    []afkWarnEvent
	pauses   []afkPauseEvent
	settings []afkSettingsEvent
}

type afkWarnEvent struct {
	player uint32
	active bool
	secs   float64
}

type afkPauseEvent struct {
	player uint32
	paused bool
}

type afkSettingsEvent struct {
	settings nodes.AFKSettings
	on       bool
}

func (w *testAFKWorld) BootPlayer(player uint32, reason int) {
	w.boots = append(w.boots, [2]uint32{player, uint32(reason)})
}
func (w *testAFKWorld) ResetAFKTimer(player uint32) { w.resets = append(w.resets, player) }
func (w *testAFKWorld) AFKWarn(player uint32, active bool, secs float64) {
	w.warns = append(w.warns, afkWarnEvent{player: player, active: active, secs: secs})
}
func (w *testAFKWorld) PauseAFK(player uint32, _ *runtime.State, paused bool) {
	w.pauses = append(w.pauses, afkPauseEvent{player: player, paused: paused})
}
func (w *testAFKWorld) SetAFKSettings(_ *runtime.State, s nodes.AFKSettings, on bool) {
	w.settings = append(w.settings, afkSettingsEvent{settings: s, on: on})
}

func TestAFKRegistryModelsAllClasses(t *testing.T) {
	t.Parallel()
	reg := nodes.New()
	for _, class := range []string{
		"STUStatescriptActionBootPlayer",
		"STUStatescriptActionResetAFKTimer",
		"STUStatescriptStateShowAFKWarning",
		"STUStatescriptStatePauseAFKForPlayer",
		"STUStatescriptStatePauseAllAFK",
		"STUStatescriptStateAFKSettings",
	} {
		if reg.Stub(class) {
			t.Errorf("%s is still stubbed", class)
		}
		if !reg.Models(class) {
			t.Errorf("%s has no model", class)
		}
	}
}

func TestAFKNodesForwardToWorld(t *testing.T) {
	t.Parallel()
	w := &testAFKWorld{}
	c, inst := rigOn(t, w, []int{0, 1, 2, 3, 4},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(5)),
		stateNode(1, "STUStatescriptStateShowAFKWarning", `, "m_countDownTime": `+floatVar(12.5)),
		stateNode(2, "STUStatescriptStatePauseAFKForPlayer", `, "m_player": `+dynamicVar(20)),
		stateNode(3, "STUStatescriptStatePauseAllAFK", ``),
		stateNode(4, "STUStatescriptStateAFKSettings", `, "m_enableAFK": 1, "m_combatAFKEnabled": 1, "m_combatAFKTimeout": `+floatVar(60)+`, "m_combatAFKMinParticipants": 4, "m_combatAFKIgnorePassives": 1, "m_combatAFKNoXPOnly": 1, "m_combatAFKCarryOverRounds": 1, "m_inActiveCombat": 1`),
		actionNode(5, "STUStatescriptActionResetAFKTimer", `, "m_targets": `+dynamicVar(21)+`, "m_outPlug": `+outPlugTo(6)),
		actionNode(6, "STUStatescriptActionBootPlayer", `, "m_player": `+dynamicVar(20)+`, "m_reason": 2, "m_outPlug": `+outPlugTo(7)),
		setVarThen(7, 50, 1, -1))
	writeVar(inst, 20, expr.Entity{ID: victim})
	writeVar(inst, 21, expr.Array{expr.Entity{ID: bystander}, expr.Entity{ID: victim}})

	inst.State(0).Begin(1)
	if !varIs(inst, 50, 1) {
		t.Fatalf("boot plug did not continue")
	}
	if len(w.resets) != 2 || w.resets[0] != bystander || w.resets[1] != victim {
		t.Fatalf("resets = %v, want [%d %d]", w.resets, bystander, victim)
	}
	if len(w.boots) != 1 || w.boots[0] != [2]uint32{victim, 2} {
		t.Fatalf("boots = %v, want [[%d 2]]", w.boots, victim)
	}

	inst.State(1).Begin(2)
	inst.State(2).Begin(2)
	inst.State(3).Begin(2)
	inst.State(4).Begin(2)
	c.RunFrame(2, nil)
	if len(w.warns) != 1 || w.warns[0] != (afkWarnEvent{player: victim, active: true, secs: 12.5}) {
		t.Fatalf("warns = %+v", w.warns)
	}
	if len(w.pauses) != 2 || w.pauses[0] != (afkPauseEvent{player: victim, paused: true}) || w.pauses[1] != (afkPauseEvent{player: 0, paused: true}) {
		t.Fatalf("pauses = %+v", w.pauses)
	}
	if len(w.settings) != 1 || !w.settings[0].on || !w.settings[0].settings.EnableAFK || w.settings[0].settings.CombatTimeout != 60 || w.settings[0].settings.CombatMinParticipants != 4 || !w.settings[0].settings.CombatCarryOverRounds {
		t.Fatalf("settings = %+v", w.settings)
	}

	inst.State(1).End(false)
	inst.State(2).End(false)
	inst.State(3).End(false)
	inst.State(4).End(false)
	c.RunFrame(3, nil)
	if len(w.warns) != 2 || w.warns[1] != (afkWarnEvent{player: victim, active: false, secs: 0}) {
		t.Fatalf("warn end = %+v", w.warns)
	}
	if len(w.pauses) != 4 || w.pauses[2] != (afkPauseEvent{player: victim, paused: false}) || w.pauses[3] != (afkPauseEvent{player: 0, paused: false}) {
		t.Fatalf("pause end = %+v", w.pauses)
	}
	if len(w.settings) != 2 || w.settings[1].on {
		t.Fatalf("settings end = %+v", w.settings)
	}
}
