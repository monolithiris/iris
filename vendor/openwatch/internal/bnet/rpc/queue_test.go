// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rpc

import (
	"bytes"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/bnet/protocol"
)

// queued is a server on the queue whose connections are signed in as the account their upgrade request names.
func queued(t *testing.T, q *Queue, adjust func(*Config)) *harness {
	return start(t, func(c *Config) {
		c.Queue = q
		c.Identify = func(p Peer) (string, error) { return p.Request.Header.Get("X-Account"), nil }
		if adjust != nil {
			adjust(c)
		}
	})
}

// logOn opens a connection as the account and sends Connect and Logon; it returns once the Logon is answered.
func (h *harness) logOn(account string) *client {
	h.t.Helper()
	c := h.dialRaw()
	if r := c.handshake(upgradeRequest("X-Account: " + account)); r.StatusCode != http.StatusSwitchingProtocols {
		h.t.Fatalf("status %d", r.StatusCode)
	}
	c.send(0x82, protocol.RequestFrame(protocol.ConnectionService, protocol.Connect, 1, nil))
	c.response(1)
	c.send(0x82, protocol.RequestFrame(protocol.AuthenticationServer, protocol.Logon, 2, nil))
	c.response(2)
	return c
}

// notification reads the next frame as a call of a client's listener and returns its body.
func (c *client) notification(hash, method uint32) []byte {
	c.t.Helper()
	h, body := c.next()
	if h.ServiceID == protocol.ResponseServiceID || h.ServiceHash != hash || h.MethodID != method {
		c.t.Fatalf("header %+v, want %s.method%d", h, protocol.ServiceName(hash), method)
	}
	return body
}

// signedIn reads OnLogonComplete and checks it signs the client in.
func (c *client) signedIn() {
	c.t.Helper()
	code, result, err := protocol.ReadLogonResult(c.notification(protocol.AuthenticationClient, protocol.OnLogonComplete))
	if err != nil || code != 0 || len(result.SessionKey) == 0 {
		c.t.Fatalf("OnLogonComplete: code 0x%X, %v", code, err)
	}
}

// behind reads OnLogonQueueUpdate and checks how many wait ahead.
func (c *client) behind(ahead uint32) {
	c.t.Helper()
	body := c.notification(protocol.AuthenticationClient, protocol.OnLogonQueueUpdate)
	if want := protocol.LogonQueueUpdate(ahead, uint64(testNow.Add(queueRefresh).UnixMicro()), 0); !bytes.Equal(body, want) {
		c.t.Fatalf("OnLogonQueueUpdate %x, want %d ahead (%x)", body, ahead, want)
	}
}

// admitted reads the end of the wait and the sign-in.
func (c *client) admitted() {
	c.t.Helper()
	if body := c.notification(protocol.AuthenticationClient, protocol.OnLogonQueueEnd); len(body) != 0 {
		c.t.Fatalf("OnLogonQueueEnd has a body: %x", body)
	}
	c.signedIn()
}

// quiet checks that the server sends nothing for a while.
func (c *client) quiet(wait time.Duration) {
	c.t.Helper()
	if err := c.conn.SetReadDeadline(time.Now().Add(wait)); err != nil {
		c.t.Fatal(err)
	}
	opcode, payload, err := c.read()
	var timeout net.Error
	if !errors.As(err, &timeout) || !timeout.Timeout() {
		c.t.Fatalf("got opcode %d %x %v, want nothing", opcode, payload, err)
	}
	if err := c.conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		c.t.Fatal(err)
	}
}

func TestNoQueueBelowTheLimit(t *testing.T) {
	h := queued(t, NewQueue(2), nil)
	h.logOn("ana").signedIn()
	h.logOn("bob").signedIn()
	h = queued(t, NewQueue(0), nil)
	for _, account := range []string{"ana", "bob", "cid"} {
		h.logOn(account).signedIn()
	}
}

// The queue keeps its order, an account that holds a place takes no new one, and a freed place goes to the first in
// the queue only; the others are told how many are ahead now.
func TestTheQueueGivesAPlaceOnceInOrder(t *testing.T) {
	h := queued(t, NewQueue(1), nil)
	ana := h.logOn("ana")
	ana.signedIn()
	bob := h.logOn("bob")
	bob.behind(0)
	cid := h.logOn("cid")
	cid.behind(1)
	ana2 := h.logOn("Ana") // a second stream of the account, another spelling
	ana2.signedIn()

	ana.conn.Close()
	bob.quiet(300 * time.Millisecond) // the account still holds its place
	ana2.conn.Close()
	bob.admitted()
	cid.behind(0)
	cid.quiet(300 * time.Millisecond)

	bob.conn.Close()
	cid.admitted()
}

// A connection that leaves the queue gives up its turn: those behind it move up, and the wait outlasts the sign-in
// time.
func TestALeaverLeavesTheQueue(t *testing.T) {
	h := queued(t, NewQueue(1), func(c *Config) { c.SignInTimeout = 400 * time.Millisecond })
	ana := h.logOn("ana")
	ana.signedIn()
	bob := h.logOn("bob")
	bob.behind(0)
	cid := h.logOn("cid")
	cid.behind(1)

	bob.conn.Close()
	cid.behind(0)
	cid.quiet(800 * time.Millisecond)
	ana.conn.Close()
	cid.admitted()
}

// Two servers on one queue have one limit: an account counts once whichever server it signed in on.
func TestServersShareTheQueue(t *testing.T) {
	q := NewQueue(1)
	local, joined := queued(t, q, nil), queued(t, q, nil)
	ana, ana2 := local.logOn("ana"), joined.logOn("ana")
	ana.signedIn()
	ana2.signedIn()
	bob := joined.logOn("bob")
	bob.behind(0)
	if in, waiting := q.Counts(); in != 1 || waiting != 1 {
		t.Fatalf("counts %d signed in, %d waiting, want 1 and 1", in, waiting)
	}
	ana.conn.Close()
	bob.quiet(300 * time.Millisecond)
	ana2.conn.Close()
	bob.admitted()
}

// A higher limit places the first waiters at once; a lower one takes no place from anyone.
func TestTheLimitChangesWhilePlayersWait(t *testing.T) {
	q := NewQueue(1)
	h := queued(t, q, nil)
	ana := h.logOn("ana")
	ana.signedIn()
	bob, cid, dan := h.logOn("bob"), h.logOn("cid"), h.logOn("dan")
	bob.behind(0)
	cid.behind(1)
	dan.behind(2)
	q.SetLimit(3)
	bob.admitted()
	cid.admitted()
	dan.behind(0)
	q.SetLimit(1)
	ana.quiet(300 * time.Millisecond)
	if in, waiting := q.Counts(); in != 3 || waiting != 1 {
		t.Fatalf("counts %d signed in, %d waiting, want 3 and 1", in, waiting)
	}
	ana.conn.Close()
	bob.conn.Close()
	dan.quiet(300 * time.Millisecond) // two hold places over a limit of one
	cid.conn.Close()
	dan.admitted()
}

// An admin never waits: it gets its place at once on a full server, before those who wait, who keep their order and their numbers. It
// counts as signed in, so the line moves only when the count is under the limit again. A second logon of an admin and one under another
// spelling are as good.
func TestAnAdminDoesNotWait(t *testing.T) {
	q := NewQueue(1)
	q.Admin = func(account string) bool { return strings.EqualFold(account, "gm") }
	h := queued(t, q, nil)
	ana := h.logOn("ana")
	ana.signedIn()
	bob, cid := h.logOn("bob"), h.logOn("cid")
	bob.behind(0)
	cid.behind(1)
	gm := h.logOn("GM")
	gm.signedIn()
	bob.quiet(200 * time.Millisecond)
	cid.quiet(200 * time.Millisecond)
	if in, waiting := q.Counts(); in != 2 || waiting != 2 {
		t.Fatalf("counts %d signed in, %d waiting, want 2 and 2", in, waiting)
	}
	ana.conn.Close()
	bob.quiet(300 * time.Millisecond) // the admin holds the one place
	gm.conn.Close()
	bob.admitted()
	cid.behind(0)
	bob.conn.Close()
	cid.admitted()
}

// An account made an admin while it waits gets its place at its next check, and those behind it move up.
func TestAnAdminMadeWhileItWaitsGetsIn(t *testing.T) {
	q := NewQueue(1)
	var admin atomic.Bool
	q.Admin = func(account string) bool { return account == "cid" && admin.Load() }
	h := queued(t, q, nil)
	h.logOn("ana").signedIn()
	bob, cid, dan := h.logOn("bob"), h.logOn("cid"), h.logOn("dan")
	bob.behind(0)
	cid.behind(1)
	dan.behind(2)
	admin.Store(true)
	cid.quiet(200 * time.Millisecond)
	q.mu.Lock()
	q.waiting[1].wake.Reset(0) // queueRefresh is over
	q.mu.Unlock()
	cid.admitted()
	dan.behind(1)
	bob.quiet(200 * time.Millisecond)
}

func TestEndEndsAWaitingConnection(t *testing.T) {
	h := queued(t, NewQueue(1), nil)
	h.logOn("ana").signedIn()
	bob := h.logOn("bob")
	bob.behind(0)
	if n := h.server.End("bob"); n != 1 {
		t.Fatalf("End: %d connections, want 1", n)
	}
	bob.notification(protocol.ConnectionService, protocol.ForceDisconnect)
	if opcode, payload, err := bob.read(); err != nil || opcode != opClose || binary16(payload) != closePolicy {
		t.Fatalf("got opcode %d %x %v, want a close", opcode, payload, err)
	}
}

// A connection that closes while it waits says so in the log, and so does the logon whose wait ends.
func TestTheLogFollowsTheQueue(t *testing.T) {
	log := &recordLog{}
	h := queued(t, NewQueue(1), func(c *Config) { c.Log = log })
	ana := h.logOn("ana")
	ana.signedIn()
	bob := h.logOn("bob")
	bob.behind(0)
	cid := h.logOn("cid")
	cid.behind(1)
	cid.conn.Close()
	bob.quiet(300 * time.Millisecond)
	ana.conn.Close()
	bob.admitted()
	deadline := time.Now().Add(5 * time.Second)
	for !log.holds("cid leaves the queue") || !log.holds("bob has its place after the wait") {
		if time.Now().After(deadline) {
			t.Fatalf("the log does not follow the queue: %q", log.snapshot())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if log.holds("ana leaves the queue") || log.holds("bob leaves the queue") {
		t.Errorf("a connection that held a place is logged as leaving the queue: %q", log.snapshot())
	}
}

// holds reports whether a logged line has the text.
func (l *recordLog) holds(text string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, line := range l.lines {
		if strings.Contains(line, text) {
			return true
		}
	}
	return false
}

// snapshot is a copy of the logged lines.
func (l *recordLog) snapshot() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.lines...)
}

// A server holds MaxConns connections: the next is closed before it is read, and a freed one makes room again.
func TestMaxConnsBoundsTheConnections(t *testing.T) {
	h := queued(t, NewQueue(0), func(c *Config) { c.MaxConns = 3 })
	var in []*client
	for _, account := range []string{"ana", "bob", "cid"} {
		c := h.logOn(account)
		c.signedIn()
		in = append(in, c)
	}
	refusedNow := func() bool {
		conn, err := net.Dial("tcp", h.addr)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatal(err)
		}
		_, err = conn.Read(make([]byte, 1))
		return err != nil && !errors.Is(err, os.ErrDeadlineExceeded)
	}
	if !refusedNow() {
		t.Fatal("a fourth connection was kept")
	}
	in[0].conn.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.server.mu.Lock()
		n := len(h.server.conns)
		h.server.mu.Unlock()
		if n < 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the closed connection is still counted")
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.logOn("dan").signedIn()
}

// A game whose sign-in is refused after its wait ends the wait and reads the code, and gives its place back at once:
// the next in the queue gets it while the refused connection is still open.
func TestARefusalAfterTheWaitFreesThePlace(t *testing.T) {
	h := queued(t, NewQueue(1), func(c *Config) {
		c.Profile = func(account string) (Profile, error) {
			if account == "bob" {
				return Profile{}, errors.New("unreadable")
			}
			return testProfile, nil
		}
	})
	ana := h.logOn("ana")
	ana.signedIn()
	bob := h.logOn("bob")
	bob.behind(0)
	cid := h.logOn("cid")
	cid.behind(1)

	ana.conn.Close()
	if body := bob.notification(protocol.AuthenticationClient, protocol.OnLogonQueueEnd); len(body) != 0 {
		t.Fatalf("OnLogonQueueEnd has a body: %x", body)
	}
	code, _, err := protocol.ReadLogonResult(bob.notification(protocol.AuthenticationClient, protocol.OnLogonComplete))
	if err != nil || code != protocol.ErrorNoProfile {
		t.Fatalf("bob's OnLogonComplete: code 0x%X, %v, want 0x%X", code, err, protocol.ErrorNoProfile)
	}
	// cid moves up to the front first and may hear so before bob's refusal hands it the place.
	for {
		h, body := cid.next()
		if h.ServiceHash == protocol.AuthenticationClient && h.MethodID == protocol.OnLogonQueueUpdate {
			continue
		}
		if h.ServiceHash != protocol.AuthenticationClient || h.MethodID != protocol.OnLogonQueueEnd || len(body) != 0 {
			t.Fatalf("cid: header %+v, want OnLogonQueueEnd", h)
		}
		break
	}
	cid.signedIn()
	if signedIn, waiting := h.server.cfg.Queue.Counts(); signedIn != 1 || waiting != 0 {
		t.Fatalf("queue holds %d signed in and %d waiting, want cid alone", signedIn, waiting)
	}
}
