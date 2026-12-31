// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
)

// Catches: Play vs AI fillers that hold an engaged target but never hurt it (cm9/ai5): the hero AI 0x1853's engage state names
// input 0x0D80000000000250, which its fire control (STUAITargetingComponent m_initialFireControls) maps to logical button 29, and the bots pressed a
// button only for bots.fire_input 0x23A, so on Gibraltar no hp moved for 10 min. Asserts: the definition's fire control maps
// 0x250 to the secondary bit and 0x23A to the primary. A filler holds a visible foe from its perception table, and within
// 30 s of the players' control some filler loses health.
func TestAVsAIFillerDamagesAFoeInFront(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{6, 6})
	if !ok {
		t.Skip("Gibraltar Escort: not in the map list")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 1}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	a := newBenchWith(t, game, nil)
	p := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(p)
	a.pick(p, strikeHero)
	untilControl(t, a, p)
	full := map[*Player]float64{}
	mapped, perceived, hurt := false, false, false
	for i := 0; i < 62*30; i++ {
		a.step()
		for team := 0; team < 2; team++ {
			for _, b := range botsOf(a.m, team) {
				if !b.hasBody {
					continue
				}
				if br := b.bot.brain; br != nil {
					if br.buttons[guidname.IdentifierAIFireSecondary] == commands.Secondary && br.buttons[a.m.deps.Names.AI().FireInput] == commands.Fire {
						mapped = true
					}
					if record, ok := br.engine.Record(br.target); ok {
						if record.Ally {
							t.Fatalf("%s engaged an ally: %08X", b.name, br.target)
						}
						perceived = perceived || record.Visible
					}
				}
				v := a.m.combat.Vitals(b.body)
				if v == nil {
					continue
				}
				hp := v.Now[0] + v.Now[1] + v.Now[2]
				if was, ok := full[b]; !ok || hp > was {
					full[b] = hp
				} else if !hurt && (hp < was || v.Dead()) {
					hurt = true
					t.Logf("%s lost health at %.1f s (%.0f -> %.0f)", b.name, float64(i)/62, was, hp)
				}
			}
		}
		if mapped && perceived && hurt {
			return
		}
	}
	if !mapped {
		t.Error("no filler's fire control maps 0x250 to secondary and 0x23A to primary")
	}
	if !perceived {
		t.Error("no filler engaged a visible foe from its perception table")
	}
	if !hurt {
		t.Errorf("no filler lost health in 30 s: %s", vsAIDiag(a))
	}
}
