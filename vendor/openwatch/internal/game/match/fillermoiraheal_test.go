// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
)

// A Moira filler heals a hurt ally: the ally stands between her and the foe she engages (her aim's way, aimEngaged) at half
// health, and gains health from her within 8 s. Spawn rooms are left first (their heal 0x0D62 would heal anyone).
func TestVsAIMoiraFillerHealsAHurtAlly(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{6, 6})
	if !ok {
		t.Skip("no Gibraltar")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 1}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	var keep []catalog.GameHero
	for _, name := range []string{"Moira"} {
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
	var moira, ally *Player
	for i := 0; i < 62*40 && (moira == nil || ally == nil); i++ {
		a.step()
		moira, ally = nil, nil
		for _, b := range botsOf(a.m, 1) {
			if !b.hasBody || b.bot.brain == nil {
				continue
			}
			if b.name == "Moira" && moira == nil {
				moira = b
			} else if ally == nil {
				ally = b
			}
		}
	}
	if moira == nil || ally == nil {
		t.Fatalf("no Moira filler and ally on team 1: %s", vsAIDiag(a))
	}
	br := moira.bot.brain
	start, best, hurtAt := 0.0, 0.0, -1
	for i := 0; i < 62*90 && (hurtAt < 0 || i < hurtAt+62*8); i++ {
		a.step()
		if !moira.hasBody || !ally.hasBody || br.target == 0 {
			continue
		}
		facts, ok := searchWorld{a.m}.Facts(br.target)
		v := a.m.combat.Vitals(ally.body)
		if !ok || v == nil || v.Dead() {
			continue
		}
		at, to := moira.mover.Position, facts.Position
		dx, dz := to[0]-at[0], to[2]-at[2]
		if d := math.Hypot(dx, dz); d > 3 {
			ally.mover.Relocate([3]float64{at[0] + dx/d*2.5, at[1], at[2] + dz/d*2.5})
		}
		hp := v.Now[0] + v.Now[1] + v.Now[2]
		if hurtAt < 0 {
			v.Now[0] = math.Max(1, v.Most[0]/2)
			hp = v.Now[0] + v.Now[1] + v.Now[2]
			start, best, hurtAt = hp, hp, i
		}
		best = math.Max(best, hp)
	}
	if hurtAt < 0 {
		t.Fatalf("Moira engaged no foe in 90 s: %s", vsAIDiag(a))
	}
	in, d, ok := br.engine.Engage()
	t.Logf("Moira engage input %#x within %.1f on %v button %#x target %d; ally %s hp %.0f -> best %.0f", in, d, ok, br.buttonOf(a.m, in), br.target, ally.name, start, best)
	if best <= start {
		t.Errorf("ally %s not healed by Moira in 8 s (hp %.0f)", ally.name, start)
	}
}
