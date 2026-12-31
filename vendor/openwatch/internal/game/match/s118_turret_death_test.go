// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// s118Scene: Symmetra's Sentry Turret deployed with a Soldier: 76 5 m ahead; kill destroys it, then the foe stands in its old
// range for 3 s. Answers the turret, the foe's health lost after the kill and whether the foe's client was queued its destroy.
func s118Scene(t *testing.T, kill func(s *scene, a, foe *Player, turret *entities.Entity)) (turret *entities.Entity, lost float64, destroyed bool) {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", heroNamed(t, "Symmetra"), 0}, sceneHero{"Bravo", heroNamed(t, "Soldier: 76"), 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 5})
	look := input{pitch: 4000, held: true}
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	press := look
	press.buttons = btnShift
	s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
	s.drive(2.5, actor{a, steady(look)}, actor{foe, steady(input{})})
	turret = turretOf(s)
	if turret == nil {
		t.Fatalf("no turret 2.5 s after Symmetra's shift")
	}
	box := foe.out.(*reelTap).out.(*testBox)
	queued := len(box.entities)
	t.Logf("foe lost %.1f before the kill", 200-healthOf(s, foe))
	if sc := s.a.m.scriptOf(foe.Body()); sc != nil {
		for _, au := range sc.Comp.Auras() {
			t.Logf("before the kill: foe aura %x owner %08X", au.Aura, au.Owner)
		}
	}
	kill(s, a, foe, turret)
	if !turret.Died() && !turret.Gone() {
		t.Fatalf("the turret %08X outlived the kill", turret.ID)
	}
	dying := 0.0
	for ; !turret.Gone() && dying < 3; dying += 0.05 {
		s.drive(0.05, actor{a, steady(look)}, actor{foe, steady(input{})})
	}
	t.Logf("turret died %v, gone %.2f s after the kill loop", turret.Died(), dying)
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	before := healthOf(s, foe)
	s.drive(3, actor{a, steady(look)}, actor{foe, steady(input{})})
	for _, u := range box.entities {
		if u.Op == world.OpCreate || u.Op == world.OpDestroy {
			t.Logf("foe client: op %d entity %08X", u.Op, u.Entity)
		}
	}
	for _, u := range box.entities[queued:] {
		destroyed = destroyed || (u.Entity == turret.ID && u.Op == world.OpDestroy)
	}
	if sc := s.a.m.scriptOf(foe.Body()); sc != nil {
		for _, au := range sc.Comp.Auras() {
			t.Logf("foe aura %x owner %08X", au.Aura, au.Owner)
			if au.Owner == turret.ID {
				t.Errorf("the foe still runs the dead turret's aura %x", au.Aura)
			}
		}
	}
	t.Logf("turret %08X died %v gone %v; foe lost %.1f after; destroy queued %v", turret.ID, turret.Died(), turret.Gone(), before-healthOf(s, foe), destroyed)
	return turret, before - healthOf(s, foe), destroyed
}

func s118Shoot(s *scene, a, foe *Player, turret *entities.Entity) {
	at := [3]float64{turret.Position.X, turret.Position.Y + 0.2, turret.Position.Z}
	yaw, pitch, _ := toward(foe, at)
	look := input{pitch: 4000, held: true}
	for i := 0; i < 30 && !turret.Died() && !turret.Gone(); i++ {
		s.drive(0.05, actor{a, steady(look)}, actor{foe, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch, held: true})})
	}
}

func s118Press(buttons int) func(s *scene, a, foe *Player, turret *entities.Entity) {
	return func(s *scene, a, foe *Player, turret *entities.Entity) {
		at := [3]float64{turret.Position.X, turret.Position.Y + 0.2, turret.Position.Z}
		here := a.mover.Position
		s.placeFrom(foe, a, [3]float64{at[0] + 1.2 - here[0], 0, at[2] - here[2]})
		yaw, pitch, _ := toward(foe, at)
		look := input{pitch: 4000, held: true}
		s.drive(0.1, actor{a, steady(look)}, actor{foe, steady(input{yaw: yaw, pitch: pitch, held: true})})
		for i := 0; i < 20 && !turret.Died() && !turret.Gone(); i++ {
			s.drive(0.05, actor{a, steady(look)}, actor{foe, steady(input{buttons: buttons, yaw: yaw, pitch: pitch})})
			s.drive(0.5, actor{a, steady(look)}, actor{foe, steady(input{yaw: yaw, pitch: pitch, held: true})})
		}
		hp, _ := madeHost{s.a.m}.Health(turret.ID)
		s.t.Logf("turret health after the presses %v", hp)
		s.placeFrom(foe, a, [3]float64{at[0] - here[0], 0, at[2] + 5 - here[2]})
	}
}

// Catches: a destroyed Sentry Turret that keeps beaming and damaging (user, public 0ff59499) when it dies alone: its graphs
// remove it (0x157F n0 #478 -> n11 -> n65 Wait 0.05 -> n10), its controller goes with it, the foe's client is queued both
// destroys, its ApplyAura states let go of the slow (0x054) and 0x026E, and no damage follows. Passes on 0ff59499 too.
func TestS118DestroyedSentryTurretStopsDamaging(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		kill func(s *scene, a, foe *Player, turret *entities.Entity)
	}{{"shots", s118Shoot}, {"melee", s118Press(btnMelee)}, {"rocket", s118Press(btnSecondary)}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, lost, destroyed := s118Scene(t, c.kill)
			if lost > 0 {
				t.Errorf("the foe lost %g health in the 3 s after the turret died", lost)
			}
			if !destroyed {
				t.Errorf("the foe's client was queued no destroy of the dead turret")
			}
		})
	}
}

// Catches: two Sentry Turrets slowing one enemy and the one whose application is in force destroyed: the slow 0x054 (graph
// 0x1E7) the other still holds on kept #40, its 0x0F entry's sender, on the dead turret, and the graph aims its effect n1
// at #40 (STUConfigVarGetEntityPosition), so the enemy's client drew the slow beam from the turret that died while the living one hurt it.
// Fails without runtime.Component.release giving the newest application left 0x0F again.
func TestS118SecondTurretAuraAfterTheFirstDies(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", heroNamed(t, "Symmetra"), 0}, sceneHero{"Bravo", heroNamed(t, "Soldier: 76"), 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 5})
	idle := actor{foe, steady(input{})}
	for _, yaw := range []int{-3000, 3000} {
		look := input{yaw: yaw, pitch: 4000, held: true}
		s.drive(0.3, actor{a, steady(look)}, idle)
		press := look
		press.buttons = btnShift
		s.drive(0.05, actor{a, steady(press)}, idle)
		s.drive(0.6, actor{a, steady(look)}, idle)
	}
	look := input{pitch: 4000, held: true}
	s.drive(2, actor{a, steady(look)}, idle)
	var made []*entities.Entity
	for _, e := range s.madeAll() {
		if e.Definition&0xFFFF == 0x2658 {
			made = append(made, e)
		}
	}
	if len(made) != 2 {
		t.Fatalf("%d turrets, want 2", len(made))
	}
	comp := s.a.m.scriptOf(foe.Body()).Comp
	senderOf := func(au *runtime.Instance) expr.Value {
		for _, v := range au.Vars() {
			if v.ID == 40 {
				return v.Base()
			}
		}
		return nil
	}
	// the turret whose application came last: the one #40 of the slow (0x054, graph 0x1E7, its 0x0F entry's sender) names
	var first *entities.Entity
	for _, au := range comp.Auras() {
		t.Logf("before: foe aura %x graph %#x owner %08X #40 %v", au.Aura, au.Graph.Index, au.Owner, senderOf(au))
		if e, ok := senderOf(au).(expr.Entity); ok && au.Aura&0xFFFF == 0x54 {
			for _, m := range made {
				if m.ID == e.ID {
					first = m
				}
			}
		}
	}
	if first == nil {
		t.Fatalf("the foe's slow aura names no turret")
	}
	s118Shoot(s, a, foe, first)
	if !first.Died() && !first.Gone() {
		t.Fatalf("the first turret %08X outlived the shots", first.ID)
	}
	s.drive(0.3, actor{a, steady(look)}, idle)
	for _, au := range comp.Auras() {
		sender := senderOf(au)
		t.Logf("after: foe aura %x owner %08X #40 %v", au.Aura, au.Owner, sender)
		if e, ok := sender.(expr.Entity); ok && e.ID == first.ID {
			t.Errorf("the foe's aura %x still names the dead turret %08X as its sender (#40)", au.Aura, first.ID)
		}
	}
}
