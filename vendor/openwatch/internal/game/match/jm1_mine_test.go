// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
)

// jm1 (user): "make sure Junkrat's mine gets destroyed if he deploys another one." The Concussion Mine 0x0F9B keeps one per
// master (its pet component's m_maxNumPetsThisType 1, deployable flag m_deathGeneratesCombatEvent 1), so the second throw ends the first on the server
// (entities.keepPets: it dies, its graph 0x096B plays effect 0x26A3 and removes it). The clients draw the mine as the
// thrower's predicted projectile copy (the shot's confirmed ids), which lived on to the shot's bound (1000 s): the first mine
// lay on every client. Catches: a stopped shot whose server entity went not ending its clients' copy (combat.endStood).
func TestJunkratsSecondMineEndsTheFirstOnHisClient(t *testing.T) {
	t.Parallel()
	s, _ := deployRun(t, "Junkrat", btnShift, false, false, 2)
	p := s.order[0]
	mines := func() (ids []uint32) {
		for _, sh := range s.a.m.combat.Projectiles().Shots() {
			if sh.Definition&0xFFFF == 0x0F9B {
				ids = append(ids, sh.Created...)
			}
		}
		return ids
	}
	first := mines()
	if len(first) == 0 || len(s.madeOf(guidname.EntityConcussionMine)) != 1 {
		t.Fatalf("after the first throw: copies %X, server mines %d; want one of each", first, len(s.madeOf(guidname.EntityConcussionMine)))
	}
	drive := ackedDrive(s, p)
	for i := 0; i < int(2/0.016); i++ {
		in := input{}
		if i < 3 {
			in.buttons = btnShift
		}
		drive(0.016, &in)
	}
	second := slices.DeleteFunc(mines(), func(id uint32) bool { return slices.Contains(first, id) })
	if len(second) == 0 {
		t.Fatalf("the second throw made no mine copy (copies %X)", mines())
	}
	box := s.a.boxes[p]
	for _, id := range first {
		if !box.destroys(id) {
			t.Errorf("the first mine's copy %08X was not destroyed on Junkrat's client after the second mine", id)
		}
	}
	for _, id := range second {
		if box.destroys(id) {
			t.Errorf("the second mine's copy %08X was destroyed", id)
		}
	}
	if n := len(s.madeOf(guidname.EntityConcussionMine)); n != 1 {
		t.Errorf("%d server mines stand after the second throw, want 1", n)
	}
}
