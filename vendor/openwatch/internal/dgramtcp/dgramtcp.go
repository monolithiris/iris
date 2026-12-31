// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package dgramtcp carries a game's UDP datagrams inside TCP streams, each datagram as its length (2 bytes,
// big-endian) and its bytes. A player whose network cuts the game's UDP to the host reaches the server through an SSH
// tunnel's TCP forwards this way (CONNECT.md, "Through an SSH server"): openwatch join puts the game's datagrams in
// streams (Bridge), and the host's server takes them out (Relay). Russia's freeze of connections to foreign data
// centres after about 16 KB (since 2025-06) is reported for TCP and to leave SSH alone; UDP to a frozen server is
// reported to pass as a rule and to be dropped for some addresses, so a bridge tries the game's UDP first (Direct). A
// stream may also name a port of the server's voice media range (DialPort, Ports): a call's audio goes that way.
package dgramtcp

import (
	"bufio"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"openwatch/internal/logx"
	"openwatch/internal/tasks"
)

// Idle is how long a stream may bring nothing for the server before Relay ends it: a connected game sends several
// datagrams a second, and its next datagram after a quiet spell (the lobby between matches) starts a new stream.
const Idle = 2 * time.Minute

// MaxStreams is how many streams Relay carries at once, and how many sources Bridge does. Relay counts the game's and
// the voice's (DialPort) apart, MaxStreams each, so that calls never take a game stream's place.
const MaxStreams = 64

// maxConnsPerSource caps simultaneous tunnel streams from a single remote IP so one peer cannot exhaust all relay slots.
const maxConnsPerSource = 8

// initialReadTimeout bounds how long a newly accepted stream may sit before delivering its first complete frame.
var initialReadTimeout = 10 * time.Second

// maxDatagram is the largest datagram a frame holds.
const maxDatagram = 1<<16 - 1

// dialRetryWarn is how often Bridge says that it could not open a stream, while it cannot.
const dialRetryWarn = 5 * time.Second

// portMark, as the length of a stream's first frame, says that the stream names the UDP port its datagrams go to, in
// the next 2 bytes (big-endian), in place of the relay's target (DialPort): no IPv4 datagram is that long (65507 bytes
// at most), so no stream of a game's datagrams starts with it.
const portMark = 0xFFFF

// Ports are the UDP ports other than the target's that a stream may name (DialPort), on the target's host: the voice
// server's media range, one port per call.
type Ports struct {
	First, Last int // the range; zero names none
	// Vouch, when set, is told each socket that carries a stream to one of them and the address the stream came from;
	// the func it returns is called when the stream ends. The voice server takes a call's datagrams only from the
	// address of its player's XMPP connection, which for a player in an SSH tunnel is the SSH server's, as the stream's
	// (voiceserver.Server.Vouch).
	Vouch func(socket netip.AddrPort, from netip.Addr) (done func())
}

// DialPort is a bridge's dial for datagrams that go to port at the relay's end (Ports): each stream names it first.
func DialPort(dial func(context.Context) (net.Conn, error), port int) func(context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		stream, err := dial(ctx)
		if err != nil {
			return nil, err
		}
		if _, err := stream.Write([]byte{portMark >> 8, portMark & 0xFF, byte(port >> 8), byte(port)}); err != nil {
			stream.Close()
			return nil, err
		}
		return stream, nil
	}
}

// Relay carries the streams that reach l until ctx ends or l fails: each stream's datagrams go to target from a UDP
// socket of its own, so the server tells the players apart by that socket, and what the server sends to that socket
// goes back on the stream. A stream ends when either side does, or after Idle with nothing for the server.
func Relay(ctx context.Context, l net.Listener, target string, log logx.Logger) error {
	return RelayPorts(ctx, l, target, Ports{}, log)
}

func remoteIP(addr net.Addr) (netip.Addr, bool) {
	if tcp, ok := addr.(*net.TCPAddr); ok {
		return tcp.AddrPort().Addr().Unmap(), true
	}
	if addr == nil {
		return netip.Addr{}, false
	}
	if ap, err := netip.ParseAddrPort(addr.String()); err == nil {
		return ap.Addr().Unmap(), true
	}
	return netip.Addr{}, false
}

// RelayPorts is Relay whose streams may also name one of ports (DialPort); a stream that names another port is closed.
func RelayPorts(ctx context.Context, l net.Listener, target string, ports Ports, log logx.Logger) error {
	to, err := net.ResolveUDPAddr("udp4", target)
	if err != nil {
		return fmt.Errorf("the game server %q: %w", target, err)
	}
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	slots := make(chan struct{}, 2*MaxStreams) // the game's and the voice's, counted apart once a stream says which (relay)
	var held [2]atomic.Int32
	var (
		srcMu    sync.Mutex
		bySource = map[netip.Addr]int{}
	)
	for {
		conn, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		srcIP, hasIP := remoteIP(conn.RemoteAddr())
		if hasIP {
			srcMu.Lock()
			if bySource[srcIP] >= maxConnsPerSource {
				srcMu.Unlock()
				log.Warnf("[tunnel] a stream from %s refused: %d from that address are carried already", conn.RemoteAddr(), maxConnsPerSource)
				conn.Close()
				continue
			}
			bySource[srcIP]++
			srcMu.Unlock()
		}
		releaseSource := func() {
			if !hasIP {
				return
			}
			srcMu.Lock()
			if bySource[srcIP] <= 1 {
				delete(bySource, srcIP)
			} else {
				bySource[srcIP]--
			}
			srcMu.Unlock()
		}
		select {
		case slots <- struct{}{}:
		default:
			releaseSource()
			log.Warnf("[tunnel] a stream from %s refused: %d are carried already", conn.RemoteAddr(), 2*MaxStreams)
			conn.Close()
			continue
		}
		wg.Go(func() {
			defer func() {
				<-slots
				releaseSource()
			}()
			tasks.Contain(log, "a game stream", func() { relay(ctx, conn, to, ports, &held, log) })
		})
	}
}

// relay carries one stream; held counts the game's streams and the voice's being carried, MaxStreams each.
func relay(ctx context.Context, stream net.Conn, to *net.UDPAddr, ports Ports, held *[2]atomic.Int32, log logx.Logger) {
	defer stream.Close()
	stop := context.AfterFunc(ctx, func() { stream.Close() }) // its end ends the way back too, which closes udp
	defer stop()
	r := bufio.NewReaderSize(stream, 64<<10)
	initDeadline := time.Now().Add(initialReadTimeout)
	if err := stream.SetReadDeadline(initDeadline); err != nil {
		return
	}
	head, err := r.Peek(2)
	if err != nil {
		return
	}
	named := binary.BigEndian.Uint16(head) == portMark
	if named {
		var mark [4]byte
		if _, err := io.ReadFull(r, mark[:]); err != nil {
			return
		}
		port := int(binary.BigEndian.Uint16(mark[2:]))
		if ports.First == 0 || port < ports.First || port > ports.Last {
			log.Warnf("[tunnel] a stream from %s names UDP %d, which it may not reach: closed", stream.RemoteAddr(), port)
			return
		}
		to = &net.UDPAddr{IP: to.IP, Port: port}
	}
	kind, what := 0, "game"
	if named {
		kind, what = 1, "voice"
	}
	if held[kind].Add(1) > MaxStreams {
		held[kind].Add(-1)
		log.Warnf("[tunnel] a %s stream from %s refused: %d are carried already", what, stream.RemoteAddr(), MaxStreams)
		return
	}
	defer held[kind].Add(-1)
	udp, err := net.DialUDP("udp4", nil, to)
	if err != nil {
		log.Warnf("[tunnel] the stream from %s cannot reach %s: %v", stream.RemoteAddr(), to, err)
		return
	}
	defer udp.Close()
	if named && ports.Vouch != nil {
		if from, ok := stream.RemoteAddr().(*net.TCPAddr); ok {
			defer ports.Vouch(udp.LocalAddr().(*net.UDPAddr).AddrPort(), from.AddrPort().Addr().Unmap())()
		}
	}
	log.Infof("[tunnel] a stream from %s is carried to %s from %s", stream.RemoteAddr(), to, udp.LocalAddr())
	back := make(chan struct{})
	go func() {
		defer close(back)
		_ = toStream(stream, udp)
		stream.Close()
	}()
	buf := make([]byte, maxDatagram)
	first := true
	for {
		deadline := time.Now().Add(Idle)
		if first {
			deadline = initDeadline
		}
		if err := stream.SetReadDeadline(deadline); err != nil {
			break
		}
		b, err := readFrame(r, buf)
		if err != nil {
			break
		}
		first = false
		if named && behind(r, VoiceLatest) {
			continue
		}
		_, _ = udp.Write(b) // a datagram the server's socket cannot take is lost, as on the network
	}
	udp.Close()
	stream.Close() // the way back may be blocked writing to a peer that reads no more: no deadline would ever free it
	<-back
}

// Direct is where a bridge sends each source's datagrams itself, over UDP, before it puts them in a stream: the TCP
// freeze that sends a player through the tunnel is reported to leave UDP to the same server alone (AmneziaWG on a
// frozen Hetzner server, 2026-11), and UDP drops a lost datagram where a stream holds every later one back behind it
// (about 240 ms median at 3% loss, against 140 ms direct, measured). A source whose datagrams go unanswered for Wait
// at first, or for Quiet after answers came, goes into a stream, and so does every source after it: a server that
// blocks UDP from this network blocks it for all of them. The server routes a datagram by the connection id in its
// header and follows a client's newest address (internal/game/server), so a match goes on across the change.
type Direct struct {
	Addr  *net.UDPAddr  // the game server; nil puts every source in a stream from its first datagram
	Wait  time.Duration // zero is DirectWait
	Quiet time.Duration // zero is DirectQuiet
	// What names the datagrams in the log, which way they go; empty is the game's.
	What string
	// Latest, when not zero, drops a datagram that comes back on a source's stream with at least that many whole ones
	// read in behind it (VoiceLatest).
	Latest int
}

// VoiceLatest is how many whole datagrams of a voice stream may be read in behind the one taken from it before that one
// is dropped (Direct.Latest, and a stream that names a port): 100 ms of a call's 20 ms frames (voiceserver's
// voiceSlot). A stream held back by a stall arrives as a backlog that loopback, the SSH channel's window (about 2 MB)
// and the TCP buffers took whole: the writer never waits, so only the reader can drop it (measured through frp, a 3 s
// stall brought audio 3 s old). The call then plays the newest 100 ms, not a backlog that would keep it behind; game
// datagrams keep every one.
const VoiceLatest = 5

// behind reports whether r holds at least most whole frames already, without reading more: the frame just read from it
// is then older than the newest most.
func behind(r *bufio.Reader, most int) bool {
	b, _ := r.Peek(r.Buffered())
	for range most {
		if len(b) < 2 || len(b) < 2+int(binary.BigEndian.Uint16(b)) {
			return false
		}
		b = b[2+int(binary.BigEndian.Uint16(b)):]
	}
	return true
}

// DirectWait is how long a source's first datagrams over UDP may go unanswered: the game server answers a SYN within
// a round trip, and the game sends SYNs until one is answered.
const DirectWait = 3 * time.Second

// DirectQuiet is how long answers over UDP may stop while the source sends: the game server sends a world frame
// each tick while a session is open.
const DirectQuiet = 5 * time.Second

// Bridge carries the datagrams that reach pc until ctx ends: each source gets a stream of its own from dial, which
// takes its datagrams, and what the stream brings back goes to that source. A source whose stream has ended gets a new
// one with its next datagram. Bridge closes pc as it returns.
func Bridge(ctx context.Context, pc *net.UDPConn, dial func(context.Context) (net.Conn, error), log logx.Logger) {
	BridgeDirect(ctx, pc, Direct{}, dial, log)
}

// source is one game socket behind a bridge: over UDP (udp) until that goes unanswered, then in a stream.
type source struct {
	udp    *net.UDPConn
	since  time.Time    // its first datagram over udp
	heard  atomic.Int64 // when udp last brought an answer (Unix ns), 0 before the first
	stream net.Conn
}

// BridgeDirect is Bridge that sends each source's datagrams to direct.Addr over UDP first (Direct).
func BridgeDirect(ctx context.Context, pc *net.UDPConn, direct Direct, dial func(context.Context) (net.Conn, error), log logx.Logger) {
	wait, quiet := cmp.Or(direct.Wait, DirectWait), cmp.Or(direct.Quiet, DirectQuiet)
	stop := context.AfterFunc(ctx, func() { pc.Close() })
	defer stop()
	var (
		mu      sync.Mutex
		sources = map[netip.AddrPort]*source{}
		wg      sync.WaitGroup
		blocked atomic.Bool // a source's UDP went unanswered: the next sources start in streams
		reached atomic.Bool // UDP brought an answer once: said in the log
		inside  atomic.Bool // a stream opened once: said in the log for named datagrams
	)
	say := func(game, named string) string { // the log line for the game, or for direct.What
		if direct.What == "" {
			return game
		}
		return direct.What + named
	}
	if direct.Addr == nil {
		blocked.Store(true)
	}
	drop := func(src netip.AddrPort, s *source, stream net.Conn) {
		stream.Close()
		mu.Lock()
		if sources[src] == s && s.stream == stream {
			delete(sources, src)
		}
		mu.Unlock()
	}
	defer func() {
		pc.Close()
		mu.Lock()
		for _, s := range sources {
			if s.udp != nil {
				s.udp.Close()
			}
			if s.stream != nil {
				s.stream.Close()
			}
		}
		mu.Unlock()
		wg.Wait()
	}()
	var warned time.Time
	frame := make([]byte, 2+maxDatagram)
	for {
		n, src, err := pc.ReadFromUDPAddrPort(frame[2:])
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			log.Warnf("[tunnel] reading the game's datagrams: %v", err)
			continue
		}
		now := time.Now()
		mu.Lock()
		s, held := sources[src], len(sources)
		mu.Unlock()
		if s == nil {
			if held >= MaxStreams {
				continue
			}
			s = &source{}
			if !blocked.Load() {
				if udp, err := net.DialUDP("udp4", nil, direct.Addr); err == nil {
					s.udp, s.since = udp, now
					wg.Go(func() {
						tasks.Contain(log, "the game's datagrams back over UDP", func() {
							fromDirect(udp, pc, src, &s.heard, func() {
								if !reached.Swap(true) {
									log.Infof("[tunnel] %s", say("The game server answers over UDP: the game plays without the SSH tunnel, which carries the sign-in and the lobby",
										" is answered over UDP: it goes without the SSH tunnel"))
								}
							})
						})
					})
				}
			}
			mu.Lock()
			sources[src] = s
			mu.Unlock()
		}
		if s.udp != nil {
			heard := s.heard.Load()
			unanswered := heard == 0 && now.Sub(s.since) > wait || heard != 0 && now.Sub(time.Unix(0, heard)) > quiet
			if !unanswered {
				_, _ = s.udp.Write(frame[2 : 2+n]) // a datagram the socket cannot take is lost, as on the network
				continue
			}
			s.udp.Close()
			s.udp = nil
			if !blocked.Swap(true) {
				if heard == 0 {
					log.Warnf("[tunnel] %s %v: %s", say("The game server did not answer over UDP in", " was not answered over UDP in"), wait,
						say("the game goes through the SSH tunnel", "it goes through the SSH tunnel"))
				} else {
					log.Warnf("[tunnel] %s %v: %s", say("The game server's answers over UDP stopped for", "'s answers over UDP stopped for"), quiet,
						say("the game goes through the SSH tunnel", "it goes through the SSH tunnel"))
				}
			}
		}
		if s.stream == nil {
			stream, err := dial(ctx)
			if err != nil {
				if time.Since(warned) >= dialRetryWarn {
					warned = time.Now()
					log.Warnf("[tunnel] the game's datagrams cannot reach the tunnel: %v", err)
				}
				continue
			}
			if direct.What != "" && direct.Addr == nil && !inside.Swap(true) {
				log.Infof("[tunnel] %s goes through the SSH tunnel", direct.What)
			}
			mu.Lock()
			s.stream = stream
			mu.Unlock()
			wg.Go(func() {
				tasks.Contain(log, "a game stream back", func() { _ = fromStream(stream, pc, src, direct.Latest) })
				drop(src, s, stream)
			})
		}
		binary.BigEndian.PutUint16(frame, uint16(n))
		if _, err := s.stream.Write(frame[:2+n]); err != nil {
			drop(src, s, s.stream)
		}
	}
}

// fromDirect sends each datagram that udp brings to dst from pc, keeping when it came in heard, until udp is closed.
func fromDirect(udp *net.UDPConn, pc *net.UDPConn, dst netip.AddrPort, heard *atomic.Int64, first func()) {
	buf := make([]byte, maxDatagram)
	for {
		n, err := udp.Read(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue // an ICMP error of an earlier datagram: the next may still go
		}
		heard.Store(time.Now().UnixNano())
		first()
		if _, err := pc.WriteToUDPAddrPort(buf[:n], dst); err != nil && errors.Is(err, net.ErrClosed) {
			return
		}
	}
}

// toStream writes each datagram from into stream as a frame, until either fails.
func toStream(stream io.Writer, from net.Conn) error {
	frame := make([]byte, 2+maxDatagram)
	for {
		n, err := from.Read(frame[2:])
		if err != nil {
			return err
		}
		binary.BigEndian.PutUint16(frame, uint16(n))
		if _, err := stream.Write(frame[:2+n]); err != nil {
			return err
		}
	}
}

// fromStream sends each frame of stream to dst from pc, until the stream ends; with latest, not one that has latest
// whole frames read in behind it (VoiceLatest).
func fromStream(stream io.Reader, pc *net.UDPConn, dst netip.AddrPort, latest int) error {
	r := bufio.NewReaderSize(stream, 64<<10)
	buf := make([]byte, maxDatagram)
	for {
		b, err := readFrame(r, buf)
		if err != nil {
			return err
		}
		if latest > 0 && behind(r, latest) {
			continue
		}
		if _, err := pc.WriteToUDPAddrPort(b, dst); err != nil && errors.Is(err, net.ErrClosed) {
			return err
		}
	}
}

// readFrame reads one frame into buf, which holds maxDatagram bytes, and returns its datagram.
func readFrame(r io.Reader, buf []byte) ([]byte, error) {
	if _, err := io.ReadFull(r, buf[:2]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(buf[:2]))
	if _, err := io.ReadFull(r, buf[:n]); err != nil {
		return nil, err
	}
	return buf[:n], nil
}
