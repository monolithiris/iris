// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Catches: the admin teleport and bot-hurt "me" moving and hurting D.Va's parked pilot while her controls drive the mech, so a
// scripted run left the mech where it stood at full health (live 2026-12-07: teleport "done", the client's mech never moved).
func TestTheTeleportAndHurtCommandsActOnTheDrivenMech(t *testing.T) {
	t.Parallel()
	game := practice([2]int{1, 0})
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Collision = floorLibrary(t, game) }), frames: map[*Player]uint32{},
		acked: map[*Player]int{}}
	a := s.a
	p := a.join(1, "A", 0)
	s.order = []*Player{p}
	a.spawn(p)
	a.pick(p, guidname.HeroDVa)
	a.run(1)
	for i := 0; i < 40 && p.driven() == nil; i++ {
		s.drive(0.1, actor{p, steady(input{})})
	}
	d := p.driven()
	if d == nil {
		t.Fatal("D.Va's controls never reached the mech")
	}
	to := d.mover.Position
	to[0] += 10
	if err := a.m.Teleport(p, to); err != nil {
		t.Fatal(err)
	}
	if at := d.mover.Position; math.Abs(at[0]-to[0]) > 0.01 || math.Abs(at[2]-to[2]) > 0.01 {
		t.Fatalf("the mech is at %v after a teleport to %v", at, to)
	}
	if _, err := a.m.HurtBots(p, gamehost.BotWhich{Team: gamehost.WhichSelf}, 0.4); err != nil {
		t.Fatal(err)
	}
	if v := a.m.combat.Vitals(d.pet.ID); v == nil || math.Abs(v.Total()-0.4*v.MostTotal()) > 0.01 {
		t.Fatalf("the mech's pools %v, want 40%%", v)
	}
	// the heal commands raise the same pools the hurt lowered, not the parked pilot's
	if _, err := a.m.HealBots(p, gamehost.BotWhich{Team: gamehost.WhichSelf}, 1); err != nil && err != gamehost.ErrNoSuchBot {
		t.Fatal(err)
	}
	if _, err := a.m.HealPlayer(p, 1); err != nil {
		t.Fatal(err)
	}
	if v := a.m.combat.Vitals(d.pet.ID); v == nil || math.Abs(v.Total()-v.MostTotal()) > 0.01 {
		t.Fatalf("the mech's pools %v after the heal, want full", v)
	}
}
