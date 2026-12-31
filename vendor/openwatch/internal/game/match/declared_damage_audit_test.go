// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/bots"
)

// damageRun is deployRun with an enemy (B, Soldier: 76) whose client sees the owner's made entities: the owner (A) uses the
// buttons, then B's blasts hurt every enemy entity in reach (the made entities and A's body), then kill them, then A's blast
// kills B; both respawn. withBots keeps the Practice Range's training bots and has A hurt and kill them too.
func damageRun(t *testing.T, name string, buttons int, fire, ult, withBots bool) *scene {
	t.Helper()
	deps := testDeps(t)
	hero := func(n string) uint64 {
		for _, h := range deps.Heroes.All() {
			if h.Name == n {
				return h.GUID
			}
		}
		t.Fatalf("no hero %s", n)
		return 0
	}
	game := practice([2]int{1, 1})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) {
		d.Collision = library
		if !withBots {
			d.Bots = &bots.Table{}
		}
	}), frames: map[*Player]uint32{}}
	a := s.a.join(1, "A", 0)
	b := s.a.join(2, "B", 1)
	s.order = append(s.order, a, b)
	s.a.spawn(a)
	s.a.spawn(b)
	s.a.pick(a, hero(name))
	s.a.pick(b, hero("Soldier: 76"))
	acked := map[*Player]int{}
	drive := func(seconds float64, in *input) {
		for i := 0; i < int(seconds/0.016); i++ {
			var now input
			if in != nil {
				now = *in
			}
			s.drive(0.016, actor{a, steady(now)}, actor{b, steady(input{})})
			for _, p := range s.order {
				box := s.a.boxes[p]
				for ; acked[p] < len(box.entities); acked[p]++ {
					if u := box.entities[acked[p]]; u.Stream != nil {
						if ar, ok := u.Stream.(interface{ Arrived(int) }); ok {
							ar.Arrived(u.ChunkLast)
						}
					}
				}
			}
		}
	}
	drive(1, nil)
	if ult {
		if _, err := s.a.m.FillUltimate(a, 1); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		drive(0.2, nil)
	}
	for i := 0; i < 190; i++ {
		in := input{}
		if i < 3 {
			in.buttons = buttons
		}
		if fire && i >= 63 && i < 66 {
			in.buttons = btnPrimary
		}
		drive(0.016, &in)
	}
	t.Logf("made before damage: %d", len(s.madeAll()))
	blast := func(owner *Player, amount float64) int {
		return s.a.m.combat.Explode(owner, [3]float64{0, 2, 0}, func(float64) float64 { return amount }, 1000)
	}
	t.Logf("hurt: %d hit", blast(b, 30))
	drive(0.5, nil)
	t.Logf("kill: %d hit", blast(b, 100000))
	drive(0.5, nil)
	t.Logf("made after kill: %d", len(s.madeAll()))
	t.Logf("A hurts: %d hit", blast(a, 30))
	drive(0.5, nil)
	t.Logf("A kills: %d hit", blast(a, 100000))
	drive(12, nil)
	return s
}

// TestNoUpdateNamesAComponentAfterDamage is TestEveryUpdateNamesOnlyComponentsItsCreateDeclared under damage, deaths, respawns
// and a second viewer (an enemy whose client sees the made entities as foreign ones), plus one scene with the Practice Range's
// training bots hurt and killed: the health (51) updates combat sends must name only entities whose create or definition holds
// the component, and reach a viewer only after the entity's create did.
func TestNoUpdateNamesAComponentAfterDamage(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		buttons  int
		fire     bool
		ult      bool
		withBots bool
	}{
		{"Symmetra", btnShift, false, false, false}, {"Symmetra", zBtnE, true, false, false}, {"Torbjörn", btnShift, false, false, false},
		{"Junkrat", btnShift, false, false, false}, {"Junkrat", btnUltimate, false, true, false}, {"D.Va", btnUltimate, false, true, false},
		{"Ashe", btnUltimate, false, true, false}, {"Orisa", btnSecondary, false, false, false}, {"Mei", btnUltimate, false, true, false},
		{"Winston", zBtnE, false, false, false}, {"Baptiste", zBtnE, false, false, false}, {"Soldier: 76", btnPrimary, false, false, true},
	} {
		t.Run(fmt.Sprintf("%s_%x_bots%v", c.name, c.buttons, c.withBots), func(t *testing.T) {
			t.Parallel()
			s := damageRun(t, c.name, c.buttons, c.fire, c.ult, c.withBots)
			found, audited := declaredAudit(s)
			t.Logf("updated components audited (index: records): %v", audited)
			if len(found) > 0 {
				t.Errorf("%d updates name components their entity's create did not declare:\n%v", len(found), found)
			}
		})
	}
}
