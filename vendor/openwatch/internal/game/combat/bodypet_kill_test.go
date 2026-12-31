// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"fmt"
	"io"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/logx"
)

const petKillBody = 0x0400000000000001

// petKillPlayer is a standing player with the body definition petKillBody.
type petKillPlayer struct{ standingPlayer }

func (p petKillPlayer) BodyGUID() uint64      { return petKillBody }
func (p petKillPlayer) Fire() *onfire.Tracker { return nil }

// drivingPlayer drives the pet drive (D.Va in her mech).
type drivingPlayer struct {
	petKillPlayer
	drive Drive
}

func (p drivingPlayer) Driving() (Drive, bool) { return p.drive, true }

// standingPet is a body pet that stands and that nobody drives (B.O.B.).
type standingPet struct {
	entity, master uint32
	feet           Vec
}

func (p standingPet) Entity() uint32               { return p.entity }
func (p standingPet) Name() string                 { return "pet" }
func (p standingPet) PlayerSlot() int              { return -1 }
func (p standingPet) Script() *driver.BodyScript   { return nil }
func (p standingPet) PetPools() ([3]float64, bool) { return [3]float64{1200, 0, 0}, true }
func (p standingPet) MasterEntity() uint32         { return p.master }
func (p standingPet) PetDriven() bool              { return false }
func (p standingPet) PetBody() (Vec, uint64, bool, bool) {
	return p.feet, petKillBody, false, true
}

type petKillArena struct {
	Arena
	players []Combatant
	pets    []Pet
}

func (a petKillArena) Combatants() []Combatant  { return a.players }
func (a petKillArena) Bots() []*bots.Bot        { return nil }
func (a petKillArena) Ghosts() []observers.Body { return nil }
func (a petKillArena) PetBodies() []Pet         { return a.pets }
func (a petKillArena) FreeForAll() bool         { return false }
func (a petKillArena) Collision() Collision     { return nil }
func (a petKillArena) Label() string            { return "pet kill" }
func (a petKillArena) Tick() int                { return 0 }
func (a petKillArena) RespawnSeconds() float64  { return 10 }

func petKillMovers(t *testing.T) *mover.Movers {
	t.Helper()
	cfg := mover.Config{Constants: clientconst.Default(), Roles: roles.Default()}
	height := cfg.Roles.Field("mover_component", "stand_height")
	store, err := graph.Parse([]byte(fmt.Sprintf(`{"graphs": [], "bodies": {"0x%016X": {"graphs": [], "mover": {%q: 2}}}}`, uint64(petKillBody), height)))
	if err != nil {
		t.Fatal(err)
	}
	return mover.NewMovers(store, cfg)
}

// Catches: the world's kill of a master (Ashe in a kill volume) also killed her B.O.B. 50 m away, and credited a pusher with
// him. Only the body the player drives and the parked body die.
func TestAWorldKillOfTheMasterLeavesHerBodyPetStanding(t *testing.T) {
	t.Parallel()
	const ashe, bob = 0x201, 0x300
	p := petKillPlayer{standingPlayer{teamed: newTeamed(0, ashe, 0)}}
	p.script.World = driver.NewBodyWorld(0, 0, ashe, nil)
	pet := standingPet{entity: bob, master: ashe, feet: Vec{50, 0, 0}}
	c := &Combat{cfg: Config{Log: logx.New(io.Discard), Movers: petKillMovers(t),
		Arena: petKillArena{players: []Combatant{p}, pets: []Pet{pet}}},
		vitals: map[uint32]*Vitals{ashe: NewVitals(ashe, 200, 0, 0), bob: NewVitals(bob, 1200, 0, 0)}}
	if got := len(c.targets()); got != 2 {
		t.Fatalf("%d targets, want Ashe and B.O.B.", got)
	}
	if !c.KillByWorld(p) {
		t.Fatal("Ashe did not die in the kill volume")
	}
	if v := c.vitals[bob]; v.Total() != 1200 {
		t.Fatalf("B.O.B. has %v of 1200 after Ashe's fall, want all of it", v.Total())
	}
}

// Catches: a kill that leaves the pet the player drives, or the body she parked, alive (c573577cb).
func TestAKillOfADriverTakesTheDrivenPetAndTheParkedBody(t *testing.T) {
	t.Parallel()
	const dva, mech = 0x201, 0x300
	p := drivingPlayer{petKillPlayer: petKillPlayer{standingPlayer{teamed: newTeamed(0, dva, 0)}},
		drive: Drive{Entity: mech, Feet: Vec{5, 0, 0}, Body: petKillBody}}
	p.script.World = driver.NewBodyWorld(0, 0, dva, nil)
	c := &Combat{cfg: Config{Log: logx.New(io.Discard), Movers: petKillMovers(t),
		Arena: petKillArena{players: []Combatant{p}}},
		vitals: map[uint32]*Vitals{dva: NewVitals(dva, 150, 0, 0), mech: NewVitals(mech, 400, 0, 0)}}
	if got := len(c.targets()); got != 2 {
		t.Fatalf("%d targets, want the mech and D.Va", got)
	}
	if !c.KillByWorld(p) {
		t.Fatal("the world's kill took nothing")
	}
	if c.vitals[mech].Total() != 0 || c.vitals[dva].Total() != 0 {
		t.Fatalf("mech %v, D.Va %v after the world's kill, want both 0", c.vitals[mech].Total(), c.vitals[dva].Total())
	}
}
