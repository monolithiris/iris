// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
)

// Catches: Play vs AI fillers of Moira and Echo that never fight (ai8): their hero AI (0x118E, graph 0xAAA, ai.engage n3) is
// not 0x1853, the fire-input path the other fillers were checked on (fillerfire, fillerengage). The hero list is cut to Moira,
// Echo and the human's hero, so every team's fillers are those (pickFillHero's role order). Asserts: each Moira and Echo filler
// turns an engage state on and holds its fire input, a filler loses health (damage from a filler), and a living hurt filler
// gains health (Moira's heal) within 60 s on Gibraltar.
func TestVsAIMoiraAndEchoFillersFight(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{6, 6})
	if !ok {
		t.Skip("no Gibraltar")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 1}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	var keep []catalog.GameHero
	for _, name := range []string{"Moira", "Echo"} {
		h, ok := deps.Heroes.Find(name)
		if !ok {
			t.Skipf("no %s", name)
		}
		keep = append(keep, h)
	}
	if h, ok := deps.Heroes.Get(strikeHero); ok {
		keep = append(keep, h)
	}
	a := newBenchWith(t, game, func(d *Deps) { d.Heroes = catalog.NewGameHeroes(keep) })
	p := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(p)
	a.pick(p, strikeHero)
	untilControl(t, a, p)
	type stat struct{ engage, held, hurt, healed int }
	stats := map[*Player]*stat{}
	last := map[*Player]float64{}
	hurt, healed := false, false
	for i := 0; i < 62*60; i++ {
		a.step()
		for team := 0; team < 2; team++ {
			for _, b := range botsOf(a.m, team) {
				br := b.bot.brain
				if !b.hasBody || br == nil {
					continue
				}
				s := stats[b]
				if s == nil {
					s = &stat{}
					stats[b] = s
				}
				if _, _, ok := br.engine.Engage(); ok {
					s.engage++
				}
				if br.intent.Held {
					s.held++
				}
				v := a.m.combat.Vitals(b.body)
				if v == nil {
					continue
				}
				hp := v.Now[0] + v.Now[1] + v.Now[2]
				if was, ok := last[b]; ok && !v.Dead() {
					if hp < was {
						s.hurt++
						hurt = true
					} else if hp > was && was > 0 {
						s.healed++
						healed = true
					}
				}
				last[b] = hp
				if v.Dead() {
					delete(last, b)
				}
			}
		}
	}
	for b, s := range stats {
		t.Logf("t%d %s engage %d held %d hurt %d healed %d", b.team, b.name, s.engage, s.held, s.hurt, s.healed)
		if b.name == "Moira" || b.name == "Echo" {
			if s.engage == 0 || s.held == 0 {
				t.Errorf("t%d %s: engage %d held %d, want both > 0", b.team, b.name, s.engage, s.held)
			}
		}
	}
	if !hurt {
		t.Errorf("no filler lost health in 60 s: %s", vsAIDiag(a))
	}
	if !healed {
		t.Errorf("no hurt filler gained health in 60 s (Moira heals)")
	}
}
