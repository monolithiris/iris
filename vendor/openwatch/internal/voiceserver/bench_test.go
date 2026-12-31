// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voiceserver

import (
	"encoding/xml"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"
)

// forwardFrame is markForwarded on a copy: the frame a listener gets.
func forwardFrame(f []byte) []byte {
	out := append([]byte(nil), f...)
	markForwarded(out)
	return out
}

// benchRoom is a media server with a room of n+1 calls whose ids are known, each latched to a UDP socket of its own on
// loopback that takes what it is sent; the first is the talker.
func benchRoom(b *testing.B, n int) (*mediaServer, []*leg, []*net.UDPConn) {
	b.Helper()
	m := newMediaServer(settings{mediaIP: "127.0.0.1", mediaBind: "127.0.0.1", mediaPorts: [2]int{0, 0}, callsPerIP: 100},
		&recordLog{})
	lo := netip.MustParseAddr("127.0.0.1")
	var legs []*leg
	var socks []*net.UDPConn
	for i := 0; i <= n; i++ {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			b.Fatal(err)
		}
		u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			b.Fatal(err)
		}
		u.SetReadBuffer(4 << 20)
		peer := u.LocalAddr().(*net.UDPAddr).AddrPort()
		l := &leg{srv: m, callid: "c" + strconv.Itoa(i), room: "room", user: ".u" + strconv.Itoa(i) + ".", conn: conn, want: lo,
			stop: make(chan struct{}), csrc: streamOf(uint32(0xa0000000 + i))}
		l.sender.Store(uint32(0xa0000000 + i))
		l.channel.Store(1)
		l.peer.Store(&peer)
		l.known.Store(true)
		m.mu.Lock()
		m.legs[i] = l
		m.mu.Unlock()
		legs = append(legs, l)
		socks = append(socks, u)
		b.Cleanup(func() { conn.Close(); u.Close() })
	}
	m.mu.Lock()
	m.setMembersLocked("room")
	m.mu.Unlock()
	return m, legs, socks
}

// One voice frame of the talker forwarded to the n others: the per-frame path, from the datagram read to the last
// listener's send in the frame's slot (the sends are real loopback UDP writes; the slots are sent here, in step, not by
// the room's pacer).
func BenchmarkVoiceFrame(b *testing.B) {
	for _, n := range []int{1, 5, 11} {
		b.Run("listeners="+strconv.Itoa(n), func(b *testing.B) {
			_, legs, socks := benchRoom(b, n)
			talker := legs[0]
			from := socks[0].LocalAddr().(*net.UDPAddr).AddrPort()
			talker.peer.Store(&from)
			r := talker.inRoom.Load()
			r.pacing = true
			frames := make([][]byte, 1<<10)
			for i := range frames {
				frames[i] = gameFrameIn(talker.csrc, talker.sender.Load(), 1, true, 0x4000, uint16(i))
			}
			buf := make([]byte, maxDatagram)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				n := copy(buf, frames[i%len(frames)]) // the receive buffer, as a read fills it
				talker.packet(buf[:n], from)
				r.mu.Lock()
				r.epoch = r.epoch.Add(-voiceSlot) // 20 ms go by per frame, as when someone talks
				for s, last := r.sent+1, r.talk[talker].last; s <= last; s++ {
					r.sendLocked(s)
					r.sent = s
				}
				r.mu.Unlock()
			}
			b.StopTimer()
			if got := legs[1].forwarded.Load(); got != uint64(b.N) {
				b.Fatalf("%d frames forwarded to a listener, want %d", got, b.N)
			}
		})
	}
}

// A call's 5 s tick: its keepalive frame and its ping.
func BenchmarkKeepaliveTick(b *testing.B) {
	_, legs, _ := benchRoom(b, 1)
	l := legs[0]
	keepalive := serverFrame(frameKeepalive, flagKeepalive, nil)
	ping := append([]byte("lmpp"), make([]byte, 12)...)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l.send(ptVoice, keepalive)
		l.send(ptPing, ping)
	}
}

// The roster of a room of 12 as one more joins: the joiner's whole room and the others' entry of it, made once per
// join (each sent 3 times, 20 ms apart, by the joiner's and the others' sends).
func BenchmarkRosterAtAJoin(b *testing.B) {
	_, legs, _ := benchRoom(b, 11)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		all := *legs[0].inRoom.Load().members.Load()
		whole, delta := rosterFrame(all, true), rosterFrame(legs[:1], true)
		legs[0].send(ptVoice, whole)
		for _, o := range all[1:] {
			o.send(ptVoice, delta)
		}
	}
}

// discardConn is a client connection that takes everything written to it.
type discardConn struct{ net.Conn }

func (discardConn) Write(p []byte) (int, error)      { return len(p), nil }
func (discardConn) Close() error                     { return nil }
func (discardConn) SetWriteDeadline(time.Time) error { return nil }
func (discardConn) SetReadDeadline(time.Time) error  { return nil }
func (discardConn) RemoteAddr() net.Addr             { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

// benchXMPP is a server with a room of n+1 logged-in connections that discard what they are sent; the first is the one
// whose stanzas are handled.
func benchXMPP(b *testing.B, n int) (*xmppServer, *xconn) {
	b.Helper()
	media := newMediaServer(settings{mediaIP: "127.0.0.1", mediaBind: "127.0.0.1", mediaPorts: [2]int{0, 0}, callsPerIP: 100},
		&recordLog{})
	s := newXMPPServer(settings{domain: "voice.test.invalid", issuer: "openwatch", mediaPorts: [2]int{0, 0}, callsPerIP: 100},
		testKey, &recordLog{}, media)
	noRelayBounds(s) // the relay itself is measured, not its bucket
	s.rooms[testRoom] = map[string]*xconn{}
	var first *xconn
	for i := 0; i <= n; i++ {
		nick := "p" + strconv.Itoa(i)
		x := &xconn{s: s, c: discardConn{}, ip: netip.MustParseAddr("127.0.0.1"), authed: true, user: node(nick),
			domain: "voice.test.invalid", legs: map[string]*leg{}, joined: map[string]string{testRoom: nick},
			extra: map[string]string{}, names: map[string]string{}, out: make(chan string, outboxStanzas)}
		x.jid = x.user + "@voice.test.invalid/V1"
		done := make(chan struct{})
		go x.writer(done)
		b.Cleanup(func() { x.closeOut(); <-done })
		s.rooms[testRoom][nick] = x
		if first == nil {
			first = x
		}
	}
	b.Cleanup(func() {
		for _, l := range first.legs {
			l.close("bench")
		}
	})
	return s, first
}

// stanzaOf parses one stanza as the connection's reader does.
func stanzaOf(b *testing.B, raw string) *elem {
	dec := xml.NewDecoder(strings.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		b.Fatal(err)
	}
	e, err := readStanza(dec, tok.(xml.StartElement))
	if err != nil {
		b.Fatal(err)
	}
	return e
}

// A presence update in a room of 12 (the game's <m><audio/>... once its media is up): parsed, answered, relayed to 11
// (the relay's bucket lifted, as one update a frame would empty it).
func BenchmarkStanzaPresence(b *testing.B) {
	_, x := benchXMPP(b, 11)
	raw := "<presence id='u1' to='" + testRoom + "/p0'><m xmlns='urn:vivox:presence'><audio/><display_name>p0</display_name></m></presence>"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e := stanzaOf(b, raw)
		x.pmu.Lock()
		x.stanza(e)
		x.pmu.Unlock()
	}
}

// An invite (a call's offer) answered: parsed, a media port given (bound), the SDP answer written. The same call again
// each time, so the earlier port is let go first.
func BenchmarkStanzaInvite(b *testing.B) {
	_, x := benchXMPP(b, 1)
	raw := "<iq type='set' id='i1' to='" + testRoom + "'><invite xmlns='urn:vivox:muc' callid='c1' v='2'>" + esc(gameOffer) + "</invite></iq>"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e := stanzaOf(b, raw)
		x.pmu.Lock()
		x.stanza(e)
		x.pmu.Unlock()
	}
}
