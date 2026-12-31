// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package dgramtcp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/logx"
)

// echo is a game server stand-in: it sends each datagram back to its source with the source's address in front.
func echo(t *testing.T) *net.UDPConn {
	t.Helper()
	pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, maxDatagram)
		for {
			n, src, err := pc.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			_, _ = pc.WriteToUDPAddrPort(append([]byte(src.String()+"|"), buf[:n]...), src)
		}
	}()
	return pc
}

// A game's datagrams that go into Bridge come out of Relay at the game server, and its answers come back to the game,
// each game on a socket of its own at the server's end: two games behind one bridge stay two players.
func TestDatagramsCrossTheTunnelBothWaysAndKeepTheirGamesApart(t *testing.T) {
	log := logx.New(io.Discard)
	server := echo(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() { _ = Relay(ctx, l, server.LocalAddr().String(), log) })
	bridge, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	dial := func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp4", l.Addr().String())
	}
	wg.Go(func() { Bridge(ctx, bridge, dial, log) })
	defer cancel()

	sources := map[string]bool{}
	for game := range 2 {
		c, err := net.DialUDP("udp4", nil, bridge.LocalAddr().(*net.UDPAddr))
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		for _, size := range []int{0, 1, 1400, 9000} {
			want := bytes.Repeat([]byte{byte('a' + game)}, size)
			if _, err := c.Write(want); err != nil {
				t.Fatal(err)
			}
			if err := c.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, maxDatagram)
			n, err := c.Read(buf)
			if err != nil {
				t.Fatalf("game %d, %d bytes: no answer: %v", game, size, err)
			}
			src, got, ok := bytes.Cut(buf[:n], []byte("|"))
			if !ok || !bytes.Equal(got, want) {
				t.Fatalf("game %d, %d bytes: the answer is %q", game, size, buf[:n])
			}
			from, err := netip.ParseAddrPort(string(src))
			if err != nil || from == c.LocalAddr().(*net.UDPAddr).AddrPort() {
				t.Fatalf("game %d: the server saw %q, not the relay's socket", game, src)
			}
			sources[string(src)] = true
		}
	}
	if len(sources) != 2 {
		t.Fatalf("the server saw the two games from %v; want two sockets", sources)
	}
}

// A frame is the datagram's length, big-endian, and its bytes; a stream cut inside a frame is an error, not a datagram.
func TestAFrameIsItsLengthAndItsBytes(t *testing.T) {
	var stream bytes.Buffer
	from, to := net.Pipe()
	go func() {
		_, _ = to.Write([]byte("hello"))
		to.Close()
	}()
	if err := toStream(&stream, from); err == nil {
		t.Fatal("toStream ended without the pipe's error")
	}
	if want := []byte{0, 5, 'h', 'e', 'l', 'l', 'o'}; !bytes.Equal(stream.Bytes(), want) {
		t.Fatalf("frame % x, want % x", stream.Bytes(), want)
	}
	buf := make([]byte, maxDatagram)
	if b, err := readFrame(bytes.NewReader([]byte{0, 5, 'h', 'e', 'l', 'l', 'o'}), buf); err != nil || string(b) != "hello" {
		t.Fatalf("readFrame: %q, %v", b, err)
	}
	if _, err := readFrame(bytes.NewReader([]byte{0, 5, 'h', 'e'}), buf); err == nil {
		t.Fatal("a cut frame read as a datagram")
	}
}

// relayTo starts a Relay to server and returns a dial of it that counts its streams.
func relayTo(t *testing.T, ctx context.Context, wg *sync.WaitGroup, server *net.UDPConn) (func(context.Context) (net.Conn, error), *atomic.Int32) {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	wg.Go(func() { _ = Relay(ctx, l, server.LocalAddr().String(), logx.New(io.Discard)) })
	var dials atomic.Int32
	return func(ctx context.Context) (net.Conn, error) {
		dials.Add(1)
		var d net.Dialer
		return d.DialContext(ctx, "tcp4", l.Addr().String())
	}, &dials
}

// ask sends a datagram from c and returns the answer, or "" when none comes in a second.
func ask(t *testing.T, c *net.UDPConn, b string) string {
	t.Helper()
	if _, err := c.Write([]byte(b)); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, maxDatagram)
	n, err := c.Read(buf)
	if err != nil {
		return ""
	}
	return string(buf[:n])
}

func listenUDP(t *testing.T) *net.UDPConn {
	t.Helper()
	pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	return pc
}

func dialUDP(t *testing.T, to *net.UDPConn) *net.UDPConn {
	t.Helper()
	c, err := net.DialUDP("udp4", nil, to.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// A game server that answers over UDP gets the game's datagrams that way: no stream opens.
func TestAGameServerThatAnswersOverUDPIsPlayedWithoutAStream(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	server := echo(t)
	dial, dials := relayTo(t, ctx, &wg, server)
	bridge := listenUDP(t)
	wg.Go(func() {
		BridgeDirect(ctx, bridge, Direct{Addr: server.LocalAddr().(*net.UDPAddr)}, dial, logx.New(io.Discard))
	})
	c := dialUDP(t, bridge)
	for i := range 5 {
		if got := ask(t, c, "syn"); !strings.HasSuffix(got, "|syn") {
			t.Fatalf("datagram %d: the answer is %q", i, got)
		}
	}
	if dials.Load() != 0 {
		t.Fatalf("%d streams opened for a server that answers over UDP", dials.Load())
	}
}

// A game server that does not answer over UDP gets the game's datagrams in a stream after Wait, and so does every
// later source, from its first datagram.
func TestAGameServerThatDoesNotAnswerOverUDPIsReachedThroughAStream(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	server := echo(t)
	dial, dials := relayTo(t, ctx, &wg, server)
	silent := listenUDP(t) // takes the datagrams, answers none: a blocked path
	bridge := listenUDP(t)
	wg.Go(func() {
		BridgeDirect(ctx, bridge, Direct{Addr: silent.LocalAddr().(*net.UDPAddr), Wait: 300 * time.Millisecond}, dial, logx.New(io.Discard))
	})
	c := dialUDP(t, bridge)
	if got := ask(t, c, "syn"); got != "" {
		t.Fatalf("an answer %q over a path that answers nothing", got)
	}
	time.Sleep(400 * time.Millisecond)
	if got := ask(t, c, "syn"); !strings.HasSuffix(got, "|syn") {
		t.Fatalf("after the wait, through the stream: the answer is %q", got)
	}
	later := dialUDP(t, bridge)
	if got := ask(t, later, "syn"); !strings.HasSuffix(got, "|syn") {
		t.Fatalf("a later source's first datagram: the answer is %q", got)
	}
	if dials.Load() != 2 {
		t.Fatalf("%d streams, want one for each source", dials.Load())
	}
}

// Answers over UDP that stop while the game sends move the source into a stream, and the game goes on.
func TestUDPAnswersThatStopMoveTheGameIntoAStream(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	server := echo(t)
	dial, dials := relayTo(t, ctx, &wg, server)
	// a path that answers until cut is closed
	path := listenUDP(t)
	var cut atomic.Bool
	go func() {
		buf := make([]byte, maxDatagram)
		for {
			n, src, err := path.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			if !cut.Load() {
				_, _ = path.WriteToUDPAddrPort(append([]byte("direct|"), buf[:n]...), src)
			}
		}
	}()
	bridge := listenUDP(t)
	wg.Go(func() {
		BridgeDirect(ctx, bridge, Direct{Addr: path.LocalAddr().(*net.UDPAddr), Quiet: 300 * time.Millisecond}, dial, logx.New(io.Discard))
	})
	c := dialUDP(t, bridge)
	if got := ask(t, c, "frame"); got != "direct|frame" {
		t.Fatalf("before the cut: %q", got)
	}
	cut.Store(true)
	_ = ask(t, c, "frame")
	time.Sleep(400 * time.Millisecond)
	if got := ask(t, c, "frame"); !strings.HasSuffix(got, "|frame") || strings.HasPrefix(got, "direct|") {
		t.Fatalf("after the cut: %q, want the stream's answer", got)
	}
	if dials.Load() != 1 {
		t.Fatalf("%d streams, want 1", dials.Load())
	}
}

// A stream that names a port of the relay's Ports (a voice call's media port) carries its datagrams to that port on the
// target's host, not to the target, from a socket the relay vouches for as the stream's address until the stream ends;
// a stream that names any other port is closed and reaches nothing.
func TestAStreamThatNamesAPortReachesThatPortAndIsVouchedFor(t *testing.T) {
	log := logx.New(io.Discard)
	game, voice := echo(t), echo(t)
	gameAddr, voicePort := game.LocalAddr().String(), voice.LocalAddr().(*net.UDPAddr).Port
	game.Close() // an answer comes from the voice's port, then
	var mu sync.Mutex
	vouched := map[netip.AddrPort]netip.Addr{}
	ports := Ports{First: voicePort, Last: voicePort, Vouch: func(socket netip.AddrPort, from netip.Addr) func() {
		mu.Lock()
		vouched[socket] = from
		mu.Unlock()
		return func() { mu.Lock(); delete(vouched, socket); mu.Unlock() }
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	wg.Go(func() { _ = RelayPorts(ctx, l, gameAddr, ports, log) })
	dial := func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp4", l.Addr().String())
	}

	stream, err := DialPort(dial, voicePort)(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = stream.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := stream.Write([]byte{0, 2, 'h', 'i'}); err != nil {
		t.Fatal(err)
	}
	b, err := readFrame(stream, make([]byte, maxDatagram))
	if err != nil {
		t.Fatal(err)
	}
	src, got, _ := bytes.Cut(b, []byte("|"))
	if string(got) != "hi" {
		t.Fatalf("the answer is %q", b)
	}
	socket := netip.MustParseAddrPort(string(src))
	mu.Lock()
	from, ok := vouched[socket]
	mu.Unlock()
	if want := stream.LocalAddr().(*net.TCPAddr).AddrPort().Addr(); !ok || from != want {
		t.Fatalf("the relay's socket %v is vouched for as %v (%v); want the stream's address %v", socket, from, ok, want)
	}
	stream.Close()
	waitUntil(t, "the vouch ends with the stream", func() bool { mu.Lock(); defer mu.Unlock(); return len(vouched) == 0 })

	for _, port := range []int{voicePort + 1, int(netip.MustParseAddrPort(gameAddr).Port())} {
		other, err := DialPort(dial, port)(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_ = other.SetDeadline(time.Now().Add(5 * time.Second))
		_, _ = other.Write([]byte{0, 2, 'h', 'i'})
		var timeout net.Error // closed: an end or a reset, never the deadline
		if _, err := readFrame(other, make([]byte, maxDatagram)); err == nil || errors.As(err, &timeout) && timeout.Timeout() {
			t.Fatalf("a stream that names UDP %d: %v; want it closed", port, err)
		}
		other.Close()
	}
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not in 5 s", what)
		}
	}
}

// A voice stream's backlog, frames that a stall held and then let go at once, is dropped where it arrives, both ways:
// of 20 frames read in together only the newest VoiceLatest go on, and a frame that comes alone after them goes on.
func TestAVoiceStreamsBacklogIsDroppedWhereItArrives(t *testing.T) {
	frames := func(from, to int) []byte {
		var b []byte
		for i := from; i <= to; i++ {
			b = append(b, 0, 1, byte(i))
		}
		return b
	}
	listen := func() *net.UDPConn {
		u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { u.Close() })
		return u
	}
	expect := func(way string, u *net.UDPConn, want []byte) {
		t.Helper()
		var got []byte
		buf := make([]byte, 64)
		for len(got) < len(want) {
			_ = u.SetReadDeadline(time.Now().Add(5 * time.Second))
			n, err := u.Read(buf)
			if err != nil {
				t.Fatalf("%s: got %v, then %v; want %v", way, got, err, want)
			}
			got = append(got, buf[:n]...)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("%s: got %v; want %v", way, got, want)
		}
	}
	newest := frames(20-VoiceLatest+1, 20)
	var want []byte
	for i := 2; i < len(newest); i += 3 {
		want = append(want, newest[i])
	}

	// coming back to the launcher (BridgeDirect's fromStream with Direct.Latest)
	pc, game := listen(), listen()
	near, far := net.Pipe()
	defer near.Close()
	go func() { _ = fromStream(far, pc, game.LocalAddr().(*net.UDPAddr).AddrPort(), VoiceLatest) }()
	go func() { _, _ = near.Write(frames(1, 20)) }()
	expect("to the launcher", game, want)
	go func() { _, _ = near.Write(frames(21, 21)) }()
	expect("to the launcher, later", game, []byte{21})

	// going to the host (RelayPorts, a stream that names a port)
	voice := listen()
	port := voice.LocalAddr().(*net.UDPAddr).Port
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	wg.Go(func() { _ = RelayPorts(ctx, l, "127.0.0.1:9", Ports{First: port, Last: port}, logx.New(io.Discard)) })
	stream, err := DialPort(func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp4", l.Addr().String())
	}, port)(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if _, err := stream.Write(frames(1, 20)); err != nil {
		t.Fatal(err)
	}
	expect("to the host", voice, want)
	if _, err := stream.Write(frames(21, 21)); err != nil {
		t.Fatal(err)
	}
	expect("to the host, later", voice, []byte{21})
}

// One remote IP may hold at most maxConnsPerSource streams at once, and an idle new socket that sends no initial frame
// is closed after initialReadTimeout so one attacker cannot hold all tunnel slots.
func TestRelayCapsStreamsPerSourceAndTimesOutIdleInitialStreams(t *testing.T) {
	oldInit := initialReadTimeout
	t.Cleanup(func() { initialReadTimeout = oldInit })
	initialReadTimeout = 5 * time.Second

	server := echo(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	wg.Go(func() { _ = Relay(ctx, l, server.LocalAddr().String(), logx.New(io.Discard)) })

	held := make([]net.Conn, 0, maxConnsPerSource)
	defer func() {
		for _, c := range held {
			c.Close()
		}
	}()
	for i := range maxConnsPerSource {
		c, err := net.DialTimeout("tcp4", l.Addr().String(), 2*time.Second)
		if err != nil {
			t.Fatalf("stream %d dial: %v", i, err)
		}
		if _, err := c.Write([]byte{0, 2, 'o', 'k'}); err != nil {
			c.Close()
			t.Fatalf("stream %d write: %v", i, err)
		}
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		if _, err := readFrame(c, make([]byte, maxDatagram)); err != nil {
			c.Close()
			t.Fatalf("stream %d echo: %v", i, err)
		}
		held = append(held, c)
	}

	// The next connection from the same source IP must be refused immediately.
	extra, err := net.DialTimeout("tcp4", l.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatalf("extra dial: %v", err)
	}
	_ = extra.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 16)
	_, err = extra.Read(buf)
	extra.Close()
	var ne net.Error
	if err == nil || (errors.As(err, &ne) && ne.Timeout()) {
		t.Fatalf("connection over per-source cap was not closed immediately: err=%v", err)
	}

	// Closing one held stream frees a slot for the same source IP.
	held[0].Close()
	held = held[1:]
	waitUntil(t, "freed per-source slot allows a new stream", func() bool {
		c, err := net.DialTimeout("tcp4", l.Addr().String(), time.Second)
		if err != nil {
			return false
		}
		defer c.Close()
		if _, err := c.Write([]byte{0, 2, 'h', 'i'}); err != nil {
			return false
		}
		_ = c.SetReadDeadline(time.Now().Add(time.Second))
		_, err = readFrame(c, make([]byte, maxDatagram))
		return err == nil
	})

	// Close remaining held streams and verify an idle newly accepted connection is closed after initialReadTimeout.
	for _, c := range held {
		c.Close()
	}
	held = nil
	initialReadTimeout = 100 * time.Millisecond
	idleConn, err := net.DialTimeout("tcp4", l.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatalf("idle dial: %v", err)
	}
	defer idleConn.Close()
	start := time.Now()
	_ = idleConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, err = idleConn.Read(buf)
	if err == nil || (errors.As(err, &ne) && ne.Timeout()) {
		t.Fatalf("idle initial socket was not closed by initialReadTimeout: err=%v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("idle initial socket took %v to close; want about %v", elapsed, initialReadTimeout)
	}
}
