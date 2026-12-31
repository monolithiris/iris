// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/scripttest"
)

// madeArena is an arena of one made entity with pools that a shot's cast meets (MadeTargeter) and nothing else.
type madeArena struct {
	Arena
	made Target
}

func (a madeArena) Combatants() []Combatant             { return nil }
func (a madeArena) Bots() []*bots.Bot                   { return nil }
func (a madeArena) FreeForAll() bool                    { return false }
func (a madeArena) Collision() Collision                { return nil }
func (a madeArena) Ghosts() []observers.Body            { return []observers.Body{madePet{a.made.Entity}} }
func (a madeArena) MadeTargets(uint64, uint32) []Target { return []Target{a.made} }

// madePet is the made entity as combat's pets have it: its own pools.
type madePet struct{ entity uint32 }

func (p madePet) Entity() uint32               { return p.entity }
func (p madePet) Name() string                 { return "made" }
func (p madePet) PlayerSlot() int              { return -1 }
func (p madePet) Script() *driver.BodyScript   { return nil }
func (p madePet) PetPools() ([3]float64, bool) { return [3]float64{600, 0, 0}, true }

type petBodiesArena struct {
	madeArena
	ghostReads int
}

func (a *petBodiesArena) Ghosts() []observers.Body {
	a.ghostReads++
	return a.madeArena.Ghosts()
}

func (a *petBodiesArena) PetBodies() []Pet { return []Pet{madePet{a.made.Entity}} }

func TestHealthLookupUsesPetBodiesWithoutReadingGhosts(t *testing.T) {
	arena := &petBodiesArena{madeArena: madeArena{made: Target{Entity: 9}}}
	c := &Combat{cfg: Config{Arena: arena}, vitals: map[uint32]*Vitals{}}
	if got := c.VitalsAt(8); got != nil {
		t.Fatal("an absent entity has health")
	}
	if got, ok := c.Resolve(9); !ok || !got.Pet || got.Vitals.Total() != 600 {
		t.Fatalf("made entity health = %+v, found %t", got, ok)
	}
	if arena.ghostReads != 0 {
		t.Fatalf("health lookup read the observer roster %d times", arena.ghostReads)
	}
}

// shooterOf is a shooter of a team with a body.
type shooterOf struct {
	Combatant
	team int
}

func (s shooterOf) Team() int    { return s.team }
func (s shooterOf) Slot() int    { return 0 }
func (s shooterOf) Body() uint32 { return 1 }

// Catches: a weapon's shot passing through a made entity it meets (a barrier stopped no bullet and a turret could not be shot):
// the shot's ray meets an enemy's made entity at its hull, 5 m out, and a friend's one is passed through.
func TestAShotMeetsAnEnemysMadeEntityAtItsShapes(t *testing.T) {
	t.Parallel()
	hull := func(origin, direction Vec, reach float64) (float64, bool) { return 5, reach >= 5 }
	for _, c := range []struct {
		name string
		team int
		hits bool
	}{{"an enemy's", 1, true}, {"a friend's", 0, false}} {
		made := Target{Entity: 9, Team: c.team, Feet: Vec{0, 0, 5}, Pet: true, Hull: hull,
			Volumes: []Volume{{Radius: 0.2, Region: guidname.HitPartHead, Head: true, Crit: 2}}}
		combat := &Combat{cfg: Config{Arena: madeArena{made: made}}, vitals: map[uint32]*Vitals{}, history: map[uint32][]historyEntry{}}
		direct := &HitDef{Amount: 20, Reach: Reach{Enemies: true, Allies: true}}
		hits, _ := combat.pelletHits(shooterOf{team: 0}, direct, shotView{reach: 40, filter: guidname.FilterDefaultShot}, []Vec{{0, 0, 1}}, false)
		if met := len(hits) == 1 && hits[0].target.Entity == 9 && hits[0].damage == 20; met != c.hits {
			t.Errorf("%s made entity: met %v, want %v (hits %v)", c.name, met, c.hits, hits)
		}
		if c.hits && len(hits) == 1 && (len(hits[0].parts) != 1 || hits[0].parts[0] != (partDamage{guidname.HitPartHead, 20})) {
			t.Errorf("the hull hit should also name the part, got %v", hits[0].parts)
		}
	}
}

func BenchmarkHitscanPellets(b *testing.B) {
	made := Target{Entity: 9, Team: 1, Feet: Vec{0.1, 0, 5}, Pet: true,
		Volumes: VolumesOf(armedModel, CritTable{guidname.HitPartHead: 2})}
	c := &Combat{cfg: Config{Arena: madeArena{made: made}}, vitals: map[uint32]*Vitals{}, history: map[uint32][]historyEntry{9: {
		{tick: 100, feet: Vec{-0.1, 0, 5}, volumes: made.Volumes},
		{tick: 110, feet: made.Feet, volumes: made.Volumes},
	}}}
	shooter := shooterOf{team: 0}
	direct := &HitDef{Amount: 20, Reach: Reach{Enemies: true}}
	view := shotView{origin: Vec{0, 1.98, 0}, reach: 40, view: 105, filter: guidname.FilterDefaultShot}
	var rays [20]Vec
	for i := range rays {
		rays[i] = Aim(40*(i-10), 0)
	}
	for _, count := range []struct {
		name string
		n    int
	}{{"single", 1}, {"shotgun", 20}} {
		b.Run(count.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				c.pelletHits(shooter, direct, view, rays[:count.n], false)
			}
		})
	}
}

// Catches: a barrier broken by an earlier shot of the same tick that still stops the next one: its entity dies later in the tick, but its
// health is already gone.
func TestABrokenMadeEntityStopsNoFurtherShot(t *testing.T) {
	t.Parallel()
	for _, broken := range []bool{false, true} {
		made := Target{Entity: 9, Team: 1, Pet: true, Hull: func(_, _ Vec, _ float64) (float64, bool) { return 5, true }}
		vitals := NewVitals(9, 100, 0, 0)
		vitals.HasDied = broken
		c := &Combat{cfg: Config{Names: scripttest.Names(), Arena: madeArena{made: made}}, vitals: map[uint32]*Vitals{9: vitals}}
		if met := len(c.meetableMade(nil, shooterOf{team: 0}, nil, false, 0)) == 1; met == broken {
			t.Errorf("broken %v: a shot can meet it: %v", broken, met)
		}
	}
}
