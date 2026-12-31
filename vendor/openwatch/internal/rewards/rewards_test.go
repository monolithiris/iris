// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rewards

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestEconomyConfigNormalizationAndHelpers(t *testing.T) {
	t.Parallel()

	def := DefaultEconomyConfig()
	if def.Mode != ModeSandbox || !def.AutoRefill() || def.HappyHour() || def.XPMultiplier != 1.0 {
		t.Fatalf("unexpected defaults: %+v", def)
	}

	if m, err := NormalizeMode(""); err != nil || m != ModeSandbox {
		t.Fatalf("NormalizeMode(\"\") = (%q, %v)", m, err)
	}
	if m, err := NormalizeMode(" PROGRESSION "); err != nil || m != ModeProgression {
		t.Fatalf("NormalizeMode(\"PROGRESSION\") = (%q, %v)", m, err)
	}
	if _, err := NormalizeMode("commercial"); err == nil {
		t.Fatal("expected invalid mode to fail")
	}

	for _, tc := range []struct {
		in, want float64
	}{
		{0, 1.0},
		{math.NaN(), 1.0},
		{-2.0, 0.5},
		{0.2, 0.5},
		{0.5, 0.5},
		{1.0, 1.0},
		{2.5, 2.5},
		{10.0, 10.0},
		{99.0, 10.0},
		{math.Inf(1), 10.0},
		{math.Inf(-1), 0.5},
	} {
		if got := ClampXPMultiplier(tc.in); got != tc.want {
			t.Errorf("ClampXPMultiplier(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}

	prog := EconomyConfig{
		Mode:           ModeProgression,
		XPMultiplier:   2.0,
		StarterCredits: 250,
		StarterBoxes:   map[uint32]int{0: 3},
	}.Normalized()
	if prog.AutoRefill() {
		t.Error("progression mode must disable auto-refill")
	}
	if !prog.HappyHour() {
		t.Error("xp_multiplier > 1.0 must enable Happy Hour")
	}
	if !prog.HasStarterOverrides() {
		t.Error("expected starter overrides to be detected")
	}
}

func TestStoreCreateListRevokeAndPersistence(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "local", "reward_codes.json")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open missing file: %v", err)
	}

	exp := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	created, err := s.Create(RewardCode{
		Code:      " winter-2026 ",
		Label:     "Winter Welcome",
		MaxUses:   10,
		ExpiresAt: &exp,
		Grants: Grants{
			Credits:      500,
			CompPoints:   100,
			LeagueTokens: 50,
			Boxes:        map[uint32]int{0: 2, 3: 1},
			Items:        []uint64{0x02500000000003CC},
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Code != "WINTER-2026" {
		t.Fatalf("normalized code = %q, want WINTER-2026", created.Code)
	}
	if created.PerAccountLimit != 1 {
		t.Fatalf("default PerAccountLimit = %d, want 1", created.PerAccountLimit)
	}

	// Duplicate rejected case-insensitively.
	if _, err := s.Create(RewardCode{Code: "winter-2026", Grants: Grants{Credits: 10}}); !errors.Is(err, ErrCodeExists) {
		t.Fatalf("duplicate create = %v, want ErrCodeExists", err)
	}

	// Invalid code & empty grants rejected.
	if _, err := s.Create(RewardCode{Code: "bad code!", Grants: Grants{Credits: 10}}); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("invalid code = %v, want ErrInvalidCode", err)
	}
	if _, err := s.Create(RewardCode{Code: "EMPTY-GRANT"}); !errors.Is(err, ErrInvalidGrants) {
		t.Fatalf("empty grant = %v, want ErrInvalidGrants", err)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("file mode = %04o, want 0600", perm)
		}
	}

	// Re-open from disk and verify round-trip.
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("re-open: %v", err)
	}
	list := s2.List()
	if len(list) != 1 || list[0].Code != "WINTER-2026" || list[0].Grants.Credits != 500 || list[0].Grants.Boxes[3] != 1 {
		t.Fatalf("reloaded list = %+v", list)
	}

	revoked, err := s2.Revoke("winter-2026")
	if err != nil || !revoked.Revoked {
		t.Fatalf("Revoke = (%+v, %v)", revoked, err)
	}
	if _, err := s2.Revoke("DOES-NOT-EXIST"); !errors.Is(err, ErrCodeNotFound) {
		t.Fatalf("Revoke unknown = %v, want ErrCodeNotFound", err)
	}
}

func TestStoreRedeemLimitsExpiryRevokeAndRollback(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "reward_codes.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	exp := now.Add(time.Hour)

	if _, err := s.Create(RewardCode{
		Code:            "SUMMER-GIFT",
		MaxUses:         2,
		PerAccountLimit: 1,
		ExpiresAt:       &exp,
		Grants:          Grants{Credits: 250, Boxes: map[uint32]int{1: 2}},
	}); err != nil {
		t.Fatal(err)
	}

	// First account succeeds (case-insensitive code and account name).
	g, err := s.Redeem("Alice", "summer-gift", now)
	if err != nil {
		t.Fatalf("Alice redeem: %v", err)
	}
	if g.Credits != 250 || g.Boxes[1] != 2 {
		t.Fatalf("unexpected grants: %+v", g)
	}

	// Same account with different casing hits per-account limit.
	if _, err := s.Redeem("ALICE", "SUMMER-GIFT", now); !errors.Is(err, ErrAccountLimitReached) {
		t.Fatalf("repeat redeem = %v, want ErrAccountLimitReached", err)
	}

	// Second account succeeds, reaching MaxUses = 2.
	if _, err := s.Redeem("Bob", "SUMMER-GIFT", now); err != nil {
		t.Fatalf("Bob redeem: %v", err)
	}

	// Third account hits global max uses.
	if _, err := s.Redeem("Carol", "SUMMER-GIFT", now); !errors.Is(err, ErrCodeLimitReached) {
		t.Fatalf("third redeem = %v, want ErrCodeLimitReached", err)
	}

	// Rollback frees Bob's use so Carol can redeem.
	if err := s.RollbackRedeem("Bob", "SUMMER-GIFT"); err != nil {
		t.Fatalf("RollbackRedeem: %v", err)
	}
	if _, err := s.Redeem("Carol", "SUMMER-GIFT", now); err != nil {
		t.Fatalf("Carol redeem after rollback: %v", err)
	}

	// Expiry check.
	if _, err := s.Create(RewardCode{
		Code:      "SHORT-LIVED",
		ExpiresAt: &exp,
		Grants:    Grants{Credits: 100},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Redeem("Dave", "SHORT-LIVED", exp); !errors.Is(err, ErrCodeExpired) {
		t.Fatalf("expired redeem = %v, want ErrCodeExpired", err)
	}

	// Revoked check.
	if _, err := s.Create(RewardCode{
		Code:   "REVOKABLE",
		Grants: Grants{Credits: 100},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Revoke("REVOKABLE"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Redeem("Dave", "REVOKABLE", now); !errors.Is(err, ErrCodeRevoked) {
		t.Fatalf("revoked redeem = %v, want ErrCodeRevoked", err)
	}
}

func TestStoreRateLimitsFailedRedemptionsPerAccount(t *testing.T) {
	t.Parallel()

	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(RewardCode{
		Code:   "VALID-CODE",
		Grants: Grants{Credits: 500},
	}); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	for i := range DefaultMaxFailedAttempts {
		if _, err := s.Redeem("Eve", "WRONG-GUESS", now.Add(time.Duration(i)*time.Second)); !errors.Is(err, ErrCodeNotFound) {
			t.Fatalf("attempt %d = %v, want ErrCodeNotFound", i+1, err)
		}
	}

	// 6th attempt within the 1-minute window is rate-limited even for a valid code.
	if _, err := s.Redeem("Eve", "VALID-CODE", now.Add(30*time.Second)); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("rate-limited attempt = %v, want ErrRateLimited", err)
	}

	// Another account is unaffected.
	if _, err := s.Redeem("Frank", "VALID-CODE", now.Add(30*time.Second)); err != nil {
		t.Fatalf("Frank unaffected redeem = %v", err)
	}

	// Once the window expires, Eve can redeem again.
	if _, err := s.Redeem("Eve", "VALID-CODE", now.Add(DefaultRateLimitWindow+10*time.Second)); err != nil {
		t.Fatalf("Eve after window = %v", err)
	}
}

func TestStoreConcurrentRedeemRespectsMaxUses(t *testing.T) {
	t.Parallel()

	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(RewardCode{
		Code:            "RACE-TEST",
		MaxUses:         3,
		PerAccountLimit: 1,
		Grants:          Grants{Credits: 100},
	}); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	var wg sync.WaitGroup
	var mu sync.Mutex
	succeeded := 0
	for i := range 20 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			acct := "player-" + string(rune('a'+idx))
			if _, err := s.Redeem(acct, "RACE-TEST", now); err == nil {
				mu.Lock()
				succeeded++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if succeeded != 3 {
		t.Fatalf("concurrent redemptions succeeded = %d, want 3", succeeded)
	}
}

func TestGrantsSummary(t *testing.T) {
	t.Parallel()

	g := Grants{
		Credits:      500,
		CompPoints:   150,
		LeagueTokens: 25,
		Boxes:        map[uint32]int{0: 1, 4: 3},
		Items:        []uint64{0x02500000000003CC, 0x02500000000003CD},
	}
	boxNames := map[uint32]string{0: "Standard", 4: "Lunar New Year"}
	got := g.Summary(func(id uint32) string { return boxNames[id] })
	want := "+500 credits, +150 competitive points, +25 league tokens, +1 Standard box, +3 Lunar New Year boxes, +2 items"
	if got != want {
		t.Fatalf("Summary = %q, want %q", got, want)
	}
}
