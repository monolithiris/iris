// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/lobby/lobbytest"
)

func BenchmarkEquippedHeroSkin(b *testing.B) {
	h := lobbytest.New(b, "", nil)
	account, err := h.Registry.Get("Player")
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = h.Server.Content.Collection.Skin(account.Profile, guidname.HeroSoldier76)
	}
}

func BenchmarkHandoffAppearance(b *testing.B) {
	h := lobbytest.New(b, "", nil)
	account, err := h.Registry.Get("Player")
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		h.Server.PlayerSkins(account)
		h.Server.Content.Collection.Intros(account.Profile)
	}
}

func TestUnrankedTop500LookupDoesNotOpenUnrelatedProfiles(t *testing.T) {
	t.Parallel()
	h := lobbytest.New(t, "", nil)
	path := filepath.Join(h.Dir, "profiles", "Unrelated.json")
	const malformed = "{"
	if err := os.WriteFile(path, []byte(malformed), 0o600); err != nil {
		t.Fatal(err)
	}
	account, err := h.Registry.Get("Unranked")
	if err != nil {
		t.Fatal(err)
	}
	h.Server.LockState()
	places := h.Server.Content.Ranked.Places(account.Profile)
	h.Server.UnlockState()
	if len(places) != 0 {
		t.Fatalf("unranked profile has leaderboard places: %v", places)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != malformed {
		t.Fatalf("unranked Top 500 lookup changed an unrelated profile to %d bytes: %v", len(data), err)
	}
}

func TestEligibleTop500LookupStillRanksThePlayer(t *testing.T) {
	t.Parallel()
	h := lobbytest.New(t, "", nil)
	ranked := h.Server.Content.Ranked
	newSupport := func(name string, rating int) *accounts.Account {
		t.Helper()
		account, err := h.Registry.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		account.Profile.RatedSeason = ranked.Current().Number
		account.Profile.Ratings["support"] = rating
		account.Profile.Matches["support"] = ranked.TopMatchesOf("support")
		return account
	}
	h.Server.LockState()
	defer h.Server.UnlockState()
	first := newSupport("First", 4000)
	second := newSupport("Second", 3500)
	if places := ranked.Places(first.Profile); len(places) != 1 || places["support"] != 1 {
		t.Errorf("first profile places = %v, want first for support", places)
	}
	if places := ranked.Places(second.Profile); len(places) != 1 || places["support"] != 2 {
		t.Errorf("second profile places = %v, want second for support", places)
	}
}

func BenchmarkUnrankedTop500Places(b *testing.B) {
	h := lobbytest.New(b, "", nil)
	for i := range 256 {
		path := filepath.Join(h.Dir, "profiles", fmt.Sprintf("Player%d.json", i))
		if err := os.WriteFile(path, []byte(`{"unlocks_reset_v2": true}`), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	account, err := h.Registry.Get("Unranked")
	if err != nil {
		b.Fatal(err)
	}
	h.Server.LockState()
	defer h.Server.UnlockState()
	h.Server.LeaderboardPlayers()
	b.ReportAllocs()
	for b.Loop() {
		h.Server.Content.Ranked.Places(account.Profile)
	}
}
