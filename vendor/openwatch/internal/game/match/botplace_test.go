// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Catches: a test row could put a bot only at the first free spot ahead of the player (4 m), so a row whose check needs a
// body elsewhere (at a slam's landing spot, beside the dash line, behind an ally) had no way to lay itself out.
// BotOptions.Place puts it ahead/right of the player's facing or at a point, on the floor, facing the player.
func TestABotIsPutWhereTheRowPlacesIt(t *testing.T) {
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
	feet, yaw := p.mover.Position, p.mover.Yaw
	angle := float64(yaw) * 2 * math.Pi / 65536
	fx, fz := math.Sin(angle), math.Cos(angle)
	near := func(got, want [3]float64) bool { return math.Hypot(got[0]-want[0], got[2]-want[2]) < 0.05 }

	// the player stands in its own spawn room: an enemy placed there is refused (the room's drain would kill it, 0xC8E n91),
	// an ally is not
	if _, err := a.m.SpawnBot(p, guidname.HeroTracer, gamehost.BotOptions{Passive: true, Place: &gamehost.BotPlace{Ahead: 3, Right: 1}}); err != gamehost.ErrNoRoom {
		t.Fatalf("an enemy placed in the player's spawn room: %v, want ErrNoRoom", err)
	}
	info, err := a.m.SpawnBot(p, guidname.HeroTracer, gamehost.BotOptions{Passive: true, Team: gamehost.BotSelf, Place: &gamehost.BotPlace{Ahead: 3, Right: 1}})
	if err != nil {
		t.Fatalf("ahead 3, right 1: %v", err)
	}
	want := [3]float64{feet[0] + fx*3 - fz*1, 0, feet[2] + fz*3 + fx*1}
	if !near(info.Position, want) {
		t.Fatalf("ahead 3, right 1: bot at %v, want x/z %v (player %v yaw %d)", info.Position, want, feet, yaw)
	}
	var bot *Player
	for _, b := range a.m.heroBots() {
		if b.entity == info.Entity {
			bot = b
		}
	}
	if face := yawToward(bot.mover.Position, feet); bot.mover.Yaw != face {
		t.Fatalf("the bot faces %d, not the player (%d)", bot.mover.Yaw, face)
	}

	at := [3]float64{feet[0] - fx*2, feet[1], feet[2] - fz*2} // behind the player
	info, err = a.m.SpawnBot(p, guidname.HeroTracer, gamehost.BotOptions{Passive: true, Team: gamehost.BotSelf, Place: &gamehost.BotPlace{At: &at}})
	if err != nil {
		t.Fatalf("at %v: %v", at, err)
	}
	if !near(info.Position, at) {
		t.Fatalf("at: bot at %v, want x/z %v", info.Position, at)
	}
}
