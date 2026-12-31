// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
)

// strikeBench is Genji on the bench floor with enemies standing on the dash line at the given distances ahead of start.
type strikeBench struct {
	s       *scene
	genji   *Player
	enemies []*Player
	start   [3]float64
	angle   float64
}

func newStrikeBench(t *testing.T, ahead ...float64) *strikeBench {
	t.Helper()
	sizes := [2]int{1, len(ahead)}
	who := []sceneHero{{"Genji", strikeHero, 0}}
	for range ahead {
		who = append(who, sceneHero{"Other", guidname.HeroTracer, 1})
	}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = solidLibrary(t, practice(sizes), nil) }, who...)
	b := &strikeBench{s: s, genji: s.order[0], enemies: s.order[1:]}
	s.placeFrom(b.genji, b.genji, [3]float64{0, 0, 30})
	for i, e := range b.enemies {
		s.placeFrom(e, b.genji, [3]float64{40 + 5*float64(i), 0, 0}) // out of the way
	}
	s.drive(0.3, actor{b.genji, steady(input{})}) // the drive's yaw (0) is the facing the dash takes
	b.start = b.genji.mover.Position
	b.angle = float64(b.genji.mover.Yaw) * 2 * math.Pi / 65536
	for i, e := range b.enemies {
		e.mover.Relocate(b.at(ahead[i]))
	}
	s.drive(0.1, actor{b.genji, steady(input{})})
	return b
}

// at is the point m metres ahead of start on the dash line.
func (b *strikeBench) at(m float64) [3]float64 {
	return [3]float64{b.start[0] + math.Sin(b.angle)*m, b.start[1], b.start[2] + math.Cos(b.angle)*m}
}

func (b *strikeBench) health(p *Player) float64 {
	now, _, _ := b.s.a.m.combat.PoolsOf(p.body)
	return now[0] + now[1] + now[2]
}

// dash puts Genji back at start, dashes and returns how far he went.
func (b *strikeBench) dash() float64 {
	b.genji.mover.Relocate(b.start)
	b.s.drive(0.1, actor{b.genji, steady(input{})})
	b.s.drive(0.05, actor{b.genji, steady(input{buttons: btnShift, forward: 127})})
	b.s.drive(1.1, actor{b.genji, steady(input{})})
	end := b.genji.mover.Position
	return math.Hypot(end[0]-b.start[0], end[2]-b.start[2])
}

// Swift Strike hits an enemy on each dash, not once per life: its ModifyHealth 0x1DB n12 stays on for the body's life and
// gives its package to each entity that joins list #375, which n67 empties at each dash's begin and n72 at its end.
// Catches: the second dash through the same enemy dealing nothing.
func TestSwiftStrikeHitsTheSameEnemyOnEachDash(t *testing.T) {
	t.Parallel()
	b := newStrikeBench(t, 5)
	enemy := b.enemies[0]
	for i := 1; i <= 2; i++ {
		before := b.health(enemy)
		if travel := b.dash(); travel < 14.9 {
			t.Fatalf("dash %d went %.3f m, want 15 m", i, travel)
		}
		if lost := before - b.health(enemy); math.Abs(lost-50) > 0.5 {
			t.Fatalf("dash %d: the enemy lost %.1f, want 50", i, lost)
		}
		b.s.drive(8, actor{b.genji, steady(input{})}) // the cooldown
	}
}

// A kill in a dash resets Swift Strike, and the next dash hits an enemy the first one hit (the dash-kill-dash-back play):
// the Eliminated 0x93 sets #4072 (n9 -> n18), so the ability's stop (n13 -> n20) starts no cooldown.
// Catches: no reset, or the second dash dealing nothing to the enemy the first one hit.
func TestSwiftStrikeResetDashHitsTheSameEnemyAgain(t *testing.T) {
	t.Parallel()
	b := newStrikeBench(t, 4, 8)
	weak, other := b.enemies[0], b.enemies[1]
	b.s.a.m.combat.LowerPoolsTo(weak.body, [3]float64{10, 0, 0})
	before := b.health(other)
	b.dash()
	if !b.s.a.m.combat.IsDead(weak) {
		t.Fatal("the first dash did not kill the weak enemy")
	}
	if lost := before - b.health(other); math.Abs(lost-50) > 0.5 {
		t.Fatalf("first dash: the other enemy lost %.1f, want 50", lost)
	}
	before = b.health(other)
	if travel := b.dash(); travel < 14.9 {
		t.Fatalf("the dash after the kill went %.3f m, want 15 m (no reset)", travel)
	}
	if lost := before - b.health(other); math.Abs(lost-50) > 0.5 {
		t.Fatalf("second dash: the other enemy lost %.1f, want 50", lost)
	}
}
