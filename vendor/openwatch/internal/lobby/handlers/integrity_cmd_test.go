// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/signin"
)

// Catches: regression in 38300 commands 1, 2, 3 encoding, forced hash-only flag=1, or window hash calculation.
func TestIntegrityCommandBuilders(t *testing.T) {
	t.Parallel()

	if got := IntegrityCmdHandles(false)["+0x78"]; !reflect.DeepEqual(got, []any{uint32(1), uint32(0)}) {
		t.Fatalf("cmd 1 (brief) = %#v", got)
	}
	if got := IntegrityCmdHandles(true)["+0x78"]; !reflect.DeepEqual(got, []any{uint32(1), uint32(1)}) {
		t.Fatalf("cmd 1 (details) = %#v", got)
	}

	if _, ok := IntegrityCmdFile(""); ok {
		t.Fatal("empty file probe unexpectedly accepted")
	}
	fileMsg, ok := IntegrityCmdFile("ab\x00c")
	if !ok {
		t.Fatal("file probe rejected")
	}
	if got := fileMsg["+0x78"]; !reflect.DeepEqual(got, []any{uint32(2), uint32('a'), uint32('b'), uint32('c')}) {
		t.Fatalf("cmd 2 = %#v", got)
	}

	// Case-insensitive UTF-16LE rol32(h^(b|0x20), 3) over non-zero bytes.
	hLower, lLower := WindowHash("ab")
	hUpper, lUpper := WindowHash("AB")
	if hLower != hUpper || lLower != 4 || lUpper != 4 || hLower == 0 {
		t.Fatalf("WindowHash case mismatch: (%#x,%d) vs (%#x,%d)", hLower, lLower, hUpper, lUpper)
	}
	if hLower != 0x1b50 {
		t.Fatalf("WindowHash(\"ab\") = %#x, want 0x1b50", hLower)
	}

	if _, ok := IntegrityCmdWindowRules([]lobby.WindowRule{{}}); ok {
		t.Fatal("empty window rules unexpectedly accepted")
	}
	many := make([]lobby.WindowRule, 12)
	for i := range many {
		many[i] = lobby.WindowRule{Title: "Win"}
	}
	winMsg, ok := IntegrityCmdWindowRules(many)
	if !ok {
		t.Fatal("window rules probe rejected")
	}
	words := winMsg["+0x78"].([]any)
	if len(words) != 3+5*10 {
		t.Fatalf("cmd 3 len = %d, want %d", len(words), 3+5*10)
	}
	// flag (words[2]) MUST always be 1 (hash-only).
	if words[0] != uint32(3) || words[1] != uint32(10) || words[2] != uint32(1) {
		t.Fatalf("cmd 3 header = %#v, want [3 10 1]", words[:3])
	}
	hWin, lWin := WindowHash("Win")
	wantFirst := []any{uint32(0), uint32(0), hWin, uint32(lWin), uint32(1)}
	if !reflect.DeepEqual(words[3:8], wantFirst) {
		t.Fatalf("cmd 3 first rule = %#v, want %#v", words[3:8], wantFirst)
	}
	// Bit-31 hash (e.g. "ProcessHacker" >= 0x80000000) must stay unsigned uint32 so jamcodec.Encode succeeds.
	hHigh, _ := WindowHash("ProcessHacker")
	if hHigh < 0x80000000 {
		t.Fatalf("expected high-bit hash for ProcessHacker, got %#x", hHigh)
	}
	highMsg, ok := IntegrityCmdWindowRules([]lobby.WindowRule{{Title: "ProcessHacker", MaxHits: 2}})
	if !ok {
		t.Fatal("high-bit window rule rejected")
	}
	if highWords := highMsg["+0x78"].([]any); highWords[5] != hHigh {
		t.Fatalf("high-bit hash word = %#v (%T), want uint32(%#x)", highWords[5], highWords[5], hHigh)
	}
}

// Catches: active integrity probing failing to arm 38300 commands 1, 2, 3 (with flag=1) alongside 4
// for a consented session, arming for an unconsented session, or sending 20819 (which acts on the client).
func TestActiveIntegrityProbingArmsAllCommandsOnlyWhenConsented(t *testing.T) {
	oldWait := integrityWait
	var waits atomic.Int32
	integrityWait = func(ctx context.Context, d time.Duration) bool {
		if waits.Add(1) <= 1 {
			return ctx.Err() == nil
		}
		<-ctx.Done()
		return false
	}
	t.Cleanup(func() { integrityWait = oldWait })

	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		Register(s, mm)
	}, lobby.Settings{
		IntegrityMode:         lobby.IntegrityLog,
		IntegrityPollInterval: 5 * time.Second,
		IntegrityHandles:      true,
		IntegrityDenylist:     []string{"cheat.exe"},
		IntegrityModules:      []string{"openwatch.dll"},
		IntegrityWindowRules: []lobby.WindowRule{
			{Class: "SampleClass", Title: "ProcessHacker", MaxHits: 2},
		},
	})

	// Unconsented session must NOT receive any 38300 (not even empty) or 20819 probe.
	unconsented := h.Login("Bravo")
	for _, m := range unconsented.Collect(150 * time.Millisecond) {
		if m.CRC == jamgroups.Lobby && m.ID == 20819 {
			t.Fatal("unconsented session received 20819")
		}
		if m.CRC == jamgroups.Data && m.ID == 38300 {
			t.Fatalf("unconsented session received 38300: %v", m.Value)
		}
	}

	// Mark Alpha's sign-in as consented via signin.Store before login.
	si, err := h.SignIn("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	if !h.SignIns.SetIntegrityConsent(si.CID, signin.IntegrityConsent{Digest: "consent-digest"}) {
		t.Fatal("SetIntegrityConsent returned false")
	}
	a := h.DialSignIn(si)
	a.Send(jamgroups.OutConnect, lobby.LoginMessage, a.LoginMessage())

	var cmds [][]int32
	deadline := time.After(5 * time.Second)
	for len(cmds) < 5 {
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for commands: cmds=%#v", cmds)
		default:
			for _, m := range a.Collect(20 * time.Millisecond) {
				if m.Err != nil {
					t.Fatalf("decode error: %v", m.Err)
				}
				if m.CRC == jamgroups.Data && m.ID == 38300 {
					raw := jamcodec.ListAt(m.Value, "+0x78")
					var w []int32
					for _, v := range raw {
						w = append(w, int32(jamcodec.UintAt(jamcodec.Message{"x": v}, "x")))
					}
					cmds = append(cmds, w)
				}
				if m.CRC == jamgroups.Lobby && m.ID == 20819 {
					t.Fatal("sent 20819")
				}
			}
		}
	}
	if len(cmds[0]) != 0 {
		t.Fatalf("first 38300 must be empty login trigger, got %#v", cmds[0])
	}
	if !slices.ContainsFunc(cmds[1:], func(w []int32) bool { return slices.Equal(w, []int32{4}) }) {
		t.Fatalf("missing cmd 4 in %#v", cmds[1:])
	}
	if !slices.ContainsFunc(cmds[1:], func(w []int32) bool { return slices.Equal(w, []int32{1, 1}) }) {
		t.Fatalf("missing cmd 1 in %#v", cmds[1:])
	}
	if !slices.ContainsFunc(cmds[1:], func(w []int32) bool { return len(w) > 1 && w[0] == 2 }) {
		t.Fatalf("missing cmd 2 in %#v", cmds[1:])
	}
	// Command 3 must have flag=1 (words[2]==1) and MaxHits=2 (words[7]==2).
	if !slices.ContainsFunc(cmds[1:], func(w []int32) bool { return len(w) == 8 && w[0] == 3 && w[2] == 1 && w[7] == 2 }) {
		t.Fatalf("missing hash-only cmd 3 in %#v", cmds[1:])
	}
}
