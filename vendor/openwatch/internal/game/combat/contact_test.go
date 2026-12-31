// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/scripttest"
)

// impactOf is the impact block (m_projectileImpact) of a graph's volley node, by its position.
func impactOf(t *testing.T, graph, pos int) data.Object {
	t.Helper()
	g := scripttest.Graphs(t).Graph(graph)
	if g == nil {
		t.Fatalf("no graph %#x", graph)
	}
	for _, n := range g.Nodes {
		if n != nil && n.Pos == pos {
			if impact := data.Obj(n.Fields["m_projectileImpact"]); impact != nil {
				return impact
			}
		}
	}
	t.Fatalf("graph %#x has no volley n%d with an impact", graph, pos)
	return nil
}

// Catches: a projectile meeting every enemy its impact reaches (m_modifyHealthEnemies), where the client's sweep leaves the
// enemies out of its query when the impact's m_collideWithEnemies is 0. The thrown
// turret's impact (0x157E n30, uid 379) writes 0 (and m_modifyHealthEnemies 1): its projectile flies through an enemy 5 m out. The
// control is the rocket launcher's impact (0x0023 n8, uid 17), which writes 1: its projectile stops on the same enemy.
func TestAProjectileWhoseImpactDoesNotCollideWithEnemiesFliesThroughThem(t *testing.T) {
	t.Parallel()
	hull := func(origin, direction Vec, reach float64) (float64, bool) { return 5, reach >= 5 }
	for _, c := range []struct {
		name        string
		graph, node int
		meets       bool
	}{{"the thrown turret (m_collideWithEnemies 0)", 0x157E, 30, false}, {"the rocket launcher (m_collideWithEnemies 1)", 0x0023, 8, true}} {
		impact := impactOf(t, c.graph, c.node)
		enemy := Target{Entity: 9, Team: 1, Feet: Vec{0, 0, 5}, Pet: true, Hull: hull}
		combat := &Combat{cfg: Config{Arena: madeArena{made: enemy}}, vitals: map[uint32]*Vitals{}, history: map[uint32][]historyEntry{}}
		r := &Rocket{Shooter: shooterOf{team: 0}, Direct: &HitDef{Reach: reachOf(impact), Contact: contactOf(impact)}}
		best := combat.firstHit(r, move{from: Vec{0, 1, 0}, to: Vec{0, 1, 10}, direction: Vec{0, 0, 1}, length: 10}, combat.targets())
		if met := best.found && best.body && best.enemy.Entity == 9; met != c.meets {
			t.Errorf("%s: met the enemy %v, want %v", c.name, met, c.meets)
		}
	}
}

// Catches: a projectile meeting an ally only when it has an aura or a healing for it, where the client's sweep keeps the allies
// in its query when the impact's m_collideWithAllies or m_collideWithSelf is set (the 's: query +0x198 =
// both clear). 0x1932 n58 writes m_collideWithAllies 1 and has neither: its projectile stops on an ally 5 m out. The control is
// the rocket launcher's impact (0x0023 n8), whose bytes are clear: it flies through the same ally.
func TestAProjectileWhoseImpactCollidesWithAlliesStopsOnThem(t *testing.T) {
	t.Parallel()
	hull := func(origin, direction Vec, reach float64) (float64, bool) { return 5, reach >= 5 }
	for _, c := range []struct {
		name        string
		graph, node int
		meets       bool
	}{{"0x1932 n58 (m_collideWithAllies 1)", 0x1932, 58, true}, {"the rocket launcher (m_collideWithAllies 0)", 0x0023, 8, false}} {
		impact := impactOf(t, c.graph, c.node)
		ally := Target{Entity: 9, Team: 0, Feet: Vec{0, 0, 5}, Pet: true, Hull: hull}
		combat := &Combat{cfg: Config{Arena: madeArena{made: ally}}, vitals: map[uint32]*Vitals{}, history: map[uint32][]historyEntry{}}
		r := &Rocket{Shooter: shooterOf{team: 0}, Direct: &HitDef{Reach: reachOf(impact), Contact: contactOf(impact)}}
		best := combat.firstHit(r, move{from: Vec{0, 1, 0}, to: Vec{0, 1, 10}, direction: Vec{0, 0, 1}, length: 10}, combat.targets())
		if met := best.found && best.body && best.ally && best.enemy.Entity == 9; met != c.meets {
			t.Errorf("%s: met the ally %v, want %v", c.name, met, c.meets)
		}
	}
}
