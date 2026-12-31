// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/driver"
)

// dupCopyOf has Echo duplicate a hero (dkNew's scene) and gives the scene and the copy she drives, frames caught up.
func dupCopyOf(t *testing.T, hero string) (*s73Scene, *drive) {
	t.Helper()
	x := dkNew(t, "Echo", hero)
	if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
		t.Fatal(err)
	}
	x.idle(0.2)
	yaw, pitch := dkAim(x)
	x.play(0.05, input{buttons: btnUltimate, yaw: yaw, pitch: pitch})
	x.play(1.6, input{yaw: yaw, pitch: pitch})
	x.idle(1.5)
	d := x.me.driven()
	if d == nil {
		t.Fatalf("Echo drives no copy of %s", hero)
	}
	x.scene.frames[x.me] = uint32(x.a.tick) // the idles left the frames behind the tick (dkRun)
	x.play(0.2, input{})
	return x, d
}

// Catches: Echo's copy of Sombra that throws Translocator but cannot translocate to it. The copy's 0x0C19 n8 begins the
// translocate only while STUConfigVarGetProjectileOwner(#5875 the beacon, 0) is GetOwner (the copy); the owner walked past the
// copy to Echo's parked body, so the second E did nothing (the copy stayed 12.3 m from the beacon).
func TestEchosCopyOfSombraTranslocatesToItsBeacon(t *testing.T) {
	t.Parallel()
	x, copyBody := dupCopyOf(t, "Sombra")
	yaw := 16384 // away from the foe
	x.play(0.05, input{buttons: btnAbility2, yaw: yaw})
	x.play(2, input{yaw: yaw})
	b := beaconOf(x.scene)
	if b == nil {
		t.Fatal("no beacon 2 s after the copy's throw")
	}
	landed := [3]float64{b.Position.X, b.Position.Y, b.Position.Z}
	from := copyBody.mover.Position
	x.play(0.05, input{buttons: btnAbility2, yaw: yaw})
	x.play(1, input{yaw: yaw})
	end := copyBody.mover.Position
	t.Logf("copy from %v beacon %v end %v", from, landed, end)
	if d := math.Hypot(end[0]-landed[0], end[2]-landed[2]); d > 1 {
		t.Errorf("the copy ends %.2f m from its beacon, want at it", d)
	}
}

// madeBy reports whether the made entity's chain of makers reaches the entity.
func madeBy(s *scene, e *entities.Entity, maker uint32) bool {
	for i := 0; e != nil && i < 64; i++ {
		if e.Maker == maker {
			return true
		}
		e = s.a.m.made.Get(e.Maker)
	}
	return false
}

// Catches: a duplicated ability that acts through an entity it made and later asks STUConfigVarGetProjectileOwner(entity, 0)
// == GetOwner (Translocator 0x0C19 n8, Orisa's Halt! 0x0CCB n63), answered with Echo's parked body instead of the copy whose
// graph made it. Census of the kits whose made entities the owner uses again: every entity the copy's shift and E make (and
// what those make) must name the copy as their owner, as a hero's own entities name the hero.
// Widowmaker is left out: her copy's shift and E made no entity in this scene.
func TestEchosCopyOwnsWhatItsAbilitiesMake(t *testing.T) {
	t.Parallel()
	for _, hero := range []string{"Sombra", "Symmetra", "Junkrat", "Mei", "Torbjörn", "Baptiste", "Orisa"} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			x, copyBody := dupCopyOf(t, hero)
			for _, b := range []int{btnShift, btnAbility2} {
				yaw, pitch := dkAim(x)
				x.play(0.05, input{buttons: b, yaw: yaw + 16384, pitch: pitch})
				x.play(1.2, input{yaw: yaw + 16384, pitch: pitch})
			}
			n := 0
			for _, e := range x.scene.madeAll() {
				if e.Body || e.Gone() || !madeBy(x.scene, e, copyBody.pet.ID) {
					continue
				}
				n++
				for mode := 0; mode <= 1; mode++ {
					if owner, ok := x.a.m.made.OwnerLink(e.ID, mode); !ok || owner != copyBody.pet.ID {
						t.Errorf("%s made %08X (definition %X) mode %d answers owner %08X, want the copy %08X (Echo %08X)",
							hero, e.ID, e.Definition, mode, owner, copyBody.pet.ID, x.me.body)
					}
				}
			}
			t.Logf("%s: %d made entities of the copy", hero, n)
			if n == 0 {
				t.Errorf("%s's copy made nothing on shift and E", hero)
			}
		})
	}
}

// Catches: a pet the copy made that outlives Duplicate's end, and so answers STUConfigVarGetProjectileOwner with the gone copy.
// Retail's Duplicate ends the control state (0x19EB n3) -> n157 wait -> n45 GetAllPets(#9737) -> n48 for each n47
// DestroyEntity: every pet of the player (#9737, n44's GetPrimaryPossessorEntity of Echo's body; Torbjörn's turret 0x28B7
// holds a STUPetComponent) goes. While the copy
// stands the turret names it as its owner; in the wait it answers the invalid id, as a gone owner does.
func TestEchosCopysTurretGoesWithTheCopy(t *testing.T) {
	t.Parallel()
	x, copyBody := dupCopyOf(t, "Torbjörn")
	yaw, pitch := dkAim(x)
	x.play(0.05, input{buttons: btnShift, yaw: yaw + 16384, pitch: pitch})
	x.play(1.5, input{yaw: yaw + 16384, pitch: pitch})
	var turret *entities.Entity
	for _, e := range x.scene.madeAll() {
		if e.Definition&0xFFFF == 0x28B7 && !e.Gone() && madeBy(x.scene, e, copyBody.pet.ID) {
			turret = e
		}
	}
	if turret == nil {
		t.Fatal("the copy's shift made no turret")
	}
	if owner, ok := x.a.m.made.OwnerLink(turret.ID, 0); !ok || owner != copyBody.pet.ID {
		t.Errorf("the turret answers owner %08X, want the copy %08X", owner, copyBody.pet.ID)
	}
	for i := 0; i < 400 && x.me.driven() != nil; i++ {
		x.idle(0.05)
	}
	if x.me.driven() != nil {
		t.Fatal("Duplicate did not end in 20 s")
	}
	ended := x.a.tick
	stands := func() bool { e := x.a.m.made.Get(turret.ID); return e != nil && !e.Gone() }
	for i := 0; i < 120 && stands(); i++ {
		x.idle(0.05)
	}
	if stands() {
		owner, ok := x.a.m.made.OwnerLink(turret.ID, 0)
		t.Fatalf("the copy's turret %08X still stands 6 s after Duplicate's end (owner %08X %v)", turret.ID, owner, ok)
	}
	t.Logf("the turret went %d ticks after Duplicate's end", x.a.tick-ended)
}

// Catches: a state of the copy's graph that reads what the copy made, kept from Echo's client. Junkrat's 096A n10 (state 5)
// is on while his Concussion Mine stands: #2281 && STUConfigVarGetEntityExists(mine) && STUConfigVarGetEntityCombinedHealth(mine) &&
// STUConfigVarGetProjectileOwner(mine, 0) == GetOwner. In the copy's graph GetOwner is the copy, and the client answers the mine's
// owner from its component 50 (+0x18, filled from the shot record's entity block, the copy's: projectiles.shooterOf), so the
// switch is a state her client holds (driver.BodyWorld.OwnerHolds: the owner walk ends at the copy) and goes to her view as on
// the server. Owned by Echo's parked body, the switch was off on the server and kept from her client.
func TestEchosCopyOfJunkratsMineSwitchStaysOnInHerView(t *testing.T) {
	t.Parallel()
	x, copyBody := dupCopyOf(t, "Junkrat")
	if copyBody.script == nil {
		t.Fatal("the copy runs no statescript")
	}
	yaw, pitch := dkAim(x)
	x.play(0.05, input{buttons: btnShift, yaw: yaw + 16384, pitch: pitch})
	on, sent, frames := 0, 0, 0
	for i := 0; i < 90; i++ {
		x.play(0.016, input{yaw: yaw + 16384, pitch: pitch})
		inst := -1
		for _, in := range copyBody.script.Comp.Instances() {
			if in.Graph.Index == 0x096A {
				inst = in.ID
				if st := in.State(5); st != nil && st.Active {
					on++
				}
			}
		}
		if inst < 0 {
			continue
		}
		frames++
		if info, ok := copyBody.script.Snapshot().States.Get(driver.StateKey{inst, 5}); ok && info.Active {
			sent++
		}
	}
	t.Logf("the copy's 096A n10 on in %d of %d frames on the server, in Echo's view %d", on, frames, sent)
	if on == 0 {
		t.Fatal("the copy's mine switch never came on on the server")
	}
	if sent != on {
		t.Errorf("the copy's mine switch is on in %d server frames but in Echo's view in %d", on, sent)
	}
}
