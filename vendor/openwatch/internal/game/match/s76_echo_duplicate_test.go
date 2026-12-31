// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

// s76 (community report from the public server: "Echo ultimate not working reliably"): Echo's Duplicate (0x19EB) on enemies of
// several kinds, every player's client view kept (s73's scene). The ultimate takes the enemy in the crosshair (n939, 40 m, 10
// degrees), spends her charge only then (n123 Power = 0 after n84 found a target; n889/n893 fail and keep it), makes the copy from
// the target's definition (n205, STUConfigVarGetEntityDefinition) and runs 0x1544 on it, hands her the controls; the copy fires and uses its own
// ultimate; 15 s later (n5 DurationMax, n547 chase) or when the copy dies (n1269: var 38 no longer valid) Echo is back in her own
// body with the health she left it with, on the server and in every client.

// s76New is s73's scene with the enemy a hero of the case 10 m straight ahead of Echo (in the 10-degree cone); with change
// the bench's deps after the scene's own (a test's log).
func s76New(t *testing.T, foe string, with ...func(d *Deps)) *s73Scene {
	t.Helper()
	sizes := [2]int{2, 1}
	s := &scene{t: t, a: newBenchWith(t, practice(sizes), func(d *Deps) {
		d.Bots = &bots.Table{}
		d.Collision = modelFloorLibrary(t, practice(sizes))
		for _, f := range with {
			f(d)
		}
	}), frames: map[*Player]uint32{}}
	who := []sceneHero{{"Alpha", heroNamed(t, "Echo"), 0}, {"Charlie", heroNamed(t, "Reinhardt"), 0}, {"Bravo", heroNamed(t, foe), 1}}
	x := &s73Scene{scene: s, lost: map[*Player]map[int]bool{}, acks: map[*Player]int{}, drops: map[*Player]int{}}
	for i, h := range who {
		p := s.a.join(uint64(i+1), h.name, h.team)
		s.order = append(s.order, p)
		x.lost[p] = map[int]bool{}
		x.views = append(x.views, x.s73View(t, p))
	}
	for _, p := range s.order {
		s.a.spawn(p)
	}
	for i, h := range who {
		s.a.pick(s.order[i], h.hero)
	}
	s.a.run(1)
	x.me, x.ally, x.foe = s.order[0], s.order[1], s.order[2]
	x.idle(1)
	s.placeFrom(x.me, x.me, [3]float64{0, 0, 30})
	s.placeFrom(x.ally, x.me, [3]float64{-4, 0, 0})
	s.placeFrom(x.foe, x.me, [3]float64{0, 0, 10})
	x.idle(0.5)
	return x
}

// s76Ult fills Echo's charge, hurts her by 60 and presses her ultimate at the enemy; it returns her charge before and her health.
func s76Ult(x *s73Scene) (charge, health float64) {
	if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
		x.t.Fatal(err)
	}
	x.a.m.combat.VitalsAt(x.me.body).Damage(60)
	x.idle(0.2)
	charge, health = ultCharge(x.me.bodyScript), x.a.m.combat.VitalsAt(x.me.body).Total()
	yaw, pitch := x.aim(x.foe)
	x.play(0.05, input{buttons: btnUltimate, yaw: yaw, pitch: pitch})
	x.play(1.6, input{yaw: yaw, pitch: pitch})
	return charge, health
}

// s76Copy checks that Echo drives a copy of the enemy, that every client has it created, and returns it.
func s76Copy(t *testing.T, x *s73Scene, what string) *drive {
	t.Helper()
	d := x.me.driven()
	if d == nil {
		t.Fatalf("%s: Echo drives no copy 1.6 s after her ultimate (her charge %.0f)", what, ultCharge(x.me.bodyScript))
	}
	if want := x.foe.ownBodyGUID(); d.definition != want && !s116MadeByCopyOf(x.a.m, d.pet, want) {
		t.Errorf("%s: the copy is %X, the enemy's body is %X", what, d.definition, want)
	}
	if d.script == nil {
		t.Fatalf("%s: the copy has no statescript", what)
	}
	if x.me.possessionSlots()[0] != d.pet.ID {
		t.Errorf("%s: Echo's component 44 controls %08X, not the copy %08X", what, x.me.possessionSlots()[0], d.pet.ID)
	}
	for vi, v := range x.views {
		if e := v.Entity(d.pet.ID); e == nil || !e.Created {
			t.Errorf("%s: client %d has no copy %08X", what, vi, d.pet.ID)
		}
	}
	return d
}

// s76Back checks that Echo is back in her own body, alive with health, the copy gone on the server and every client.
func s76Back(t *testing.T, x *s73Scene, copyID uint32, health float64, what string) {
	t.Helper()
	if x.me.driven() != nil {
		t.Fatalf("%s: Echo still drives the copy", what)
	}
	if x.a.m.combat.IsDead(x.me) {
		t.Errorf("%s: Echo is dead", what)
	}
	if v := x.a.m.combat.VitalsAt(x.me.body); v == nil || v.Total() != health {
		got := -1.0
		if v != nil {
			got = v.Total()
		}
		t.Errorf("%s: Echo has %.0f health, she left her body with %.0f", what, got, health)
	}
	if x.me.possessionSlots()[0] != x.me.body {
		t.Errorf("%s: Echo's component 44 still controls %08X", what, x.me.possessionSlots()[0])
	}
	if x.me.concealBits() != 0 {
		t.Errorf("%s: Echo's body still hidden (bits %#x)", what, x.me.concealBits())
	}
	for _, line := range x.clientExtra(map[uint32]bool{copyID: true, x.me.body: true, x.foe.body: true}) {
		t.Errorf("%s: %s", what, line)
	}
	for vi, v := range x.views {
		if e := v.Entity(x.me.body); e == nil || !e.Created {
			t.Errorf("%s: client %d has no body of Echo", what, vi)
		}
		if now, most, known := v.Health(x.me.body); known && now != health {
			t.Errorf("%s: client %d shows Echo's health %.0f/%.0f, want %.0f", what, vi, now, most, health)
		}
	}
}

func TestEchoDuplicateTellsTheClientWhoseReticleSettingsToUse(t *testing.T) {
	x := s76New(t, "Soldier: 76")
	box := x.a.boxes[x.me]
	check := func(body uint32, wantHero uint64) {
		t.Helper()
		slots := echoPossessionOnWire(t, box, x.me.entity)
		if slots != [3]uint64{uint64(body), uint64(body), uint64(body)} {
			t.Errorf("Echo's client received slots %08X, want %08X in each", slots, body)
		}
		// selects the reticle profile from the primary body's hero component.
		create := creates(t, box)[uint32(slots[2])].create
		if create == nil {
			t.Fatalf("no create for primary body %08X", slots[2])
		}
		if hero, _ := create.Components.Uint(123, 0); hero != wantHero {
			t.Errorf("reticle profile hero %016X, want %016X (body definition %X, hero component %v)", hero, wantHero, create.Definition, create.Components[123])
		}
	}
	check(x.me.body, x.me.hero.GUID)
	s76Ult(x)
	copy := s76Copy(t, x, "reticle profile")
	check(copy.pet.ID, x.foe.hero.GUID)
	x.idle(17)
	check(x.me.body, x.me.hero.GUID)
}

func echoPossessionOnWire(t *testing.T, box *testBox, controller uint32) [3]uint64 {
	t.Helper()
	var slots [3]uint64
	for _, u := range box.entities {
		raw := box.records[u]
		if u.Entity != controller || u.Op != world.OpUpdate || raw == nil {
			continue
		}
		components, err := servertest.ReadUpdate(raw)
		if err != nil {
			t.Fatal(err)
		}
		for i := range slots {
			if value, ok := components.Uint(44, i); ok {
				slots[i] = value
			}
		}
	}
	return slots
}

// Catches: a Duplicate that does not start on an enemy in the crosshair, copies the wrong body, leaves Echo's controls on her
// own body, a copy whose weapon or ultimate does nothing, or one that never ends at 15 s or leaves Echo hidden, dead, without her
// health or the copy on a client (s76, the public server's "Echo ultimate not working reliably").
func TestS76EchoDuplicate(t *testing.T) {
	t.Parallel()
	for _, foe := range []string{"Soldier: 76", "D.Va", "Torbjörn", "Genji", "Reinhardt"} {
		t.Run("Timer/"+foe, func(t *testing.T) {
			t.Parallel()
			x := s76New(t, foe)
			x.liveLoop() // the frame loop marks Echo's body seen on the other clients: only then does her health go to them (combat.has)
			charge, health := s76Ult(x)
			if ultCharge(x.me.bodyScript) >= charge {
				t.Errorf("Echo's charge %.0f -> %.0f: not spent", charge, ultCharge(x.me.bodyScript))
			}
			d := s76Copy(t, x, foe)
			copyID := d.pet.ID
			// the copy's weapon: two seconds of primary fire at the enemy
			foeBody := x.foe.body
			if fd := x.foe.driven(); fd != nil {
				foeBody = fd.pet.ID // D.Va in her mech
			}
			hp := x.a.m.combat.VitalsAt(foeBody).Total()
			yaw, pitch := x.aim(x.foe)
			x.play(2, input{buttons: btnPrimary, held: true, yaw: yaw, pitch: pitch})
			if after := x.a.m.combat.VitalsAt(foeBody).Total(); after >= hp && foe != "Reinhardt" {
				t.Errorf("%s: the copy's primary fire did no damage to the enemy (%.0f -> %.0f)", foe, hp, after)
			}
			x.play(0.3, input{yaw: yaw, pitch: pitch})
			// the copy's own ultimate, filled
			if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
				t.Errorf("filling the copy's charge: %v", err)
			} else {
				before := ultCharge(d.script)
				x.play(0.05, input{buttons: btnUltimate, yaw: yaw, pitch: pitch})
				x.play(0.5, input{yaw: yaw, pitch: pitch})
				if x.me.driven() != nil && ultCharge(d.script) >= before {
					t.Errorf("the copy's ultimate spent nothing (%.0f -> %.0f)", before, ultCharge(d.script))
				}
			}
			x.idle(17)
			s76Back(t, x, copyID, health, foe+" after 15 s")
		})
	}
	t.Run("CopyDies", func(t *testing.T) {
		t.Parallel()
		x := s76New(t, "Soldier: 76")
		x.liveLoop() // the frame loop marks Echo's body seen on the other clients: only then does her health go to them (combat.has)
		_, health := s76Ult(x)
		d := s76Copy(t, x, "copy dies")
		copyID := d.pet.ID
		// the enemy Soldier fires at the copy's middle until it falls (at most 4 s)
		at := d.mover.Position
		at[1] += 1
		fy, fp := aimFromEye(x.foe, at)
		for i := 0; i < 250 && x.me.driven() != nil; i++ {
			x.drive(0.016, actor{x.me, steady(input{})}, actor{x.ally, steady(input{})}, actor{x.foe, steady(input{buttons: btnPrimary, yaw: fy, pitch: fp})})
			x.s73Ack()
		}
		if v := x.a.m.combat.VitalsAt(copyID); v != nil {
			t.Logf("the copy has %.0f/%.0f", v.Total(), v.MostTotal())
		}
		x.idle(3)
		s76Back(t, x, copyID, health, "after the copy died")
	})
	t.Run("NoTargetKeepsTheCharge", func(t *testing.T) {
		t.Parallel()
		x := s76New(t, "Soldier: 76")
		x.placeFrom(x.foe, x.me, [3]float64{0, 0, 45}) // beyond n939's 40 m; 2 s for the search's facts to take the jump (0.5 s still had it at 10 m)
		x.idle(2)
		charge, _ := s76Ult(x)
		if d := x.me.driven(); d != nil {
			t.Errorf("Echo drives a copy (%X; enemy %X, ally %X) of an enemy %.1f m away (echo %v foe %v)", d.definition, x.foe.ownBodyGUID(), x.ally.ownBodyGUID(), standsAt(x.me, x.foe.mover.Position), x.me.mover.Position, x.foe.mover.Position)
			return
		}
		if now := ultCharge(x.me.bodyScript); now != charge {
			t.Errorf("the failed Duplicate changed her charge %.0f -> %.0f", charge, now)
		}
		// the aim off the enemy (40 degrees aside, beyond the 10-degree cone)
		x.placeFrom(x.foe, x.me, [3]float64{8, 0, 10})
		x.idle(0.3)
		x.play(0.05, input{buttons: btnUltimate})
		x.play(1.6, input{})
		if x.me.driven() != nil {
			t.Error("Echo drives a copy of an enemy outside the cone")
		}
		if now := ultCharge(x.me.bodyScript); now != charge {
			t.Errorf("the Duplicate with no enemy in the cone changed her charge %.0f -> %.0f", charge, now)
		}
	})
	t.Run("TargetDiesDuringTheCast", func(t *testing.T) {
		t.Parallel()
		x := s76New(t, "Soldier: 76")
		if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
			t.Fatal(err)
		}
		x.idle(0.2)
		health := x.a.m.combat.VitalsAt(x.me.body).Total()
		yaw, pitch := x.aim(x.foe)
		x.play(0.05, input{buttons: btnUltimate, yaw: yaw, pitch: pitch})
		x.play(0.1, input{yaw: yaw, pitch: pitch})
		if !x.a.m.combat.Kill(x.foe, x.me) {
			t.Fatal("the enemy refused the kill")
		}
		x.play(1.6, input{yaw: yaw, pitch: pitch})
		var copyID uint32
		if d := x.me.driven(); d != nil {
			copyID = d.pet.ID
			t.Logf("the copy of the dead enemy was made (%X)", d.definition)
		}
		x.idle(17)
		s76Back(t, x, copyID, health, "target died during the cast")
	})
}
