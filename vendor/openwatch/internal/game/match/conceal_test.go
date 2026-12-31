// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// The own-body sweep (p110_ownbody): the concealment word goes to the body's owner too (4e08e1ab), and while a hull made around the body
// is there the owner's client holds the word with the spectator bit (settleOwnHulls). A concealment that began then sent the owner the
// plain word, which took the bit away and paired the capsule with the hull again; the other clients never get the bit.
func TestTheConcealWordToItsOwnerKeepsTheOwnHullsSpectatorBit(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, e := s.order[0], s.order[1]
	a.ownHullBody = a.body
	key := &runtime.State{}
	if !s.a.m.conceal(a, nodes.ConcealFromAll, key, true) {
		t.Fatal("the concealment was refused")
	}
	own, other := a.bodyWordFor(a), a.bodyWordFor(e)
	if own&concealAllBit == 0 || other&concealAllBit == 0 {
		t.Fatalf("bit 9 missing: own %#x, other %#x", own, other)
	}
	if own&spectatorBit == 0 {
		t.Errorf("the owner's word %#x drops the spectator bit while the hull around the body is there", own)
	}
	if other&spectatorBit != 0 {
		t.Errorf("another client's word %#x carries the owner's spectator bit", other)
	}
	a.ownHullBody = 0
	if a.bodyWordFor(a)&spectatorBit != 0 {
		t.Error("the spectator bit outlives the hull")
	}
}
