// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
)

// D.Va's Boosters into an enemy training bot shove it along: the bump's n16 ModifyHealth gives the bot its damage package's
// knockback (combat.Modify -> knock), and where she catches it up her mech's body is an obstacle to the bot's solve, which moves
// the bot out of it (botbodies.go). Before the body solve, the bot rested where the knock left it and she ended inside it.
func TestBoostersShoveAnEnemyBotOutOfDVasWay(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 1})
	library := floorLibrary(t, game)
	var guid uint64
	for _, h := range deps.Spawnable.All() {
		if h.Name == "D.Va" {
			guid = h.GUID
		}
	}
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Collision = library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, guid)
	drive := ackedDrive(s, p)
	drive(1, nil)
	mv := p.mover
	if d := p.driven(); d != nil && d.mover != nil {
		mv = d.mover
	}
	m := s.a.m
	var target *bots.Bot
	for _, b := range m.bots {
		if !b.Dead && !m.friendlyBot(p, b) {
			target = b
			break
		}
	}
	if target == nil {
		t.Skip("no enemy training bot in the data")
	}
	for _, b := range m.bots { // the others out of the way
		if b != target {
			b.Place([3]float64{mv.Position[0] + 50, mv.Position[1], mv.Position[2] - 50}, [3]float64{}, 0, m.tick)
		}
	}
	start := [3]float64{mv.Position[0], mv.Position[1], mv.Position[2] + 4} // yaw 0: forward is +z
	target.Place(start, [3]float64{}, 0, m.tick)
	flew := false
	for i := range 62 { // 1 s
		in := input{}
		if i < 2 {
			in.buttons = 0x08 // Boosters (Shift)
		}
		drive(0.016, &in)
		flew = flew || mv.Flying()
	}
	if !flew {
		t.Fatal("D.Va's Boosters never started a free flight")
	}
	moved := math.Hypot(target.Position[0]-start[0], target.Position[2]-start[2])
	t.Logf("D.Va at %v, bot from %v to %v: shoved %.2f m", mv.Position, start, target.Position, moved)
	if moved < 0.5 {
		t.Errorf("the enemy bot in D.Va's boost path moved %.2f m, want it shoved out of her body", moved)
	}
	t.Logf("D.Va's flight collides with characters: %v (the swapped mover's character collision)", mv.Values().CharacterCollision != 0)
}

// An enemy player's body standing in a training bot's is an obstacle to the bot's solve, which moves the bot out of it (the
// client's solve of a remote character: character-bodies.md section 1). Before, the server never solved a bot against the
// players: it stayed inside the body, and the player's own solve was the only one that separated them.
func TestAnEnemyPlayersBodySolvesATrainingBotOutOfIt(t *testing.T) {
	t.Parallel()
	game := practice([2]int{1, 1})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Collision = library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	for _, h := range testDeps(t).Spawnable.All() {
		if h.Name == "Soldier: 76" {
			s.a.pick(p, h.GUID)
		}
	}
	drive := ackedDrive(s, p)
	drive(1, nil)
	m := s.a.m
	var target *bots.Bot
	for _, b := range m.bots {
		if !b.Dead && !m.friendlyBot(p, b) {
			target = b
			break
		}
	}
	if target == nil {
		t.Skip("no enemy training bot in the data")
	}
	for _, b := range m.bots {
		if b != target {
			b.Place([3]float64{p.mover.Position[0] + 50, p.mover.Position[1], p.mover.Position[2] - 50}, [3]float64{}, 0, m.tick)
		}
	}
	data, ok := m.deps.Movers.Find(target.Body, m.deps.Log)
	if !ok {
		t.Skip("the bot's body has no mover")
	}
	start := [3]float64{p.mover.Position[0] + 0.3, p.mover.Position[1], p.mover.Position[2]}
	target.Place(start, [3]float64{}, 0, m.tick)
	for range 31 {
		drive(0.016, &input{})
	}
	t.Logf("player has body %v, collides %d, bot carried %v", p.hasBody, p.mover.Values().CharacterCollision, target.Carried())
	own, body := m.deps.Movers.StandingCapsule(data, target.Position), p.mover.Capsule()
	gap := math.Hypot(float64(own.A[0]-body.A[0]), float64(own.A[2]-body.A[2]))
	t.Logf("bot from %v to %v, player at %v: centres %.3f m apart, radii %.2f + %.2f", start, target.Position, p.mover.Position, gap, own.Radius, body.Radius)
	if own.Radius < 0.1 {
		t.Errorf("the bot's body is a %.2f m sphere, want its mover's stand radius", own.Radius)
	}
	if capsulesOverlap(own, body) {
		t.Errorf("the bot is still inside the player's body after 0.5 s (centres %.3f m apart, radii %.2f + %.2f)", gap, own.Radius, body.Radius)
	}
}
