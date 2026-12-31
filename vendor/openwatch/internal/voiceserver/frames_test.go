// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voiceserver

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// Frames Unity's Vivox server sent to Unity's public Linux voice library 5.28 on 2026-11-08 (two clients, probeA
// talking, probeB listening, room duo1; captured with tcpdump, RTP header cut off). The account names are the
// capture's with five letters of the project's issuer replaced by "realm", so their lengths and every other byte are
// as captured.
const (
	unityUser     = ".90724-realm-54380.probeA."
	unityResource = "1794-140074-924680-76a5d19bfce6054c"
	unityCallid   = "496461521"
	unitySender   = 0x6bd01e33
	unityChannel  = 0x3f21d0dd
	// to probeB when probeA's first frame arrived: probeA's entry
	unityRosterAdd = "60031bc7000000000000000000000000000000400000004d032000013f21d0dd6bd01e33" +
		"2e39303732342d7265616c6d2d35343338302e70726f6265412e00" +
		"2d313739342d3134303037342d3932343638302d373661356431396266636536303534632e343936343631353231" + "00000026"
	// to probeB when probeA left
	unityRosterGone = "60031ac70000000000000000000000000000004000000049010000023f21d0dd6bd01e33" +
		"2e39303732342d7265616c6d2d35343338302e70726f6265412e00" +
		"2d313739342d3134303037342d3932343638302d373661356431396266636536303534632e343936343631353231"
	unityKeepalive = "6003048100000000000000000000000000000120"
	// probeA's voice frame (start) as sent, and as probeB received it
	unityVoiceUp   = "600110096bd01e333f21d0dd12361fc000004000780be4e296b9d6fc"
	unityVoiceDown = "600310096bd01e333f21d0dd12361fc000000001780be4e296b9d6fc"
)

func TestFramesMatchUnityServer(t *testing.T) {
	l := &leg{user: unityUser, resource: unityResource, callid: unityCallid}
	l.sender.Store(unitySender)
	l.channel.Store(unityChannel)
	if got := hex.EncodeToString(rosterFrame([]*leg{l}, true)); got != unityRosterAdd {
		t.Errorf("roster add\n got %s\nwant %s", got, unityRosterAdd)
	}
	if got := hex.EncodeToString(rosterFrame([]*leg{l}, false)); got != unityRosterGone {
		t.Errorf("roster leave\n got %s\nwant %s", got, unityRosterGone)
	}
	if got := hex.EncodeToString(serverFrame(frameKeepalive, flagKeepalive, nil)); got != unityKeepalive {
		t.Errorf("keepalive %s, want %s", got, unityKeepalive)
	}
	up, _ := hex.DecodeString(unityVoiceUp)
	if got := hex.EncodeToString(forwardFrame(up)); got != unityVoiceDown {
		t.Errorf("forwarded %s, want %s", got, unityVoiceDown)
	}
	// Unity's two-entry roster to a joiner is the two single entries back to back under one header.
	b := &leg{user: ".90724-realm-54380.probeB.", resource: "1794-140068-798022-78f4801c54d1f64d", callid: "1910196284"}
	b.sender.Store(0xe39ba763)
	b.channel.Store(unityChannel)
	full := hex.EncodeToString(rosterFrame([]*leg{b, l}, true))
	if !strings.HasPrefix(full, "60033347") || !strings.HasSuffix(full, unityRosterAdd[40:]) {
		t.Errorf("full roster %s", full)
	}
}

// gameFrame is a packet as the 1.74 game sends it: RTP pt 127, then a type 9 frame (idle: header only; voice: 91
// bytes of voice data, the size of the game's 111-byte packets), in the RTP stream of the sender (streamOf).
func gameFrame(sender, channel uint32, voice bool, flags uint32, seq uint16) []byte {
	return gameFrameIn(streamOf(sender), sender, channel, voice, flags, seq)
}

// streamOf is the SSRC a test client sends a sender's frames under.
func streamOf(sender uint32) uint32 { return sender ^ 0x5eed5eed }

// gameFrameIn is gameFrame in the RTP stream ssrc.
func gameFrameIn(ssrc, sender, channel uint32, voice bool, flags uint32, seq uint16) []byte {
	p := make([]byte, rtpHead)
	p[0], p[1] = 0x80, 0x7f
	binary.BigEndian.PutUint16(p[2:], seq)
	binary.BigEndian.PutUint32(p[4:], uint32(seq)*640)
	binary.BigEndian.PutUint32(p[8:], ssrc)
	f := make([]byte, frameHead)
	binary.BigEndian.PutUint16(f, frameFromClient)
	binary.BigEndian.PutUint32(f[4:], sender)
	binary.BigEndian.PutUint32(f[8:], channel)
	binary.BigEndian.PutUint32(f[16:], flags)
	if voice {
		binary.BigEndian.PutUint32(f[12:], 0x091c4e80)
		f = append(f, bytes.Repeat([]byte{0x78}, 91)...)
	}
	binary.BigEndian.PutUint16(f[2:], uint16(len(f)-2)<<6|frameSender)
	return append(p, f...)
}

// packets reads what arrives at u within wait.
func packets(u *net.UDPConn, wait time.Duration) [][]byte {
	var out [][]byte
	end := time.Now().Add(wait)
	for {
		u.SetReadDeadline(end)
		b := make([]byte, 2048)
		n, _, err := u.ReadFromUDP(b)
		if err != nil {
			return out
		}
		out = append(out, b[:n])
	}
}

// frameType is the type of a server frame packet (-1 for anything else).
func frameType(p []byte) int {
	if len(p) < rtpHead+frameHead || p[1]&0x7f != ptVoice || binary.BigEndian.Uint16(p[rtpHead:]) != frameFromServer {
		return -1
	}
	return int(binary.BigEndian.Uint16(p[rtpHead+2:]) & 0x3f)
}

// voiceFrom waits for a forwarded voice frame of sender (0: any) at u (roster and keepalive frames are skipped).
func voiceFrom(t *testing.T, u *net.UDPConn, sender uint32, wait time.Duration) []byte {
	end := time.Now().Add(wait)
	for time.Now().Before(end) {
		u.SetReadDeadline(end)
		b := make([]byte, 2048)
		n, _, err := u.ReadFromUDP(b)
		if err != nil {
			return nil
		}
		p := b[:n]
		if frameType(p) == frameSender && (sender == 0 || binary.BigEndian.Uint32(p[rtpHead+4:]) == sender) {
			return p
		}
	}
	return nil
}

// rosterOf parses a roster packet into entries.
type entry struct {
	name, tag, op string
	room, id      uint32
}

func rosterOf(p []byte) []entry {
	f := p[rtpHead+frameHead:]
	var out []entry
	for len(f) >= 16 {
		n := int(binary.BigEndian.Uint32(f))
		e := f[16 : 16+n]
		name, rest, _ := bytes.Cut(e, []byte{0})
		out = append(out, entry{string(name), string(rest[1 : 1+int(rest[0])]), hex.EncodeToString(f[4:8]),
			binary.BigEndian.Uint32(f[8:]), binary.BigEndian.Uint32(f[12:])})
		f = f[16+n:]
	}
	return out
}

func TestRosterForwardAndLeaveAsUnity(t *testing.T) {
	ts := startServer(t, nil, func(s *xmppServer) { s.media.rosterGap = 5 * time.Millisecond })
	now := time.Now()
	a, b := dial(t, ts.addr), dial(t, ts.addr)
	a.login(node("1001"), mint(testKey, loginClaims("1001", now)))
	b.login(node("1002"), mint(testKey, loginClaims("1002", now)))
	join := func(tc *tclient, id, nick string) {
		tc.write("<presence to='" + testRoom + "/" + nick + "'><x xmlns='http://jabber.org/protocol/muc'><password>" +
			mint(testKey, joinClaims(id, testChannel, now)) + "</password></x></presence>")
		tc.until(func(e *elem) bool { return e.Local == "message" })
	}
	join(a, "1001", "a")
	pa := answerPort(t, a.invite(testRoom, "111"))
	lo := net.IPv4(127, 0, 0, 1)
	ua, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
	ub, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
	defer ua.Close()
	defer ub.Close()
	const roomA, roomB = 0x7e57c4a7, 0x7e57c4a7 // every member's room id is the same
	ua.WriteToUDP(gameFrame(0xa0a0a0a0, roomA, false, 0x0120, 0), &net.UDPAddr{IP: lo, Port: pa})
	got := packets(ua, 300*time.Millisecond)
	if len(got) != 3 {
		t.Fatalf("a alone: %d packets, want its roster 3 times: %x", len(got), got)
	}
	for _, p := range got {
		if e := rosterOf(p); frameType(p) != frameRoster || len(e) != 1 ||
			e[0] != (entry{node("1001"), "V1.111", "03200001", roomA, 0xa0a0a0a0}) {
			t.Fatalf("a's roster %x (%+v)", p, e)
		}
	}
	ua.WriteToUDP(gameFrame(0xa0a0a0a0, roomA, true, 0x4000, 1), &net.UDPAddr{IP: lo, Port: pa})
	if got := packets(ua, 150*time.Millisecond); len(got) != 0 {
		t.Fatalf("a's own voice came back: %x", got)
	}

	join(b, "1002", "b")
	pb := answerPort(t, b.invite(testRoom, "222"))
	ub.WriteToUDP(gameFrame(0xb0b0b0b0, roomB, false, 0x0120, 0), &net.UDPAddr{IP: lo, Port: pb})
	gb, ga := packets(ub, 300*time.Millisecond), packets(ua, 100*time.Millisecond)
	if len(gb) != 3 || len(ga) != 3 {
		t.Fatalf("rosters: b got %d, a got %d", len(gb), len(ga))
	}
	rb, ra := rosterOf(gb[0]), rosterOf(ga[0])
	wantA, wantB := entry{node("1001"), "V1.111", "03200001", roomA, 0xa0a0a0a0}, entry{node("1002"), "V1.222", "03200001", roomB, 0xb0b0b0b0}
	if len(rb) != 2 || rb[0] != wantA || rb[1] != wantB {
		t.Fatalf("b's roster %+v", rb)
	}
	if len(ra) != 1 || ra[0] != wantB {
		t.Fatalf("a's news of b %+v", ra)
	}
	if binary.BigEndian.Uint32(gb[0][8:]) == binary.BigEndian.Uint32(ga[0][8:]) {
		t.Fatal("a and b got one SSRC")
	}

	sent := gameFrame(0xa0a0a0a0, roomA, true, 0x4000, 2)
	ua.WriteToUDP(sent, &net.UDPAddr{IP: lo, Port: pa})
	heard := voiceFrom(t, ub, 0xa0a0a0a0, time.Second)
	if heard == nil {
		t.Fatal("b did not hear a")
	}
	want := forwardFrame(sent[rtpHead:])
	if !bytes.Equal(heard[rtpHead:], want) || binary.BigEndian.Uint32(heard[rtpHead+16:]) != 0x0001 ||
		!bytes.Equal(heard[8:12], gb[0][8:12]) {
		t.Fatalf("b heard %x, want %x under b's SSRC %x", heard, want, gb[0][8:12])
	}
	if got := packets(ua, 100*time.Millisecond); len(got) != 0 {
		t.Fatalf("a got its own voice back: %x", got)
	}
	ua.WriteToUDP(gameFrame(0xa0a0a0a0, roomA, false, 0x0120, 3), &net.UDPAddr{IP: lo, Port: pa})
	if got := packets(ub, 100*time.Millisecond); len(got) != 0 {
		t.Fatalf("a's idle frame reached b: %x", got)
	}

	// a's own ping is answered with the marker bit; nothing else changes.
	ping := append([]byte{0x80, 0x7e, 0, 9, 0, 0, 0, 0, 0xef, 0x68, 0xf2, 0xfd}, []byte("lmpp\x00\x00\x24\x33\x00\x05\x5b\xa3\x00\x00\x00\x01")...)
	ua.WriteToUDP(ping, &net.UDPAddr{IP: lo, Port: pa})
	pong := packets(ua, 150*time.Millisecond)
	if len(pong) != 1 || pong[0][1] != 0xfe || !bytes.Equal(pong[0][2:], ping[2:]) {
		t.Fatalf("ping answer %x", pong)
	}

	a.write("<presence to='" + testRoom + "/a' type='unavailable'/>")
	var leaves int
	for _, p := range packets(ub, 300*time.Millisecond) {
		if e := rosterOf(p); frameType(p) == frameRoster && len(e) == 1 &&
			e[0] == (entry{node("1001"), "V1.111", "01000002", roomB, 0xa0a0a0a0}) {
			leaves++
		}
	}
	if leaves != 3 {
		t.Fatalf("b got %d leave rosters of a", leaves)
	}
	ts.log.logged(t, node("1002")+`" speaks as b0b0b0b0`)
	a.c.Close()
	b.c.Close()
}

func TestKeepaliveAndPing(t *testing.T) {
	ts := startServer(t, nil, func(s *xmppServer) {
		s.media.tickEvery = 80 * time.Millisecond
		s.media.rosterGap = time.Millisecond
	})
	now := time.Now()
	a := dial(t, ts.addr)
	a.login(node("1001"), mint(testKey, loginClaims("1001", now)))
	a.write("<presence to='" + testRoom + "/a'><x xmlns='http://jabber.org/protocol/muc'><password>" +
		mint(testKey, joinClaims("1001", testChannel, now)) + "</password></x></presence>")
	a.until(func(e *elem) bool { return e.Local == "message" })
	port := answerPort(t, a.invite(testRoom, "111"))
	lo := net.IPv4(127, 0, 0, 1)
	u, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
	defer u.Close()
	u.WriteToUDP(gameFrame(0xa0a0a0a0, 0x7e57c4a7, false, 0x0120, 0), &net.UDPAddr{IP: lo, Port: port})
	var keepalives, pings int
	for _, p := range packets(u, 700*time.Millisecond) { // 80 ms ticks: 8 or so, 2 are enough on a busy machine
		switch {
		case frameType(p) == frameKeepalive:
			keepalives++
			if hex.EncodeToString(p[rtpHead:]) != unityKeepalive {
				t.Errorf("keepalive %x", p)
			}
		case p[1] == ptPing && string(p[rtpHead:rtpHead+4]) == "lmpp":
			pings++
		}
	}
	if keepalives < 2 || pings < 2 {
		t.Errorf("%d keepalives, %d pings in 700 ms", keepalives, pings)
	}
}

// A game that stops sending (its PC asleep, its network gone, the process hung) while its XMPP connection stays open
// leaves the room once the server has heard nothing on its call for the prelogin's LostRTPTimeout: the others' member
// list, which the game counts its channel's players from, drops it then. A game that keeps sending stays.
func TestASilentGameLeavesItsRoom(t *testing.T) {
	ts := startServer(t, nil, func(s *xmppServer) {
		s.media.tickEvery = 40 * time.Millisecond
		s.media.lostAfter = 300 * time.Millisecond
		s.media.rosterGap = time.Millisecond
	})
	now := time.Now()
	a, b := dial(t, ts.addr), dial(t, ts.addr)
	a.login(node("1001"), mint(testKey, loginClaims("1001", now)))
	b.login(node("1002"), mint(testKey, loginClaims("1002", now)))
	join := func(tc *tclient, id, nick string) {
		tc.write("<presence to='" + testRoom + "/" + nick + "'><x xmlns='http://jabber.org/protocol/muc'><password>" +
			mint(testKey, joinClaims(id, testChannel, now)) + "</password></x></presence>")
		tc.until(func(e *elem) bool { return e.Local == "message" })
	}
	join(a, "1001", "a")
	join(b, "1002", "b")
	pa, pb := answerPort(t, a.invite(testRoom, "111")), answerPort(t, b.invite(testRoom, "222"))
	lo := net.IPv4(127, 0, 0, 1)
	ua, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
	ub, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
	defer ua.Close()
	defer ub.Close()
	ua.WriteToUDP(gameFrame(0xa0a0a0a0, 0x7e57c4a7, false, 0x0120, 0), &net.UDPAddr{IP: lo, Port: pa})
	stop := make(chan struct{})
	defer close(stop)
	go func() { // b's game idles as the 1.74 client does: an idle frame a few times a second
		for seq := uint16(0); ; seq++ {
			ub.WriteToUDP(gameFrame(0xb0b0b0b0, 0x7e57c4a7, false, 0x0120, seq), &net.UDPAddr{IP: lo, Port: pb})
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
	}()

	// a sends nothing more, on UDP or XMPP, and keeps its connection open.
	b.c.SetReadDeadline(time.Now().Add(3 * time.Second))
	b.until(func(e *elem) bool {
		return e.Local == "presence" && e.attr("from") == testRoom+"/a" && e.attr("type") == "unavailable"
	})
	ts.log.logged(t, node("1001")+`": call "111" ended, its game sent nothing for`)
	if lines := ts.log.with(node("1002") + `": call "222" ended`); len(lines) != 0 {
		t.Fatalf("b, which kept sending, lost its call: %q", lines)
	}
}

// A game gone between its invite and its first frame (its PC asleep, its network lost) leaves its room too: the cut
// counts from the call's start, not from a first frame that never comes.
func TestAGameGoneBeforeItsFirstFrameLeavesItsRoom(t *testing.T) {
	ts := startServer(t, nil, func(s *xmppServer) {
		s.media.tickEvery = 40 * time.Millisecond
		s.media.lostAfter = 300 * time.Millisecond
		s.media.rosterGap = time.Millisecond
	})
	now := time.Now()
	a, b := dial(t, ts.addr), dial(t, ts.addr)
	a.login(node("1001"), mint(testKey, loginClaims("1001", now)))
	b.login(node("1002"), mint(testKey, loginClaims("1002", now)))
	for _, p := range []struct {
		tc       *tclient
		id, nick string
	}{{a, "1001", "a"}, {b, "1002", "b"}} {
		p.tc.write("<presence to='" + testRoom + "/" + p.nick + "'><x xmlns='http://jabber.org/protocol/muc'><password>" +
			mint(testKey, joinClaims(p.id, testChannel, now)) + "</password></x></presence>")
		p.tc.until(func(e *elem) bool { return e.Local == "message" })
	}
	answerPort(t, a.invite(testRoom, "111")) // a's game never sends a packet

	b.c.SetReadDeadline(time.Now().Add(3 * time.Second))
	b.until(func(e *elem) bool {
		return e.Local == "presence" && e.attr("from") == testRoom+"/a" && e.attr("type") == "unavailable"
	})
	ts.log.logged(t, node("1001")+`": call "111" ended, its game sent nothing for`)
}

// A game that called its room again (a new call id) before its silent old call was cut stays in the room: the cut ends
// only the old call, and the others are told nothing.
func TestTheCutLeavesTheGamesNewCall(t *testing.T) {
	ts := startServer(t, nil, func(s *xmppServer) {
		s.media.tickEvery = 40 * time.Millisecond
		s.media.lostAfter = 300 * time.Millisecond
		s.media.rosterGap = time.Millisecond
	})
	now := time.Now()
	a, b := dial(t, ts.addr), dial(t, ts.addr)
	a.login(node("1001"), mint(testKey, loginClaims("1001", now)))
	b.login(node("1002"), mint(testKey, loginClaims("1002", now)))
	for _, p := range []struct {
		tc       *tclient
		id, nick string
	}{{a, "1001", "a"}, {b, "1002", "b"}} {
		p.tc.write("<presence to='" + testRoom + "/" + p.nick + "'><x xmlns='http://jabber.org/protocol/muc'><password>" +
			mint(testKey, joinClaims(p.id, testChannel, now)) + "</password></x></presence>")
		p.tc.until(func(e *elem) bool { return e.Local == "message" })
	}
	lo := net.IPv4(127, 0, 0, 1)
	old, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
	ua, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
	defer old.Close()
	defer ua.Close()
	po := answerPort(t, a.invite(testRoom, "111")) // the old call: one frame, then nothing
	old.WriteToUDP(gameFrame(0xa0a0a0a0, 0x7e57c4a7, false, 0x0120, 0), &net.UDPAddr{IP: lo, Port: po})
	pa := answerPort(t, a.invite(testRoom, "333"))
	stop := make(chan struct{})
	defer close(stop)
	go func() { // the new call idles as the 1.74 client does
		for seq := uint16(0); ; seq++ {
			ua.WriteToUDP(gameFrame(0xa0a0a0a0, 0x7e57c4a7, false, 0x0120, seq), &net.UDPAddr{IP: lo, Port: pa})
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
	}()

	ts.log.logged(t, node("1001")+`": call "111" ended, its game sent nothing for`)
	time.Sleep(200 * time.Millisecond) // the new call lives on past the old one's cut
	if lines := ts.log.with(node("1001") + `": call "333" ended`); len(lines) != 0 {
		t.Fatalf("the game's new call ended with its old one: %q", lines)
	}
	if lines := ts.log.with(node("1001")+`" left`, testRoom); len(lines) != 0 {
		t.Fatalf("the game left the room while its new call was in it: %q", lines)
	}
}

// An account's sender id is its own while it has a call or used it within idGrace: no other account may use it (a
// voice under a teammate's name); a 0 id, ids switched in a call and another stream are dropped. After the grace, with
// no call, another account may take it, so that an id taken first by someone else cannot keep its owner out of voice.
func TestSenderIDBoundToAccount(t *testing.T) {
	lo := net.IPv4(127, 0, 0, 1)
	const room = 0x7e57c4a7
	type p struct {
		u    *net.UDPConn
		tc   *tclient
		port int
	}
	ts := startServer(t, nil, func(s *xmppServer) { s.media.rosterGap = time.Millisecond })
	clock := time.Now()
	var cmu sync.Mutex
	ts.media.mu.Lock()
	ts.media.now = func() time.Time { cmu.Lock(); defer cmu.Unlock(); return clock }
	ts.media.mu.Unlock()
	in := func(id, nick, callid string) p {
		now := time.Now()
		tc := dial(t, ts.addr)
		tc.login(node(id), mint(testKey, loginClaims(id, now)))
		tc.write("<presence to='" + testRoom + "/" + nick + "'><x xmlns='http://jabber.org/protocol/muc'><password>" +
			mint(testKey, joinClaims(id, testChannel, now)) + "</password></x></presence>")
		tc.until(func(e *elem) bool { return e.Local == "message" })
		u, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
		x := p{u, tc, answerPort(t, tc.invite(testRoom, callid))}
		t.Cleanup(func() { u.Close(); tc.c.Close() })
		return x
	}
	send := func(x p, f []byte) { x.u.WriteToUDP(f, &net.UDPAddr{IP: lo, Port: x.port}) }
	heardFrom := func(u *net.UDPConn) []uint32 {
		var out []uint32
		for _, pk := range packets(u, 200*time.Millisecond) {
			if frameType(pk) == frameSender {
				out = append(out, binary.BigEndian.Uint32(pk[rtpHead+4:]))
			}
		}
		return out
	}
	a, b, c := in("1001", "a", "111"), in("1002", "b", "222"), in("1003", "c", "333")
	send(a, gameFrame(0xa0a0a0a0, room, false, 0x0120, 0))
	send(c, gameFrame(0xc0c0c0c0, room, false, 0x0120, 0))
	ts.log.logged(t, node("1003")+`" speaks as c0c0c0c0`)
	packets(c.u, 100*time.Millisecond)
	send(b, gameFrame(0xa0a0a0a0, room, true, 0x4000, 1)) // a's id
	send(b, gameFrame(0, room, true, 0x4000, 2))          // the server's
	if got := heardFrom(c.u); len(got) != 0 {
		t.Fatalf("c heard %08x from a refused b", got)
	}
	send(c, gameFrame(0xc0c0c0c0, room, true, 0x4000, 1)) // b, refused, must not listen in
	if got := heardFrom(b.u); len(got) != 0 {
		t.Fatalf("refused b heard %08x", got)
	}
	send(b, gameFrame(0xb0b0b0b0, room, true, 0x4000, 3))           // its own
	send(b, gameFrame(0xb1b1b1b1, room, true, 0x4000, 4))           // switched in the call
	send(b, gameFrameIn(0x1234, 0xb0b0b0b0, room, true, 0x4000, 5)) // its ids in another stream
	if got := heardFrom(c.u); len(got) != 1 || got[0] != 0xb0b0b0b0 {
		t.Fatalf("c heard %08x, want b's own id once", got)
	}
	ts.media.mu.Lock()
	legB := ts.media.legs[b.port]
	ts.media.mu.Unlock()
	if n := legB.refused.Load(); n != 4 {
		t.Errorf("%d frames of b refused, want 4", n)
	}
	ts.log.logged(t, node("1002")+`": voice frames under the sender id a0a0a0a0 dropped: the sender id of another account`)

	// a leaves: its id is still its own for idGrace, then d may take it.
	a.tc.write("<presence to='" + testRoom + "/a' type='unavailable'/>")
	ts.log.logged(t, node("1001")+`" left`)
	d := in("1004", "d", "444")
	send(d, gameFrame(0xa0a0a0a0, room, false, 0x0120, 1))
	ts.log.logged(t, node("1004")+`": voice frames under the sender id a0a0a0a0 dropped`)
	cmu.Lock()
	clock = clock.Add(idGrace + time.Second)
	cmu.Unlock()
	send(d, gameFrame(0xa0a0a0a0, room, false, 0x0120, 2))
	ts.log.logged(t, node("1004")+`" speaks as a0a0a0a0`)
	// b's id, used by its live call however long ago, stays b's.
	e := in("1005", "e", "555")
	send(e, gameFrame(0xb0b0b0b0, room, false, 0x0120, 1))
	ts.log.logged(t, node("1005")+`": voice frames under the sender id b0b0b0b0 dropped: the sender id of another account`)
}

// Catches: a forwarded voice frame stamped with the time it reached the server, which carries the talker's network jitter
// into the listener's playback as gaps and overlaps (choppy voice across the internet, 2026-12-04). The talker's frames
// are 20 ms apart by their own timestamps and sent 2 to 38 ms apart: the listener must get them exactly 640 (20 ms of
// 32 kHz) apart. After a pause longer than spurtGap the next frame is tied to the listener's clock again, and a talker
// whose timestamps do not move gets the listener's clock, as before.
func TestAForwardedFrameKeepsTheTalkersSpacing(t *testing.T) {
	ts := startServer(t, nil, func(s *xmppServer) { s.media.rosterGap = 5 * time.Millisecond; s.media.hold = voiceHold })
	now := time.Now()
	a, b := dial(t, ts.addr), dial(t, ts.addr)
	defer a.c.Close()
	defer b.c.Close()
	a.login(node("1001"), mint(testKey, loginClaims("1001", now)))
	b.login(node("1002"), mint(testKey, loginClaims("1002", now)))
	lo := net.IPv4(127, 0, 0, 1)
	ua, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
	ub, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
	defer ua.Close()
	defer ub.Close()
	const room = 0x7e57c4a7
	var pa int
	for _, m := range []struct {
		tc     *tclient
		id     string
		u      *net.UDPConn
		sender uint32
	}{{a, "1001", ua, 0xa0a0a0a0}, {b, "1002", ub, 0xb0b0b0b0}} {
		m.tc.write("<presence to='" + testRoom + "/" + m.id + "'><x xmlns='http://jabber.org/protocol/muc'><password>" +
			mint(testKey, joinClaims(m.id, testChannel, now)) + "</password></x></presence>")
		m.tc.until(func(e *elem) bool { return e.Local == "message" })
		port := answerPort(t, m.tc.invite(testRoom, m.id))
		m.u.WriteToUDP(gameFrame(m.sender, room, false, 0x0120, 0), &net.UDPAddr{IP: lo, Port: port})
		packets(m.u, 100*time.Millisecond)
		if m.u == ua {
			pa = port
		}
	}
	packets(ua, 50*time.Millisecond)
	send := func(frame []byte) { ua.WriteToUDP(frame, &net.UDPAddr{IP: lo, Port: pa}) }
	stamps := func(n int) []uint32 {
		var out []uint32
		for len(out) < n {
			p := voiceFrom(t, ub, 0xa0a0a0a0, time.Second)
			if p == nil {
				t.Fatalf("b heard %d of a's %d frames", len(out), n)
			}
			out = append(out, binary.BigEndian.Uint32(p[4:]))
		}
		return out
	}

	gaps := []time.Duration{2, 38, 9, 31, 20, 4, 36, 15, 25}
	for i, g := range append([]time.Duration{0}, gaps...) {
		time.Sleep(g * time.Millisecond)
		send(gameFrame(0xa0a0a0a0, room, true, 0x4000, uint16(10+i)))
	}
	got := stamps(len(gaps) + 1)
	for i := 1; i < len(got); i++ {
		if d := got[i] - got[i-1]; d != 640 {
			t.Errorf("frames %d and %d are %d apart on b's stream, want the talker's 640 (sent %d ms apart): %v", i-1, i, d, gaps[i-1], got)
		}
	}

	// a pause, then a spurt: tied to b's clock again, not 640 after the last
	time.Sleep(spurtGap + 300*time.Millisecond)
	send(gameFrame(0xa0a0a0a0, room, true, 0x4000, uint16(10+len(gaps)+1)))
	after := stamps(1)[0]
	if d := after - got[len(got)-1]; d < 32*1000 {
		t.Errorf("after a %v pause the next frame is %d after the last (%v): not tied to b's clock again", spurtGap+300*time.Millisecond, d, time.Duration(d/32)*time.Millisecond)
	}

	// a talker whose timestamp does not move: b's clock, frames in order
	still := gameFrame(0xa0a0a0a0, room, true, 0x4000, 40)
	for range 3 {
		time.Sleep(30 * time.Millisecond)
		send(still)
	}
	flat := stamps(3)
	if !(flat[0] < flat[1] && flat[1] < flat[2]) {
		t.Errorf("frames of one timestamp were stamped %v: not by b's clock", flat)
	}
	a.write("<presence to='" + testRoom + "/1001' type='unavailable'/>")
	ts.log.logged(t, "its voice's jitter")
}

// Catches: two members talking at once reaching a listener as two packets per 20 ms on two timestamp lines, one per
// talker, which the listener's game played as stutter that got worse the more people talked (2026-12-05). Unity's server
// sends one packet per slot with both frames, the second without its marker, every packet 640 after the last.
func TestTwoTalkersShareOnePacketPerSlot(t *testing.T) {
	ts := startServer(t, nil, func(s *xmppServer) { s.media.rosterGap = 5 * time.Millisecond; s.media.hold = voiceHold })
	now := time.Now()
	lo := net.IPv4(127, 0, 0, 1)
	const room = 0x7e57c4a7
	type member struct {
		u      *net.UDPConn
		port   int
		sender uint32
	}
	var ms []member
	for i, id := range []string{"1001", "1002", "1003"} {
		tc := dial(t, ts.addr)
		defer tc.c.Close()
		tc.login(node(id), mint(testKey, loginClaims(id, now)))
		tc.write("<presence to='" + testRoom + "/" + id + "'><x xmlns='http://jabber.org/protocol/muc'><password>" +
			mint(testKey, joinClaims(id, testChannel, now)) + "</password></x></presence>")
		tc.until(func(e *elem) bool { return e.Local == "message" })
		u, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
		defer u.Close()
		m := member{u, answerPort(t, tc.invite(testRoom, id)), uint32(0xa0a0a0a0 + i)}
		u.WriteToUDP(gameFrame(m.sender, room, false, 0x0120, 0), &net.UDPAddr{IP: lo, Port: m.port})
		ms = append(ms, m)
	}
	for _, m := range ms {
		packets(m.u, 150*time.Millisecond) // rosters
	}
	a, b, c := ms[0], ms[1], ms[2]
	const n = 12
	start := time.Now()
	for i := range n {
		// a talks every 20 ms; b's frames come 0 to 10 ms after a's, at an uneven pace
		slot := start.Add(time.Duration(i) * voiceSlot)
		time.Sleep(time.Until(slot))
		a.u.WriteToUDP(gameFrame(a.sender, room, true, 0x4000, uint16(1+i)), &net.UDPAddr{IP: lo, Port: a.port})
		time.Sleep(time.Until(slot.Add(time.Duration(i%3*5) * time.Millisecond)))
		b.u.WriteToUDP(gameFrame(b.sender, room, true, 0x4000, uint16(301+i)), &net.UDPAddr{IP: lo, Port: b.port})
	}
	var got [][]byte
	for _, p := range packets(c.u, 500*time.Millisecond) {
		if frameType(p) == frameSender {
			got = append(got, p)
		}
	}
	both := 0
	for i, p := range got {
		f := p[rtpHead:]
		size := int(binary.BigEndian.Uint16(f[2:])>>6) + 2
		if size == len(f) {
			continue
		}
		next := f[size:]
		if len(next) != size-2 || binary.BigEndian.Uint32(next[2:]) != b.sender || binary.BigEndian.Uint32(f[4:]) != a.sender {
			t.Fatalf("packet %d holds %x: want a's frame whole, then b's without its marker", i, f)
		}
		both++
		if i > 0 {
			if d := binary.BigEndian.Uint32(p[4:]) - binary.BigEndian.Uint32(got[i-1][4:]); d != slotStamp {
				t.Errorf("packets %d and %d are %d apart on c's stream, want one slot (%d)", i-1, i, d, slotStamp)
			}
		}
	}
	if both < n-2 {
		t.Fatalf("c got %d packets, %d with both talkers' frames: want about %d", len(got), both, n)
	}
}

// A call that hears voice gets no keepalive frame and its pings take no sequence number, as from Unity's server: the
// client plays each of either in a voice stream as 20 ms of silence. Its voice packets are numbered one after another.
func TestNoKeepaliveOrPingNumberInVoice(t *testing.T) {
	ts := startServer(t, nil, func(s *xmppServer) {
		s.media.tickEvery = 60 * time.Millisecond
		s.media.rosterGap = 5 * time.Millisecond
		s.media.hold = voiceHold
	})
	now := time.Now()
	lo := net.IPv4(127, 0, 0, 1)
	const room = 0x7e57c4a7
	var us []*net.UDPConn
	var ports []int
	for i, id := range []string{"1001", "1002"} {
		tc := dial(t, ts.addr)
		defer tc.c.Close()
		tc.login(node(id), mint(testKey, loginClaims(id, now)))
		tc.write("<presence to='" + testRoom + "/" + id + "'><x xmlns='http://jabber.org/protocol/muc'><password>" +
			mint(testKey, joinClaims(id, testChannel, now)) + "</password></x></presence>")
		tc.until(func(e *elem) bool { return e.Local == "message" })
		u, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
		defer u.Close()
		port := answerPort(t, tc.invite(testRoom, id))
		u.WriteToUDP(gameFrame(uint32(0xa0a0a0a0+i), room, false, 0x0120, 0), &net.UDPAddr{IP: lo, Port: port})
		us, ports = append(us, u), append(ports, port)
	}
	packets(us[1], 150*time.Millisecond) // rosters
	const n = 30                         // 600 ms of voice: ten ticks
	start := time.Now()
	for i := range n {
		time.Sleep(time.Until(start.Add(time.Duration(i) * voiceSlot)))
		us[0].WriteToUDP(gameFrame(0xa0a0a0a0, room, true, 0x4000, uint16(1+i)), &net.UDPAddr{IP: lo, Port: ports[0]})
	}
	got := packets(us[1], 400*time.Millisecond)
	// in the order sent: a loopback can deliver two packets the other way round (23 in 200,000 here), as a network
	// can, and the client takes them by number; a ping repeats the number of the packet before it
	seq0 := binary.BigEndian.Uint16(got[0][2:])
	sort.SliceStable(got, func(i, j int) bool {
		a, b := int16(binary.BigEndian.Uint16(got[i][2:])-seq0), int16(binary.BigEndian.Uint16(got[j][2:])-seq0)
		if a != b {
			return a < b
		}
		return got[i][1]&0x7f != ptPing && got[j][1]&0x7f == ptPing
	})
	first, last := -1, -1
	for i, p := range got {
		if p[1]&0x7f == ptVoice && frameType(p) == frameSender {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 || last-first < n-2 {
		t.Fatalf("b got %d packets, voice from %d to %d", len(got), first, last)
	}
	pings, voice := 0, 0
	prev := binary.BigEndian.Uint16(got[first][2:])
	heard := binary.BigEndian.Uint32(got[first][4:]) // the stamp of the last voice packet, 32 per ms
	tick := uint32(60 * slotStamp / 20)              // tickEvery in stamps
	for _, p := range got[first+1 : last+1] {
		seq, stamp := binary.BigEndian.Uint16(p[2:]), binary.BigEndian.Uint32(p[4:])
		switch {
		case p[1]&0x7f == ptPing:
			pings++
			if seq != prev {
				t.Errorf("a ping in voice is numbered %d after %d: want the same number", seq, prev)
			}
		case frameType(p) == frameKeepalive:
			// one is due only when the call heard no voice for a tick: a test sender held up longer than the hold
			// (a busy machine) starts a new spurt, and the voice stops for real
			if stamp-heard < tick {
				t.Errorf("a keepalive in voice (seq %d) %d ms after the last voice, want none within %d", seq,
					(stamp-heard)/32, tick/32)
			}
		default:
			heard = stamp
			voice++
			if seq != prev+1 {
				t.Errorf("voice packet numbered %d after %d", seq, prev)
			}
		}
		prev = seq
	}
	if pings < 3 || voice < n-3 {
		t.Fatalf("%d pings and %d voice packets in voice", pings, voice)
	}
}

// framesOf lists the frames of a server packet as type and sender: the first whole, each next one without its marker.
func framesOf(p []byte) (out [][2]uint32) {
	f := p[rtpHead:]
	for first := true; len(f) >= 6; first = false {
		head := f
		if first {
			head = f[2:]
		}
		w := binary.BigEndian.Uint16(head)
		size := int(w>>6) + 2
		if !first {
			size -= 2
		}
		out = append(out, [2]uint32{uint32(w & 0x3f), binary.BigEndian.Uint32(head[2:])})
		if size <= 0 || size > len(f) {
			break
		}
		f = f[size:]
	}
	return out
}

// A member who leaves or joins while another talks is told in the talker's voice packets, as from Unity's server: sent
// as packets of their own, the three roster copies each took a sequence number, which the client played as 20 ms of
// silence in everyone's voice.
func TestARosterRidesInTheVoice(t *testing.T) {
	ts := startServer(t, nil, func(s *xmppServer) { s.media.rosterGap = 20 * time.Millisecond; s.media.hold = voiceHold })
	now := time.Now()
	lo := net.IPv4(127, 0, 0, 1)
	const room = 0x7e57c4a7
	type member struct {
		tc     *tclient
		u      *net.UDPConn
		port   int
		sender uint32
	}
	enter := func(i int, id string) member {
		tc := dial(t, ts.addr)
		tc.login(node(id), mint(testKey, loginClaims(id, now)))
		tc.write("<presence to='" + testRoom + "/" + id + "'><x xmlns='http://jabber.org/protocol/muc'><password>" +
			mint(testKey, joinClaims(id, testChannel, now)) + "</password></x></presence>")
		tc.until(func(e *elem) bool { return e.Local == "message" })
		u, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
		m := member{tc, u, answerPort(t, tc.invite(testRoom, id)), uint32(0xa0a0a0a0 + i)}
		u.WriteToUDP(gameFrame(m.sender, room, false, 0x0120, 0), &net.UDPAddr{IP: lo, Port: m.port})
		return m
	}
	var ms []member
	for i, id := range []string{"1001", "1002", "1003"} {
		ms = append(ms, enter(i, id))
	}
	for _, m := range ms {
		defer m.tc.c.Close()
		defer m.u.Close()
		packets(m.u, 150*time.Millisecond) // rosters
	}
	a, b, c := ms[0], ms[1], ms[2]
	const n = 60 // 1.2 s of a's voice
	done := make(chan struct{})
	go func() {
		defer close(done)
		start := time.Now()
		for i := range n {
			time.Sleep(time.Until(start.Add(time.Duration(i) * voiceSlot)))
			a.u.WriteToUDP(gameFrame(a.sender, room, true, 0x4000, uint16(1+i)), &net.UDPAddr{IP: lo, Port: a.port})
		}
	}()
	got := make(chan [][]byte)
	go func() { got <- packets(b.u, 1800*time.Millisecond) }()
	time.Sleep(300 * time.Millisecond)
	c.tc.write("<presence to='" + testRoom + "/1003' type='unavailable'/>")
	time.Sleep(300 * time.Millisecond)
	d := enter(3, "1004")
	defer d.tc.c.Close()
	defer d.u.Close()
	<-done
	all := <-got

	first, last := -1, -1
	for i, p := range all {
		for _, f := range framesOf(p) {
			if f == [2]uint32{frameSender, a.sender} {
				if first < 0 {
					first = i
				}
				last = i
			}
		}
	}
	if first < 0 || last-first < n-5 {
		t.Fatalf("b got %d packets, a's voice from %d to %d", len(all), first, last)
	}
	rosters := 0
	prev := binary.BigEndian.Uint16(all[first][2:])
	for i, p := range all[first+1 : last+1] {
		if p[1]&0x7f == ptPing {
			continue
		}
		seq := binary.BigEndian.Uint16(p[2:])
		if seq != prev+1 {
			t.Errorf("packet %d numbered %d after %d", first+1+i, seq, prev)
		}
		prev = seq
		fs := framesOf(p)
		if len(fs) == 0 || fs[0] != [2]uint32{frameSender, a.sender} {
			t.Errorf("packet %d (seq %d) in a's voice holds %v, not a's frame first", first+1+i, seq, fs)
		}
		for _, f := range fs[1:] {
			if f[0] == frameRoster {
				rosters++
			}
		}
	}
	if rosters != 6 {
		t.Errorf("%d roster frames rode in a's voice: want c's leave and d's join 3 times each", rosters)
	}
}

// A roster copy of a call that is no longer in the room is dropped at the next slot, so the room's pacer can stop; one
// queued after the call closed is not taken.
func TestARosterCopyOfACallGoneIsDropped(t *testing.T) {
	srv := &mediaServer{rosterRepeat: 3}
	in, gone := &leg{srv: srv, stop: make(chan struct{})}, &leg{srv: srv, stop: make(chan struct{})}
	r := &mediaRoom{epoch: time.Now(), talk: map[*leg]*talker{}}
	r.members.Store(&[]*leg{in})
	r.ride = map[*leg][]riding{gone: {{f: serverFrame(frameRoster, flagRoster, nil), left: 3}}}
	r.sendLocked(1)
	if _, ok := r.ride[gone]; ok || r.queuedLocked() {
		t.Fatalf("the copy of a call not in the room stays: %v", r.ride)
	}
	close(gone.stop)
	gone.inRoom.Store(r)
	r.pacing = true // no pacer started by the test
	gone.roster(serverFrame(frameRoster, flagRoster, nil))
	if len(r.ride) != 0 {
		t.Fatalf("a closed call took a roster copy: %v", r.ride)
	}
}

// slotRoom is a room of a listener and n talkers whose frames are size bytes (the game's are 91 to 151, 2026-12-05),
// for sendLocked: fill queues every talker's frame for a slot, and the listener's packets come to u.
func slotRoom(t *testing.T, n, size int) (r *mediaRoom, to *leg, u *net.UDPConn, fill func(s int64)) {
	t.Helper()
	lo := net.IPv4(127, 0, 0, 1)
	u, err := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { u.Close() })
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	srv := &mediaServer{rosterRepeat: 3}
	to = &leg{srv: srv, stop: make(chan struct{}), conn: c, opened: time.Now()}
	at := u.LocalAddr().(*net.UDPAddr).AddrPort()
	to.peer.Store(&at)
	r = &mediaRoom{epoch: time.Now(), talk: map[*leg]*talker{}, ride: map[*leg][]riding{}}
	members := []*leg{to}
	for range n {
		m := &leg{srv: srv, stop: make(chan struct{})}
		members = append(members, m)
		r.talk[m] = &talker{}
	}
	r.members.Store(&members)
	f := make([]byte, size)
	binary.BigEndian.PutUint16(f, 0x6003|uint16(size-2)<<6)
	fill = func(s int64) {
		for _, m := range members[1:] {
			r.talk[m].q[s%talkQueue] = queued{slot: s, on: true, f: f}
		}
	}
	return r, to, u, fill
}

// A slot of many talkers goes in one packet that fits an Ethernet MTU: before, the frames of 12 talkers of the game's
// sizes made a datagram of about 1800 bytes, cut in two on its way, and the slot was lost with either half.
func TestAPacketOfManyTalkersFitsAnMTU(t *testing.T) {
	for _, c := range []struct{ talkers, fit int }{{5, 5}, {6, 6}, {11, 9}} {
		r, to, u, fill := slotRoom(t, c.talkers, 151)
		fill(1)
		r.sendLocked(1)
		got := packets(u, 100*time.Millisecond)
		if len(got) != 1 || len(got[0])-rtpHead > packetMost {
			t.Fatalf("%d talkers: %d packets (%d sent), want one of at most %d bytes of frames", c.talkers, len(got),
				to.out.Load(), packetMost)
		}
		want := 151 + (c.fit-1)*149
		if len(got[0])-rtpHead != want || to.forwarded.Load() != uint64(c.fit) || to.overflow.Load() != uint64(c.talkers-c.fit) {
			t.Errorf("%d talkers: %d bytes of frames, %d forwarded, %d left out; want %d, %d, %d", c.talkers,
				len(got[0])-rtpHead, to.forwarded.Load(), to.overflow.Load(), want, c.fit, c.talkers-c.fit)
		}
	}
}

// A repeat of a roster frame that finds a slot full of voice never goes as a packet of its own (its sequence number
// would be 20 ms of silence in all voice): it waits, and after rideWaitMost slots it goes first and the voice takes the
// rest.
func TestARosterCopyWaitsForRoomAndDoesNotStarve(t *testing.T) {
	r, to, u, fill := slotRoom(t, 11, 151)
	roster := make([]byte, 300)
	binary.BigEndian.PutUint16(roster, 0x6003|uint16(len(roster)-2)<<6|frameRoster)
	r.ride[to] = []riding{{f: roster, left: 1, sent: 2}}
	for s := int64(1); s <= rideWaitMost+1; s++ {
		fill(s)
		r.sendLocked(s)
		got := packets(u, 50*time.Millisecond)
		if len(got) != 1 {
			t.Fatalf("slot %d: %d packets, want one", s, len(got))
		}
		frames := len(got[0]) - rtpHead
		if frames > packetMost {
			t.Fatalf("slot %d: %d bytes of frames", s, frames)
		}
		rode := len(r.ride[to]) == 0
		if s <= rideWaitMost && rode {
			t.Fatalf("slot %d: the copy went in a full slot (%d bytes)", s, frames)
		}
		if s == rideWaitMost+1 && !rode {
			t.Fatalf("slot %d: the copy still waits after %d slots", s, rideWaitMost)
		}
	}
	if r.queuedLocked() {
		t.Errorf("the room still has work after the copy went: %v", r.ride)
	}
}

// rosterSenders reads the roster frames of a server packet (each frame's size from its own header: the first whole, each
// next one without its marker) and returns the sender ids of their entries, or an error at a size that does not add up.
func rosterSenders(p []byte) ([]uint32, error) {
	var out []uint32
	f := p[rtpHead:]
	for first := true; len(f) > 0; first = false {
		head := f
		if first {
			head = f[2:]
		}
		w := binary.BigEndian.Uint16(head)
		size := int(w>>6) + 2
		if !first {
			size -= 2
		}
		if size > len(f) || size < frameHead-2 {
			return out, fmt.Errorf("a frame of %d bytes in %d left", size, len(f))
		}
		if w&0x3f == frameRoster {
			e := head[frameHead-2 : size-(len(f)-len(head))]
			for len(e) >= 16 {
				n := int(binary.BigEndian.Uint32(e))
				if 16+n > len(e) {
					return out, fmt.Errorf("an entry of %d bytes in %d left", n, len(e)-16)
				}
				out = append(out, binary.BigEndian.Uint32(e[12:]))
				e = e[16+n:]
			}
			if len(e) != 0 {
				return out, fmt.Errorf("%d bytes after the last entry", len(e))
			}
		}
		f = f[size:]
	}
	return out, nil
}

// A custom game's match channel holds its 12 players and their spectators. A roster of them does not fit one frame
// (its size has 10 bits, at most 1023 bytes: about 10 members of the game's name lengths), so the server splits it; a
// room of 18 from one address takes the limits of a LAN host's calls_per_address 54; and the last to join hears the first.
func TestARoomOfElevenAndOfEighteen(t *testing.T) {
	for _, n := range []int{11, 18} {
		t.Run(fmt.Sprint(n), func(t *testing.T) { roomOf(t, n) })
	}
}

func roomOf(t *testing.T, n int) {
	lan, err := Config{Domain: "voice.test.invalid", Issuer: "openwatch", Bind: "127.0.0.1", PublicHost: "127.0.0.1", Key: testKey, CallsPerAddress: 54}.settings()
	if err != nil || lan.callsPerIP != 54 || lan.maxConnsPerIP != 18 {
		t.Fatalf("calls_per_address 54: %d calls and %d connections per address (%v), want 54 and 18", lan.callsPerIP, lan.maxConnsPerIP, err)
	}
	ts := startServer(t, func(c *settings) {
		lo := freeMediaRange(t, 40)
		c.mediaPorts = [2]int{lo, lo + 39}
		c.callsPerIP, c.maxConnsPerIP = lan.callsPerIP, lan.maxConnsPerIP
	}, func(s *xmppServer) { s.media.rosterGap = 5 * time.Millisecond })
	now := time.Now()
	lo := net.IPv4(127, 0, 0, 1)
	const room = 0x7e57c4a7
	type member struct {
		u      *net.UDPConn
		port   int
		sender uint32
	}
	var ms []member
	for i := range n {
		id := fmt.Sprintf("%016x", 0x19a71751+i) // the game's own names: ".openwatch.ow<16 hex>.", 30 bytes
		tc := dial(t, ts.addr)
		defer tc.c.Close()
		res := fmt.Sprintf("%04d-140068-798022-78f4801c54d1f64d", i) // a resource as long as the Vivox library's
		tc.res = res
		tc.login(node(id), mint(testKey, loginClaims(id, now)))
		tc.write("<presence to='" + testRoom + "/" + res + "'><x xmlns='http://jabber.org/protocol/muc'><password>" +
			mint(testKey, joinClaims(id, testChannel, now)) + "</password></x></presence>")
		tc.until(func(e *elem) bool { return e.Local == "message" })
		u, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
		defer u.Close()
		m := member{u, answerPort(t, tc.invite(testRoom, fmt.Sprintf("%010d", 1910196284+i))), uint32(0xa0a0a000 + i)}
		u.WriteToUDP(gameFrame(m.sender, room, false, 0x0120, 0), &net.UDPAddr{IP: lo, Port: m.port})
		ms = append(ms, m)
	}
	last := ms[n-1]
	seen := map[uint32]bool{}
	for _, p := range packets(last.u, 400*time.Millisecond) {
		senders, err := rosterSenders(p)
		if err != nil {
			t.Fatalf("the last joiner's roster packet of %d bytes: %v", len(p), err)
		}
		for _, s := range senders {
			seen[s] = true
		}
	}
	for _, m := range ms {
		if !seen[m.sender] {
			t.Errorf("the last joiner's roster has no entry for %08x (%d of %d seen)", m.sender, len(seen), n)
		}
	}
	for _, m := range ms[:n-1] {
		packets(m.u, 50*time.Millisecond)
	}
	first := ms[0]
	first.u.WriteToUDP(gameFrame(first.sender, room, true, 0x4000, 1), &net.UDPAddr{IP: lo, Port: first.port})
	if voiceFrom(t, last.u, first.sender, time.Second) == nil {
		t.Fatal("the last joiner did not hear the first")
	}
}

// A joiner of a room of 11 or more gets its roster in several frames. With voice due in every slot, each frame's first
// copy goes ahead of the voice and ahead of any repeat: a roster that fits one packet of packetMost bytes (11 or 13
// members of the game's names: frames of 1000 and 118 or 314 bytes) lands whole in the slot after the join; one that
// does not (14 members: 1000 and 412; 18: 1000 and 804; 21: 1000, 1000 and 118) in the two slots after it, no frame
// fits behind 1000 bytes of another. The joiner, which knows no member before its roster, gets the voice left room in
// those slots and all of it after. Before, the second frame waited behind all three copies of the first, up to 13
// slots, and with every slot full of voice even the first found no room.
func TestASplitRosterLandsInTheNextSlotsWhileAllTalk(t *testing.T) {
	for _, c := range []struct{ members, slots int }{{11, 1}, {13, 1}, {14, 2}, {18, 2}, {21, 2}} {
		t.Run(fmt.Sprint(c.members), func(t *testing.T) {
			r, to, u, fill := slotRoom(t, c.members-1, 151)
			all := *r.members.Load()
			for i, m := range all {
				m.user = fmt.Sprintf(".openwatch.ow%016x.", 0x19a71751+i)
				m.resource = fmt.Sprintf("%04d-140068-798022-78f4801c54d1f64d", i)
				m.callid = fmt.Sprintf("%010d", 1000000+i)
			}
			for _, f := range rosterFrames(all, true) {
				r.ride[to] = append(r.ride[to], riding{f: f, left: 3})
			}
			frames := len(r.ride[to])
			most := int64(c.slots + frames*2*(rideWaitMost+1)) // then each repeat after at most rideWaitMost slots
			heard := uint64(0)
			for s := int64(1); s <= most+5; s++ {
				fill(s)
				r.sendLocked(s)
				got := packets(u, 50*time.Millisecond)
				if len(got) != 1 || len(got[0])-rtpHead > packetMost {
					t.Fatalf("slot %d: %d packets (want one of at most %d bytes of frames)", s, len(got), packetMost)
				}
				if s > int64(c.slots) && to.forwarded.Load() == heard {
					t.Fatalf("slot %d: no voice reached the joiner after its roster landed", s)
				}
				heard = to.forwarded.Load()
				unsent := 0
				for _, g := range r.ride[to] {
					if g.sent == 0 {
						unsent++
					}
				}
				if s >= int64(c.slots) && unsent > 0 {
					t.Fatalf("slot %d: %d of %d roster frames have not gone yet, want all by slot %d", s, unsent, frames, c.slots)
				}
				if s == int64(c.slots)-1 && unsent == 0 {
					t.Fatalf("slot %d: all %d frames went already, want slot %d (DESIGN.md says so)", s, frames, c.slots)
				}
				if !r.queuedLocked() {
					if s > most {
						t.Errorf("the copies took %d slots, want at most %d", s, most)
					}
					return
				}
			}
			t.Fatalf("roster copies still waiting after %d slots: %d", most+5, len(r.ride[to]))
		})
	}
}
