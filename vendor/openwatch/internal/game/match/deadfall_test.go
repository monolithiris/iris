// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/world"
)

// Catches (F-2464, repro-sweep2 U-0031): a hero killed mid-jump whose body stayed where he died, so Mercy's resurrect icon hung
// in the air over the ragdoll on the floor. The client's mover steps a dead body as any other (stepDeadBody): the body falls on
// with its velocity at death and lands, its keys and view not read, and a resurrection brings it back where it landed.
func TestADeadHeroKilledMidJumpFallsToTheFloor(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", guidname.HeroTracer, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	s.drive(0.5, actor{a, steady(input{})}, actor{e, steady(input{})})
	floor := e.mover.Position
	if e.mover.Airborne() {
		t.Fatal("the victim does not stand on the floor")
	}
	jump := func(tick int) input {
		if tick == 0 {
			return input{buttons: btnJump}
		}
		return input{}
	}
	s.drive(0.2, actor{a, steady(input{})}, actor{e, jump})
	died := e.mover.Position
	if !e.mover.Airborne() || died[1] < floor[1]+0.3 {
		t.Fatalf("the jump did not lift the victim: y %.2f, floor %.2f", died[1], floor[1])
	}
	if !s.a.m.combat.Kill(e, a) {
		t.Fatal("the victim did not die")
	}
	// the dead player's client still sends keys and view: none moves the body
	s.drive(2, actor{a, steady(input{})}, actor{e, steady(input{forward: 127, side: 127, buttons: btnJump, yaw: 9000})})
	lay := e.mover.Position
	if !s.a.m.combat.IsDead(e) {
		t.Fatal("the victim came back")
	}
	if e.mover.Airborne() || math.Abs(lay[1]-floor[1]) > 0.05 {
		t.Fatalf("the dead body lies at y %.2f (airborne %v), want the floor %.2f; it died at %.2f", lay[1], e.mover.Airborne(), floor[1], died[1])
	}
	if d := math.Hypot(lay[0]-died[0], lay[2]-died[2]); d > 0.3 {
		t.Errorf("the dead body moved %.2f m across the floor: its keys moved it", d)
	}
	if record := s.a.m.movementOf(e.mover, e.ownBodyGUID(), true); math.Abs(record.Position[1]-floor[1]) > 0.05 || record.Flags&0x2000 == 0 {
		t.Errorf("the record other clients get: y %.2f flags %#x, want the floor %.2f and the dead bit", record.Position[1], record.Flags, floor[1])
	}
	if !s.a.m.reviveInPlace(e) {
		t.Fatal("the resurrection did not revive the body")
	}
	s.drive(0.2, actor{a, steady(input{})}, actor{e, steady(input{})})
	if back := e.mover.Position; math.Hypot(back[0]-lay[0], back[2]-lay[2]) > 0.05 || math.Abs(back[1]-lay[1]) > 0.05 {
		t.Errorf("revived at %.2f, want where the body lay %.2f", back, lay)
	}
}

// Catches (#438 review): a body killed in the air that then fell into a kill volume, unmarked because the kill volumes skip the
// dead, so Mercy's resurrect (none-of WorldKillKind) brought the player back inside it to die again (s75). The body that falls
// out of bounds after its death carries WorldKillKind as one the world killed.
func TestADeadBodyThatFallsIntoAKillVolumeCannotBeResurrected(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", guidname.HeroTracer, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	s.drive(0.5, actor{a, steady(input{})}, actor{e, steady(input{})})
	floor := e.mover.Position
	jump := func(tick int) input {
		if tick == 0 {
			return input{buttons: btnJump}
		}
		return input{}
	}
	s.drive(0.2, actor{a, steady(input{})}, actor{e, jump})
	if !s.a.m.combat.Kill(e, a) {
		t.Fatal("the victim did not die")
	}
	// the pit under the body, there only once it is dead
	s.a.m.volumes = append(s.a.m.volumes, mapobjs.Volume{Placeable: 1, Amount: 1000,
		Boxes: []mapobjs.Box{{Shape: graph.SphereShape, Centre: floor, Radius: 0.5}}})
	s.drive(2, actor{a, steady(input{})}, actor{e, steady(input{})})
	if !s.a.m.combat.IsDead(e) {
		t.Fatal("the victim came back")
	}
	if !e.worldKilledNow() || e.kindBits()&WorldKillKind == 0 {
		t.Fatalf("the dead body in the kill volume: world-killed %v, word %#x; want WorldKillKind %#x", e.worldKilledNow(), e.kindBits(), WorldKillKind)
	}
	if a.worldKilledNow() || s.a.m.combat.IsDead(a) {
		t.Fatal("the killer outside the volume was marked or killed")
	}
}

// Catches (#438 review): the dead step skipped seeCommand, so a dead body was stepped against the objects posed at the previous
// command's time (another player's view delay), and a body on a payload or a lift met them where they were not for its client.
func TestADeadBodyIsSteppedAtItsOwnCommandsTime(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", guidname.HeroTracer, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	s.drive(0.5, actor{a, steady(input{})}, actor{e, steady(input{})})
	if !s.a.m.combat.Kill(e, a) {
		t.Fatal("the victim did not die")
	}
	s.drive(0.2, actor{a, steady(input{delay: 5})}, actor{e, steady(input{delay: 5})})
	a.TakeCommands([]commands.Command{{Frame: a.lastCommand.Frame + 1, Extra: 5, Subframe: commands.NoSubframe}})
	frame := e.lastCommand.Frame + 1
	e.TakeCommands([]commands.Command{{Frame: frame, Extra: 77, Subframe: commands.NoSubframe}})
	if !s.a.m.combat.IsDead(e) {
		t.Fatal("the victim came back")
	}
	m := s.a.m
	if got, want := m.viewLag, 0.077+float64(m.tick-int(frame))*world.TickSeconds; math.Abs(got-want) > 1e-9 {
		t.Errorf("the dead body's step saw the objects %.4f s back, want its own command's %.4f s", got, want)
	}
}
