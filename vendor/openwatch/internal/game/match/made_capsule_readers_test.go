// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
)

// Catches: a search that takes a player's body by its mover's stand capsule where the body's definition holds a target capsule
// override. The client's candidate record asks the override before the character mover, for
// every entity it builds, and Wrecking Ball's body 0x200B holds one; only a made entity's facts took it (7dba143dc). A Wrecking
// Ball player is searched as the override's capsule: its base at his feet plus m_basePositionPS, its height and its radius.
func TestAPlayersBodyIsSearchedAsItsCapsuleOverride(t *testing.T) {
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroNamed(t, "Wrecking Ball"), 0}, sceneHero{"Bravo", heroNamed(t, "Soldier: 76"), 1})
	ball := s.order[0]
	if ball.ownBodyGUID() != guidname.EntityWreckingBall {
		t.Fatalf("Alpha's body is %X, want Wrecking Ball's %X", ball.ownBodyGUID(), uint64(guidname.EntityWreckingBall))
	}
	base, height, radius, ok := s.a.m.capsuleOverride(guidname.EntityWreckingBall)
	if !ok {
		t.Fatal("the data gives Wrecking Ball's body no capsule override")
	}
	data, _ := s.a.m.deps.Movers.Find(guidname.EntityWreckingBall, nil)
	if height == data.StandHeight && radius == data.StandRadius && base == [3]float64{} {
		t.Fatal("the override is the mover's stand capsule: the test cannot tell them apart")
	}
	f, ok := searchWorld{s.a.m}.entityFacts(ball.body)
	if !ok {
		t.Fatal("no facts for Wrecking Ball's body")
	}
	if f.Shape != base || f.Height != height || f.Radius != radius {
		t.Errorf("his body is searched as a capsule at %v of %v by %v, want the override's at %v of %v by %v", f.Shape, f.Height, f.Radius,
			base, height, radius)
	}
	soldier, _ := searchWorld{s.a.m}.entityFacts(s.order[1].body)
	if soldier.Shape != ([3]float64{}) {
		t.Errorf("Soldier's body, with no override, is searched with its base moved by %v", soldier.Shape)
	}
}

// Catches: a player's body's facts (filterFacts) taking a new room at every ask while nothing changed, or handing out the room
// they kept (Player.bodyFacts) for values that are not the same bit for bit (a -0 for a 0, another named pool part), or a room
// that changes under an answer already given.
func TestABodysFactsKeepTheirRoomOnlyWhileItsValuesHold(t *testing.T) {
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroNamed(t, "Soldier: 76"), 0})
	p, m := s.order[0], s.a.m
	p.mover.Velocity = [3]float64{}
	zero, ok := m.filterFacts(p, p.body)
	if !ok || zero.Velocity == nil || zero.Place == nil {
		t.Fatal("no velocity or place for the body")
	}
	if again, _ := m.filterFacts(p, p.body); again.Place != zero.Place || again.Hero != zero.Hero {
		t.Error("nothing changed, and the body's facts took a new room")
	}
	p.mover.Velocity[0] = math.Copysign(0, -1)
	negative, _ := m.filterFacts(p, p.body)
	if negative.Velocity == zero.Velocity || !math.Signbit(negative.Velocity[0]) || math.Signbit(zero.Velocity[0]) {
		t.Error("a -0 velocity was answered with the kept room's 0")
	}
	at := *negative.Place
	p.mover.Position[1] += 1
	moved, _ := m.filterFacts(p, p.body)
	if moved.Place[1] != at[1]+1 || *negative.Place != at {
		t.Errorf("after a move the body stands at %v and the answer before it at %v, want %v and %v", *moved.Place, *negative.Place,
			at[1]+1, at)
	}
	r := factsRoom{pools: driver.Pools{Named: []driver.NamedPart{{ID: 1, Now: 50, Most: 50}}}}
	o := r
	o.pools.Named = []driver.NamedPart{{ID: 1, Now: 50, Most: 50}}
	if !r.same(&o) {
		t.Error("a room is not the same as its copy")
	}
	if o.pools.Named[0].Now = 49; r.same(&o) {
		t.Error("a named pool part that changed is the same")
	}
}
