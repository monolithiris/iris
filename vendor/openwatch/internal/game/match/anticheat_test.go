// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroptions"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

func TestAntiCheatPauseAFKPerCallClampAndCumulativeBudget(t *testing.T) {
	t.Parallel()
	settings := nodes.AFKSettings{EnableAFK: true, InActiveCombat: true, HasIdleTimeout: true, IdleTimeout: 45}

	t.Run("per-call duration clamped to 30s", func(t *testing.T) {
		m, p, _ := afkTracker(settings, 1)
		m.stepAFKAt(0)
		// Malicious single huge PauseAFK(500s) must clamp to 30s.
		m.PauseAFK(p, 500)
		for at := 1.0; at <= 70; at++ {
			m.stepAFKAt(at)
		}
		if p.afk.booted {
			t.Fatalf("player booted too early at 70s (30s pause + 40s idle < 45s)")
		}
		for at := 71.0; at <= 76; at++ {
			m.stepAFKAt(at)
		}
		if !p.afk.booted {
			t.Fatalf("player with single PauseAFK(500) was not booted by 76s; used=%.1f until=%.1f",
				m.afkClientPauseUsed(p), p.afk.clientPauseUntil)
		}
	})

	t.Run("spamming 21627 cannot bypass AFK past 90s cumulative budget", func(t *testing.T) {
		m, p, _ := afkTracker(settings, 1)
		m.stepAFKAt(0)
		// Spam PauseAFK(20) every 15s indefinitely.
		for at := 1.0; at <= 150; at++ {
			if int(at)%15 == 1 {
				m.PauseAFK(p, 20)
			}
			m.stepAFKAt(at)
			if at == 89 && p.afk.booted {
				t.Fatalf("legitimate pause booted before 90s budget elapsed at t=%.0f", at)
			}
		}
		if !p.afk.booted {
			t.Fatalf("spamming PauseAFK(20) bypassed AFK for 150s; used=%.1f lastIdle=%.1f",
				m.afkClientPauseUsed(p), p.afk.lastIdle)
		}
		if used := m.afkClientPauseUsed(p); used < afkPauseBudgetSecs-0.01 || used > afkPauseBudgetSecs+0.01 {
			t.Fatalf("cumulative pause credit used = %.2f, want %.2f", used, afkPauseBudgetSecs)
		}
	})

	t.Run("mode pause does not burn client budget and rejoin keeps used budget", func(t *testing.T) {
		m, p, _ := afkTracker(settings, 1)
		m.phase = combat.PhaseAssemble // modePaused = true
		m.stepAFKAt(0)
		m.PauseAFK(p, 30)
		for at := 1.0; at <= 30; at++ {
			m.stepAFKAt(at)
		}
		if used := m.afkClientPauseUsed(p); used != 0 {
			t.Fatalf("modePaused consumed %.2f s of client pause budget, want 0", used)
		}
		// Now play and burn the full 90s budget.
		m.phase = combat.PhasePlaying
		for at := 31.0; at <= 135; at++ {
			if int(at)%10 == 1 {
				m.PauseAFK(p, 15)
			}
			m.stepAFKAt(at)
		}
		if used := m.afkClientPauseUsed(p); used < afkPauseBudgetSecs-0.01 {
			t.Fatalf("expected budget exhausted, got %.2f", used)
		}
		// A rejoined Player with the same account inherits the exhausted budget.
		rejoined := &Player{m: m, name: "Rejoined", account: p.account, spawned: true, out: &testBox{}}
		m.players = append(m.players, rejoined)
		m.PauseAFK(rejoined, 30)
		if rejoined.afk.clientPauseUntil != 0 {
			t.Fatalf("rejoined player got fresh PauseAFK credit until %.1f", rejoined.afk.clientPauseUntil)
		}
	})
}

func TestAntiCheatChangeSettingRateLimitAndKeyCap(t *testing.T) {
	t.Parallel()
	m := &Match{deps: &Deps{Log: quiet{}}}
	p := &Player{m: m, name: "SettingsSpammer", account: 10}
	m.players = []*Player{p}

	// Burst of 64 distinct keys at t=0 must all succeed (zero FP on initial join sync).
	for i := range settingBurst {
		m.ChangeSetting(p, jamcodec.Message{"+0x80": uint32(1000 + i), "+0x78": uint64(i + 1)})
	}
	if len(p.settings) != settingBurst {
		t.Fatalf("initial burst stored %d keys, want %d", len(p.settings), settingBurst)
	}

	// Next call at same timestamp must be rate-limited.
	m.ChangeSetting(p, jamcodec.Message{"+0x80": uint32(9999), "+0x78": uint64(42)})
	if _, ok := p.settings[9999]; ok {
		t.Fatal("65th ChangeSetting at t=0 bypassed rate limit")
	}

	// Advance time to refill and fill up to maxSavedSettings (256) unique keys.
	key := uint32(2000)
	for len(p.settings) < maxSavedSettings {
		m.now += 1.0 // refills 20 tokens
		for range 20 {
			if len(p.settings) >= maxSavedSettings {
				break
			}
			m.ChangeSetting(p, jamcodec.Message{"+0x80": key, "+0x78": uint64(1)})
			key++
		}
	}
	if len(p.settings) != maxSavedSettings {
		t.Fatalf("stored %d keys, want %d", len(p.settings), maxSavedSettings)
	}

	// Adding a brand-new key past maxSavedSettings must be rejected.
	m.now += 5.0
	m.ChangeSetting(p, jamcodec.Message{"+0x80": uint32(999999), "+0x78": uint64(7)})
	if _, ok := p.settings[999999]; ok {
		t.Fatalf("new setting key past cap %d was accepted", maxSavedSettings)
	}

	// Updating an existing key at the cap must still succeed.
	m.ChangeSetting(p, jamcodec.Message{"+0x80": uint32(1000), "+0x78": uint64(777)})
	if p.settings[1000] != 777 {
		t.Fatalf("updating existing setting at cap failed: got %d, want 777", p.settings[1000])
	}
}

func TestAntiCheatHeroOptionsRateLimitAndEntryCap(t *testing.T) {
	t.Parallel()
	table := &heroptions.Table{Heroes: map[uint64]map[int]heroptions.Option{0: {10: {}}}}
	m := &Match{deps: &Deps{Log: quiet{}, HeroOptions: table}}
	p := &Player{m: m, name: "OptionsSpammer", account: 20}
	m.players = []*Player{p}

	// 1. Entry cap: a single 21604 payload with 300 entries must be bounded to maxHeroOptions (128).
	items := make([]any, 300)
	for i := range items {
		hero := uint64(1 + i/50)
		if table.Heroes[hero] == nil {
			table.Heroes[hero] = map[int]heroptions.Option{}
		}
		table.Heroes[hero][100+i] = heroptions.Option{}
		items[i] = jamcodec.Message{
			"+0x0":  uint64(1 + i/50),
			"+0x8":  uint64(100 + i),
			"+0x10": uint64(1),
		}
	}
	m.HeroOptions(p, jamcodec.Message{"+0x90": true, "+0x91": true, "+0x78": items})
	if got := p.heroOptions.count(); got != maxHeroOptions {
		t.Fatalf("hero options stored %d entries, want cap %d", got, maxHeroOptions)
	}

	// 2. Rate limit: remaining 31 burst calls at t=0 succeed, 33rd is dropped.
	for i := 1; i < heroOptionsBurst; i++ {
		m.HeroOptions(p, jamcodec.Message{"+0x90": true, "+0x91": true, "+0x78": []any{
			jamcodec.Message{"+0x0": uint64(0), "+0x8": uint64(10), "+0x10": uint64(i)},
		}})
	}
	if p.heroOptions[0][10] != uint64(heroOptionsBurst-1) {
		t.Fatalf("burst HeroOptions did not apply: got %d", p.heroOptions[0][10])
	}
	m.HeroOptions(p, jamcodec.Message{"+0x90": true, "+0x91": true, "+0x78": []any{
		jamcodec.Message{"+0x0": uint64(0), "+0x8": uint64(10), "+0x10": uint64(9999)},
	}})
	if p.heroOptions[0][10] == 9999 {
		t.Fatal("HeroOptions past burst at t=0 bypassed rate limit")
	}

	// Advancing by 0.25s refills >1 token at 5/sec -> next update succeeds.
	m.now += 0.25
	m.HeroOptions(p, jamcodec.Message{"+0x90": true, "+0x91": true, "+0x78": []any{
		jamcodec.Message{"+0x0": uint64(0), "+0x8": uint64(10), "+0x10": uint64(9999)},
	}})
	if p.heroOptions[0][10] != 9999 {
		t.Fatal("HeroOptions did not recover after token refill")
	}

	// 3. A multi-message list whose middle chunk is rate-limited must be discarded, not partially applied.
	m.now += 0.25
	m.HeroOptions(p, jamcodec.Message{"+0x90": true, "+0x91": false, "+0x78": []any{
		jamcodec.Message{"+0x0": uint64(0), "+0x8": uint64(10), "+0x10": uint64(7777)},
	}})
	// Second message arrives at the same timestamp with 0 tokens left -> dropped and clears nextOptions.
	m.HeroOptions(p, jamcodec.Message{"+0x90": false, "+0x91": false, "+0x78": []any{
		jamcodec.Message{"+0x0": uint64(0), "+0x8": uint64(10), "+0x10": uint64(8888)},
	}})
	m.now += 1.0
	m.HeroOptions(p, jamcodec.Message{"+0x90": false, "+0x91": true, "+0x78": []any{
		jamcodec.Message{"+0x0": uint64(0), "+0x8": uint64(10), "+0x10": uint64(6666)},
	}})
	if p.heroOptions[0][10] != 9999 {
		t.Fatalf("partial hero options list was applied after dropped chunk: got %d, want 9999", p.heroOptions[0][10])
	}
}

func TestAntiCheatSaveCameraRateLimitDedupeAndCap(t *testing.T) {
	t.Parallel()
	m := &Match{
		deps: &Deps{Log: quiet{}},
		maps: catalog.GameMap{MapGUID: guidname.MapKingsRow},
	}
	makeSpec := func(account uint64, name string) *Player {
		cmd := commands.Command{Frame: 100, Yaw: 1000, Pitch: 200}
		p := &Player{
			m:           m,
			identity:    identity{account: account, name: name},
			team:        gamehost.SpectatorTeam,
			cameraKnown: true,
			cameraAt:    [3]float64{1, 2, 3},
			lastCommand: &cmd,
			out:         &testBox{},
		}
		m.players = append(m.players, p)
		return p
	}
	spec := makeSpec(101, "Spec1")

	// Burst of 10 saves on the same index deduplicates into a single pending camera save.
	for i := range saveCameraBurst {
		spec.cameraAt = [3]float64{float64(i), 2, 3}
		m.SaveCamera(spec, jamcodec.Message{"+0x78": uint64(2), "+0x7c": float64(50 + i)})
	}
	if len(m.cameraSaves) != 1 {
		t.Fatalf("duplicate saves for same (account, index) produced %d entries, want 1", len(m.cameraSaves))
	}
	if m.cameraSaves[0].Camera.FOV != float64(50+saveCameraBurst-1) {
		t.Fatalf("deduplicated save did not keep latest FOV: got %v", m.cameraSaves[0].Camera.FOV)
	}

	// 11th save at same timestamp must be rate-limited.
	m.SaveCamera(spec, jamcodec.Message{"+0x78": uint64(3), "+0x7c": 70.0})
	if len(m.cameraSaves) != 1 {
		t.Fatalf("11th SaveCamera at t=0 bypassed rate limit: cameraSaves=%d", len(m.cameraSaves))
	}

	// Across many spectators saving all 10 bookmark indices, pending cameraSaves caps at maxCameraSaves (64).
	for acct := uint64(200); acct < 210; acct++ {
		sp := makeSpec(acct, "SpecN")
		for idx := 0; idx <= maxBookmark; idx++ {
			m.SaveCamera(sp, jamcodec.Message{"+0x78": uint64(idx), "+0x7c": 70.0})
		}
	}
	saves := m.TakeCameraSaves()
	if len(saves) != maxCameraSaves {
		t.Fatalf("pending camera saves = %d, want cap %d", len(saves), maxCameraSaves)
	}
}

func TestAntiCheatGameMessageFallbackRateLimit(t *testing.T) {
	t.Parallel()
	m := &Match{deps: &Deps{Log: quiet{}}}
	p := &Player{m: m, identity: identity{account: 30, name: "MsgFlood"}, entity: 0xA0000100}
	m.players = []*Player{p}

	// Flood an unhandled/unlisted 21616 game message ID.
	msg := jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": uint64(p.entity)},
		"+0x80": []byte{},
		"+0xA8": uint64(0x0240000000009999),
		"+0xB0": uint64(0),
	}
	for range gameMessageBurst + 50 {
		m.GameMessage(p, msg, 10.0)
	}
	if p.refused.total != gameMessageBurst {
		t.Fatalf("unhandled GameMessage reached refusedReason %d times at t=10s, want burst cap %d",
			p.refused.total, gameMessageBurst)
	}

	// After 1 second at 30/sec refill, 30 more messages pass (total = burst + 30).
	for range 40 {
		m.GameMessage(p, msg, 11.0)
	}
	if p.refused.total != gameMessageBurst+30 {
		t.Fatalf("after 1s refill refused.total = %d, want %d", p.refused.total, gameMessageBurst+30)
	}
	var _ server.Player = p
}
