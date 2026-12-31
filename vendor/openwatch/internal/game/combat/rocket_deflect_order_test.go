// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/roles"
)

type rocketDeflector struct {
	standingPlayer
	at    float64
	takes int
}

func (d *rocketDeflector) Deflects(from, to Vec, _ uint64) (float64, bool) {
	if to[2] <= from[2] || d.at < from[2] || d.at > to[2] {
		return 0, false
	}
	return (d.at - from[2]) / (to[2] - from[2]), true
}

func (d *rocketDeflector) DeflectedShot(float64, uint32) { d.takes++ }

type rocketDeflectArena struct {
	standingArena
	world Collision
}

func (a rocketDeflectArena) Collision() Collision { return a.world }

func TestProjectileDeflectionFollowsContactOrder(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"bodies":{"0x04000000000003CF":{"mover":{"m_standingTotalHeight":2,"m_standingCapsuleRadius":0.125}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	movers := mover.NewMovers(store, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	for _, tc := range []struct {
		name                    string
		target, other, wall     float64
		box, second             float64
		pierce                  int
		firstTakes, secondTakes int
		targetLoss              float64
	}{
		{name: "body before box", target: 0.375, box: 0.375, targetLoss: 40},
		{name: "wall before box", wall: 0.25, box: 0.375},
		{name: "box at wall contact", wall: 0.25, box: 0.25, firstTakes: 1},
		{name: "pierce before box", target: 0.375, other: 0.6, box: 0.375, pierce: 2, firstTakes: 1, targetLoss: 40},
		{name: "farther box listed first", box: 0.375, second: 0.125, secondTakes: 1},
		{name: "nearer box listed first", box: 0.125, second: 0.375, firstTakes: 1},
		{name: "boxes at the same distance", box: 0.125, second: 0.125, secondTakes: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			player := func(id int, team int, feet Vec) standingPlayer {
				p := newTeamed(id, uint32(200+id*2), team)
				p.script = nil
				return standingPlayer{teamed: p, feet: feet}
			}
			shooter := player(0, 0, Vec{0, 0, -1})
			target := player(1, 1, Vec{0, 0, tc.target})
			other := player(2, 1, Vec{0, 0, tc.other})
			first := &rocketDeflector{standingPlayer: player(3, 1, Vec{2, 0, 0}), at: tc.box}
			second := &rocketDeflector{standingPlayer: player(4, 1, Vec{-2, 0, 0}), at: tc.second}
			arena := rocketDeflectArena{}
			arena.players = []Combatant{shooter, first}
			if tc.second > 0 {
				arena.players = append(arena.players, second)
			}
			if tc.target > 0 {
				arena.players = append(arena.players, target)
			}
			if tc.other > 0 {
				arena.players = append(arena.players, other)
			}
			if tc.wall > 0 {
				arena.world = wallAt(tc.wall)
			}
			c := &Combat{
				cfg:    Config{Arena: arena, Movers: movers},
				vitals: map[uint32]*Vitals{},
			}
			for _, p := range []Combatant{shooter, first, second, target, other} {
				c.vitals[p.Body()] = NewVitals(p.Body(), 200, 0, 0)
			}
			r := &Rocket{
				Shooter: shooter, Body: shooter.Body(), Position: Vec{0, 1, 0},
				Direction: Vec{0, 0, 1}, Velocity: Vec{0, 0, 31.25}, Left: 1,
				Direct: &HitDef{Amount: 40, Pierce: tc.pierce, Reach: Reach{Enemies: true}},
			}
			c.rockets = []*Rocket{r}
			c.fly(r)
			if got := 200 - c.vitals[target.Body()].Total(); got != tc.targetLoss {
				t.Errorf("near enemy lost %v HP, want %v", got, tc.targetLoss)
			}
			if got := c.vitals[other.Body()].Total(); got != 200 {
				t.Errorf("far enemy has %v HP, want 200", got)
			}
			if first.takes != tc.firstTakes || second.takes != tc.secondTakes {
				t.Errorf("deflection notices (%d, %d), want (%d, %d)", first.takes, second.takes, tc.firstTakes, tc.secondTakes)
			}
			if tc.wall > 0 && tc.firstTakes == 0 && r.Path != tc.wall {
				t.Errorf("projectile traveled %v m to the wall, want %v", r.Path, tc.wall)
			}
			if len(c.rockets) != 0 {
				t.Error("projectile kept flying after its terminal contact")
			}
		})
	}
}

// placedDeflector is a deflector whose box is a 1 m wide wall across z at its feet, as a barrier held before its body.
type placedDeflector struct {
	standingPlayer
	takes int
}

func (d *placedDeflector) Deflects(from, to Vec, _ uint64) (float64, bool) {
	if to[2] <= from[2] || d.feet[2] < from[2] || d.feet[2] > to[2] {
		return 0, false
	}
	share := (d.feet[2] - from[2]) / (to[2] - from[2])
	if x := from[0] + (to[0]-from[0])*share; x < d.feet[0]-0.5 || x > d.feet[0]+0.5 {
		return 0, false
	}
	return share, true
}

func (d *placedDeflector) DeflectedShot(float64, uint32) { d.takes++ }

// A hitscan ray meets a deflector's box where the shooter's client drew its body at the shot's view tick, as it meets the bodies:
// a barrier carried onto the ray after the view tick takes nothing its shooter saw pass it, and one carried off the ray still
// takes what its shooter saw it stop. Catches: live 2026-12-04, 101 near misses that met their target as rewound and that a
// deflector metres in front of the target took, tested where it stood at the server's tick.
func TestAHitscanRayMeetsADeflectorWhereItsShooterSawIt(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"bodies":{"0x04000000000003CF":{"mover":{"m_standingTotalHeight":2,"m_standingCapsuleRadius":0.125}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	movers := mover.NewMovers(store, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	player := func(id, team int, feet Vec) standingPlayer {
		p := newTeamed(id, uint32(200+id*2), team)
		p.script = nil
		return standingPlayer{teamed: p, feet: feet}
	}
	for _, tc := range []struct {
		name       string
		then, now  Vec // the deflector at the view tick 100 and at the server's tick 110
		hit, stops bool
	}{
		{"carried onto the ray since", Vec{2, 0, 3}, Vec{0, 0, 3}, true, false},
		{"carried off the ray since", Vec{0, 0, 3}, Vec{2, 0, 3}, false, true},
	} {
		shooter := player(0, 0, Vec{0, 0, -1})
		target := player(1, 1, Vec{0, 0, 5})
		barrier := &placedDeflector{standingPlayer: player(3, 1, tc.now)}
		barrier.feet[1] = -3 // its own body stays under the ray: only its box is on the way
		then, now := tc.then, tc.now
		then[1], now[1] = -3, -3
		c := &Combat{
			cfg:     Config{Arena: rocketDeflectArena{standingArena: standingArena{players: []Combatant{shooter, barrier, target}}}, Movers: movers},
			vitals:  map[uint32]*Vitals{},
			history: map[uint32][]historyEntry{barrier.Body(): {{tick: 100, feet: then}, {tick: 110, feet: now}}},
			tick:    110,
		}
		for _, p := range []Combatant{shooter, barrier, target} {
			c.vitals[p.Body()] = NewVitals(p.Body(), 200, 0, 0)
		}
		direct := &HitDef{Amount: 40, Reach: Reach{Enemies: true}}
		view := shotView{origin: Vec{0, 1, 0}, reach: 40, view: 100}
		hits, _ := c.pelletHits(shooter, direct, view, []Vec{{0, 0, 1}}, true)
		if got := len(hits) == 1 && hits[0].target.Entity == target.Body(); got != tc.hit {
			t.Errorf("%s: the target hit %v (%d hits), want %v", tc.name, got, len(hits), tc.hit)
		}
		if got := barrier.takes > 0; got != tc.stops {
			t.Errorf("%s: the barrier took the ray %v, want %v", tc.name, got, tc.stops)
		}
	}
}

// A projectile's step meets a deflector's box where the shooter's client drew its body for the step, as it meets the bodies (shownTo).
// Catches: a Genji who moved in the view delay had his box beside the body the projectile was tested against, so it hit him from
// the front through Deflect (issue 669).
func TestAProjectileMeetsADeflectorWhereItsShooterSawIt(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"bodies":{"0x04000000000003CF":{"mover":{"m_standingTotalHeight":2,"m_standingCapsuleRadius":0.125}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	movers := mover.NewMovers(store, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	player := func(id, team int, feet Vec) standingPlayer {
		p := newTeamed(id, uint32(200+id*2), team)
		p.script = nil
		return standingPlayer{teamed: p, feet: feet}
	}
	for _, tc := range []struct {
		name      string
		then, now Vec     // the deflector's feet at the tick the shooter saw, 100, and at the server's tick 110
		viewBack  float64 // the shooter's view delay in frames
		stops     bool
	}{
		{"carried onto the way since", Vec{2, 0, 3}, Vec{0, 0, 3}, 10, false},
		{"carried off the way since", Vec{0, 0, 3}, Vec{2, 0, 3}, 10, true},
		{"on the way now, no view delay", Vec{2, 0, 3}, Vec{0, 0, 3}, 0, true},
	} {
		shooter, target := player(0, 0, Vec{0, 0, -1}), player(1, 1, Vec{0, 0, 3.3})
		then, now := tc.then, tc.now
		then[1], now[1] = -3, -3 // its own body stays under the flight: only its box is on the way
		barrier := &placedDeflector{standingPlayer: player(3, 1, now)}
		c := &Combat{
			cfg:     Config{Arena: rocketDeflectArena{standingArena: standingArena{players: []Combatant{shooter, barrier, target}}}, Movers: movers},
			vitals:  map[uint32]*Vitals{},
			history: map[uint32][]historyEntry{barrier.Body(): {{tick: 100, feet: then}, {tick: 110, feet: now}}},
			tick:    110,
		}
		for _, p := range []Combatant{shooter, barrier, target} {
			c.vitals[p.Body()] = NewVitals(p.Body(), 200, 0, 0)
		}
		r := &Rocket{
			Shooter: shooter, Body: shooter.Body(), Position: Vec{0, 1, 2.9}, Direction: Vec{0, 0, 1}, Velocity: Vec{0, 0, 31.25}, Left: 1,
			Direct: &HitDef{Amount: 40, Reach: Reach{Enemies: true}}, frame: 111, viewBack: tc.viewBack,
		}
		c.rockets = []*Rocket{r}
		c.fly(r)
		if got := barrier.takes > 0; got != tc.stops {
			t.Errorf("%s: the box took the projectile %v, want %v", tc.name, got, tc.stops)
		}
		if hit := c.vitals[target.Body()].Total() < 200; hit == tc.stops {
			t.Errorf("%s: the target behind the box was hit %v, want %v", tc.name, hit, !tc.stops)
		}
	}
}
