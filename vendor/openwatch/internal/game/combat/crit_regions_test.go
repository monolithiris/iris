// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
)

// Catches: every head critical by 2, whatever the body (criticalTable, the one region combat.critical_region): the definition
// 0x1EBB's health component names two crit regions, 0x0DA000000000000D with 0x05C0000000000015 (m_damageMult 2) and
// 0x0DA0000000000015 with 0x05C0000000000039 (4). DATA, read from the install's graph data: a shot of 20 at its x4 region takes
// 80, at its x2 region 40, at a volume of no crit region 20.
func TestAHitOnACritRegionTakesItsCritInfosMultiplier(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	crits := CritTableOf(store, 0x0400000000001EBB)
	const second = 0x0DA0000000000015
	if crits[guidname.HitPartHead] != 2 || crits[second] != 4 {
		t.Fatalf("0x1EBB's crit table %v", crits)
	}
	model := []props.HitVolume{
		{A: props.Vec{0, 2, 0}, B: props.Vec{0, 2, 0}, Radius: 0.2, Region: guidname.HitPartHead},
		{A: props.Vec{0, 1.2, 0}, B: props.Vec{0, 1.2, 0}, Radius: 0.2, Region: second},
		{A: props.Vec{0, 0.4, 0}, B: props.Vec{0, 0.4, 0}, Radius: 0.2},
	}
	made := Target{Entity: 9, Team: 1, Feet: Vec{0, 0, 5}, Pet: true, Volumes: VolumesOf(model, crits)}
	combat := &Combat{cfg: Config{Arena: madeArena{made: made}}, vitals: map[uint32]*Vitals{}, history: map[uint32][]historyEntry{}}
	for _, c := range []struct {
		name   string
		height float64
		want   float64
		region uint64
	}{{"the x2 region", 2, 40, guidname.HitPartHead}, {"the x4 region", 1.2, 80, second}, {"no crit region", 0.4, 20, 0}} {
		direct := &HitDef{Amount: 20, Reach: Reach{Enemies: true}}
		view := shotView{origin: Vec{0, c.height, 0}, reach: 40, filter: guidname.FilterDefaultShot}
		hits, _ := combat.pelletHits(shooterOf{team: 0}, direct, view, []Vec{{0, 0, 1}}, false)
		if len(hits) != 1 || hits[0].damage != c.want || hits[0].critical != (c.want > 20) {
			t.Errorf("%s: hits %+v, want one of %v", c.name, hits, c.want)
			continue
		}
		if c.region != 0 && (len(hits[0].parts) != 1 || hits[0].parts[0] != (partDamage{c.region, c.want})) {
			t.Errorf("%s: parts %+v, want %#x to take %v", c.name, hits[0].parts, c.region, c.want)
		}
	}
}

func TestARewoundCapsuleKeepsItsHeadCriticalMultiplier(t *testing.T) {
	t.Parallel()
	crits := CritTableOf(gamedatatest.Graphs(t), 0x0400000000001EBB)
	target := Target{Entity: 7, Feet: Vec{2, 0, 5}, Height: 2, Radius: 0.4, Eye: 1.65,
		HeadBelow: 0.2, HeadCrit: crits[guidname.HitPartHead]}
	c := &Combat{history: map[uint32][]historyEntry{7: {
		{tick: 100, feet: Vec{0, 0, 5}, height: 2, eye: 1.65},
		{tick: 110, feet: target.Feet, height: 2, eye: 1.65},
	}}}
	view := c.seenAt(target, 105)
	_, head, multiplier, _, hit := view.traceCrit(Vec{1, 1.65, 0}, Vec{0, 0, 1}, 10, 0)
	if !hit || !head || multiplier != 2 {
		t.Fatalf("rewound capsule at %v: hit %t, head %t, multiplier %v, want a 2x critical hit", view.Feet, hit, head, multiplier)
	}
}
