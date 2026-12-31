// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches (issue 699): a phased body's word without the bits that say so (STUFilterBit PHASED_OUT, FRIENDLY_PHASED_OUT), so a client
// aims Hack at a Reaper in Wraith Form and Guardian Angel at a Moira in Fade, which the server refuses. Every client is told as the
// state begins and as it ends, the owner's too, and the body's own filters read the same bits.
func TestAPhasedBodysWordSaysSoToEveryClient(t *testing.T) {
	for _, c := range []struct {
		hero    string
		buttons int
		want    uint64
	}{
		{"Reaper", btnShift, PhasedKind},  // Wraith Form's PhaseOut is of type ENEMY
		{"Moira", moiraFade, phasedKinds}, // Fade's is of type ENEMY_AND_FRIENDLY
	} {
		t.Run(c.hero, func(t *testing.T) {
			t.Parallel()
			sizes := [2]int{2, 1}
			s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
				sceneHero{"Subject", heroNamed(t, c.hero), 0}, sceneHero{"Ally", guidname.HeroReaper, 0}, sceneHero{"Enemy", guidname.HeroReaper, 1})
			s.acked = map[*Player]int{}
			a, p, players := s.a, s.order[0], s.order
			tick := func(buttons int) {
				var actors []actor
				for _, q := range players {
					held := input{}
					if q == p {
						held.buttons = buttons
					}
					actors = append(actors, actor{q, steady(held)})
				}
				s.drive(0.016, actors...)
				for _, q := range players {
					a.m.RemoteMovements(q) // a client counts as having a body once its movement went to it
				}
			}
			tick(0)
			outOfSpawnRoom(p) // the room phases who stands in it
			for range 60 {
				tick(0)
			}
			from := map[*Player]int{}
			for _, viewer := range players {
				from[viewer] = len(a.boxes[viewer].entities)
			}
			if p.phasedKind() != 0 {
				t.Fatalf("phased bits %#x before the ability", p.phasedKind())
			}
			on := 0
			for f := range 300 {
				buttons := 0
				if f < 3 {
					buttons = c.buttons
				}
				tick(buttons)
				if p.phasedKind() != 0 {
					on++
				}
				if got := p.bodyScript.World.Filter & phasedKinds; got != p.phasedKind() {
					t.Fatalf("frame %d: the body's own filters read %#x, its word says %#x", f, got, p.phasedKind())
				}
			}
			if on < 40 || on > 220 {
				t.Fatalf("phased for %d frames", on)
			}
			for _, viewer := range players {
				got := sentPhasedBits(t, a, p, viewer, from[viewer])
				if len(got) > 0 && got[0] == 0 {
					got = got[1:] // a word sent for another of the ability's states just before
				}
				if !slices.Equal(got, []uint64{c.want, 0}) {
					t.Errorf("%s was sent the phased bits %#x, want %#x and then none", viewer.name, got, c.want)
				}
			}
		})
	}
}

// sentPhasedBits is the phased bits of each word of p's body viewer's client was sent from its update from on.
func sentPhasedBits(t *testing.T, a *bench, p, viewer *Player, from int) []uint64 {
	t.Helper()
	records := map[string]uint64{}
	rest := p.bodyWordFor(viewer) &^ (phasedKinds | concealBit)
	for _, bits := range []uint64{0, PhasedKind, phasedKinds} {
		for _, hidden := range []uint64{0, concealBit} {
			records[string(wordRecord(t, p, rest|bits|hidden))] = bits
		}
	}
	var got []uint64
	for _, u := range a.boxes[viewer].entities[from:] {
		if u.Entity != p.body || u.Build == nil {
			continue
		}
		r, err := u.Build(0)
		if err != nil || r == nil {
			continue
		}
		raw, _ := r.Bytes()
		if bits, ok := records[string(raw)]; ok && (len(got) == 0 || got[len(got)-1] != bits) {
			got = append(got, bits)
		}
	}
	return got
}

// Catches: the pilot's phased bits on the mech she rides, which is no phased body: no ability would aim at a D.Va in her mech.
func TestAPilotsPhasedBitsStayOffHerMech(t *testing.T) {
	t.Parallel()
	s, a, _ := mechVersus(t, tankHero)
	if a.phasedKind() == 0 {
		t.Fatal("the pilot is not phased while she rides")
	}
	mech := a.driven().pet
	facts, ok := searchWorld{s.a.m}.heroFacts(mech.ID)
	if !ok || facts.Word&phasedKinds != 0 {
		t.Errorf("the mech's facts: found %v, word %#x", ok, facts.Word)
	}
	if word := (madeHost{s.a.m}).BodyWord(mech); word&phasedKinds != 0 {
		t.Errorf("the mech's word on the clients is %#x", word)
	}
}
