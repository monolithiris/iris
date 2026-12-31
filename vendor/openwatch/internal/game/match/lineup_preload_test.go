// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

// The native preloader takes the own selection from code values set by 0x288B and reads component 75 for a peer.
// A peer's controller exists throughout selection. The peer learns each confirmed hero and its skin before a body exists.
func TestAMissionPeerPreloadsTheConfirmedHeroBeforeSpawn(t *testing.T) {
	a, team := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 2, false)
	viewer, teammate := team[0], team[1]
	viewOf(t, a, viewer)
	a.ackDelay(viewer, pingTrip, nil)
	a.ackDelay(teammate, pingTrip, nil)
	for until := a.now + 150; a.now < until && !a.m.lineupAcceptsPicks(); {
		a.live(0.5, team...)
	}
	if !a.m.lineupAcceptsPicks() {
		t.Fatal("hero selection did not open")
	}
	box := a.boxes[viewer]
	check := func(wantHero, wantSkin uint64) *world.EntityUpdate {
		t.Helper()
		a.live(0.25, team...)
		var hero, skin uint64
		var preload *world.EntityUpdate
		if teammate.hasBody {
			t.Fatal("the teammate already has a body")
		}
		for _, update := range box.entities {
			wire := box.records[update]
			if update.Op != world.OpUpdate || update.Entity != teammate.entity || len(wire) == 0 {
				continue
			}
			comps, err := servertest.ReadUpdate(wire)
			if err != nil {
				t.Fatal(err)
			}
			if got, ok := comps.Uint(75, 0); ok {
				hero, preload = got, update
			}
			if got, ok := comps.Uint(75, 1); ok {
				skin = got
			}
		}
		if hero != wantHero || skin != wantSkin {
			t.Errorf("peer preload has hero %X, skin %X, want hero %X, skin %X", hero, skin, wantHero, wantSkin)
		}
		return preload
	}
	pickOnScreen(a, teammate, guidname.HeroReinhardt)
	first := check(guidname.HeroReinhardt, 0x0A50000000001B87)
	pickOnScreen(a, teammate, 0) // Change Hero clears the selection before the new pick.
	check(0, 0)
	pickOnScreen(a, teammate, guidname.HeroMercy)
	check(guidname.HeroMercy, 0x0A50000000001B7B)
	if first == nil {
		t.Fatal("the first confirmed selection sent no component 75 update")
	}
	resend, err := first.Build(0)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := resend.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	comps, err := servertest.ReadUpdate(raw)
	if err != nil {
		t.Fatal(err)
	}
	if hero, _ := comps.Uint(75, 0); hero != guidname.HeroMercy {
		t.Errorf("the retried update named %X instead of the latest selection", hero)
	}
}
