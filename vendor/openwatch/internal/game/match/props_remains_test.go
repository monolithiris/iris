// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/breakables"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server"
)

// mapBench is a match on a map with the install's collision and one player on team 0.
func mapBench(t *testing.T, mapGUID, mode uint64, name string, freeForAll bool, sizes []int) *bench {
	t.Helper()
	if testing.Short() {
		t.Skip("reads the map's collision")
	}
	lib := gameModels(t)
	game, ok := testDeps(t).Maps.Find(mapGUID, mode, name, freeForAll, sizes)
	if !ok {
		t.Fatalf("%s is not hostable", name)
	}
	at := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &at)
	lib.Wait()
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Collision = lib
	a.m = New(&deps, game, 7, func(server.Player) {})
	a.spawn(a.join(1, "P1", 0))
	a.run(1)
	return a
}

// propSolid is the index of the breakable prop of a definition whose object stands within a metre of (x, z).
func propSolid(t *testing.T, m *Match, definition uint64, x, z float64) int {
	t.Helper()
	for i := range m.solids {
		s := &m.solids[i]
		if s.prop && s.object.Definition == definition && math.Hypot(s.object.Position[0]-x, s.object.Position[2]-z) < 1 {
			return i
		}
	}
	t.Fatalf("no breakable prop of %X at %.1f, %.1f", definition, x, z)
	return -1
}

// groundOnTop is the ground a hero finds over the middle of the box, from just over its top down to its foot, in the map's
// collision with the objects over it (what the mover stands on); false when there is none that high.
func groundOnTop(m *Match, low, high [3]float64) (float64, bool) {
	g, ok := m.collisionView().Ground((low[0]+high[0])/2, (low[2]+high[2])/2, high[1]+0.2, low[1], collision.Mover)
	return g.Y, ok && g.Y > (low[1]+high[1])/2
}

// Catches: a broken prop taking every one of its hulls out of the world. The client gives each part of a broken zone the body of
// its m_brokenBodyType (: none for 0; category 0x80 for 3, 0x1000 for 2, else 0x100, which the mover's filter
// leaves out), so a part the data keeps STATIC stays where a hero stands on it. DATA: Numbani's 0xE97 by both spawn rooms has one
// part, m_brokenBodyType 3; Black Forest's fence 0x16B3 and door 0x1367 leave it at the default 1 (DYNAMIC).
func TestABrokenPropKeepsThePartsItsDataKeepsStatic(t *testing.T) {
	for _, c := range []struct {
		name       string
		mapGUID    uint64
		mode       uint64
		modeName   string
		freeForAll bool
		sizes      []int
		definition uint64
		x, z       float64
		stays      bool
	}{
		{"NumbaniSpawnProp", 0x0800000000000751, guidname.ModeHybrid, "Hybrid", false, []int{6, 6}, 0x0400000000000E97, -19.6, 16.9, true},
		{"BlackForestFence", 0x080000000000070C, guidname.ModeDeathmatch, "Deathmatch", true, []int{8}, 0x04000000000016B3, -25.7, -9.8, false},
		{"BlackForestDoor", 0x080000000000070C, guidname.ModeDeathmatch, "Deathmatch", true, []int{8}, 0x0400000000001367, -17.9, -20.1, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := mapBench(t, c.mapGUID, c.mode, c.modeName, c.freeForAll, c.sizes)
			m := a.m
			i := propSolid(t, m, c.definition, c.x, c.z)
			low, high, placeable := m.solids[i].low, m.solids[i].high, m.solids[i].object.Placeable
			if _, ok := groundOnTop(m, low, high); !ok {
				t.Fatalf("the whole prop gives no ground over its middle (box %.2f..%.2f)", low, high)
			}
			m.damageProp(&m.solids[i], 10000, breakables.AnyLevel)
			if !m.props.Broken(placeable) {
				t.Fatal("the prop did not break")
			}
			y, stays := groundOnTop(m, low, high)
			if stays != c.stays {
				t.Fatalf("after the break a hero over the prop stands on it %v (at %.2f, top %.2f), want %v", stays, y, high[1], c.stays)
			}
		})
	}
}

// Catches: a breakable prop whose placed obstacles, built by addSolid before it is a prop, do not say so (contacts.StaticShape.Prop) while the
// ones built later do (obstaclesAt). The mover's own were always right: moveObstacles builds them after addProp, so no slam depended on it.
func TestAStandingPropsFirstObstaclesSayItIsAProp(t *testing.T) {
	m := mapBench(t, guidname.MapDorado, guidname.ModeEscort, "", false, []int{6, 6}).m
	checked := 0
	for i := range m.solids {
		s := &m.solids[i]
		if !s.prop || s.route != nil || s.carries {
			continue
		}
		for _, o := range s.obstacles {
			checked++
			if !o.Shape.Prop || !o.Shape.Breakable {
				t.Errorf("the prop %X at %.1f: prop %v, breakable %v", s.object.Definition, s.object.Position, o.Shape.Prop, o.Shape.Breakable)
				break
			}
		}
	}
	if checked == 0 {
		t.Fatal("no standing prop has an obstacle")
	}
}
