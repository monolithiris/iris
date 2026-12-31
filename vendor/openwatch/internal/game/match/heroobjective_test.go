// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

func TestAssaultFillerReceivesTheAuthoredPlayingSignal(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapHanamura, guidname.ModeAssault, "Assault", false, []int{1, 1})
	if !ok {
		t.Fatal("no Hanamura Assault in the map list")
	}
	game.AI = []catalog.AITeam{{Team: 1, Level: 1}}
	a := newBenchWith(t, game, serverOnly(nil))
	p := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(p)
	a.pick(p, strikeHero)
	untilControl(t, a, p)
	a.step()
	const playing = 0x0240000000000694
	mode := a.m.modePlay.mode
	if mode == nil || !slices.ContainsFunc(mode.Held(), func(d runtime.Delivery) bool { return d.Message == playing }) {
		t.Fatal("the Assault mode did not hold its playing signal")
	}
	fillers := botsOf(a.m, 1)
	if len(fillers) != 1 || fillers[0].bot.brain == nil {
		t.Fatalf("no hero brain for the Assault team: %d fillers", len(fillers))
	}
	comp := fillers[0].bot.brain.script.Comp
	if comp.Running(0x0456) == nil {
		t.Fatal("the Assault filler did not run hero AI 0x0456")
	}
	for _, id := range []int{0x097A, 0x0788} {
		if v := comp.EntityVar(id, false); v == nil || !expr.Truthy(v.Value()) {
			t.Errorf("the hero AI did not set #%04X while F4A holds 0x694", id)
		}
	}
}
