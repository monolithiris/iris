// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

func TestJunkensteinJunkratFiresAnArcThatHurtsADefender(t *testing.T) {
	const (
		junkratBody = 0x0400000000000380
		bossAI      = 0x04000000000016FB
		grenade     = 0x0400000000000385
	)
	game, ok := testDeps(t).Maps.Find(guidname.MapJunkensteinsRevenge, guidname.ModeJunkensteinsRevenge, "Junkenstein's Revenge", false, []int{4})
	if !ok {
		t.Fatal("Junkenstein's Revenge is unavailable")
	}
	a := newBenchCard(t, game, guidname.TypeCard|0x3C, serverOnly(func(d *Deps) {
		d.Rand = expr.NewRand(1)
	}))
	p := a.join(1, "Defender", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroSoldier76)
	for elapsed := 0.0; a.m.stage() < 2 && !a.m.over() && elapsed < 45; elapsed += 0.25 {
		a.run(0.25)
	}
	if a.m.stage() != 2 || !p.hasBody {
		t.Fatalf("no playable defender: stage %d, body %v", a.m.stage(), p.hasBody)
	}
	at := p.feet()
	id, ok := a.m.madeSet().MakeEntity(nodes.Making{
		Maker: GameModeEntity, Definition: junkratBody, Controller: bossAI, HasTeam: true, Team: 1,
		Position: expr.Vec3{X: at[0] + 20, Y: at[1], Z: at[2]}, HasFacing: true, Facing: expr.Vec3{X: -1},
	})
	if !ok {
		t.Fatal("could not create the boss's body")
	}
	ctrl, ok := a.m.made.ControllerOf(id)
	if !ok {
		t.Fatal("the boss has no controller")
	}
	comp := a.m.made.Get(ctrl).Component()
	aim := comp.Running(0xCB5)
	if aim == nil {
		t.Fatal("the boss has no CB5 aim graph")
	}
	v := a.m.combat.VitalsOf(p)
	if v == nil {
		t.Fatal("defender has no health pools")
	}
	before := v.Total()
	var shot *combat.Rocket
	var first combat.Vec
	var moved bool
	for end := a.now + 7; a.now < end && v.Total() >= before; {
		a.step()
		for _, r := range a.m.combat.Rockets() {
			if r.Body != id || r.Definition != grenade {
				continue
			}
			if shot == nil {
				shot, first = r, r.Position
				target, known := a.m.aimPoint(id, p.body)
				if !known {
					t.Fatal("the defender's aim point is unavailable")
				}
				direct, ok := unit(combat.Vec{target[0] - r.Start[0], target[1] - r.Start[1], target[2] - r.Start[2]})
				if !ok || r.Direction[1]-direct[1] < 0.1 || math.Abs(r.Speed-25) > 0.01 || math.Abs(r.Flight.G(0)-12.25) > 0.01 {
					t.Fatalf("grenade direction %v (direct %v), speed %.3f, gravity %.3f", r.Direction, direct, r.Speed, r.Flight.G(0))
				}
			}
			if r == shot && r.Position != first && r.Velocity[1] < r.Speed*r.Direction[1] {
				moved = true
			}
		}
	}
	if shot == nil {
		engine, _, _ := a.m.made.AIOf(ctrl)
		t.Fatalf("CB5 n20 active=%v, engagements=%v: boss fired no 22B grenade", aim.NodeState(aim.Graph.Node(20)).Active, engine.Engages())
	}
	if !moved || v.Total() >= before {
		t.Fatalf("boss grenade moved=%v, defender health %.1f -> %.1f", moved, before, v.Total())
	}
}
