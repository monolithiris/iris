// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// EnvNetSim is the switch of a bad network for a test with a real game on this machine (openwatch admin switch OW174_NET_SIM
// 80,5,0.01: ping ms, jitter ms, loss share): each way takes half the ping plus up to half the jitter and may lose a datagram;
// "", 0,0,0 (or a value it cannot read) takes the socket as it is. A switch, not the environment: the socket reads it on every
// datagram (Config.NetSim), so a batch can play its rows under different networks in one session.
const EnvNetSim = "OW174_NET_SIM"

// netSimQueue is how many datagrams can wait out their delay each way; past it they are lost, as a full socket buffer loses them.
const netSimQueue = 4096

// netSim is a bad network: what EnvNetSim's value says.
type netSim struct {
	ping, jitter time.Duration
	loss         float64
}

// parseNetSim reads EnvNetSim's value; false: none ("", 0,0,0 or a value it cannot read).
func parseNetSim(spec string) (netSim, bool) {
	if spec == "" {
		return netSim{}, false
	}
	var pingMS, jitterMS int
	var loss float64
	if _, err := fmt.Sscanf(spec, "%d,%d,%g", &pingMS, &jitterMS, &loss); err != nil || pingMS < 0 || jitterMS < 0 || loss < 0 || loss > 1 {
		return netSim{}, false
	}
	if pingMS == 0 && jitterMS == 0 && loss == 0 {
		return netSim{}, false
	}
	return netSim{time.Duration(pingMS) * time.Millisecond, time.Duration(jitterMS) * time.Millisecond, loss}, true
}

// lost says whether a datagram is lost on the way.
func (n netSim) lost() bool { return n.loss > 0 && rand.Float64() < n.loss }

// delay is one way's time.
func (n netSim) delay() time.Duration {
	d := n.ping / 2
	if n.jitter > 0 {
		d += rand.N(n.jitter/2 + 1)
	}
	return d
}

// simLine is one way of the network: a datagram leaves it in the order it came, never before the one ahead of it, as a queue on
// a route delays without reordering. So jitter moves arrivals but loses nothing to a reorder.
type simLine struct{ last time.Time }

// due is when a datagram that came now leaves the line.
func (l *simLine) due(now time.Time, sim netSim, on bool) time.Time {
	at := now
	if on {
		at = now.Add(sim.delay())
	}
	if at.Before(l.last) {
		at = l.last
	}
	l.last = at
	return at
}

type simDatagram struct {
	data []byte
	addr net.Addr
	at   time.Time
}

// simConn is a socket behind a bad network that EnvNetSim switches on and off while it runs. Late and lost datagrams are all it
// adds: what is read and written is unchanged. Off, with nothing waiting, it reads and writes the socket directly.
type simConn struct {
	net.PacketConn
	spec func() string
	logf func(string, ...any) // says each new value of the switch (nil: nothing)
	said atomic.Pointer[string]

	// the read side: one reader (Server.take) at a time
	in       []simDatagram
	inLine   simLine
	deadline time.Time

	// the write side: any goroutine
	mu      sync.Mutex
	outLine simLine
	out     chan simDatagram
	pending atomic.Int32 // datagrams in out or being written
	writing sync.Once

	closed  chan struct{}
	closing sync.Once
}

func newSimConn(conn net.PacketConn, spec func() string) *simConn {
	return &simConn{PacketConn: conn, spec: spec, out: make(chan simDatagram, netSimQueue), closed: make(chan struct{})}
}

// sim is the network now; a value of the switch it has not had before is said in the log, so a run's log shows what it ran under.
func (s *simConn) sim() (netSim, bool) {
	spec := s.spec()
	n, on := parseNetSim(spec)
	if last := s.said.Load(); (last == nil || *last != spec) && s.said.CompareAndSwap(last, &spec) && s.logf != nil {
		if on {
			s.logf("[game] the bad network %s is %q: ping %v, jitter %v, loss %g each way", EnvNetSim, spec, n.ping, n.jitter, n.loss)
		} else {
			s.logf("[game] the bad network %s is off (%q): the socket is used as it is", EnvNetSim, spec)
		}
	}
	return n, on
}

// ReadFrom is the next datagram whose delay is over.
func (s *simConn) ReadFrom(buf []byte) (int, net.Addr, error) {
	for {
		now := time.Now()
		if len(s.in) > 0 && !s.in[0].at.After(now) {
			d := s.in[0]
			s.in = s.in[1:]
			return copy(buf, d.data), d.addr, nil
		}
		var wake time.Time
		if len(s.in) > 0 {
			wake = s.in[0].at
		}
		if !wake.Equal(s.deadline) {
			if err := s.PacketConn.SetReadDeadline(wake); err != nil {
				return 0, nil, err
			}
			s.deadline = wake
		}
		n, from, err := s.PacketConn.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) {
				continue
			}
			return n, from, err
		}
		sim, on := s.sim()
		if !on && len(s.in) == 0 {
			return n, from, nil
		}
		if on && sim.lost() {
			continue
		}
		if len(s.in) >= netSimQueue {
			continue
		}
		s.in = append(s.in, simDatagram{append([]byte(nil), buf[:n]...), from, s.inLine.due(time.Now(), sim, on)})
	}
}

// WriteTo sends the datagram after its delay; a real send's failure then goes unseen, as on a network.
func (s *simConn) WriteTo(data []byte, to net.Addr) (int, error) {
	sim, on := s.sim()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !on && s.pending.Load() == 0 {
		return s.PacketConn.WriteTo(data, to)
	}
	if on && sim.lost() {
		return len(data), nil
	}
	s.writing.Do(func() { go s.send() })
	select {
	case s.out <- simDatagram{append([]byte(nil), data...), to, s.outLine.due(time.Now(), sim, on)}:
		s.pending.Add(1)
	default: // as a full socket buffer does
	}
	return len(data), nil
}

// send writes the waiting datagrams at their times, in order.
func (s *simConn) send() {
	wait := time.NewTimer(0)
	defer wait.Stop()
	for {
		select {
		case d := <-s.out:
			wait.Reset(time.Until(d.at))
			select {
			case <-wait.C:
			case <-s.closed:
				return
			}
			s.PacketConn.WriteTo(d.data, d.addr)
			s.pending.Add(-1)
		case <-s.closed:
			return
		}
	}
}

// Close closes the socket.
func (s *simConn) Close() error {
	s.closing.Do(func() { close(s.closed) })
	return s.PacketConn.Close()
}
