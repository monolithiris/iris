// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package services_test

import (
	"errors"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/services"
)

func TestSeatFillsTheSmallerTeamThenTheSpectators(t *testing.T) {
	room := &services.CustomRoom{Slots: map[uint64]services.CustomSlot{}}
	for account := range uint64(12) {
		if !room.Seat(account) {
			t.Fatalf("got no place for player %d of 12", account)
		}
	}
	sizes := map[int]int{}
	for _, place := range room.Slots {
		sizes[place.Team]++
	}
	if sizes[0] != 6 || sizes[1] != 6 {
		t.Fatalf("got teams of %d and %d, want 6 and 6", sizes[0], sizes[1])
	}
	if !room.Seat(100) {
		t.Fatal("got no place for a 13th player, want a spectator's")
	}
	want := services.CustomSlot{Section: services.SectionSpectators, Team: 2, Slot: 0}
	if got := room.Slots[100]; got != want {
		t.Fatalf("got the 13th player at %+v, want %+v", got, want)
	}
	for account := uint64(101); account < 106; account++ {
		room.Seat(account)
	}
	if room.Seat(200) {
		t.Fatal("got a place in a full room")
	}
}

// Max Spectators (settings +0x1D0 +0x8) is how many spectators a room seats, up to the client's 12.
func TestMaxSpectatorsBoundsTheSpectators(t *testing.T) {
	for _, tc := range []struct {
		setting any
		want    int
	}{{nil, 6}, {uint64(0), 0}, {uint64(2), 2}, {uint64(12), 12}, {uint64(40), 12}} {
		room := &services.CustomRoom{Slots: map[uint64]services.CustomSlot{}, Settings: content.Message{}}
		if tc.setting != nil {
			room.Settings["+0x1D0"] = content.Message{"+0x8": tc.setting}
		}
		for account := range uint64(12 + 20) {
			room.Seat(account)
		}
		spectators := 0
		for _, place := range room.Slots {
			if place.Section == services.SectionSpectators {
				spectators++
			}
		}
		last := services.CustomSlot{Section: services.SectionSpectators, Team: 2, Slot: tc.want - 1}
		if spectators != tc.want || tc.want > 0 && !room.HasSlot(last) || room.HasSlot(services.CustomSlot{Section: services.SectionSpectators, Team: 2, Slot: tc.want}) {
			t.Errorf("setting %v: got %d spectators, want %d and slots 0 to %d", tc.setting, spectators, tc.want, tc.want-1)
		}
	}
}

func TestAFullRoomTakesNoGuest(t *testing.T) {
	room := &services.CustomRoom{Slots: map[uint64]services.CustomSlot{}}
	for account := range uint64(18) {
		room.Seat(account)
	}
	if room.AddGuest(&accounts.Account{ID: 200}) || len(room.Guests) != 0 {
		t.Fatalf("a full room took a guest: %d guests", len(room.Guests))
	}
}

func TestFreeForAllSeatsFillInWireOrderAndKeepOverflowVisible(t *testing.T) {
	room := &services.CustomRoom{Slots: map[uint64]services.CustomSlot{}}
	room.SetLayout([2]int{6, 6}, 8)
	for slot := range 8 {
		account := uint64(slot + 1)
		want := services.CustomSlot{Section: services.SectionTeams, Team: services.CustomFreeForAllTeam, Slot: slot}
		if !room.Seat(account) || room.WireSlot(room.Slots[account]) != want {
			t.Fatalf("account %d did not get the FFA row %+v", account, want)
		}
	}
	if !room.Seat(9) || room.Slots[9].Section != services.SectionSpectators {
		t.Fatalf("the ninth seat is %+v, want a spectator", room.Slots[9])
	}
	delete(room.Slots, 1)
	room.SetLayout([2]int{6, 6}, 4)
	want := services.CustomSlot{Section: services.SectionTeams, Team: services.CustomFreeForAllTeam, Slot: 0}
	if place := room.WireSlot(room.Slots[5]); place != want {
		t.Errorf("first displaced account is at %+v, want the free row %+v", place, want)
	}
	for account := uint64(6); account <= 8; account++ {
		if place := room.Slots[account]; place.Section != services.SectionUnassigned {
			t.Errorf("overflow account %d is at %+v, want unassigned", account, place)
		}
	}
}

func TestSmallTeamLayoutPreservesSeatsAndKeepsOverflowVisible(t *testing.T) {
	team := func(index, slot int) services.CustomSlot {
		return services.CustomSlot{Section: services.SectionTeams, Team: index, Slot: slot}
	}
	spectator := services.CustomSlot{Section: services.SectionSpectators, Team: 2, Slot: 2}
	unassigned := services.CustomSlot{Section: services.SectionUnassigned, Slot: 4}
	room := &services.CustomRoom{
		Slots: map[uint64]services.CustomSlot{1: team(0, 0), 2: team(0, 1), 3: team(0, 2), 4: spectator, 5: unassigned},
		AI:    []services.CustomAI{{ID: 3}},
	}
	room.SetLayout([2]int{1, 1}, 0)
	for id, expected := range map[uint64]services.CustomSlot{1: team(0, 0), 2: team(1, 0), 4: spectator, 5: unassigned} {
		if got := room.Slots[id]; got != expected {
			t.Errorf("account %d got %+v, want %+v", id, got, expected)
		}
	}
	if got := room.Slots[3]; got.Section != services.SectionUnassigned || got == unassigned {
		t.Errorf("the AI overflow got %+v, want a separate unassigned seat", got)
	}
	if room.HasSlot(team(0, 1)) {
		t.Error("the room accepts a second seat on team 0 in 1v1")
	}
	if !room.AddGuest(&accounts.Account{ID: 6}) || room.Slots[6].Section != services.SectionSpectators {
		t.Fatalf("new guest got %+v, want a spectator while both teams are full", room.Slots[6])
	}
	room.SetLayout([2]int{6, 6}, 0)
	if room.Slots[2] != team(1, 0) || room.Slots[4] != spectator || room.Slots[5] != unassigned {
		t.Fatal("restoring the old layout altered a valid seat")
	}
}

// A failed prepare is kept under the zero key (the handlers' SetPreparedWorkshop with no input): neither check may take a zero
// key for that failure. Catches (PR #382 review): either zero-key guard dropped, so an input with no key matched the kept
// failure and a Save took the failure for its own prepare.
func TestAKeptPrepareFailureMatchesNoZeroKey(t *testing.T) {
	room := &services.CustomRoom{}
	room.SetPreparedWorkshop([2][32]byte{}, nil, errors.New("cannot read the Workshop export"))
	if room.PreparedWorkshopFor([2][32]byte{}) {
		t.Error("PreparedWorkshopFor took the zero key for the kept failure")
	}
	if room.PreparedWorkshopForExport([32]byte{}) {
		t.Error("PreparedWorkshopForExport took the zero key for the kept failure")
	}
	key := [2][32]byte{{1}, {2}}
	room.SetPreparedWorkshop(key, nil, errors.New("cannot prepare"))
	if !room.PreparedWorkshopFor(key) || !room.PreparedWorkshopForExport(key[1]) {
		t.Error("a failure kept under its input's key is not found by that key")
	}
}
