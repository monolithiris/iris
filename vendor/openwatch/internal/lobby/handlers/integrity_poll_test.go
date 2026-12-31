// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/telemetry"
	"openwatch/internal/testutil"
)

// Catches: 38300 [4] not sent after login, arriving before login's empty 38300, or not repeating/disabling cleanly; 20819
// sent, which acts on the client (docs/INTEGRITY.md).
func TestActiveIntegrityProbingSends38300Cmd4AndNever20819(t *testing.T) {
	oldWait := integrityWait
	var waits atomic.Int32
	integrityWait = func(ctx context.Context, d time.Duration) bool {
		if waits.Add(1) <= 2 { // initial delay + one periodic tick
			return ctx.Err() == nil
		}
		<-ctx.Done()
		return false
	}
	t.Cleanup(func() { integrityWait = oldWait })

	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		s.IntegrityConsent = func(string, uint64) (string, string, bool) { return "test-digest", "", true }
		Register(s, mm)
	}, lobby.Settings{IntegrityMode: lobby.IntegrityLog, IntegrityPollInterval: 5 * time.Second})

	path := filepath.Join(t.TempDir(), "integrity.jsonl")
	reports, err := telemetry.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reports.Close()
	h.Server.Integrity = reports

	a := h.Login("Alpha")
	var gotEmpty38300 bool
	var gotCmd4 int
	deadline := time.After(5 * time.Second)
	for gotCmd4 < 2 {
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for probes: empty38300=%v cmd4=%d", gotEmpty38300, gotCmd4)
		default:
			for _, m := range a.Collect(20 * time.Millisecond) {
				if m.Err != nil {
					t.Fatalf("decode error: %v", m.Err)
				}
				if m.CRC == jamgroups.Data && m.ID == 38300 {
					cmds := jamcodec.ListAt(m.Value, "+0x78")
					if len(cmds) == 0 {
						if gotCmd4 > 0 {
							t.Fatalf("empty 38300 arrived after non-empty 38300")
						}
						gotEmpty38300 = true
					} else if len(cmds) == 1 && jamcodec.UintAt(jamcodec.Message{"x": cmds[0]}, "x") == 4 {
						if !gotEmpty38300 {
							t.Fatalf("38300 [4] arrived before login empty 38300")
						}
						gotCmd4++
					}
				}
				if m.CRC == jamgroups.Lobby && m.ID == 20819 {
					t.Fatal("sent 20819")
				}
			}
		}
	}

	a.Send(jamgroups.ClientReports, 38202, jamcodec.Message{"+0x78": uint64(4), "+0x7C": uint64(1), "+0x80": int64(0)})
	testutil.WaitFor(t, "38202 detection recorded", func() bool {
		raw, _ := os.ReadFile(path)
		return strings.Contains(string(raw), `"integrity_check:memoryScan"`)
	})

	sess := h.Server.SessionOf(accounts.ID("Alpha"))
	if sess == nil {
		t.Fatal("Alpha session not found")
	}
	snap := sess.IntegritySnapshot()
	if !snap.Consented || snap.ProbesSent < 2 || snap.Detections != 1 || snap.LastDetection != "integrity_check:memoryScan" {
		t.Fatalf("unexpected snapshot after 38202 report: %+v", snap)
	}

	// Default ("off") sends zero 38300 messages (not even empty) and never 20819.
	hOff := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		s.IntegrityConsent = func(string, uint64) (string, string, bool) { return "test-digest", "", true }
		Register(s, mm)
	}, lobby.Settings{})
	b := hOff.Login("Alpha")
	for _, m := range b.Collect(150 * time.Millisecond) {
		if m.CRC == jamgroups.Lobby && m.ID == 20819 {
			t.Fatalf("unexpected 20819 when probing disabled")
		}
		if m.CRC == jamgroups.Data && m.ID == 38300 {
			t.Fatalf("unexpected 38300 when probing disabled: %v", m.Value)
		}
	}
}

// Catches: enforce mode falsely kicking innocent players on benign randomized 38202(115, 0|2) self-tests.
func TestIntegrityEnforceIgnoresBenignSelfTests(t *testing.T) {
	oldWait := integrityWait
	integrityWait = func(ctx context.Context, _ time.Duration) bool {
		<-ctx.Done()
		return false
	}
	t.Cleanup(func() { integrityWait = oldWait })

	var kicked atomic.Bool
	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		s.IntegrityConsent = func(string, uint64) (string, string, bool) { return "test-digest", "", true }
		s.OnIntegrityEnforce = func(sess *lobby.Session, reason string) {
			kicked.Store(true)
			sess.Kick(0)
		}
		Register(s, mm)
	}, lobby.Settings{IntegrityMode: lobby.IntegrityEnforce, IntegrityPollInterval: 5 * time.Second})

	a := h.Login("Alpha")
	a.Expect(jamgroups.InConnect, 20500)
	a.Send(jamgroups.ClientReports, 38202, jamcodec.Message{"+0x78": uint64(115), "+0x7C": uint64(0), "+0x80": int64(992)})
	a.Send(jamgroups.ClientReports, 38202, jamcodec.Message{"+0x78": uint64(115), "+0x7C": uint64(2), "+0x80": int64(42)})
	time.Sleep(150 * time.Millisecond)
	if kicked.Load() {
		t.Fatal("enforce mode falsely kicked on benign 38202(115, 0|2) self-test")
	}
}

// Catches: enforce mode failing to invoke OnIntegrityEnforce on a confirmed 38202 detection.
func TestIntegrityEnforceKicksOnConfirmedDetection(t *testing.T) {
	oldWait := integrityWait
	integrityWait = func(ctx context.Context, _ time.Duration) bool {
		<-ctx.Done()
		return false
	}
	t.Cleanup(func() { integrityWait = oldWait })

	var mu sync.Mutex
	var gotReason string
	enforced := make(chan struct{}, 1)

	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		s.IntegrityConsent = func(string, uint64) (string, string, bool) { return "test-digest", "", true }
		s.OnIntegrityEnforce = func(sess *lobby.Session, reason string) {
			mu.Lock()
			gotReason = reason
			mu.Unlock()
			sess.Kick(0)
			select {
			case enforced <- struct{}{}:
			default:
			}
		}
		Register(s, mm)
	}, lobby.Settings{IntegrityMode: lobby.IntegrityEnforce, IntegrityPollInterval: 5 * time.Second})

	a := h.Login("Alpha")
	a.Expect(jamgroups.InConnect, 20500)
	a.Send(jamgroups.ClientReports, 38202, jamcodec.Message{"+0x78": uint64(4), "+0x7C": uint64(1), "+0x80": int64(7)})

	select {
	case <-enforced:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for enforce callback on 38202 hit")
	}
	mu.Lock()
	if gotReason != "integrity_check:memoryScan" {
		t.Fatalf("enforce reason = %q, want integrity_check:memoryScan", gotReason)
	}
	mu.Unlock()
}
