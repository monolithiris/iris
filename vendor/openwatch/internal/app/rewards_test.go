// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/admin"
	"openwatch/internal/content"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/rewards"
)

func TestRewardActsCreateListRevokeAndEconomyStatusSet(t *testing.T) {
	t.Parallel()

	localDir := t.TempDir()
	srv := &Server{
		lobby: &lobby.Server{
			Content: &content.Content{},
		},
	}
	if err := srv.initRewards(localDir, rewards.ModeSandbox, 1.0); err != nil {
		t.Fatalf("initRewards: %v", err)
	}
	defer srv.closeRewards()

	adm := admin.NewServer(admin.Config{})
	srv.registerRewardActs(adm)
	adm.Describe(rewardActDocs)

	// Verify economy.status defaults.
	status := srv.economyStatusReply()
	if status.Mode != rewards.ModeSandbox || !status.AutoRefill || status.XPMultiplier != 1.0 || status.HappyHour {
		t.Fatalf("unexpected initial economy status: %+v", status)
	}

	// Switch to progression + 2.5x Happy Hour via economy.set.
	updatedAny, err := srv.economySetAct(map[string]string{"mode": "progression", "xp_multiplier": "2.5"})
	if err != nil {
		t.Fatalf("economySetAct: %v", err)
	}
	updated := updatedAny.(economyStatusReply)
	if updated.Mode != rewards.ModeProgression || updated.AutoRefill || updated.XPMultiplier != 2.5 || !updated.HappyHour {
		t.Fatalf("updated economy status = %+v", updated)
	}
	if got := srv.lobby.Content.XPMultiplier(); got != 2.5 {
		t.Fatalf("lobby content XPMultiplier = %v, want 2.5", got)
	}

	// Create a reward code via rewardCodeCreateAct.
	createdAny, err := srv.rewardCodeCreateAct(map[string]string{
		"code":          "launch-2026",
		"label":         "Launch Gift",
		"max_uses":      "5",
		"credits":       "500",
		"comp_points":   "100",
		"league_tokens": "50",
		"boxes":         "Standard:2,4:1",
		"expires_in":    "7d",
	})
	if err != nil {
		t.Fatalf("rewardCodeCreateAct: %v", err)
	}
	created := createdAny.(rewardCodeRow)
	if created.Code != "LAUNCH-2026" || created.Status != "active" || created.Grants.Credits != 500 || created.Grants.Boxes["Standard"] != 2 || created.Grants.Boxes["Lunar New Year"] != 1 {
		t.Fatalf("created row = %+v", created)
	}

	// Verify reward_codes.json persisted to localDir.
	raw, err := os.ReadFile(filepath.Join(localDir, rewardCodesFile))
	if err != nil {
		t.Fatalf("reward_codes.json not written: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("invalid reward_codes.json: %v", err)
	}

	// Revoke the code and confirm economy.status active count drops to 0.
	if _, err := srv.rewardsState().getStore().Revoke("launch-2026"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	after := srv.economyStatusReply()
	if after.CodesTotal != 1 || after.CodesActive != 0 {
		t.Fatalf("after revoke status = %+v, want total=1 active=0", after)
	}
}

func TestRedeemCodeForAccountUpdatesProfileAndPushesToOnlinePlayer(t *testing.T) {
	t.Parallel()

	h := lobbytest.New(t, lobbytest.FindData(t), nil)
	srv := &Server{lobby: h.Server}
	localDir := t.TempDir()
	if err := srv.initRewards(localDir, rewards.ModeProgression, 1.5); err != nil {
		t.Fatalf("initRewards: %v", err)
	}
	defer srv.closeRewards()

	const testUnlock = uint64(0x02500000000003CC)
	if _, err := srv.rewardCodeCreateAct(map[string]string{
		"code":    "APP-REDEEM-1",
		"credits": "300",
		"boxes":   "2",
		"items":   "0x02500000000003CC",
	}); err != nil {
		t.Fatalf("rewardCodeCreateAct: %v", err)
	}

	acct, err := h.Registry.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	beforeCredits := acct.Profile.Credits
	beforeBoxes := acct.Profile.BoxCount(0)

	msg, err := srv.redeemCodeForAccount("Alpha", "app-redeem-1")
	if err != nil {
		t.Fatalf("redeemCodeForAccount: %v", err)
	}
	if msg == "" {
		t.Fatal("expected non-empty confirmation message")
	}

	h.Server.LockState()
	afterCredits := acct.Profile.Credits
	afterBoxes := acct.Profile.BoxCount(0)
	ownsUnlock := h.Server.Content.Collection.Owns(acct.Profile, testUnlock)
	h.Server.UnlockState()

	if afterCredits != beforeCredits+300 {
		t.Fatalf("credits = %d, want %d", afterCredits, beforeCredits+300)
	}
	if afterBoxes != beforeBoxes+2 {
		t.Fatalf("boxes = %d, want %d", afterBoxes, beforeBoxes+2)
	}
	if !ownsUnlock {
		t.Fatal("expected unlock item to be granted")
	}

	// Second redemption by same account must fail with ErrAccountLimitReached.
	if _, err := srv.redeemCodeForAccount("Alpha", "APP-REDEEM-1"); err == nil {
		t.Fatal("expected duplicate redemption to fail")
	}
}

func TestOpenIngestLogDiscardByDefaultAndOpenKeptWhenEnabled(t *testing.T) {
	t.Parallel()

	logDir := t.TempDir()
	// Default (save=false): returns nil log and creates no ingest directory or files.
	discardLog, err := openIngestLog(logDir, false)
	if err != nil {
		t.Fatalf("openIngestLog(false): %v", err)
	}
	if discardLog != nil {
		t.Fatal("expected nil log when save=false")
	}
	if _, err := os.Stat(filepath.Join(logDir, "ingest")); !os.IsNotExist(err) {
		t.Fatalf("expected no ingest directory when save=false, got err=%v", err)
	}

	// Explicit opt-in (save=true): opens daily kept telemetry log under logDir/ingest.
	savedLog, err := openIngestLog(logDir, true)
	if err != nil {
		t.Fatalf("openIngestLog(true): %v", err)
	}
	if savedLog == nil {
		t.Fatal("expected non-nil log when save=true")
	}
	savedLog.Close()
	matches, err := filepath.Glob(filepath.Join(logDir, "ingest", "ingest-*.jsonl"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("expected one daily ingest log file, got %v (err=%v)", matches, err)
	}
}
