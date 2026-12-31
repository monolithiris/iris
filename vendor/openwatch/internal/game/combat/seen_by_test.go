// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/script/nodes"
)

// seenArena says where one client drew entity 7.
type seenArena struct {
	Arena
	feet Vec
}

func (a seenArena) SeenFeet(Combatant, uint32, float64) (Vec, bool) { return a.feet, true }
func (seenArena) Combatants() []Combatant                           { return nil }

// A shot is tested at the place the shooter's client drew the target, unless its records would put that place further from the server's
// than a client that lost frames can honestly have it: which frames arrived is the client's word.
func TestAShotIsTestedWhereItsOwnClientDrewTheTargetWithinALimit(t *testing.T) {
	history := map[uint32][]historyEntry{7: {{tick: 100, feet: Vec{0, 0, 0}}, {tick: 110, feet: Vec{10, 0, 0}}}}
	target := Target{Entity: 7, Feet: Vec{10, 0, 0}}
	viewer := &struct{ Combatant }{}
	cases := []struct {
		name string
		told Vec
		want Vec
	}{
		{"a gap's line, near the kept place", Vec{5.3, 0, 0}, Vec{5.3, 0, 0}},
		{"further than a real gap can be", Vec{7, 0, 0}, Vec{5, 0, 0}},
	}
	for _, tc := range cases {
		c := &Combat{history: history, cfg: Config{Arena: seenArena{feet: tc.told}}}
		if got := c.seenBy(viewer, target, 105).Feet; got != tc.want {
			t.Errorf("%s: seen at %v, want %v", tc.name, got, tc.want)
		}
	}
	c := &Combat{history: history, cfg: Config{Arena: seenArena{feet: Vec{5.3, 0, 0}}}}
	if got := c.seenBy(nil, target, 105).Feet; got != (Vec{5, 0, 0}) {
		t.Errorf("with no viewer: seen at %v, want the kept place", got)
	}
}

// heldArena is a client that holds only the record of tick 100 of entity 7.
type heldArena struct{ seenArena }

func (heldArena) SeenRecords(Combatant, uint32, float64) (int, int, float64, bool) {
	return 100, 100, 0, true
}

// A body rewound to where its shooter's client drew it is turned and in the stance of the same records as its feet: the client's
// sampler blends the whole movement state of the records it holds,
// so a client still holding the record of a standing body facing +z draws it so, though the server's own ticks after it turned and
// crouched.
func TestARewoundBodyTakesItsTurnAndStanceFromTheHeldRecords(t *testing.T) {
	standing := []Volume{{A: Vec{0, 1.5, 0.3}, B: Vec{0, 1.5, 0.3}, Radius: 0.15}} // a head ahead of the feet along +z
	crouched := []Volume{{A: Vec{0, 0.9, 0.3}, B: Vec{0, 0.9, 0.3}, Radius: 0.15}}
	history := map[uint32][]historyEntry{7: {
		{tick: 100, height: 1.8, eye: 1.6, yaw: 0, volumes: standing},
		{tick: 101, height: 1.2, eye: 1.0, yaw: 0.5, volumes: crouched},
		{tick: 102, height: 1.2, eye: 1.0, yaw: 1.0, volumes: crouched},
	}}
	c := &Combat{history: history, cfg: Config{Arena: heldArena{seenArena{}}}}
	shown := c.seenBy(&struct{ Combatant }{}, Target{Entity: 7}, 101.5)
	if shown.Yaw != 0 || shown.Height != 1.8 || shown.Eye != 1.6 {
		t.Errorf("rewound with yaw %v, height %v, eye %v; want the held record's 0, 1.8, 1.6", shown.Yaw, shown.Height, shown.Eye)
	}
	if _, _, hit := shown.Trace(Vec{-1, 1.5, 0.3}, Vec{1, 0, 0}, 5); !hit {
		t.Error("a ray through the held record's standing head misses the rewound body")
	}
}

type seenFloorArena struct{ Arena }

func (seenFloorArena) SeenFeet(_ Combatant, _ uint32, viewTick float64) (Vec, bool) {
	if viewTick < 110 {
		return Vec{0, 0, 10}, true
	}
	return Vec{0.4, 0, 10}, true
}

func TestAHitscanRayUsesTheRewindFloorForItsTargetPosition(t *testing.T) {
	target := newTold(0, 7)
	volume := []Volume{{A: Vec{0, 1.2, 0}, B: Vec{0, 1.2, 0}, Radius: 0.15}}
	c := &Combat{
		cfg: Config{Arena: seenFloorArena{}},
		history: map[uint32][]historyEntry{7: {
			{tick: 100, feet: Vec{0, 0, 10}, volumes: volume},
			{tick: 110, feet: Vec{0.4, 0, 10}, volumes: volume},
		}},
	}
	viewer := &struct{ Combatant }{}
	victim := Target{Entity: 7, Player: target}
	cases := []struct {
		name  string
		floor int
		lag   int
		aimX  float64
	}{
		{"without a floor", 0, 0, 0},
		{"with a floor", 110, 0, 0.4},
		// review of #406: the shown lag is taken off after the floor, so the kept place read stays at the floor, not 2 ticks under
		// (no viewer: the kept place itself, which the client's drawn place would otherwise replace)
		{"with a floor and a shown lag", 110, 2, 0.4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c.cfg.ShownLag = func(Combatant, uint32) int { return tc.lag }
			target.Script().Comp.RewindFloor = tc.floor
			var who Combatant = viewer
			if tc.lag > 0 {
				who = nil
			}
			shown := c.seenBy(who, victim, 100)
			if math.Abs(shown.Feet[0]-tc.aimX) > 1e-9 {
				t.Errorf("the body was read at x=%v, want the floor's place x=%v", shown.Feet[0], tc.aimX)
			}
			if _, _, hit := shown.Trace(Vec{tc.aimX, 1.2, 0}, Vec{0, 0, 1}, 20); !hit {
				t.Fatalf("ray at x=%v missed the target posed at %v", tc.aimX, shown.Feet)
			}
		})
	}
}

// floorArena is a match with one player.
type floorArena struct {
	seenFloorArena
	who Combatant
}

func (a floorArena) Combatants() []Combatant { return []Combatant{a.who} }

// Catches (#764): a search, a cast or a deflection, which name their target by its number, taking it at its place before a teleport.
func TestATargetTakenByItsNumberKeepsItsRewindFloor(t *testing.T) {
	target := newTold(0, 7)
	c := &Combat{
		cfg: Config{Arena: floorArena{who: target}},
		history: map[uint32][]historyEntry{7: {
			{tick: 100, feet: Vec{0, 0, 10}},
			{tick: 110, feet: Vec{0.4, 0, 10}},
		}},
	}
	viewer := &struct{ Combatant }{}
	for _, tc := range []struct {
		floor int
		x     float64
	}{{0, 0}, {110, 0.4}} {
		target.Script().Comp.RewindFloor = tc.floor
		if shift, ok := c.SeenShift(viewer, 7, 100); !ok || math.Abs(0.4+shift[0]-tc.x) > 1e-9 {
			t.Errorf("floor %d: SeenShift puts the body at x=%v (%v), want %v", tc.floor, 0.4+shift[0], ok, tc.x)
		}
		if body, ok := c.BodyAt(viewer, 7, 100); !ok || math.Abs(body.Feet[0]-tc.x) > 1e-9 {
			t.Errorf("floor %d: BodyAt has the body at x=%v (%v), want %v", tc.floor, body.Feet[0], ok, tc.x)
		}
	}
}

// A missed shot whose ray passed an enemy within nearMissGrow as rewound is a near miss, and the line names the nearest view at
// which the ray meets it; a wider miss is none.
func TestANearMissNamesTheViewItsRayMeets(t *testing.T) {
	capsule := []Volume{{A: Vec{0, 0.5, 0}, B: Vec{0, 1.3, 0}, Radius: 0.3}}
	var history []historyEntry
	for tick := 100; tick <= 110; tick++ { // walking along x at 0.1 m a tick
		history = append(history, historyEntry{tick: tick, feet: Vec{float64(tick-100) * 0.1, 0, 0}, height: 1.8, volumes: capsule})
	}
	c := &Combat{history: map[uint32][]historyEntry{7: history}}
	target := Target{Entity: 7, Height: 1.8, Volumes: capsule}
	v := shotView{origin: Vec{0.15, 1, -10}, reach: 40, view: 105} // the body is at x = 0.5: the ray passes 0.05 m outside it
	ray := Vec{0, 0, 1}
	found, _, ok := c.nearMissOf(nil, []Target{target}, v, []Vec{ray})
	if !ok || found.Entity != 7 {
		t.Fatalf("no near miss (%v, %08X)", ok, found.Entity)
	}
	if got, want := c.viewThatMeets(nil, target, v, ray), "a view 1 ticks older meets it; as rewound the ray passes 0.050 m from its volumes, which moved 0.100 m in the tick before"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	v.origin = Vec{-0.1, 1, -10} // 0.3 m outside it
	if _, _, ok := c.nearMissOf(nil, []Target{target}, v, []Vec{ray}); ok {
		t.Error("a miss by 0.3 m is a near miss")
	}
}

// bodyViewer is a shooter whose body is body.
type bodyViewer struct {
	Combatant
	body uint32
}

func (v bodyViewer) Body() uint32 { return v.body }

// A body its shooter's own client knocked is rewound like any other body: that client never runs its knock on another body (the
// one drain of the mover's push array, takes only the local player's possessable) and draws the body from the
// records behind its view delay. Catches: PR #283's rule, which tested it where it was now for 2 s and so missed Doomfist's shots
// at a body he launched that moved (a player report: "doom does no dmg after uppercuting").
func TestABodyTheShooterKnockedIsRewoundLikeAnyOther(t *testing.T) {
	history := map[uint32][]historyEntry{7: {{tick: 100, feet: Vec{0, 5, 0}}, {tick: 110, feet: Vec{0, 4, 0}}}}
	target := Target{Entity: 7, Feet: Vec{0, 4, 0}}
	c := &Combat{history: history, cfg: Config{Arena: seenArena{feet: Vec{0, 4.5, 0}}}}
	c.RecordPush(nodes.PushRecord{Victim: 7, Instigator: 3})
	for _, viewer := range []bodyViewer{{body: 3}, {body: 4}} {
		if got := c.seenBy(viewer, target, 105).Feet; got != (Vec{0, 4.5, 0}) {
			t.Errorf("shooter %d: seen at %v, want the rewound place", viewer.body, got)
		}
	}
}
