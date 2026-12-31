// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Catches: the sweep had no death by an enemy hero (only KillSelf, the player's own death), so 0x5AC n1's branches, which all
// filter the died message's killer (an enemy hero), and the kill notices never ran. KillWithEnemyBot kills through the damage
// path with a killer: the enemy bot kills the player, and after the respawn the player kills the bot.
func TestAnEnemyHeroBotAndThePlayerKillEachOtherByTheTestCommand(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), func(*Deps) {})
	p := a.join(1, "blue", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroTracer)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	if !p.hasBody {
		t.Fatal("no body of the pick")
	}
	a.run(1)
	if err := a.m.KillWithEnemyBot(p, true); err != errNoEnemyBot {
		t.Fatalf("with no bot: %v, want errNoEnemyBot", err)
	}
	// passive: a bot with the hero AI walks into the player's spawn room, whose drain on an enemy (0xC8E n91) kills it first
	info, err := a.m.SpawnBot(p, guidname.HeroTracer, gamehost.BotOptions{Passive: true})
	if err != nil {
		t.Fatalf("spawn bot: %v", err)
	}
	var bot *Player
	for _, b := range a.m.heroBots() {
		if b.entity == info.Entity {
			bot = b
		}
	}
	for i := 0; i < 30*62 && !bot.hasBody; i++ {
		a.step()
	}
	a.run(1)
	if err := a.m.KillWithEnemyBot(p, true); err != nil || !a.m.combat.IsDead(p) || a.m.combat.IsDead(bot) {
		t.Fatalf("bot kills player: %v (player dead %v, bot dead %v)", err, a.m.combat.IsDead(p), a.m.combat.IsDead(bot))
	}
	a.run(a.m.respawn + 2)
	if a.m.combat.IsDead(p) {
		t.Fatal("no respawn")
	}
	if err := a.m.KillWithEnemyBot(p, false); err != nil || !a.m.combat.IsDead(bot) {
		t.Fatalf("player kills bot: %v (bot dead %v)", err, a.m.combat.IsDead(bot))
	}
}
