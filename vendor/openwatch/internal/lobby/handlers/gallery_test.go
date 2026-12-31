// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
)

// A gallery page sends one "item seen" (24501) for each new item, in bursts of hundreds. Many pages at once must not
// close the connection, and must leave the request bound to the other messages.
// Catches: 24501 on the request bound, where a burst past the drop limit closed the lobby connection (live 2026-11-27).
func TestAGalleryBurstOfSeenItemsKeepsTheConnection(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	n := lobby.DefaultRequestBurst + lobby.DefaultRequestDropLimit + 500
	for range n {
		a.Send(jamgroups.GalleryOut, 24501, jamcodec.Message{})
	}
	a.Send(jamgroups.GalleryOut, 24502, jamcodec.Message{}) // on the request bound: still answered
	a.Expect(jamgroups.HeroCatalog, 24900)
	a.Flush() // fails when the lobby closed the connection
}

func TestAnEquippedWeaponIsSavedInTheHandoffLoadout(t *testing.T) {
	const golden = uint64(0x02500000000003CC)
	f := newFixture(t, matchmaker.Settings{})
	account, err := f.h.Registry.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	account.Profile.ChangeUnlocks([]uint64{golden}, false)
	if err := account.Save(); err != nil {
		t.Fatal(err)
	}
	a := f.login("Alpha")
	hero := uint64(guidname.HeroSoldier76)
	a.Send(jamgroups.GalleryOut, 24500, jamcodec.Message{"+0x78": hero, "+0x80": golden, "+0x88": 0})
	a.Expect(jamgroups.HeroCatalog, 24902)
	a.Send(jamgroups.GalleryOut, 24502, jamcodec.Message{})
	a.Expect(jamgroups.HeroCatalog, 24900)
	profile, err := accounts.LoadOrCreate(a.account.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.h.Server.Content.Collection.Skin(profile, hero); !got.Golden {
		t.Fatalf("saved skin = %+v, want the equipped weapon\n%s", got, f.h.Log.Text())
	}
	s := f.h.Server
	s.LockState()
	defer s.UnlockState()
	if got := s.PlayerSkins(a.account)[hero]; !got.Golden {
		t.Fatalf("game handoff skin = %+v, want the equipped weapon", got)
	}
}
