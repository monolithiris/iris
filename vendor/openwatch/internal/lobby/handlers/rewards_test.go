// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"strings"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/rewards"
)

const noticeGroupCRC uint32 = 0x5F8C3ADD

func TestOpenBoxRespectsEconomyAutoRefillMode(t *testing.T) {
	const boxID = uint64(9001)

	openOnce := func(t *testing.T, autoRefill bool) int {
		t.Helper()
		f := newFixture(t, matchmaker.Settings{})
		clearHooks := handlers.SetRewardsHooks(f.h.Server, handlers.RewardsHooks{
			AutoRefill: func() bool { return autoRefill },
		})
		defer clearHooks()

		acct, err := f.h.Registry.Get("Alpha")
		if err != nil {
			t.Fatal(err)
		}
		acct.Profile.LootBoxes = []catalog.Box{{ID: int(boxID), Type: 0, Name: "Standard"}}
		acct.Profile.NextBoxID = int(boxID) + 1
		if err := acct.Save(); err != nil {
			t.Fatal(err)
		}

		a := f.login("Alpha")
		a.Send(jamgroups.ProgressionOut, 24201, jamcodec.Message{
			"+0x78": jamcodec.Message{"+0x0": []any{boxID}},
		})
		a.Expect(jamgroups.ProgressionIn, 24305)
		a.Expect(jamgroups.ProgressionIn, 24307)
		a.Flush()

		f.h.Server.LockState()
		remaining := len(a.account.Profile.LootBoxes)
		f.h.Server.UnlockState()
		return remaining
	}

	if got := openOnce(t, true); got < 5 {
		t.Fatalf("sandbox mode remaining boxes = %d, want auto-refill (>= 5)", got)
	}
	if got := openOnce(t, false); got != 0 {
		t.Fatalf("progression mode remaining boxes = %d, want 0 (no auto-refill)", got)
	}
}

func TestRedeemChatCommandWorksForNonAdminAndPushesAllUpdates(t *testing.T) {
	const testUnlock = uint64(0x02500000000003CC)

	f := newFixture(t, matchmaker.Settings{})
	// Non-admin player (ChatCommands always denies) and no game server required.
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return false }
	f.h.Server.Game = nil

	store, err := rewards.Open("")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	if _, err := store.Create(rewards.RewardCode{
		Code:  "WELCOME-2026",
		Label: "Welcome gift",
		Grants: rewards.Grants{
			Credits:      500,
			CompPoints:   150,
			LeagueTokens: 25,
			Boxes:        map[uint32]int{0: 2},
			Items:        []uint64{testUnlock},
		},
	}); err != nil {
		t.Fatal(err)
	}
	clearHooks := handlers.SetRewardsHooks(f.h.Server, handlers.RewardsHooks{
		RedeemCode: func(account, code string) (rewards.Grants, error) {
			return store.Redeem(account, code, now)
		},
		RollbackRedeem: func(account, code string) {
			_ = store.RollbackRedeem(account, code)
		},
	})
	defer clearHooks()

	a := f.login("Alpha")
	b := f.login("Bravo")
	a.Flush()
	b.Flush()

	f.h.Server.LockState()
	beforeCredits := a.account.Profile.Credits
	beforeComp := a.account.Profile.CompPoints
	beforeTokens := a.account.Profile.LeagueTokens
	beforeBoxes := a.account.Profile.BoxCount(0)
	f.h.Server.UnlockState()

	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{
		"+0x78": jamcodec.Message{},
		"+0x90": ".redeem welcome-2026",
	})

	// Expect immediate live profile updates, yellow banner (42402), and chat reply (20400).
	var (
		gotBoxes   bool
		gotCredits int64
		gotComp    int64
		gotTokens  int64
		gotUnlock  bool
		gotNotice  string
		gotReply   string
	)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && (gotNotice == "" || gotReply == "") {
		m, ok := a.Next(time.Until(deadline))
		if !ok {
			t.Fatalf("timed out waiting for .redeem updates (notice=%q reply=%q)", gotNotice, gotReply)
		}
		switch {
		case m.CRC == jamgroups.ProgressionIn && m.ID == 24302:
			gotBoxes = true
		case m.CRC == jamgroups.ProgressionIn && m.ID == 24307:
			gotCredits, _ = jamcodec.Int(m.Value["+0x78"])
		case m.CRC == jamgroups.ProgressionIn && m.ID == 24308:
			gotComp, _ = jamcodec.Int(m.Value["+0x78"])
		case m.CRC == jamgroups.ProgressionIn && m.ID == 24309:
			gotTokens, _ = jamcodec.Int(m.Value["+0x78"])
		case m.CRC == jamgroups.HeroCatalog && m.ID == 24901:
			if jamcodec.UintAt(m.Value, "+0x80") == testUnlock {
				gotUnlock = true
			}
		case m.CRC == noticeGroupCRC && m.ID == lobby.NoticeMessage:
			gotNotice = jamcodec.StringAt(m.Value, "+0x78")
		case m.CRC == jamgroups.ChatIn && m.ID == 20400:
			gotReply = serverChatText(t, m.Value)
		}
	}

	if !gotBoxes {
		t.Error("missing 24302 boxes update after .redeem")
	}
	if gotCredits != int64(beforeCredits+500) {
		t.Errorf("24307 credits = %d, want %d", gotCredits, beforeCredits+500)
	}
	if gotComp != int64(beforeComp+150) {
		t.Errorf("24308 comp points = %d, want %d", gotComp, beforeComp+150)
	}
	if gotTokens != int64(beforeTokens+25) {
		t.Errorf("24309 league tokens = %d, want %d", gotTokens, beforeTokens+25)
	}
	if !gotUnlock {
		t.Error("missing 24901 item unlock announcement after .redeem")
	}
	if !strings.Contains(gotNotice, "+500 credits") || !strings.Contains(gotNotice, "+2 Standard boxes") {
		t.Errorf("42402 banner = %q, want grant summary", gotNotice)
	}
	if gotReply != gotNotice {
		t.Errorf("20400 reply = %q, want match with 42402 banner %q", gotReply, gotNotice)
	}

	// Persisted to disk.
	saved, err := accounts.LoadOrCreate(a.account.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if saved.BoxCount(0) != beforeBoxes+2 || saved.Credits != beforeCredits+500 {
		t.Fatalf("saved profile boxes=%d credits=%d, want %d/%d", saved.BoxCount(0), saved.Credits, beforeBoxes+2, beforeCredits+500)
	}

	// Code was never broadcast to Bravo in General chat and never echoed in server logs.
	for _, m := range b.Flush() {
		if m.CRC == jamgroups.ChatIn && m.ID == 20400 {
			t.Fatalf("other player received chat message for .redeem: %v", m.Value)
		}
	}
	if strings.Contains(strings.ToLower(f.h.Log.Text()), "welcome-2026") {
		t.Fatalf("raw reward code appeared in server log:\n%s", f.h.Log.Text())
	}
}

func TestRedeemFailedGuessesAreRateLimitedAndNeverLogged(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	store, err := rewards.Open("")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	clearHooks := handlers.SetRewardsHooks(f.h.Server, handlers.RewardsHooks{
		RedeemCode: func(account, code string) (rewards.Grants, error) {
			return store.Redeem(account, code, now)
		},
	})
	defer clearHooks()

	a := f.login("Alpha")
	a.Flush()

	const secretGuess = "TOPSECRET-FAILED-GUESS-999"
	for range rewards.DefaultMaxFailedAttempts {
		a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{
			"+0x78": jamcodec.Message{},
			"+0x90": ".redeem " + secretGuess,
		})
		reply := serverChatText(t, a.Expect(jamgroups.ChatIn, 20400).Value)
		if !strings.Contains(strings.ToLower(reply), "not found") {
			t.Fatalf("failed guess reply = %q, want not-found refusal", reply)
		}
	}

	// Next attempt must be rate-limited.
	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{
		"+0x78": jamcodec.Message{},
		"+0x90": ".redeem ANOTHER-TRY",
	})
	reply := serverChatText(t, a.Expect(jamgroups.ChatIn, 20400).Value)
	if !strings.Contains(strings.ToLower(reply), "too many failed") {
		t.Fatalf("rate-limited reply = %q, want rate limit notice", reply)
	}

	// Neither secret guess string may appear in logs.
	logs := f.h.Log.Text()
	if strings.Contains(logs, secretGuess) || strings.Contains(logs, "ANOTHER-TRY") {
		t.Fatalf("failed guess leaked into server log:\n%s", logs)
	}
}
