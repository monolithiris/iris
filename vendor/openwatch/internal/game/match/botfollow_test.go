// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Catches: an admin hero bot never walked (drive ran for fillers alone), so a Retribution ally stayed where it was put while the
// tester went on, and a downed tester lay out of its 3.2 m revive reach. BotOptions.Follow walks it after its owner to
// followArrive metres; a bot put the same way without it stays where it stands.
func TestAFollowingBotWalksAfterItsOwner(t *testing.T) {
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
	botOf := func(info gamehost.Bot) *Player {
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity {
				return b
			}
		}
		t.Fatalf("no bot %d", info.Entity)
		return nil
	}
	followInfo, err := a.m.SpawnBot(p, guidname.HeroMercy, gamehost.BotOptions{Team: gamehost.BotSelf, Follow: true, Place: &gamehost.BotPlace{Ahead: 9}})
	if err != nil {
		t.Fatalf("a following ally 9 m ahead: %v", err)
	}
	stayInfo, err := a.m.SpawnBot(p, guidname.HeroMercy, gamehost.BotOptions{Team: gamehost.BotSelf, Place: &gamehost.BotPlace{Ahead: 9, Right: 2}})
	if err != nil {
		t.Fatalf("a standing ally 9 m ahead: %v", err)
	}
	follower, stayer := botOf(followInfo), botOf(stayInfo)
	put, stayPut := follower.mover.Position, stayer.mover.Position
	if d := flat(put, p.mover.Position); d < 7 {
		t.Fatalf("the follower was put %.1f m from its owner, want about 9", d)
	}
	closes := func(what string, within float64) {
		t.Helper()
		for i := 0; i < 10*62 && flat(follower.mover.Position, p.mover.Position) > followArrive+0.5; i++ {
			a.step()
		}
		if d := flat(follower.mover.Position, p.mover.Position); d > within {
			t.Fatalf("%s: the follower is %.1f m from its owner after 10 s, want within %.1f (revive reach 3.2)", what, d, within)
		}
	}
	closes("first walk", 3.2)
	if moved := flat(stayer.mover.Position, stayPut); moved > 0.5 {
		t.Fatalf("a bot with no follow walked %.1f m", moved)
	}

	// the owner moves on: to where the follower was put (a floor a bot stood on), and the follower comes after
	if err := a.m.Teleport(p, put); err != nil {
		t.Fatalf("teleport the owner: %v", err)
	}
	a.step()
	if d := flat(follower.mover.Position, p.mover.Position); d < 5 {
		t.Fatalf("the owner moved only %.1f m from the follower", d)
	}
	closes("after the owner moved", 3.2)
}

// Catches: a placed bot could be moved only by taking every bot out (bots-off) and putting it again, and the slots rest 30 s after
// a removal. TeleportBots moves the bots that BotWhich picks: the last one alone, then the whole team; none of the other team is a
// refusal.
func TestTeleportBotsMovesThePickedBots(t *testing.T) {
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
	first, err := a.m.SpawnBot(p, guidname.HeroMercy, gamehost.BotOptions{Passive: true, Team: gamehost.BotSelf, Place: &gamehost.BotPlace{Ahead: 3}})
	if err != nil {
		t.Fatalf("first bot: %v", err)
	}
	second, err := a.m.SpawnBot(p, guidname.HeroMercy, gamehost.BotOptions{Passive: true, Team: gamehost.BotSelf, Place: &gamehost.BotPlace{Ahead: 8, Right: 2}})
	if err != nil {
		t.Fatalf("second bot: %v", err)
	}
	posOf := func(info gamehost.Bot) [3]float64 {
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity {
				return b.mover.Position
			}
		}
		t.Fatalf("no bot %d", info.Entity)
		return [3]float64{}
	}
	firstAt, target := posOf(first), posOf(second)

	moved, err := a.m.TeleportBots(p, gamehost.BotWhich{}, firstAt) // the last one: second, to where first stands
	if err != nil || len(moved) != 1 || moved[0].Entity != second.Entity {
		t.Fatalf("teleport the last bot: %v %v", moved, err)
	}
	a.run(0.5)
	if d := flat(firstAt, target); d < 4 {
		t.Fatalf("the two bots were put only %.2f m apart", d)
	}
	if d := flat(posOf(second), firstAt); d > 1.0 { // put on the first bot's spot: the two bodies push apart
		t.Fatalf("the last bot is %.2f m from where it was put", d)
	}
	if d := flat(posOf(first), firstAt); d > 1.0 {
		t.Fatalf("the first bot moved %.2f m: only the last was picked", d)
	}

	moved, err = a.m.TeleportBots(p, gamehost.BotWhich{Team: gamehost.WhichAlly, All: true}, target)
	if err != nil || len(moved) != 2 {
		t.Fatalf("teleport the allies: %v %v", moved, err)
	}
	a.run(0.5)
	for _, b := range []gamehost.Bot{first, second} {
		if d := flat(posOf(b), target); d > 1.5 { // two bodies on one spot push apart
			t.Fatalf("bot %d is %.2f m from where the allies were put", b.Entity, d)
		}
	}
	if _, err := a.m.TeleportBots(p, gamehost.BotWhich{Team: gamehost.WhichEnemy}, target); err != gamehost.ErrNoSuchBot {
		t.Fatalf("teleport an enemy the player has none of: %v, want ErrNoSuchBot", err)
	}
}
