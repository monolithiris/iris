// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"testing"

	"openwatch/internal/game/entities"
)

// cryoBlock is the definition Cryo-Freeze's Pet n21 (graph 0x5FE) makes.
const cryoBlock = 0x40000000000090B

// Catches: Mei flung out of her Cryo-Freeze block at some 60 m/s (live run me1 2026-11-02: from (17.2, 0, 0) to (-81, 0, -209) in
// the 4 s): her capsule stands inside the block's own hull, and the solve pushed it out every tick with the velocity kept (the
// state's mods take gravity and friction away). She stays where she pressed, with the block on her.
func TestCryoFreezeKeepsMeiInHerBlock(t *testing.T) {
	t.Parallel()
	var mei uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Mei" {
			mei = h.GUID
		}
	}
	library := modelFloorLibrary(t, practice([2]int{1, 1}))
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", mei, 0})
	a := s.order[0]
	s.drive(0.5, actor{a, steady(input{})})
	at := a.mover.Position
	s.drive(0.05, actor{a, steady(input{buttons: btnShift, held: true})})
	var block *entities.Entity
	for tick := 0; tick < 12; tick++ {
		s.drive(0.25, actor{a, steady(input{})})
		for _, e := range s.madeAll() {
			if e.Definition == cryoBlock {
				block = e
			}
		}
		if testing.Verbose() {
			fmt.Printf("me1 t=%.2f mei=%v v=%v block=%v\n", float64(tick)*0.25, a.mover.Position, a.mover.Velocity, block)
		}
		if d := math.Hypot(a.mover.Position[0]-at[0], a.mover.Position[2]-at[2]); tick < 12 && d > 0.05 {
			t.Fatalf("Mei moved %.2f m %.2f s into Cryo-Freeze (from %v to %v)", d, float64(tick+1)*0.25, at, a.mover.Position)
		}
	}
	if block == nil {
		t.Fatal("Cryo-Freeze made no block")
	}
}

// Catches: the block's concealing state (0x623 n13, no team, its own entity) taken as its master's: Mei's word got bit 9 and the
// block's never did. While the block stands its word says hidden from every viewer (bit 9), and hers says nothing.
func TestCryoFreezeConcealsTheBlockNotMei(t *testing.T) {
	t.Parallel()
	var mei uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Mei" {
			mei = h.GUID
		}
	}
	library := modelFloorLibrary(t, practice([2]int{1, 1}))
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", mei, 0})
	a := s.order[0]
	s.drive(0.5, actor{a, steady(input{})})
	s.drive(0.05, actor{a, steady(input{buttons: btnShift, held: true})})
	s.drive(0.5, actor{a, steady(input{})})
	var block *entities.Entity
	for _, e := range s.madeAll() {
		if e.Definition == cryoBlock {
			block = e
		}
	}
	if block == nil {
		t.Fatal("Cryo-Freeze made no block")
	}
	if bits := a.concealBits(); bits != 0 {
		t.Errorf("Mei's concealment bits are %#x while her block stands, want none", bits)
	}
	if bits := block.ConcealBits(); bits != entities.ConcealAllBit {
		t.Errorf("the block's concealment bits are %#x, want bit 9", bits)
	}
	if word := block.FilterWord(); word&entities.ConcealAllBit == 0 {
		t.Errorf("the block's word %#x does not say it", word)
	}
}
