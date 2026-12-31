// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"slices"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
)

// venomMineScene is Widowmaker and a foe (tank), Widowmaker's Venom Mine thrown to the floor at her feet: in a Deathmatch on Temple
// of Anubis (ffa) or on a Practice Range of two teams, where a teammate (tank) stands with her (mate; nil in the Deathmatch). It
// fails when no mine stands.
func venomMineScene(t *testing.T, ffa bool) (s *scene, w, foe, mate *Player, mine *entities.Entity) {
	t.Helper()
	widow := heroNamed(t, "Widowmaker")
	if !ffa {
		s = newSceneTuned(t, [2]int{2, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{2, 1})) },
			sceneHero{"Alpha", widow, 0}, sceneHero{"Charlie", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
		w, mate, foe = s.order[0], s.order[1], s.order[2]
		s.placeFrom(w, w, [3]float64{0, 0, 30})
		s.placeFrom(foe, w, [3]float64{10, 0, 0})
		s.placeFrom(mate, w, [3]float64{-10, 0, 0})
		mine = s.deploy(w, foe, btnAbility2, false, guidname.EntityVenomMine&0xFFFF)
	} else {
		s = deathmatchScene(t, widow, tankHero)
		w, foe = s.order[0], s.order[1]
		mine = s.deploy(w, foe, btnAbility2, false, guidname.EntityVenomMine&0xFFFF)
	}
	if mine == nil {
		t.Fatal("no Venom Mine stands after the throw")
	}
	return s, w, foe, mate, mine
}

// deathmatchScene is a Deathmatch on Temple of Anubis in its round, one player of each hero in order; the first player's
// client box keeps the records from its own player entity's create on.
func deathmatchScene(t *testing.T, heroes ...uint64) *scene {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapTempleOfAnubis, deathmatchMode, "", true, []int{2})
	if !ok {
		t.Skip("no data for the map")
	}
	a := newBenchCard(t, game, 7, func(d *Deps) { d.Collision = modelFloorLibrary(t, game) })
	var order []*Player
	for i := range heroes {
		order = append(order, a.join(uint64(i+1), fmt.Sprintf("P%d", i+1), 0))
	}
	viewOf(t, a, order[0])
	for i, p := range order {
		a.spawn(p)
		a.pick(p, heroes[i])
	}
	for sec := 0; sec < 90 && modeStage(a) < stageRound; sec++ {
		a.run(1)
	}
	a.run(3)
	return &scene{t: t, a: a, order: order, frames: map[*Player]uint32{}}
}

// Catches (2026-11-30, Deathmatch on Petra): Widowmaker's own Venom Mine drawn red on her own screen. Asserts: in a
// free-for-all her player entity and her mine carry her group; in a match of two teams neither carries a group.
func TestAVenomMinesCreateNamesItsOwnerInAFreeForAll(t *testing.T) {
	t.Parallel()
	for _, ffa := range []bool{true, false} {
		s, w, _, _, mine := venomMineScene(t, ffa)
		// her player entity's create as the server builds it for her client
		rec, err := s.a.m.playerCreate(0, w, true)
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Contains(rec.Declared, world.GroupComponent); got != ffa {
			t.Errorf("free-for-all %v: her player entity's create carries her group: %v, want %v", ffa, got, ffa)
		}
		if ffa {
			got, ok := creates(t, s.a.boxes[w])[mine.ID]
			if !ok {
				t.Fatalf("her Venom Mine (%08X): no create on her client", mine.ID)
			}
			if v, ok := got.create.Components[world.GroupComponent][0]; !ok || v != uint64(w.entity) {
				t.Errorf("free-for-all, her Venom Mine (%08X): group %v (sent %v), want her player entity %08X", mine.ID, v, ok, w.entity)
			}
			continue
		}
		rec, err = mine.Create(0)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(rec.Declared, world.GroupComponent) {
			t.Errorf("two teams, her Venom Mine (%08X): its create carries a group, want none", mine.ID)
		}
	}
}

// Catches (2026-11-30, Deathmatch on Petra): a foe in Widowmaker's lobby team could not destroy her Venom Mine. Asserts: her own
// fire leaves her mine standing and the foe's fire destroys it, in a free-for-all and in a match of two teams (where a
// teammate's fire leaves it standing too).
func TestOnlyAnotherPlayerDestroysAVenomMine(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		ffa  bool
	}{{"Deathmatch", true}, {"two teams", false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, w, foe, mate, mine := venomMineScene(t, c.ffa)
			at := [3]float64{mine.Position.X, mine.Position.Y + 0.1, mine.Position.Z}
			fire := func(shooter, other *Player, side float64) {
				here := w.mover.Position // she stands on the mine's floor
				s.placeFrom(shooter, w, [3]float64{at[0] + side - here[0], 0, at[2] - here[2]})
				yaw, pitch := aimFromEye(shooter, at)
				s.drive(2, actor{shooter, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch, held: true})}, actor{other, steady(input{})})
			}
			host := madeHost{s.a.m}
			before, _ := host.Health(mine.ID)
			fire(w, foe, 6)
			if after, _ := host.Health(mine.ID); mine.Died() || mine.Gone() || after != before {
				t.Fatalf("her own fire hurt her mine: health %v -> %v, died %v", before, after, mine.Died())
			}
			if mate != nil {
				fire(mate, foe, 6)
				if after, _ := host.Health(mine.ID); mine.Died() || mine.Gone() || after != before {
					t.Fatalf("her teammate's fire hurt her mine: health %v -> %v, died %v", before, after, mine.Died())
				}
			}
			fire(foe, w, -6)
			if after, _ := host.Health(mine.ID); !mine.Died() && !mine.Gone() {
				t.Fatalf("two seconds of the foe's fire left her mine standing: health %v -> %v", before, after)
			}
		})
	}
}

// Catches: a cast in a free-for-all taking the caster's own mine as an enemy's, or another player's mine or body as a friend's
// (lobby teams mean nothing there). Asserts: her own body is a friend of her mine and the foe's body is hostile to her mine and
// to her body (a hitscan cast meets it), in a free-for-all and in a match of two teams, where her teammate's body is a friend of both.
func TestACastsCasterIsAFriendOnlyOfItsOwnMineInAFreeForAll(t *testing.T) {
	t.Parallel()
	for _, ffa := range []bool{true, false} {
		s, w, foe, mate, mine := venomMineScene(t, ffa)
		m, sw := s.a.m, searchWorld{s.a.m}
		of := m.castFacts(sw, mine)
		for _, c := range []struct {
			name    string
			p       *Player
			hostile bool
		}{{"her", w, false}, {"the foe's", foe, true}, {"her teammate's", mate, false}} {
			if c.p == nil {
				continue
			}
			from, ok := sw.Facts(c.p.body)
			if !ok {
				t.Fatalf("free-for-all %v: no facts of %s body", ffa, c.name)
			}
			if got := m.castHostile(from, of); got != c.hostile {
				t.Errorf("free-for-all %v: %s body hostile to her mine: %v, want %v", ffa, c.name, got, c.hostile)
			}
			if c.p == w {
				continue
			}
			her, _ := sw.Facts(w.body)
			hitscan := uint64(guidname.FilterHitscan) // its body receiver meets an enemy's body and passes a friend's
			if got := m.castMeetsBody(hitscan, m.deps.castCategory(hitscan), from, her); got != c.hostile {
				t.Errorf("free-for-all %v: %s cast meets her body: %v, want %v", ffa, c.name, got, c.hostile)
			}
		}
	}
}
