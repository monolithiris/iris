// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/roles"
)

func switchMovers(t *testing.T) *mover.Movers {
	t.Helper()
	store, err := graph.Parse([]byte(`{"bodies":{"0x04000000000003CF":{"mover":{"m_standingTotalHeight":2,"m_standingCapsuleRadius":0.125}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	return mover.NewMovers(store, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
}

func switchPlayer(id, team int, feet Vec) standingPlayer {
	p := newTeamed(id, uint32(200+id*2), team)
	p.script = nil
	return standingPlayer{teamed: p, feet: feet}
}

// drivingDeflector is a placedDeflector whose controls drive a pet (D.Va's mech): its box stands on the pet.
type drivingDeflector struct {
	placedDeflector
	pet  uint32
	feet Vec
}

func (d *drivingDeflector) Driving() (Drive, bool) {
	return Drive{Entity: d.pet, Feet: d.feet, Body: guidname.EntitySoldier76}, true
}

// Catches: the deflector of a driven pet (D.Va's matrix on her mech) rewound by the parked pilot's kept places: the pilot
// stood still while the mech walked onto the ray in the view delay, so the box took a ray its shooter saw pass the mech. Its box
// stands on the mech (Player.Deflects drives the steered body), so the mech's move is taken off the ray (deflectorsOf).
func TestADrivenDeflectorIsRewoundWithTheBodyItDrives(t *testing.T) {
	t.Parallel()
	movers := switchMovers(t)
	shooter := switchPlayer(0, 0, Vec{0, 0, -1})
	target := switchPlayer(1, 1, Vec{0, 0, 5})
	const mech = 900
	d := &drivingDeflector{placedDeflector: placedDeflector{standingPlayer: switchPlayer(3, 1, Vec{0, -3, 3})}, pet: mech, feet: Vec{0, -3, 3}}
	c := &Combat{
		cfg:    Config{Arena: rocketDeflectArena{standingArena: standingArena{players: []Combatant{shooter, d, target}}}, Movers: movers},
		vitals: map[uint32]*Vitals{},
		history: map[uint32][]historyEntry{
			mech:     {{tick: 100, feet: Vec{2, -3, 3}}, {tick: 110, feet: Vec{0, -3, 3}}}, // walked onto the ray since the view
			d.Body(): {{tick: 100, feet: Vec{0, -3, 3}}, {tick: 110, feet: Vec{0, -3, 3}}}, // the parked pilot, where the mech is now
		},
		tick: 110,
	}
	for _, e := range []uint32{shooter.Body(), d.Body(), mech, target.Body()} {
		c.vitals[e] = NewVitals(e, 200, 0, 0)
	}
	if got := c.deflectorsOf(shooter); len(got) != 1 || got[0].Entity != mech {
		t.Fatalf("deflectors %v, want the mech %d alone", got, mech)
	}
	direct := &HitDef{Amount: 40, Reach: Reach{Enemies: true}}
	hits, _ := c.pelletHits(shooter, direct, shotView{origin: Vec{0, 1, 0}, reach: 40, view: 100}, []Vec{{0, 0, 1}}, false)
	if len(hits) != 1 || hits[0].target.Entity != target.Body() || d.takes != 0 {
		t.Errorf("the mech's box, off the ray at the view tick, took it (%d hits, %d notices)", len(hits), d.takes)
	}
}
