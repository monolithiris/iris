// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
)

// strikeThroughRun dashes Genji (Swift Strike, graph 0x1DB) on the bench floor with a second hero standing on the dash line
// ahead m away (none when ahead is 0) of the given team (1: an enemy, 0: an ally), and a wall across +z through the point wall
// (none when wall is nil; the bench places Genji alike on every run); it returns Genji's horizontal travel, the other hero's
// health lost, Genji's start, and how far the other hero moved over the dash.
func strikeThroughRun(t *testing.T, ahead float64, team int, wall *[3]float64) (travel, lost float64, start [3]float64, moved float64) {
	t.Helper()
	sizes := [2]int{1, 1}
	if team == 0 {
		sizes = [2]int{2, 0}
	}
	var extra []collision.Triangle9
	if wall != nil {
		extra = wallPlane(*wall, 0)
	}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = solidLibrary(t, practice(sizes), extra) },
		sceneHero{"Genji", strikeHero, 0}, sceneHero{"Other", guidname.HeroTracer, team})
	g, o := s.order[0], s.order[1]
	s.placeFrom(g, g, [3]float64{0, 0, 30})
	s.placeFrom(o, g, [3]float64{40, 0, 0}) // out of the way
	s.drive(0.3, actor{g, steady(input{})}) // the drive's yaw (0) is the facing the dash takes
	start = g.mover.Position
	angle := float64(g.mover.Yaw) * 2 * math.Pi / 65536
	if ahead > 0 {
		o.mover.Relocate([3]float64{start[0] + math.Sin(angle)*ahead, start[1], start[2] + math.Cos(angle)*ahead})
		s.drive(0.1, actor{g, steady(input{})})
	}
	health := func() float64 { now, _, _ := s.a.m.combat.PoolsOf(o.body); return now[0] + now[1] + now[2] }
	before, was := health(), o.mover.Position
	s.drive(0.05, actor{g, steady(input{buttons: btnShift, forward: 127})})
	s.drive(1.1, actor{g, steady(input{})})
	end, now := g.mover.Position, o.mover.Position
	return math.Hypot(end[0]-start[0], end[2]-start[2]), before - health(), start, math.Hypot(now[0]-was[0], now[2]-was[2])
}

// Swift Strike passes through the other characters (gd1): its MoveTo 0x1DB n4 begins TrackTargets n69 whose subgraph holds the
// MovementMod n68 (STUStatescriptStateMovementMod) setting mod index 22 (character collision) to 0, so the body meets the map objects only
// (mover.bodiesToMeet); an enemy on the line is damaged (n12, #476 = 50), and the dash covers its 15 m with an ally on the line
// as with no one there.
//
// The aim RayCast n8 (filter asset 0x0690000000000029) passes through a hero body by the body's ray-cast receiver: a hero body's
// definition has no STURayCastReceiverComponent, and the client then gives it receiver 0x...15 for its STUHealthComponent
// , whose override answers
// 0 / 0 to 0x.29, so the entity decision drops the body. MEASURED (s66, Genji and a passive Roadhog):
// a ray down through the bot meets the floor with
// 0x...29 (receiver answer 0) and the bot's body at 1.25 m with the default shot filter 0x...01 (answer 7, the receiver's
// default for a hostile caster). A wall on the line stops the dash.
func TestSwiftStrikePassesThroughABodyOnItsLine(t *testing.T) {
	t.Parallel()
	free, _, start, _ := strikeThroughRun(t, 0, 1, nil)
	enemy, hurt, _, shoved := strikeThroughRun(t, 5, 1, nil)
	ally, _, _, nudged := strikeThroughRun(t, 5, 0, nil)
	walled, _, _, _ := strikeThroughRun(t, 0, 1, &[3]float64{start[0], start[1], start[2] + 8}) // the dash runs along +z (yaw 0)
	t.Logf("travel: free %.3f m, through an enemy %.3f m (lost %.0f), through an ally %.3f m, to a wall 8 m ahead %.3f m", free, enemy,
		hurt, ally, walled)
	if free < 14.9 || free > 15.2 {
		t.Fatalf("free travel %.3f m, want 15 m", free)
	}
	if walled < 6 || walled > 8 {
		t.Errorf("travel to a wall 8 m ahead %.3f m, want a stop at the wall (6..8 m)", walled)
	}
	if math.Abs(enemy-free) > 0.05 {
		t.Errorf("travel through an enemy %.3f m, want %.3f m (the free dash)", enemy, free)
	}
	if math.Abs(ally-free) > 0.05 {
		t.Errorf("travel through an ally %.3f m, want %.3f m (the free dash)", ally, free)
	}
	if shoved > 0.05 || nudged > 0.05 {
		// the dash's body passes characters (mod 22 at 0), so it is in no one's way either (obstaclesFor)
		t.Errorf("the dash moved the enemy on its line %.3f m and the ally %.3f m, want neither moved", shoved, nudged)
	}
	if hurt < 49 {
		t.Errorf("the enemy on the line lost %.1f, want the strike's 50", hurt)
	}
}
