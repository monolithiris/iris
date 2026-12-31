// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bytes"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/world"
)

// Catches: a hull made around a player reaching that player's client before the word that keeps the two apart (word and create in one
// datagram: cr6 run 20261102-190748, one step of 1.15 m; no word: run 20261102-185109, she runs to x -105), the word reaching anyone
// else (the block must stop them), the word going off ahead of the hull's destroy (run 20261103-000958: 1.19 m at the Cryo's end), and the block not held on her. The route is INFERRED: see
// settleOwnHulls.
func TestAHullMadeAroundAPlayerReachesItsClientBehindTheWordThatKeepsThemApart(t *testing.T) {
	t.Parallel()
	var mei uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Mei" {
			mei = h.GUID
		}
	}
	library := modelFloorLibrary(t, practice([2]int{1, 1}))
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", mei, 0}, sceneHero{"Bravo", mei, 1})
	a, b := s.order[0], s.order[1]
	s.drive(0.5, actor{a, steady(input{})}, actor{b, steady(input{})})
	box, other := s.a.boxes[a], s.a.boxes[b]
	mark, markOther := len(box.entities), len(other.entities)
	s.drive(0.05, actor{a, steady(input{buttons: btnShift, held: true})}, actor{b, steady(input{})})

	var block *entities.Entity
	told, held := 0, 0
	for tick := 0; tick < 60; tick++ {
		s.drive(0.016, actor{a, steady(input{})}, actor{b, steady(input{})})
		for _, e := range s.madeAll() {
			if e.Definition == cryoBlock {
				block = e
			}
		}
		for _, u := range s.a.m.RemoteMovements(a) {
			if block != nil && u.Entity == block.ID && u.Movement != nil {
				told++
				if u.Movement.Parent != nil && u.Movement.Parent.Entity == a.body {
					held++
				}
			}
		}
	}
	if block == nil {
		t.Fatal("Cryo-Freeze made no block")
	}
	if told == 0 || held != told {
		t.Errorf("%d of the block's %d records held on Mei, want all", held, told)
	}
	on := wordRecord(t, a, a.teamBits()|a.kindBits()|spectatorBit)
	off := wordRecord(t, a, a.teamBits()|a.kindBits())
	wordAt, createAt := -1, -1
	for i := mark; i < len(box.entities); i++ {
		u := box.entities[i]
		if u.Entity == a.body && u.Op == world.OpUpdate && u.Build != nil && recordEqual(t, u, on) && wordAt < 0 {
			wordAt = box.ticks[i]
		}
		if u.Entity == block.ID && u.Op == world.OpCreate {
			createAt = box.ticks[i]
		}
	}
	if wordAt < 0 || createAt < 0 {
		t.Fatalf("Mei's client got word at %d, create at %d; want both", wordAt, createAt)
	}
	if createAt-wordAt < ownHullLead {
		t.Errorf("block's create %d ticks behind the word, want at least %d", createAt-wordAt, ownHullLead)
	}
	for i := markOther; i < len(other.entities); i++ {
		if u := other.entities[i]; u.Entity == a.body && u.Op == world.OpUpdate && u.Build != nil && recordEqual(t, u, on) {
			t.Fatal("the other player's client got Mei the bit")
		}
	}
	mark = len(box.entities)
	for tick := 0; tick < 400 && !block.Gone(); tick++ {
		s.drive(0.016, actor{a, steady(input{})}, actor{b, steady(input{})})
	}
	if !block.Gone() {
		t.Fatal("the block did not end")
	}
	s.drive(0.05, actor{a, steady(input{})}, actor{b, steady(input{})})
	offAt, destroyAt := -1, -1
	for i := mark; i < len(box.entities); i++ {
		u := box.entities[i]
		if u.Entity == a.body && u.Op == world.OpUpdate && u.Build != nil && recordEqual(t, u, off) && offAt < 0 {
			offAt = box.ticks[i]
		}
		if u.Entity == block.ID && u.Op == world.OpDestroy {
			destroyAt = box.ticks[i]
		}
	}
	if offAt < 0 || destroyAt < 0 {
		t.Fatalf("after the block: word off at %d, destroy at %d; want both", offAt, destroyAt)
	}
	if offAt-destroyAt < ownHullLead {
		t.Errorf("the bit went off %d ticks behind the destroy, want at least %d: she pairs with the hull still there", offAt-destroyAt, ownHullLead)
	}
}

func wordRecord(t *testing.T, p *Player, word uint64) []byte {
	t.Helper()
	r, err := world.Update(0, world.Components{{Index: 26, Values: []any{word}}})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := r.Bytes()
	return raw
}

func recordEqual(t *testing.T, u *world.EntityUpdate, want []byte) bool {
	t.Helper()
	r, err := u.Build(0)
	if err != nil {
		return false
	}
	raw, _ := r.Bytes()
	return bytes.Equal(raw, want)
}
