// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Catches: an admin bot without "passive" stood and never fired (sh4: 0 damage lines in 26 s in Workshop Expanse, so no
// barrier-break row could be proven live): heroThink ran the hero AI only for fillers and dummies. Asserts: a test command's
// Soldier: 76 put in front of the player runs its AI (graph.Body.AI 0x1853), engages the player and hurts them within 15 s,
// keeps firing (>= 5 hits in the next 5 s on a still player healed back each tick: s102), and a passive one gets no brain and does not.
func TestATestCommandsBotShootsThePlayerInFront(t *testing.T) {
	t.Parallel()
	const soldier uint64 = guidname.HeroSoldier76
	for _, passive := range []bool{false, true} {
		a := newBenchWith(t, practice([2]int{1, 0}), func(*Deps) {})
		p := a.join(1, "blue", 0)
		a.spawn(p)
		a.pick(p, guidname.HeroTracer)
		for i := 0; i < 30*62 && !p.hasBody; i++ {
			a.step()
		}
		a.run(1)
		leaveServedRoom(t, a, p)
		info, err := a.m.SpawnBot(p, soldier, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: passive})
		if err != nil {
			t.Fatalf("spawn bot: %v", err)
		}
		var bot *Player
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity {
				bot = b
			}
		}
		full := healthNow(a, p)
		hurt := -1
		for i := 0; i < 15*62 && hurt < 0; i++ {
			a.step()
			if h := healthNow(a, p); h < full || a.m.combat.IsDead(p) {
				hurt = i
			}
		}
		switch {
		case passive && (bot.bot.brain != nil || hurt >= 0):
			t.Fatalf("passive bot: brain %v, hurt the player at tick %d", bot.bot.brain != nil, hurt)
		case !passive && hurt < 0:
			t.Fatalf("the bot never hurt the player in 15 s (brain %v, target %d, at %v, player at %v)",
				bot.bot.brain != nil, func() uint32 {
					if bot.bot.brain != nil {
						return bot.bot.brain.target
					}
					return 0
				}(), bot.mover.Position, p.mover.Position)
		case !passive:
			t.Logf("the bot hurt the player %.1f s after it was put in", float64(hurt)/62)
		}
		if passive {
			continue
		}
		// s102: it keeps firing. The engage input maps to secondary fire, so a Soldier held his Helix Rocket down, hit once for 120
		// and never again; healed back each tick, a still player in front takes >= 5 hits in the next 5 s.
		hits := 0
		for i := 0; i < 5*62; i++ {
			a.m.combat.VitalsOf(p).Heal(1000)
			before := healthNow(a, p)
			a.step()
			if healthNow(a, p) < before {
				hits++
			}
		}
		if hits < 5 {
			t.Fatalf("the bot hit the player %d times in 5 s after its first hit, want >= 5", hits)
		}
		t.Logf("the bot hit the player %d times in the next 5 s", hits)
	}
}

func healthNow(a *bench, p *Player) float64 { return a.m.combat.VitalsOf(p).Total() }

// leaveServedRoom moves a player who stands in a spawn room serving his team 30 m out of it (outOfSpawnRoom): a body there
// takes no damage (combat.sheltered, s34), so a test that wants him hurt poses him outside.
func leaveServedRoom(t *testing.T, a *bench, p *Player) {
	t.Helper()
	if !a.m.inServedRoom(p.team, p.mover.Position) {
		return
	}
	outOfSpawnRoom(p)
	if a.m.inServedRoom(p.team, p.mover.Position) {
		t.Fatalf("the player is still in his spawn room at %v", p.mover.Position)
	}
	// commands, so that his body script takes the room's drop of 0x723 and its Phase Out (0xC8E n33) ends: a body steps on them
	a.play(p, 0, 0.5)
}
