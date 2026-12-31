// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
)

// Catches: Play vs AI fillers whose hero AI is not 0x1853 (Zenyatta 0x1468, Lucio 0x1635, Torbjorn 0x1667) never engaging, so
// never firing (ai5/ai6): their graphs (0x0BBB, 0x0C6F, 0x0C7C) carry the fire input in STUStatescriptStateAimLead ("Bot aiming", role
// ai.engage_lead, kind engage), which the AI engine did not take. Asserts every filler with another AI turns an engage state on
// within 40 s on Gibraltar (ai7 measured 1227-3386 engaged ticks; 0 without the role).
func TestVsAIFillersOfEveryHeroAIEngage(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{6, 6})
	if !ok {
		t.Skip("no Gibraltar")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 1}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	a := newBenchWith(t, game, serverOnly(nil)) // reads the bots, the flags and the score, not the frames
	p := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(p)
	a.pick(p, strikeHero)
	type stat struct {
		ai                   uint64
		graphs               []int
		engage, target, held int
		input                uint64
		buttons              map[uint64]int
	}
	stats := map[string]*stat{}
	for i := 0; i < 62*40; i++ {
		a.step()
		for team := 0; team < 2; team++ {
			for _, b := range botsOf(a.m, team) {
				br := b.bot.brain
				if !b.hasBody || br == nil {
					continue
				}
				key := b.name
				s := stats[key]
				if s == nil {
					s = &stat{ai: a.m.deps.Graphs.Bodies()[b.ownBodyGUID()].AI, buttons: br.buttons}
					s.graphs, _ = a.m.heroAIGraphs(b)
					stats[key] = s
				}
				if in, _, ok := br.engine.Engage(); ok {
					s.engage++
					s.input = in
				}
				if br.target != 0 {
					s.target++
				}
				if br.intent.Held {
					s.held++
				}
			}
		}
	}
	for k, s := range stats {
		if s.ai&0xFFFFFFFF != 0x1853 && s.engage == 0 {
			t.Errorf("%s (AI %X) never turned an engage state on", k, s.ai)
		}
		t.Logf("%s ai %X graphs %X engage %d input %X target %d held %d buttons %v", k, s.ai, s.graphs, s.engage, s.input, s.target, s.held, s.buttons)
	}
}
