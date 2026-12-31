// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Catches: a kill feed entry for D.Va's destroyed mech with no killer, weapon, critical or assist (#800). The mech's graph makes the
// entry (0x276 n115) on every client from the variables its death message fills (n116).
func TestADestroyedMechsKillFeedNamesTheKillerTheWeaponAndTheAssist(t *testing.T) {
	t.Parallel()
	const (
		mechGraph = 0x276
		killer    = 0x0188
		weapon    = 0x2454
		assists   = 0x2450
		critical  = 0x4C1E
		shotguns  = 0x0B90000000000013
	)
	sizes := [2]int{1, 2}
	s := &scene{t: t, a: newBenchWith(t, practice(sizes), func(d *Deps) {
		d.Bots, d.Collision = &bots.Table{}, floorLibrary(t, practice(sizes))
	}), frames: map[*Player]uint32{}, acked: map[*Player]int{}}
	dva, reaper, mercy := s.a.join(1, "Alpha", 0), s.a.join(2, "Bravo", 1), s.a.join(3, "Charlie", 1)
	s.order = []*Player{dva, reaper, mercy}
	view := viewOf(t, s.a, mercy)
	s.a.ackDelay(mercy, 2, nil) // her client acknowledges, so it is sent the scripts of what it has
	for _, p := range s.order {
		s.a.spawn(p)
	}
	s.a.pick(dva, guidname.HeroDVa)
	s.a.pick(reaper, guidname.HeroReaper)
	s.a.pick(mercy, guidname.HeroMercy)
	s.a.run(1)
	for i := 0; i < 20 && dva.handingOver(); i++ {
		s.drive(0.1, actor{dva, steady(input{})})
	}
	d := dva.driven()
	if d == nil {
		t.Fatal("D.Va's controls never reached the mech")
	}
	mech := d.pet.ID
	s.drive(0.1, actor{dva, steady(input{})})
	s.placeFrom(dva, dva, [3]float64{0, 0, 30}) // clear of the spawn room
	s.placeFrom(reaper, dva, [3]float64{0, 0, 3})
	s.placeFrom(mercy, dva, [3]float64{4, 0, 6})
	s.drive(0.5, actor{dva, steady(input{})}, actor{reaper, steady(input{yaw: 32768})})

	c := s.a.m.combat
	if !c.SetHealthTo(reaper.body, 100) || !c.SetHealthTo(mech, 1) {
		t.Fatal("could not set the healths")
	}
	c.HealArea(mercy, combat.Vec(reaper.mover.Position), 1, 50) // Mercy's assist: healing the killer
	s.drive(0.3, actor{dva, steady(input{})}, actor{reaper, steady(input{yaw: 32768, buttons: btnPrimary, held: true})})
	s.drive(2.5, actor{dva, steady(input{})}, actor{reaper, steady(input{yaw: 32768})})
	if !d.pet.Died() {
		t.Fatal("the mech did not die")
	}
	body := view.Entity(mech).Body
	for id, graph := range body.Instances {
		if graph != mechGraph {
			continue
		}
		for name, want := range map[string]struct {
			id    int
			value expr.Value
		}{
			"killer":   {killer, expr.Entity{ID: reaper.body}},
			"weapon":   {weapon, expr.Asset{GUID: shotguns}},
			"critical": {critical, true},
		} {
			if got := body.Vars[[2]int{id, want.id}]; got != want.value {
				t.Errorf("a teammate's client has the %s %v, want %v", name, got, want.value)
			}
		}
		if got, _ := body.Vars[[2]int{id, assists}].(expr.Array); len(got) != 1 || got[0] != (expr.Entity{ID: mercy.body}) {
			t.Errorf("a teammate's client has the assists %v, want Mercy's body %08X", got, mercy.body)
		}
		return
	}
	t.Fatal("the client has no graph 0x276 on the mech")
}
