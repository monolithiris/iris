// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/script/scripttest"
)

// madeSplashArena gives the blast's filter (BlastFilter 1) the barrier alone and the projectile's own filter the barrier and the
// turret behind it; only the barrier is a made barrier.
type madeSplashArena struct {
	standingArena
	barrier, turret Target
	open            bool // no barrier stands
}

func (a madeSplashArena) Collision() Collision { return nil }
func (a madeSplashArena) MadeTargets(filter uint64, _ uint32) []Target {
	switch {
	case a.open && filter == 1:
		return nil
	case a.open:
		return []Target{a.turret}
	case filter == 1:
		return []Target{a.barrier}
	}
	return []Target{a.barrier, a.turret}
}
func (a madeSplashArena) IsMadeBarrier(entity uint32) bool { return entity == a.barrier.Entity }

// An enemy turret within a rocket's blast takes its splash in the open, and not through an enemy barrier between it and the blast
// point, where the barrier takes it as it does for a body behind it; the barrier is where the shooter's client saw it (rocketSight):
// one that stood beyond the turret in that view, and stepped in front of it since, does not keep the splash from it. Catches:
// madeSplash testing only the map between the blast and a made entity, so a turret behind a Reinhardt barrier took the full splash
// (review of #423), and testing it with the barrier where it stands now while bodies use the shooter's view.
func TestARocketsBlastReachesAMadeEntityOnlyPastNoBarrier(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	movers := mover.NewMovers(store, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	plane := func(at float64) func(Vec, Vec, float64) (float64, bool) {
		return func(from, direction Vec, reach float64) (float64, bool) {
			d, _, hit := wallAt(at).RayHit(from, direction, reach, 0, nil)
			return d, hit
		}
	}
	for _, row := range []struct {
		name                string
		open                bool
		now, seen           float64 // the barrier's z now and in the shooter's view (0: no view delay)
		wantTurret, wantBar float64
	}{
		{name: "in the open", open: true, wantTurret: 160, wantBar: 200},
		{name: "behind a barrier", now: 3, wantTurret: 200, wantBar: 160},
		{name: "barrier beyond it in the shooter's view", now: 3, seen: 10, wantTurret: 160, wantBar: 200},
		{name: "barrier in front of it in the shooter's view", now: 10, seen: 3, wantTurret: 200, wantBar: 160},
	} {
		t.Run(row.name, func(t *testing.T) {
			shooter := standingPlayer{teamed: newTeamed(0, 0x101, 0)}
			shooter.script = nil
			barrier := Target{Entity: 0x301, Pet: true, Team: 1, PetScript: madePet{0x301}.Script, Feet: Vec{0, 0, row.now},
				Hull: plane(row.now)}
			turret := Target{Entity: 0x302, Pet: true, Team: 1, PetScript: madePet{0x302}.Script, Feet: Vec{0, 1, 5}, Hull: plane(5)}
			arena := madeSplashArena{standingArena: standingArena{players: []Combatant{shooter}}, barrier: barrier, turret: turret,
				open: row.open}
			c := &Combat{cfg: Config{Arena: arena, Movers: movers, BlastFilter: 1, NoMods: true}, vitals: map[uint32]*Vitals{},
				history: map[uint32][]historyEntry{}}
			for _, id := range []uint32{shooter.Body(), barrier.Entity, turret.Entity} {
				c.vitals[id] = NewVitals(id, 200, 0, 0)
			}
			r := &Rocket{Shooter: shooter, Filter: 2,
				Blast: &HitDef{Amount: 40, Reach: Reach{Enemies: true}, Rings: []Ring{{Radius: 8, Scalar: 1}}}}
			if row.seen != 0 {
				// the shooter's client cast at frame 95, when the barrier stood at z seen; it stands at z now since frame 100
				r.frame, r.viewBack = 101, 5
				c.history[barrier.Entity] = []historyEntry{{tick: 90, feet: Vec{0, 0, row.seen}}, {tick: 95, feet: Vec{0, 0, row.seen}},
					{tick: 100, feet: barrier.Feet}}
			}
			c.blast(r, Vec{0, 1, 0}, Target{})
			if got := c.vitals[turret.Entity].Total(); got != row.wantTurret {
				t.Errorf("turret health = %v, want %v", got, row.wantTurret)
			}
			if got := c.vitals[barrier.Entity].Total(); got != row.wantBar {
				t.Errorf("barrier health = %v, want %v", got, row.wantBar)
			}
		})
	}
}
