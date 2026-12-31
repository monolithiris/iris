// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"strings"
	"testing"

	"openwatch/internal/game/guidname"
)

// walledArena is madeArena with a map.
type walledArena struct {
	madeArena
	wall Collision
}

func (a walledArena) Collision() Collision { return a.wall }

// A missed shot whose ray meets the target as rewound says what took the ray: the map in front of the body, with how far out
// and how far short of the body; a ray that strikes the body notes no stop. Catches: the near-miss line of the 2026-11-30
// session's 94 shots that met their target as rewound and dealt nothing, which could not say why (a wall, a prop, a deflector,
// a nearer body or a filter).
func TestAMissedShotSaysWhatTookItsRay(t *testing.T) {
	t.Parallel()
	made := Target{Entity: 9, Team: 1, Feet: Vec{0, 0, 5}, Pet: true,
		Volumes: []Volume{{A: Vec{0, 0.5, 0}, B: Vec{0, 1.3, 0}, Radius: 0.3}}}
	direct := &HitDef{Amount: 20, Reach: Reach{Enemies: true}}
	view := shotView{origin: Vec{0, 1, 0}, reach: 40, filter: guidname.FilterDefaultShot}
	rays := []Vec{{0, 0, 1}}

	walled := &Combat{cfg: Config{Arena: walledArena{madeArena{made: made}, wallAt(3)}}, vitals: map[uint32]*Vitals{},
		history: map[uint32][]historyEntry{}}
	if hits, _ := walled.pelletHits(shooterOf{team: 0}, direct, view, rays, true); len(hits) != 0 {
		t.Fatalf("the shot through the wall hit %d", len(hits))
	}
	got := walled.stopOf(made, view.origin, rays, rays[0])
	if want := "the map 3.00 m out from (0.00, 1.00, 0.00), at (0.00, 1.00, 3.00) (object 00000000, 0 the map's own; mask 0x0 surface 0x0) stopped it, 1.70 m short of the body"; got != want {
		t.Errorf("walled: %q, want %q", got, want)
	}

	open := &Combat{cfg: Config{Arena: madeArena{made: made}}, vitals: map[uint32]*Vitals{}, history: map[uint32][]historyEntry{}}
	if hits, _ := open.pelletHits(shooterOf{team: 0}, direct, view, rays, true); len(hits) != 1 {
		t.Fatalf("the open shot hit %d", len(hits))
	}
	if s := open.rayStops[0]; s.entity != 9 || s.by != stopNone {
		t.Errorf("open: noted %+v, want the body and no stop", s)
	}
	if got := open.stopOf(Target{Entity: 4}, view.origin, rays, rays[0]); !strings.HasPrefix(got, "a nearer body 00000009") {
		t.Errorf("another target: %q", got)
	}
}

// A hit on an enemy that takes none of its amount (Unchanged.Enemies: the package hurts it, as Ana's scoped dart's does) is a
// strike: the shot is no miss and writes no near-miss line. Catches: 57 of the 68 near-miss lines of Ana's scoped shot in the
// 2026-11-30 session ("the ray meets it as rewound"), each a dart that hit.
func TestAHitThatHurtsByItsPackageIsAStrike(t *testing.T) {
	t.Parallel()
	made := Target{Entity: 9, Team: 1, Feet: Vec{0, 0, 5}, Pet: true,
		Volumes: []Volume{{A: Vec{0, 0.5, 0}, B: Vec{0, 1.3, 0}, Radius: 0.3}}}
	dart := &HitDef{Amount: 70, Reach: Reach{Enemies: true}, Unchanged: Unchanged{Enemies: true}}
	view := shotView{origin: Vec{0, 1, 0}, reach: 40, filter: guidname.FilterDefaultShot}
	c := &Combat{cfg: Config{Arena: madeArena{made: made}}, vitals: map[uint32]*Vitals{}, history: map[uint32][]historyEntry{}}
	hits, _ := c.pelletHits(shooterOf{team: 0}, dart, view, []Vec{{0, 0, 1}}, true)
	if len(hits) != 1 {
		t.Fatalf("the dart hit %d", len(hits))
	}
	if !c.strike(shooterOf{team: 0}, dart, hits, 1) {
		t.Error("a dart that hit the enemy is no strike: the shot counts as a miss and logs a near miss")
	}
}
