// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

func TestEchoDuplicatesJunkratButNotHisDrivenRipTire(t *testing.T) {
	t.Parallel()
	x := s76New(t, "Junkrat")
	x.placeFrom(x.foe, x.me, [3]float64{15, 0, 10})
	if _, err := x.a.m.FillUltimate(x.foe, 1); err != nil {
		t.Fatal(err)
	}
	x.drive(0.05, actor{x.foe, steady(input{buttons: btnUltimate})}, actor{x.me, steady(input{})}, actor{x.ally, steady(input{})})
	x.idle(3.4) // the tire has left Junkrat and moves on its own
	tire := x.foe.driven()
	if tire == nil || tire.definition != guidname.EntityRipTire {
		t.Fatal("Junkrat did not take control of his RIP-Tire")
	}
	if word := (madeHost{x.a.m}).BodyWord(tire.pet); word&PlayerKind != 0 {
		t.Errorf("the driven tire's component 26 word %#x carries PlayerKind", word)
	}
	if word := tire.script.World.Filter; word&PlayerKind != 0 {
		t.Errorf("the tire's StateScript filter %#x carries PlayerKind", word)
	}
	x.placeFrom(x.foe, x.me, [3]float64{0, 0, 30})
	x.idle(1.4) // let Echo's rewound view catch up with the new position
	if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
		t.Fatal(err)
	}
	charge := ultCharge(x.me.bodyScript)
	at := tire.mover.Position
	at[1] += 0.4
	yaw, pitch := aimFromEye(x.me, at)
	x.play(0.05, input{buttons: btnUltimate, yaw: yaw, pitch: pitch})
	x.play(1.6, input{yaw: yaw, pitch: pitch})
	if d := x.me.driven(); d != nil {
		t.Errorf("aiming at the RIP-Tire made Echo drive a copy of %X", d.definition)
	}
	if got := ultCharge(x.me.bodyScript); got != charge {
		t.Fatalf("aiming at the RIP-Tire changed Echo's charge from %.0f to %.0f", charge, got)
	}

	x.placeFrom(x.foe, x.me, [3]float64{15, 0, 10})
	x.foe.mover.Relocate([3]float64{x.me.mover.Position[0], x.me.mover.Position[1], x.me.mover.Position[2] + 10})
	x.idle(1.6)
	if d := x.foe.driven(); d == nil || d.pet != tire.pet {
		t.Fatal("Junkrat lost his RIP-Tire before Echo aimed at him")
	}
	s76Ult(x)
	s76Copy(t, x, "Junkrat while he drives the RIP-Tire")
}

// TestADrivenPetsSearchWordIsItsBodyWord: every search sees a driven pet (searchWorld.drivenFacts) with the kind bits of the
// word its create tells the clients (madeHost.BodyWord, component 26), the word the clients' own filters read: PlayerKind on
// D.Va's mech, a hero body (petKind), none on Junkrat's RIP-Tire, a pet with no hero component. Catches: a server search
// that finds a driven pet the clients' filters refuse, or the reverse, for any filter, not Echo's alone.
func TestADrivenPetsSearchWordIsItsBodyWord(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		hero   string
		player bool
	}{{"D.Va", true}, {"Junkrat", false}} {
		t.Run(c.hero, func(t *testing.T) {
			t.Parallel()
			x := s76New(t, c.hero)
			if c.hero == "Junkrat" {
				if _, err := x.a.m.FillUltimate(x.foe, 1); err != nil {
					t.Fatal(err)
				}
				x.drive(0.05, actor{x.foe, steady(input{buttons: btnUltimate})}, actor{x.me, steady(input{})}, actor{x.ally, steady(input{})})
				x.idle(3.4)
			}
			d := x.foe.driven()
			if d == nil {
				t.Fatalf("%s drives no pet", c.hero)
			}
			facts, ok := searchWorld{x.a.m}.drivenFacts(x.foe, d.pet.ID)
			word := (madeHost{x.a.m}).BodyWord(d.pet)
			const kinds = PlayerKind | BodyKind
			if !ok || facts.Word&kinds != word&kinds || (word&PlayerKind != 0) != c.player {
				t.Errorf("%s's driven %X: search word %#x (known %v), body word %#x, want the same kinds and PlayerKind %v",
					c.hero, d.definition, facts.Word, ok, word, c.player)
			}
		})
	}
}
