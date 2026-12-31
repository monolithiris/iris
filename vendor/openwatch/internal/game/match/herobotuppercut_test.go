// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Catches (df6 live 20261031-131804-upper_bot2-run): a hero bot (a *Player) hit by Rising Uppercut rose 0.22 m. The stun graph
// 0xE7D that 0xDD8 launches on it hangs a velocity cap (n5, STUStatescriptActionMovementModOp_Set_Float: cap index 0 set 0) at its entry; the body took the
// knock at its next step (frame F+1) but ran the launched instance only in its own statescript run after that step, so the cap
// hung on F+2 and zeroed the flight. The client creates and starts a launched instance at once (drains
// the new instance's queued entries through), so the cap hangs on the target mover's next frame with the knock and
// folds first: the bot flies the push's arc (apex 14^2 / 2g ~ 5.6 m).
func TestHeroBotUppercutLifts(t *testing.T) {
	t.Parallel()
	const doomfist = guidname.HeroDoomfist
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = testDeps(t).Bots, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "Doom", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	drive := ackedDrive(s, p)
	s.a.pick(p, doomfist)
	drive(1, nil)
	trainer := standingEnemyBot(t, s)
	at := [3]float64{trainer.Position[0], trainer.Position[1], trainer.Position[2] + 12}
	info, err := s.a.m.SpawnBot(p, guidname.HeroTracer, gamehost.BotOptions{Passive: true, Place: &gamehost.BotPlace{At: &at}})
	if err != nil {
		t.Fatalf("spawn bot: %v", err)
	}
	var bot *Player
	for _, b := range s.a.m.heroBots() {
		if b.entity == info.Entity {
			bot = b
		}
	}
	for i := 0; i < 30*62 && (bot == nil || !bot.hasBody); i++ {
		drive(0.016, nil)
	}
	if bot == nil || !bot.hasBody {
		t.Fatal("the hero bot has no body")
	}
	drive(0.5, nil)
	start := [3]float64{bot.mover.Position[0] + 2, bot.mover.Position[1], bot.mover.Position[2]}
	p.mover = p.MoverFor(p.bodyGUID(), start, p.mover.Yaw)
	p.mover.Relocate(start)
	yaw := wayYaw(-1, 0)
	view := newRemoteView(t, s.a, p, bot.body, guidname.HeroTracer)
	s.a.onTick = func() { view.take(s.a.tick) }
	drive(0.3, &input{yaw: yaw})
	if !s.a.m.combat.Observers().Has(p, bot.body) {
		t.Fatal("Doomfist's client does not have the hero bot's body")
	}
	b0 := bot.mover.Position[1]
	up := 0.0
	clamp := s.a.m.deps.Graphs.Graph(0xE7D).Node(3).State
	clampSeen := false
	for i := 0; i < 90; i++ {
		in := &input{yaw: yaw}
		if i >= 1 && i < 4 {
			in.buttons = btnShift
		}
		drive(0.016, in)
		up = max(up, bot.mover.Position[1]-b0)
		for id, index := range view.client.Instances {
			clampSeen = clampSeen || (index == 0xE7D && view.client.States[[2]int{id, clamp}])
		}
	}
	if up < 4 {
		t.Fatalf("Rising Uppercut lifted the hero bot %.2f m; want the push's arc (> 4 m, apex ~5.6 m)", up)
	}
	// 0xE7D's m_remoteSyncNodes = [n3, n8]: the client of the one who hit the bot is told to run n8 (Play effect
	// 0x0300000000001E1E) by an RM item; n3, the clamp state, goes as a remote state.
	if ran := view.ran[[2]int{0xE7D, 8}]; len(ran) != 1 {
		t.Errorf("Doomfist's client ran 0xE7D n8 (effect 0x1E1E) at ticks %v; want once", ran)
	}
	if !clampSeen {
		t.Errorf("Doomfist's client never had 0xE7D's n3 (state %d) on in the hero bot's frames", clamp)
	}
}
