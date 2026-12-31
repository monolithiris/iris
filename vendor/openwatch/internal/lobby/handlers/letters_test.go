// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"strings"
	"testing"
	"time"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// A player with a letter gets it in 43000 with its login, before the login popups; an OK that names another letter
// changes nothing, the letter's own OK (43100) removes it from the profile, and the next login sends an empty list.
func TestALetterComesAtEachLoginUntilItsOK(t *testing.T) {
	old := menuWait
	menuWait = func(ctx context.Context, d time.Duration) bool {
		if d == offlineRefresh {
			<-ctx.Done()
			return false
		}
		return ctx.Err() == nil
	}
	t.Cleanup(func() { menuWait = old })
	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		Register(s, mm)
	}, lobby.Settings{})
	account, err := h.Registry.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	id, err := account.Profile.AddLetter(2, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	letters := func(c *lobbytest.Client) []any {
		for _, got := range c.Collect(time.Second) {
			if got.CRC == jamgroups.Letters && got.ID == 43000 {
				return jamcodec.ListAt(got.Value, "+0x78")
			}
		}
		t.Fatal("no 43000 at the login")
		return nil
	}
	a := h.Login("Alpha")
	list := letters(a)
	if len(list) != 1 {
		t.Fatalf("43000 at the login: %v, want the letter", list)
	}
	letter := list[0].(jamcodec.Message)
	sentID, _ := jamcodec.Uint(jamcodec.ListAt(jamcodec.MessageAt(letter, "+0x0"), "+0x0")[0])
	if sentID != id || jamcodec.UintAt(letter, "+0x10") != 0x0570000000000002 {
		t.Fatalf("the letter sent: %v, want id %d and 0EB 0x0570000000000002", letter, id)
	}
	unread := func() int {
		h.Server.LockState()
		defer h.Server.UnlockState()
		return len(account.Profile.Letters)
	}
	ok := func(id uint64) jamcodec.Message {
		return jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id, uint64(0)}}, "+0x88": uint64(0x0570000000000002)}
	}
	a.Send(jamgroups.LettersOut, 43100, ok(id+1))
	testutil.WaitFor(t, "the OK of another letter logged", func() bool { return strings.Contains(h.Log.Text(), "not in the profile, ignored") })
	if unread() != 1 {
		t.Fatal("the OK of another letter removed it")
	}
	a.Send(jamgroups.LettersOut, 43100, ok(id))
	testutil.WaitFor(t, "the letter read", func() bool { return unread() == 0 })
	a.Close()
	if list := letters(h.Login("Alpha")); len(list) != 0 {
		t.Fatalf("43000 at the next login: %v, want none", list)
	}
}
