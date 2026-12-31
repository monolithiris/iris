// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
)

// A player silenced at its login gets the silence flag (20811, the client's silence popup) and the silence slot of its
// restriction table (the client's silence box) with the login, and the reason of its silence in a line of the server's
// own once its menu is up; the box carries the sentence, so no line repeats it. One that is not silenced gets the flag
// off, an empty table and no line. The menu's waits pass at once here, and the presence refresh after them waits for
// the end of the session.
func TestASilencedPlayerIsToldAtItsLogin(t *testing.T) {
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
	silenced, err := h.Registry.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	silenced.Profile.SilencedUntil, silenced.Profile.SilenceReason = accounts.Forever, "spam"
	for name, want := range map[string]string{"Alpha": "Reason for your silence: spam", "Bravo": ""} {
		var lines []string
		var slots []any
		flag, flagged := false, false
		for _, got := range h.Login(name).Collect(time.Second) {
			channel := jamcodec.MessageAt(got.Value, "+0x78")
			if got.CRC == jamgroups.ChatIn && got.ID == 20400 && jamcodec.UintAt(channel, "+0x10") == services.ChannelSystem {
				lines = append(lines, jamcodec.StringAt(got.Value, "+0x100"))
			}
			if got.CRC == jamgroups.Lobby && got.ID == 20811 {
				flag, flagged = jamcodec.BoolAt(jamcodec.MessageAt(jamcodec.MessageAt(got.Value, "+0x78"), "+0x0"), "+0x8"), true
			}
			if got.CRC == jamgroups.Restrictions && got.ID == 41604 {
				slots = jamcodec.ListAt(got.Value, "+0x78")
			}
		}
		if !flagged || flag != (want != "") {
			t.Errorf("%s: silence flag (20811 +0x80) sent %v, on %v", name, flagged, flag)
		}
		if want == "" {
			if len(lines) != 0 || len(slots) != 0 {
				t.Errorf("%s: lines %q, restrictions %v, want none", name, lines, slots)
			}
			continue
		}
		if len(lines) != 1 || lines[0] != want {
			t.Errorf("%s: lines %q, want %q alone", name, lines, want)
		}
		if len(slots) != 1 || jamcodec.UintAt(slots[0].(jamcodec.Message), "+0x8") != content.SlotSilence ||
			jamcodec.UintAt(slots[0].(jamcodec.Message), "+0x0") != ^uint64(0) {
			t.Errorf("%s: restrictions %v, want the silence slot for ever", name, slots)
		}
	}
}

// A silence that runs out while the player is online ends in its client too: the refresh waits no longer than the silence lasts,
// then clears the silence slot (41605) and the silence flag (20811 +0x80). Catches: a chat that stays shut until the next login.
func TestASilenceThatRunsOutGivesAnOnlinePlayerItsChatBack(t *testing.T) {
	waits, tick := make(chan time.Duration, 8), make(chan struct{})
	old := menuWait
	menuWait = func(ctx context.Context, d time.Duration) bool {
		if d == menuReadyDelays[0] || d == menuReadyDelays[1] {
			return ctx.Err() == nil
		}
		waits <- d
		select {
		case <-tick:
			return true
		case <-ctx.Done():
			return false
		}
	}
	t.Cleanup(func() { menuWait = old })
	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		Register(s, mm)
	}, lobby.Settings{})
	alpha, err := h.Registry.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	alpha.Profile.SilencedUntil, alpha.Profile.SilenceReason = h.Server.Now().Add(30*time.Second).Unix(), "spam"
	a := h.Login("Alpha")
	if d := <-waits; d > 30*time.Second || d < 20*time.Second {
		t.Errorf("the refresh waits %v, want the 30 s of the silence at most", d)
	}
	a.Collect(300 * time.Millisecond)
	h.Server.LockState()
	alpha.Profile.SilencedUntil = h.Server.Now().Unix() - 1
	h.Server.UnlockState()
	tick <- struct{}{}
	cleared, flagged, flag := false, false, true
	for _, got := range a.Collect(time.Second) {
		switch {
		case got.CRC == jamgroups.Restrictions && got.ID == 41605:
			cleared = cleared || jamcodec.UintAt(got.Value, "+0x78") == content.SlotSilence
		case got.CRC == jamgroups.Lobby && got.ID == 20811:
			flag, flagged = jamcodec.BoolAt(jamcodec.MessageAt(jamcodec.MessageAt(got.Value, "+0x78"), "+0x0"), "+0x8"), true
		}
	}
	if !cleared || !flagged || flag {
		t.Errorf("after the silence: slot cleared %v, flag sent %v and on %v; want cleared, sent and off", cleared, flagged, flag)
	}
	if d := <-waits; d != offlineRefresh {
		t.Errorf("the next refresh waits %v, want %v", d, offlineRefresh)
	}
	h.Server.LockState()
	defer h.Server.UnlockState()
	if alpha.Profile.SilencedUntil != 0 || alpha.Profile.SilenceReason != "" {
		t.Errorf("the profile keeps the silence %d %q", alpha.Profile.SilencedUntil, alpha.Profile.SilenceReason)
	}
}
