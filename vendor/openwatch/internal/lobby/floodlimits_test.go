// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"net"
	"testing"
	"time"
)

func floodSession(t *testing.T) *Session {
	t.Helper()
	a, b := net.Pipe()
	t.Cleanup(func() { a.Close(); b.Close() })
	return &Session{Server: &Server{Settings: Settings{}.withDefaults()}, conn: a}
}

// A session at a real client's pace is never refused; one that floods gets its burst and then nothing, and is closed after the
// drop limit.
// Catches: a client holding the shared state lock with a flood of cheap requests.
func TestARequestFloodIsDroppedAndTheSessionClosed(t *testing.T) {
	s := floodSession(t)
	now := time.Unix(1000, 0)
	for i := 0; i < 50*60; i++ { // 50 a second for a minute
		now = now.Add(20 * time.Millisecond)
		if !s.takeRequest(now, 0, 0) {
			t.Fatalf("refused at request %d", i)
		}
	}
	passed := 0
	for i := 0; i < 100000 && s.reqDropped < DefaultRequestDropLimit; i++ {
		if s.takeRequest(now, 0, 0) {
			passed++
		}
	}
	if passed > DefaultRequestBurst {
		t.Fatalf("%d requests passed in one instant, burst is %d", passed, DefaultRequestBurst)
	}
	if s.reqDropped != DefaultRequestDropLimit {
		t.Fatalf("dropped %d", s.reqDropped)
	}
	if _, err := s.conn.Write([]byte{1}); err == nil {
		t.Fatal("the connection was not closed")
	}
}

func TestChatIsBoundedAndCut(t *testing.T) {
	s := floodSession(t)
	now := time.Unix(1000, 0)
	got := 0
	for i := 0; i < 100; i++ {
		if s.TakeChat(now) {
			got++
		}
	}
	if got != DefaultChatBurst {
		t.Fatalf("%d lines taken, want %d", got, DefaultChatBurst)
	}
	if !s.TakeChat(now.Add(DefaultChatWindow)) {
		t.Fatal("not refilled after the window")
	}
	if CutText("héllo wörld", 5) != "héllo" || CutText("abc", 5) != "abc" || CutText("", 0) != "" {
		t.Fatal("CutText")
	}
}

// Verifies control frames (Ping/Announce) and unknown-wire frames are rate-limited and capped (R2-B4).
func TestControlAndUnknownWireFramesAreRateLimitedAndBounded(t *testing.T) {
	s := floodSession(t)
	s.out = newOutbox()
	s.stop = func() {}
	s.crcAt = map[int]uint32{}
	s.wireOf = map[uint32]int{}
	last := time.Now()
	// Unknown-wire flood must hit RequestDropLimit and close the connection.
	for i := 0; i < DefaultRequestBurst+DefaultRequestDropLimit+10; i++ {
		s.frame([]byte{99, 1, 0}, &last)
		if s.reqDropped >= DefaultRequestDropLimit {
			break
		}
	}
	if s.reqDropped < DefaultRequestDropLimit {
		t.Fatalf("unknown wire reqDropped = %d, want >= %d", s.reqDropped, DefaultRequestDropLimit)
	}
	if _, err := s.conn.Write([]byte{1}); err == nil {
		t.Fatal("unknown-wire flood did not close connection")
	}

	// Oversized Announce frame (> maxAnnounceGroups) must disconnect immediately.
	s2 := floodSession(t)
	s2.out = newOutbox()
	s2.stop = func() {}
	s2.crcAt = map[int]uint32{}
	s2.wireOf = map[uint32]int{}
	count := uint32(maxAnnounceGroups + 10)
	bigAnn := make([]byte, 6+4*int(count))
	bigAnn[0] = 0 // jamframe.ControlWire
	bigAnn[1] = 0 // jamframe.Announce
	bigAnn[2] = byte(count)
	bigAnn[3] = byte(count >> 8)
	bigAnn[4] = byte(count >> 16)
	bigAnn[5] = byte(count >> 24)
	s2.frame(bigAnn, &last)
	if !s2.closed.Load() {
		t.Fatal("oversized Announce frame did not disconnect session")
	}
}
