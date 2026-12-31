// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"
)

// countConn counts the bytes written to it.
type countConn struct {
	net.Conn
	mu  sync.Mutex
	got int
}

func (c *countConn) SetWriteDeadline(time.Time) error { return nil }
func (c *countConn) Close() error                     { return nil }
func (c *countConn) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got += len(b)
	return len(b), nil
}

// A megabyte in small frames, a room's rule tree, goes at the shared rate, and another session's small frame goes at once.
func TestALargeSendIsSpreadAndHoldsNoOtherSessionBack(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	session := func() (*Session, *countConn) {
		conn := &countConn{}
		s := &Session{conn: conn, out: newOutbox(), ctx: ctx, stop: stop}
		go s.writeLoop(ctx)
		return s, conn
	}
	large, _ := session()
	small, _ := session()
	const size = 1 << 20
	frames := make([][]byte, size/512)
	for i := range frames {
		frames[i] = make([]byte, 512)
	}
	began := time.Now()
	if err := large.out.pushRun(frames); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	asked := time.Now()
	if _, err := small.out.push(make([]byte, 512)); err != nil {
		t.Fatal(err)
	}
	small.out.drain(5 * time.Second)
	if wait := time.Since(asked); wait > 50*time.Millisecond {
		t.Errorf("another session's small frame waited %v", wait)
	}
	large.out.drain(5 * time.Second)
	if n, _ := large.out.waiting(); n != 0 {
		t.Fatalf("%d frames still wait", n)
	}
	if took := time.Since(began); took < 250*time.Millisecond || took > 2*time.Second {
		t.Errorf("a megabyte took %v", took)
	}
	stop()
	large.out.end()
	small.out.end()
}

// A room's change goes to all its members in the same moment: past a slice each, they share the rate.
func TestARoomsChangeDoesNotGoToAllMembersAtOnce(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	const members, size = 12, 60 << 10
	var sessions []*Session
	var conns []*countConn
	began := time.Now()
	for range members {
		conn := &countConn{}
		s := &Session{conn: conn, out: newOutbox(), ctx: ctx, stop: stop}
		go s.writeLoop(ctx)
		if _, err := s.out.push(make([]byte, size)); err != nil {
			t.Fatal(err)
		}
		sessions, conns = append(sessions, s), append(conns, conn)
	}
	time.Sleep(20 * time.Millisecond)
	sent := 0
	for _, c := range conns {
		c.mu.Lock()
		sent += c.got
		c.mu.Unlock()
	}
	// a slice each at once, a slice each written up to 5 ms early (sendpace), and the shared rate since
	if most := 2*members*writeBurst + int(time.Since(began).Seconds()*(3<<20)); sent > most {
		t.Errorf("%d bytes went at once, want at most %d", sent, most)
	}
	for _, s := range sessions {
		s.out.drain(5 * time.Second)
		if n, _ := s.out.waiting(); n != 0 {
			t.Errorf("%d frames still wait", n)
		}
	}
	stop()
	for _, s := range sessions {
		s.out.end()
	}
}
