// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/gamehost"
)

// botHeroes are three playable bodies the room tests put bots of (a hero of 600 health, the Charge's and the Swift Strike's).
var botHeroes = []uint64{tankHero, chargeHero, strikeHero}

// Catches: every enemy bot put in front of a player in their own spawn room dying in about a second. The room's graph (0xD62 n4)
// finds the bodies of another team than its own inside its zone and the team body script (0xC8E n91, on the room's message
// 0xB7B) hurts them by 400 a second, as it does any intruder; a test command that puts the bot where it dies at once is
// the fault, so the bot is put outside the room (botSpot) and keeps its health.
func TestAnEnemyBotIsPutOutsideTheSpawnRoomThatWouldKillIt(t *testing.T) {
	t.Parallel()
	for _, hero := range botHeroes {
		s, p := botScene(t, chargeHero)
		b := spawnBotOf(t, s, p, hero)
		if s.a.m.inHostileRoom(b.team, b.mover.Position) {
			t.Fatalf("hero %016X: the enemy bot stands in a room that serves the player's team, at %v", hero, b.mover.Position)
		}
		s.drive(3, actor{p, steady(input{})})
		if got, want := healthOf(s, b), s.a.m.combat.VitalsOf(b).MostTotal(); got != want {
			t.Fatalf("hero %016X: the enemy bot outside the room has %.1f of %.1f health after 3 s", hero, got, want)
		}
	}
}

// Catches: the placement rule hiding the room's damage instead of avoiding it: an enemy body inside the room still takes the
// 400 a second of the team body script's intruder state (the same path as above, nothing switched off), and a bot of the
// player's own team inside it is not hurt.
func TestAnEnemyBotInTheSpawnRoomStillTakesItsDamageAndAnAllyDoesNot(t *testing.T) {
	t.Parallel()
	for _, hero := range botHeroes {
		s, p := botScene(t, chargeHero)
		enemy := spawnBotOf(t, s, p, hero)
		ally := spawnBotOf(t, s, p, hero, gamehost.BotOptions{Team: gamehost.BotSelf})
		if s.a.m.inHostileRoom(ally.team, ally.mover.Position) {
			t.Fatalf("hero %016X: an ally was put in a hostile room", hero)
		}
		s.placeFrom(enemy, p, [3]float64{0, 0, 1})
		s.placeFrom(ally, p, [3]float64{1, 0, 0})
		if !s.a.m.inHostileRoom(enemy.team, enemy.mover.Position) {
			t.Fatalf("hero %016X: the player does not stand in a room of its own team", hero)
		}
		s.drive(1, actor{p, steady(input{})})
		most := s.a.m.combat.VitalsOf(enemy).MostTotal()
		if lost := most - healthOf(s, enemy); lost < min(300, most) {
			t.Fatalf("hero %016X: the enemy in the room lost %.1f health in 1.2 s, want at least 300 or all of it", hero, lost)
		}
		if got, want := healthOf(s, ally), s.a.m.combat.VitalsOf(ally).MostTotal(); got != want {
			t.Fatalf("hero %016X: the ally in its own room has %.1f of %.1f", hero, got, want)
		}
	}
}
