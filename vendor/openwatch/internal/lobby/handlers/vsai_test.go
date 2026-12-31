// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"slices"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
)

// The three Play vs AI cards are built into client data rather than listed in 39802 (which carries Arcade, Quick Play,
// and competitive cards). Clicking Vs. AI sends 44100 directly with that card, so the server accepts 44100 for unlisted
// Play vs AI cards.
//
// Catches: the lobby refusing or ignoring a Play vs AI card because the login did not list it (the click then does nothing), a Play vs
// AI entry that asks for the role check (the cards list no roles: the client would show a role screen no stock flow has), and the
// login listing the AI cards after all (nothing in the client reads them there, and the Arcade would file a tile for each). Over the
// three levels, each a player of its own.
func TestAPlayVsAIClickIsTakenWithoutTheLoginListingTheCard(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	for i, card := range []uint64{guidname.CardPlayVsAIAILevel1, guidname.CardPlayVsAIAILevel2, guidname.CardPlayVsAIAILevel3} {
		name := []string{"Easy", "Medium", "Hard"}[i]
		p := f.login(name)
		// What the login listed (39802): none of the AI cards, in any of its three lists.
		listed := p.Expect(jamgroups.Arcade, 39802).Value
		ids := cardIDs(listed)
		if !slices.Contains(ids, guidname.CardQuickPlay) {
			t.Fatalf("%s: the login's 39802 does not list Quick Play (0x...ED): %x", name, ids)
		}
		for _, id := range ids {
			if id == card {
				t.Errorf("%s: the login lists the AI card 0x%X", name, card)
			}
		}
		p.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(card)})
		joined := p.Expect(jamgroups.Queue, 44201)
		if got := jamcodec.UintAt(jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(joined.Value, "+0x78"), "+0x0"), "+0x0"), "+0x0"); got != card {
			t.Errorf("%s: 44201 names card 0x%X, want 0x%X", name, got, card)
		}
		// No role check: the AI cards have no roles, so the client is not sent 56200.
		for _, m := range p.Collect(300 * time.Millisecond) {
			if m.CRC == jamgroups.QueueWaits && m.ID == 56200 {
				t.Errorf("%s: a role check was asked for on an AI card", name)
			}
		}
	}
}

// cardIDs are the card keys (low 64 bits) a 39802 lists: the Arcade list (+0x78 +0x0), the Quick Play card (+0x18) and the competitive
// list (+0xD0).
func cardIDs(v jamcodec.Message) []uint64 {
	var out []uint64
	body := jamcodec.MessageAt(v, "+0x78")
	for _, name := range []string{"+0x0", "+0xD0"} {
		for _, item := range jamcodec.ListAt(body, name) {
			if m, ok := item.(jamcodec.Message); ok {
				out = append(out, jamcodec.UintAt(m, "+0x0"))
			}
		}
	}
	return append(out, jamcodec.UintAt(jamcodec.MessageAt(body, "+0x18"), "+0x0"))
}
