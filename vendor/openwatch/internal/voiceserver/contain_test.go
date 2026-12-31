// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voiceserver

import (
	"bytes"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// A panic in one player's call, in one connection or in a room's sender ends that alone: the process goes on, no lock stays held, and the
// others talk.
func TestAPanicEndsOnlyItsCallConnectionOrSlot(t *testing.T) {
	var callFails, connFails atomic.Bool
	fails := func(b *atomic.Bool) func() time.Time {
		return func() time.Time {
			if b.CompareAndSwap(true, false) {
				panic("test")
			}
			return time.Now()
		}
	}
	ts := startServer(t, nil, func(s *xmppServer) { s.now, s.media.now = fails(&connFails), fails(&callFails) })
	lo := net.IPv4(127, 0, 0, 1)
	type game struct {
		tc   *tclient
		udp  *net.UDPConn
		port int
		id   uint32
	}
	enter := func(id, nick string, sender uint32) game {
		tc := player(t, ts, id, nick)
		u, err := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { u.Close() })
		return game{tc, u, answerPort(t, tc.invite(testRoom, "c"+id)), sender}
	}
	say := func(g game, voice bool, seq uint16) {
		g.udp.WriteToUDP(gameFrame(g.id, 0x7e57c4a7, voice, 0x4000+uint32(seq)*slotStamp, seq), &net.UDPAddr{IP: lo, Port: g.port})
	}
	a := enter("1001", "a", 0xa0a0a0a0)

	callFails.Store(true)
	say(a, false, 1)
	ts.log.logged(t, "a voice call stopped: panic: test")
	ts.log.logged(t, `call "c1001" ended, the server failed on it`)

	x := dial(t, ts.addr)
	x.login(node("1004"), mint(testKey, loginClaims("1004", time.Now())))
	connFails.Store(true)
	x.write("<presence to='" + testRoom + "/x'><x xmlns='http://jabber.org/protocol/muc'><password>" +
		mint(testKey, joinClaims("1004", testChannel, time.Now())) + "</password></x></presence>")
	ts.log.logged(t, "a voice connection stopped: panic: test")
	ts.log.logged(t, node("1004")+`" logged out`)

	b, c := enter("1002", "b", 0xb0b0b0b0), enter("1003", "c", 0xc0c0c0c0)
	say(b, false, 1)
	say(c, false, 1)
	time.Sleep(100 * time.Millisecond)
	ts.media.mu.Lock()
	r := ts.media.rooms[testRoom]
	ts.media.mu.Unlock()
	r.mu.Lock() // frames too short to be cut behind a roster's copy: the sender panics on it
	at := r.slotAt(time.Now()) + 2
	for _, l := range *r.members.Load() {
		q := &talker{last: at}
		q.q[at%talkQueue] = queued{slot: at, on: true}
		r.talk[l] = q
	}
	r.ride = map[*leg][]riding{(*r.members.Load())[0]: {{left: 100}}}
	pacing := r.pacing
	r.pacing = true
	r.mu.Unlock()
	if !pacing {
		go r.pace()
	}
	ts.log.logged(t, "a voice room's sender stopped: panic")
	voiceFrom(t, c.udp, 0, 200*time.Millisecond)

	// Catches: the roster frames that wait when the sender fails dropped with the voice: a player who had just joined did not hear the
	// others until a rejoin.
	ts.media.mu.Lock()
	listener := ts.media.legs[c.port]
	ts.media.mu.Unlock()
	waits := []byte("a roster that still has to go to c")
	r.mu.Lock()
	if r.pacing {
		t.Error("the failed sender still runs")
	}
	r.ride = map[*leg][]riding{listener: {{f: waits, left: 1}}}
	r.mu.Unlock()
	r.restart()
	for got, end := false, time.Now().Add(2*time.Second); !got; {
		c.udp.SetReadDeadline(end)
		buf := make([]byte, maxDatagram)
		n, err := c.udp.Read(buf)
		if err != nil {
			t.Fatal("the roster that waited when the sender failed never came")
		}
		got = bytes.Contains(buf[:n], waits)
	}
	for seq := uint16(2); seq < 6; seq++ {
		say(b, true, seq)
	}
	if voiceFrom(t, c.udp, 0, 2*time.Second) == nil {
		t.Fatal("the room is silent after its sender failed")
	}

	// a call that fails and whose end fails too: the process goes on, its player is out of the room and the lock is free
	ts.media.mu.Lock()
	failed := ts.media.legs[b.port]
	ts.media.mu.Unlock()
	callFails.Store(true)
	r.mu.Lock()
	r.talk[failed] = &talker{} // voice of its own still queued
	r.mu.Unlock()
	failed.contained(func() { panic("test") })
	ts.log.logged(t, "a voice call's unlisting stopped: panic: test")
	ts.log.logged(t, `call "c1002" ended, the server failed on it`)
	r.mu.Lock()
	if r.talk[failed] != nil {
		t.Error("the failed call's voice is still queued")
	}
	r.mu.Unlock()
	for told, end := false, time.Now().Add(2*time.Second); !told; {
		if time.Now().After(end) {
			t.Fatal("the others are not told that the failed call left")
		}
		c.udp.SetReadDeadline(end)
		buf := make([]byte, maxDatagram)
		if n, err := c.udp.Read(buf); err == nil {
			told = bytes.Contains(buf[:n], rosterFrame([]*leg{failed}, false)[frameHead:])
		}
	}
	ts.log.logged(t, node("1002")+`" left `)
	for _, l := range ts.media.members(testRoom) {
		if l == failed {
			t.Error("the failed call is still in its room")
		}
	}
	enter("1005", "e", 0xe0e0e0e0)
}

// Catches: a leave or a call's end that fails ending the whole clean-up: the player stayed in the other rooms and calls and in the list of users.
func TestALeaveThatFailsLeavesThePlayerInNothingElse(t *testing.T) {
	ts := startServer(t, nil, nil)
	x := &xconn{s: ts.srv, jid: "1001@voice/game", joined: map[string]string{}, extra: map[string]string{}, names: map[string]string{}}
	ts.srv.mu.Lock()
	ts.srv.users[x.jid] = x
	for _, room := range []string{"a", "b", "c", "d", "e"} {
		x.joined[room] = "me"
		ts.srv.rooms[room] = map[string]*xconn{"me": x}
		if room == "c" {
			ts.srv.rooms[room]["broken"] = nil // the leave panics on it
		}
	}
	ts.srv.mu.Unlock()
	x.outClosed = true
	x.legs = map[string]*leg{"broken": nil} // its end panics
	x.cleanup()
	ts.log.logged(t, "a voice connection's leave stopped: panic")
	ts.log.logged(t, "a voice connection's call end stopped: panic")
	if len(x.legs) != 0 {
		t.Errorf("the player is still in %d calls", len(x.legs))
	}
	ts.srv.mu.Lock()
	defer ts.srv.mu.Unlock()
	delete(ts.srv.rooms, "c")
	if len(ts.srv.rooms) != 0 || ts.srv.users[x.jid] != nil {
		t.Errorf("the player is still in %d rooms, listed %t", len(ts.srv.rooms), ts.srv.users[x.jid] != nil)
	}
}
