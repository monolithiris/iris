// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"testing"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// A friend in their own Practice Range who accepts a group invite goes where the group is: the server sends their game to
// the menu (TakeOut), so the leader's next queue takes them along. Before, the friend stayed in the range and the leader's
// match went without them (owner report 2026-11-24, with a friend on the 11-22 build).
func TestAnInviteAcceptedInThePracticeRangeSendsTheGameToTheMenu(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	practice(f, b)
	rangeMatch := matchOf(f, b)
	f.h.Game.Connect(b.account.ID)

	a.Send(jamgroups.PartyOut, 22102, jamcodec.Message{"+0x78": id16(b.account)})
	b.Expect(jamgroups.Party, 20704)
	b.Send(jamgroups.PartyOut, 22108, jamcodec.Message{"+0x78": id16(a.account)})
	testutil.WaitFor(t, "the party of two", func() bool { return f.members(a.account) == 2 })
	testutil.WaitFor(t, "Bravo's game sent to the menu", func() bool {
		going, _ := f.h.Game.GoingHome(context.Background(), b.account.ID, rangeMatch)
		return going
	})
}

// A friend in their own Practice Range who accepts a custom game room's invite goes to the room: the server sends their
// game to the menu (TakeOut). Before, the guest's game stayed in the range, its Leave (52902) named the room and only
// left the room, and the game waited for a take-out that never came (live 2026-11-28 08:54, Arend into trende's room).
func TestARoomInviteAcceptedInThePracticeRangeSendsTheGameToTheMenu(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	practice(f, b)
	rangeMatch := matchOf(f, b)
	f.h.Game.Connect(b.account.ID)
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.CustomGames, 23310)
	a.Send(jamgroups.GameRequest, 24001, jamcodec.Message{"+0x78": id16(b.account)})
	invite := b.Expect(jamgroups.CustomGames, 23302).Value
	b.Send(jamgroups.GameRequest, 24006, jamcodec.Message{"+0x78": jamcodec.MessageAt(invite, "+0xE0")})
	b.Expect(jamgroups.CustomGames, 23304)
	testutil.WaitFor(t, "Bravo's game sent to the menu", func() bool {
		going, _ := f.h.Game.GoingHome(context.Background(), b.account.ID, rangeMatch)
		return going
	})
}
