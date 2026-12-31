// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
)

// Catches: a breakable prop that a graph makes standing as a picture only. The doors beside the mega health pack on Black Forest are
// made by two spawners while the match runs. Their model has 4 zones (health 25, 1, 1, 1) and is not broken by the client alone, so
// the server breaks it. A standing door stops shots and its create carries the shot marker; enough damage breaks it, the clients are
// told, and shots pass. When the round resets, a spawner whose door is not at full health makes a new one.
func TestBlackForestMegaRoomDoorsStopShotsUntilTheyBreak(t *testing.T) {
	a := mapBench(t, 0x080000000000070C, guidname.ModeDeathmatch, "Deathmatch", true, []int{8})
	m := a.m
	a.run(3)
	const door = 0x0400000000001B43
	doors := map[uint32]*spawnedEntity{}
	for _, e := range m.spawned {
		if e.definition == door && !e.removed {
			doors[e.owner] = e
		}
	}
	if len(doors) != 2 {
		t.Fatalf("%d doors 0x1B43 stand, want 2", len(doors))
	}
	for _, e := range doors {
		if words := word26(m.spawnedComponents(e)); len(words) != 1 || words[0]&shotCandidate == 0 {
			t.Errorf("the create of the door at %.2f has the filter words %#x, want one with the shot marker", e.position, words)
		}
	}
	p := m.players[0]
	host := objectHost{m}
	from := [3]float64{18.31, 10.0, 4.98} // the large pack, a metre up
	shot := func(e *spawnedEntity) (dir [3]float64, distance, hit float64) {
		d := [3]float64{e.position[0] - from[0], 0, e.position[2] - from[2]}
		distance = math.Hypot(d[0], d[2])
		dir = [3]float64{d[0] / distance, 0, d[2] / distance}
		hit, _, ok := m.collisionView().RayHit(from, dir, distance+3, collision.Shots, nil)
		if !ok {
			hit = math.Inf(1)
		}
		return dir, distance, hit
	}
	var broken, whole *spawnedEntity
	for _, e := range doors {
		if broken == nil {
			broken = e
		} else {
			whole = e
		}
	}
	for _, e := range doors {
		if _, distance, hit := shot(e); hit > distance+0.5 {
			t.Errorf("a shot from the pack at the door at %.2f meets the world at %.2f, the door stands %.2f away", e.position, hit, distance)
		}
		if full, known := host.AtFullHealth(e.id); !full || !known {
			t.Errorf("the door at %.2f is at full health %v (known %v), want true", e.position, full, known)
		}
	}
	dir, distance, _ := shot(broken)
	hits := 0
	for ; hits < 10 && !m.props.Broken(broken.object().Placeable); hits++ {
		m.BreakAlongAt(from, dir, distance+3, 3, func(float64) float64 { return 10 }) // a hitscan's hit (level 3)
		if hits == 0 {
			if full, _ := host.AtFullHealth(broken.id); full {
				t.Error("the door took a hit and is still at full health")
			}
		}
	}
	if hits != 3 {
		t.Errorf("the door broke after %d hits of 10, want 3 (its zone's health 25)", hits)
	}
	if got, ok := brokenZonesSent(a.boxes[p], broken.id); !ok || got != 0xF {
		t.Errorf("the broken door's client was told the zones %#x (%v), want 0xf: its 4 zones broken", got, ok)
	}
	if _, distance, hit := shot(broken); hit <= distance+0.5 {
		t.Errorf("a shot at the broken door meets the world at %.2f, the door stood %.2f away", hit, distance)
	}
	if _, distance, hit := shot(whole); hit > distance+0.5 {
		t.Errorf("a shot at the other door meets the world at %.2f, it stands %.2f away", hit, distance)
	}
	for _, owner := range []uint32{broken.owner, whole.owner} {
		m.objects.Deliver(owner, 0x0240000000000801, nil, 0)
	}
	a.run(1)
	if !broken.removed || whole.removed {
		t.Fatalf("at message 0x801 the broken door is removed %v, the whole one %v: want only the broken one made again", broken.removed, whole.removed)
	}
	if _, kept := m.props.Zones[broken.object().Placeable]; kept {
		t.Error("the removed door kept its zone")
	}
	live := map[uint32][]*spawnedEntity{}
	for _, e := range m.spawned {
		if e.definition == door && !e.removed {
			live[e.owner] = append(live[e.owner], e)
		}
	}
	for _, owner := range []uint32{broken.owner, whole.owner} {
		if len(live[owner]) != 1 {
			t.Fatalf("spawner %08X has %d doors standing, want 1", owner, len(live[owner]))
		}
	}
	made := live[broken.owner][0]
	if _, distance, hit := shot(made); hit > distance+0.5 {
		t.Errorf("a shot at the new door meets the world at %.2f, it stands %.2f away", hit, distance)
	}
	if full, known := host.AtFullHealth(made.id); !full || !known {
		t.Errorf("the new door is at full health %v (known %v), want true", full, known)
	}
}
