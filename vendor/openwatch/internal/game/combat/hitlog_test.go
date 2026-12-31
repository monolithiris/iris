// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"strings"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/world"
)

// clientStanding is a standing shooter with a client.
type clientStanding struct{ standing }

func (clientStanding) HasClient() bool { return true }

// Catches: a player's hit on an invincible body refused with no line of why, one line for every tick of a beam, and lines for a bot's hits.
func TestAPlayersRefusedHitIsLoggedWithItsReason(t *testing.T) {
	t.Parallel()
	const target, foe = 0x202, 0x203
	log := &lineLog{}
	c := &Combat{cfg: Config{Names: scripttest.Names(), NoMods: true, Log: log, Arena: labelArena{}}, vitals: map[uint32]*Vitals{target: NewVitals(target, 200, 0, 0)}, tick: 1000}
	shooter, hurt := newTold(2, foe), newTold(1, target)
	shooter.script.World, hurt.script.World = driver.NewBodyWorld(2, 0, foe, nil), driver.NewBodyWorld(1, 0, target, nil)
	hold := &runtime.State{}
	c.SetInvincible(target, hold, true)
	hit := func(by Combatant) int {
		c.damage(by, Target{Entity: target, Player: hurt}, 20, false, Package{}, 0, false)
		n := 0
		for _, l := range log.lines {
			if strings.Contains(l, "took no health: it is invincible") {
				n++
			}
		}
		return n
	}
	if n := hit(standing{shooter}); n != 0 {
		t.Errorf("a bot's refused hit logged %d lines", n)
	}
	player := clientStanding{standing{shooter}}
	if n := hit(player); n != 1 {
		t.Errorf("a player's refused hit logged %d lines, want 1: %q", n, log.lines)
	}
	c.tick++
	if n := hit(player); n != 1 {
		t.Errorf("the next tick's refused hit made it %d lines, want 1", n)
	}
	c.SetInvincible(target, hold, false)
	c.tick += refusedEvery
	if n := hit(player); n != 1 || c.vitals[target].Total() != 180 {
		t.Errorf("a hit that lands: %d lines of refused hits, health %v, want 1 and 180", n, c.vitals[target].Total())
	}
	for _, health := range []float64{200, 0} { // a hit its pools take none of, and the shot's next pellet on the body the last one killed
		log.lines, c.refusedAt = nil, nil
		c.vitals[target] = NewVitals(target, 200, 0, 0)
		if health == 0 {
			c.vitals[target].ZeroAll()
		}
		c.damage(player, Target{Entity: target, Player: hurt}, 20, false, Package{Pools: &[3]bool{world.ShieldsPool: true}}, 0, false)
		if n := strings.Count(strings.Join(log.lines, "\n"), "its health pools took none of it"); n != min(int(health), 1) {
			t.Errorf("a hit on the shields alone of a body with %v health: %d lines: %q", health, n, log.lines)
		}
	}
}

// clientShooter is a shooterOf with a client.
type clientShooter struct{ shooterOf }

func (clientShooter) HasClient() bool      { return true }
func (clientShooter) PlayerEntity() uint32 { return 5 }
func (clientShooter) Name() string         { return "player" }

// labelMadeArena is a madeArena with a label and a wall across z there (0: none).
type labelMadeArena struct {
	madeArena
	wall float64
}

func (labelMadeArena) Label() string { return "test" }
func (a labelMadeArena) Collision() Collision {
	if a.wall == 0 {
		return nil
	}
	return wallAt(a.wall)
}

// Catches: a projectile that passes a hand's breadth from an enemy and ends in a wall with no line, one far from them with a line, and one
// that ends in a wall before the enemy with a line.
func TestAProjectileThatBrushesAnEnemyIsLoggedWhenItEnds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		aside, wall float64
		want        int
	}{{0.1, 0, 1}, {0.4, 0, 0}, {-0.1, 0, 0}, {0.1, 8, 1}, {0.1, 3, 0}} {
		// a body whose side is aside metres from the projectile's line
		grown := func(origin, direction Vec, reach, grow float64) (float64, bool) {
			return 5, reach >= 5 && grow >= tc.aside
		}
		hull := func(origin, direction Vec, reach float64) (float64, bool) { return 5, reach >= 5 && tc.aside <= 0 }
		enemy := Target{Entity: 9, Team: 1, Feet: Vec{0, 0, 5}, Pet: true, Hull: hull, HullGrown: grown}
		log := &lineLog{}
		c := &Combat{cfg: Config{Log: log, Arena: labelMadeArena{madeArena{made: enemy}, tc.wall}}, vitals: map[uint32]*Vitals{}, history: map[uint32][]historyEntry{}}
		r := &Rocket{Shooter: clientShooter{shooterOf{team: 0}}, Direct: &HitDef{Reach: Reach{Enemies: true}, Radius: 0.02, ImpactRadius: 0.05}}
		c.firstHit(r, move{from: Vec{0, 1, 0}, to: Vec{0, 1, 10}, direction: Vec{0, 0, 1}, length: 10}, c.targets())
		c.logBrush(r, "wall")
		c.logBrush(r, "wall")
		if tc.want > 0 && len(log.lines) > 0 && !strings.Contains(log.lines[0], "(radius 0.05 m)") {
			t.Errorf("the line names another radius than the one that met nobody: %q", log.lines[0])
		}
		if len(log.lines) != tc.want {
			t.Errorf("%.1f m aside, a wall at %.0f m: %d lines, want %d: %q", tc.aside, tc.wall, len(log.lines), tc.want, log.lines)
		}
		// one that flies on through the body it brushed a step before met it
		c.firstHit(r, move{from: Vec{0, 1, 0}, to: Vec{0, 1, 10}, direction: Vec{0, 0, 1}, length: 10}, c.targets())
		c.passThrough(r, rocketHit{enemy: enemy, t: 5}, move{direction: Vec{0, 0, 1}, length: 10})
		if r.brushed != nil {
			t.Errorf("%.1f m aside: a body the projectile went through is logged as brushed: %q", tc.aside, log.lines)
		}
	}
}

// Catches: a projectile that brushed an enemy and then stuck to a body logged as a near miss when it ended there.
func TestAProjectileStuckToABodyIsNoNearMiss(t *testing.T) {
	t.Parallel()
	shooter := standingPlayer{teamed: newTeamed(0, 200, 0), feet: Vec{0, 0, -1}}
	target := standingPlayer{teamed: newTeamed(1, 202, 1), feet: Vec{0, 0, 0.4}}
	shooter.script, target.script = nil, nil
	arena := rocketDeflectArena{}
	arena.players = []Combatant{shooter, target}
	store, err := graph.Parse([]byte(`{"bodies":{"0x04000000000003CF":{"mover":{"m_standingTotalHeight":2,"m_standingCapsuleRadius":0.125}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	movers := mover.NewMovers(store, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	c := &Combat{cfg: Config{Arena: arena, Movers: movers}, vitals: map[uint32]*Vitals{}}
	for _, p := range arena.players {
		c.vitals[p.Body()] = NewVitals(p.Body(), 200, 0, 0)
	}
	r := &Rocket{Shooter: shooter, Body: shooter.Body(), Position: Vec{0, 1, 0}, Direction: Vec{0, 0, 1}, Velocity: Vec{0, 0, 31.25}, Left: 1,
		Direct: &HitDef{Amount: 40, Reach: Reach{Enemies: true}}, Flight: Flight{Stick: &Stick{Max: 1, Entity: true, Fuse: 1, Hold: 1}},
		brushed: &brush{}}
	c.rockets = []*Rocket{r}
	c.fly(r)
	if !r.Stuck {
		t.Fatal("the projectile did not stick to the body")
	}
	if r.brushed != nil {
		t.Error("it still holds the enemy it brushed")
	}
}

// phasedPet is a made entity's script whose IsPhased says whether a Phase Out holds it (nodes.PhasedOut).
func phasedPet(phased bool) func() *driver.BodyScript {
	comp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 9, World: &runtime.BaseWorld{}, Registry: nodes.New()})
	comp.Set(scripttest.Names().PhasedVar(), phased)
	return func() *driver.BodyScript { return &driver.BodyScript{Comp: comp} }
}

// Catches: a player's projectile through an enemy that is phased out (Reaper in Wraith Form) with no line of why it met nobody, and one
// far from them with a line.
func TestAProjectileThroughAPhasedEnemyIsLoggedWithTheReason(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		phased bool
		aside  float64
		want   int
	}{{true, 0, 1}, {true, 0.4, 0}, {false, 0, 0}} {
		hull := func(origin, direction Vec, reach float64) (float64, bool) { return 5, reach >= 5 && tc.aside <= 0 }
		grown := func(origin, direction Vec, reach, grow float64) (float64, bool) {
			return 5, reach >= 5 && grow >= tc.aside
		}
		enemy := Target{Entity: 9, Team: 1, Feet: Vec{0, 0, 5}, Hull: hull, HullGrown: grown, Pet: true, PetScript: phasedPet(tc.phased)}
		log := &lineLog{}
		c := &Combat{cfg: Config{Names: scripttest.Names(), Log: log, Arena: labelMadeArena{madeArena{made: Target{Entity: 1}}, 0}}, vitals: map[uint32]*Vitals{9: NewVitals(9, 200, 0, 0)}, history: map[uint32][]historyEntry{}}
		r := &Rocket{Shooter: clientShooter{shooterOf{team: 0}}, Direct: &HitDef{Reach: Reach{Enemies: true}}}
		hit := c.firstHit(r, move{from: Vec{0, 1, 0}, to: Vec{0, 1, 10}, direction: Vec{0, 0, 1}, length: 10}, []Target{enemy})
		if hit.body == tc.phased {
			t.Fatalf("%+v: it met a body %v", tc, hit.body)
		}
		c.logBrush(r, "wall")
		if len(log.lines) != tc.want || tc.want > 0 && !strings.Contains(log.lines[0], refusedPhased) {
			t.Errorf("%+v: the lines %q, want %d", tc, log.lines, tc.want)
		}
	}
}

// clientBlaster is a standing player with a client.
type clientBlaster struct{ phasePackagePlayer }

func (clientBlaster) HasClient() bool { return true }
func (clientBlaster) Name() string    { return "player" }

type labelPhaseArena struct{ phasePackageArena }

func (labelPhaseArena) Label() string { return "test" }

// Catches: a player's blast on an enemy that is phased out with no line of why it took no health, and a line for one out of its range.
func TestABlastOnAPhasedEnemyIsLoggedWithTheReason(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	movers := mover.NewMovers(store, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	const targetID, shooterID = 0x101, 0x201
	for _, tc := range []struct {
		phased bool
		away   float64
		want   int
		health float64
	}{{true, 3, 1, 200}, {true, 20, 0, 200}, {false, 3, 0, 160}} {
		enemy := phasePackagePlayer{newTold(0, targetID), 0}
		enemy.Script().Comp = runtime.NewComponent(runtime.Config{Entity: targetID, Registry: nodes.New(), Names: scripttest.Names(), Graphs: store})
		enemy.Script().World = &driver.BodyWorld{}
		if tc.phased {
			strike, err := enemy.Script().Comp.Create(store.Graph(0xC51), runtime.NoID, nil, -1, nil, false) // Meteor Strike, whose n161 is a PhaseOut
			if err != nil {
				t.Fatal(err)
			}
			strike.NodeState(strike.Graph.Node(161)).Begin(0)
		}
		shooter := clientBlaster{phasePackagePlayer{newTold(1, shooterID), 1}}
		log := &lineLog{}
		c := &Combat{cfg: Config{Log: log, Arena: labelPhaseArena{phasePackageArena{players: []Combatant{enemy, shooter}}}, Movers: movers, NoMods: true},
			vitals:  map[uint32]*Vitals{targetID: NewVitals(targetID, 200, 0, 0), shooterID: NewVitals(shooterID, 200, 0, 0)},
			history: map[uint32][]historyEntry{}}
		r := &Rocket{Shooter: shooter, Blast: &HitDef{Amount: 40, Reach: Reach{Enemies: true}, Rings: []Ring{{Radius: 8, Scalar: 1}}}}
		c.blast(r, Vec{0, 1, tc.away}, Target{})
		if len(log.lines) != tc.want || tc.want > 0 && !strings.Contains(log.lines[0], refusedPhased) {
			t.Errorf("%+v: the lines %q, want %d", tc, log.lines, tc.want)
		}
		if got := c.vitals[targetID].Total(); got != tc.health {
			t.Errorf("%+v: the enemy has %v health, want %v", tc, got, tc.health)
		}
	}
}

// Catches: a hitscan shot whose ray meets an enemy that is phased out logged with a guess of what stopped it.
func TestAHitscanMissOnAPhasedEnemyNamesThePhase(t *testing.T) {
	t.Parallel()
	hull := func(origin, direction Vec, reach float64) (float64, bool) { return 5, reach >= 5 }
	c := &Combat{cfg: Config{Names: scripttest.Names(), Arena: labelMadeArena{}}, history: map[uint32][]historyEntry{}}
	v := shotView{origin: Vec{0, 1, 0}, reach: 50}
	ray := Vec{0, 0, 1}
	for _, phased := range []bool{true, false} {
		enemy := Target{Entity: 9, Team: 1, Feet: Vec{0, 0, 5}, Hull: hull, Pet: true, PetScript: phasedPet(phased)}
		c.rayStops = []rayStop{{}}
		got := c.missReason(clientShooter{shooterOf{team: 0}}, enemy, v, []Vec{ray}, ray)
		if !strings.HasPrefix(got, metAsRewound) || strings.Contains(got, refusedPhased) != phased {
			t.Errorf("phased %v: %q, want the phase named only when it is", phased, got)
		}
	}
}
