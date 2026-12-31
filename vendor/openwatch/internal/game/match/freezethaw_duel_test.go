// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

func TestFreezethawDuelFollowsTheEmptyIntroEndWithRoomAI(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapEcopointAntarctica, freezethawMode, "Freezethaw", false, []int{1, 1})
	if !ok {
		t.Fatal("no Freezethaw on Ecopoint")
	}
	a := newCustomBench(t, game, Custom{On: true, Owner: 1, AI: []gamehost.AISpec{
		{ID: 0x7A00000000000001, Hero: guidname.HeroMei, Team: 1, Difficulty: 1},
	}})
	p := a.join(1, "Player", 0)
	view := viewOf(t, a, p)
	a.ackDelay(p, 2, nil)
	a.spawn(p)
	a.pick(p, guidname.HeroMei)
	var last float64
	decreased := false
	for sec := 0; sec < 40 && modeStage(a) != 3; sec++ {
		a.run(1)
		stage := expr.Int(view.Var(GameModeEntity, 0x1A59, 0x3B))
		if stage == 1 {
			value := expr.Float(view.Var(GameModeEntity, 0, countdownVar))
			decreased = decreased || value > 0 && last > value
			last = value
		}
	}
	if modeStage(a) != 3 || !decreased {
		t.Fatalf("stage %d; client assemble countdown %t", modeStage(a), decreased)
	}
	for _, edge := range view.Edges(GameModeEntity, 0x1A59, 51) { // n127's non-duel setup timer
		if edge.On {
			t.Fatal("the duel took the non-duel setup timer")
		}
	}
	if len(view.Ran(GameModeEntity, 0x1A59, 146)) == 0 {
		t.Fatal("the client missed the duel intro's 0x09E cleanup")
	}
}
