// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

func TestDeathmatchBotsChoosePlansAndUltimatesIndependently(t *testing.T) {
	t.Parallel()
	a, players := deathmatchBench(t, 1, nil)
	m, human := a.m, players[0]
	m.custom.On = true
	const soldier = guidname.HeroSoldier76
	m.SetAI([]gamehost.AISpec{
		{ID: 0x7A00000000000001, Hero: soldier, Team: 0, Difficulty: 3},
		{ID: 0x7A00000000000002, Hero: soldier, Team: 0, Difficulty: 3},
		{ID: 0x7A00000000000003, Hero: soldier, Team: 1, Difficulty: 3},
	})
	for i := 0; i < 30; i++ {
		if bots := m.heroBots(); len(bots) == 3 && bots[0].bot.brain != nil && bots[1].bot.brain != nil && bots[2].bot.brain != nil {
			break
		}
		a.step()
	}
	bots := m.heroBots()
	if len(bots) != 3 || !m.maps.FreeForAll {
		t.Fatalf("got %d bots, FFA %v", len(bots), m.maps.FreeForAll)
	}
	first, second, other := bots[0], bots[1], bots[2]
	if !first.hostileTo(second) || !first.hostileTo(human) || !first.hostileTo(other) {
		t.Fatal("an FFA opponent was treated as an ally")
	}
	for i, player := range bots {
		if player.bot.brain == nil || player.bodyScript == nil {
			t.Fatalf("bot %d has no brain or body script", i)
		}
		player.bot.mind = nil
		player.bot.brain.target = 0
		player.bodyScript.SetUltCharge(player.bodyScript.UltCost())
		player.mover.Relocate([3]float64{float64(i), 1, 41})
	}
	human.mover.Relocate([3]float64{0, 1, 40})
	first.bot.brain.target = human.body
	m.mindOf(first).visible = true
	m.senses = [2]teamSense{}

	if bonus := m.targetBonus(second, human.body); bonus != 0 {
		t.Errorf("the second bot took the first bot's target focus: bonus %v", bonus)
	}
	if plan := m.planFor(other); plan != planObjective {
		t.Errorf("a bot without a target regrouped using opponents' headcounts: plan %d", plan)
	}

	second.bot.brain.target = other.body
	m.mindOf(second).visible = true
	for i, bot := range []*Player{first, second} {
		var cmd commands.Command
		m.runTactics(bot, &cmd, m.tick)
		if cmd.Buttons&ultimateButton == 0 {
			t.Errorf("bot %d withheld its ultimate in its own fight: buttons %#x", i, cmd.Buttons)
		}
	}
}
