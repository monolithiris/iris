// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"net"

	"openwatch/internal/game/link"
	"openwatch/internal/gamehost"
)

// An offline server is one that is never started: its caller is its only goroutine and steps its runners, datagram by datagram
// and tick by tick, at match times of its choice. Package e2e plays its matches so from start to end, as fast as the machine can and the
// same way each time, with the server's own code at both ends.

// NewDetached is an offline server that would send on conn. Its steps are HandleDatagram, TickAt and ServeCall.
func NewDetached(cfg Config, conn net.PacketConn) *Server {
	s := New(cfg)
	s.detached = true
	s.conn = conn
	if a, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		s.port = a.Port
	}
	return s
}

// HandleDatagram takes a datagram and reports the leaves, as a runner does.
func (s *Server) HandleDatagram(data []byte, from *net.UDPAddr) {
	s.safely("datagram", func() {
		conn, ok := link.PeekConnection(data)
		if !ok {
			s.drops.add(dropNotLink)
			return
		}
		r := s.routeOf(uint64(conn))
		if r == nil {
			s.drops.add(dropUnknown)
			return
		}
		r.handleDatagram(data, from)
	})
	s.reportLeaves()
}

// TickAt runs a tick of every runner at the match time now (seconds, on the clock the matches run on), oldest first, and reports the
// leaves.
func (s *Server) TickAt(now float64) {
	s.safely("tick", func() {
		defer s.drops.flush(s.now(), s.cfg.Log)
		for _, r := range s.listedRunners() {
			r.tick = s.tick
			r.safely("tick", func() { r.runTick(now) })
			if r.over() {
				s.forget(r)
			}
		}
		s.tick++
	})
	s.reportLeaves()
}

// Idle says the caller has nothing for the server to run until the next tick, as a runner that waits for it: a collection that is due
// starts (gcBetween).
func (s *Server) Idle() { s.gcBetween() }

// reportLeaves reports the leaves of every runner.
func (s *Server) reportLeaves() {
	for _, r := range s.listedRunners() {
		r.safely("leaves", r.reportLeaves)
	}
}

// ServeCall runs one call of the host interface that another goroutine made, then reports the leaves.
func (s *Server) ServeCall() {
	(<-s.calls)()
	s.reportLeaves()
}

// TickAs is TickAt with the tick's number given: a live server skips the numbers of the ticks that fell behind, and a replay needs the
// numbers it had.
func (s *Server) TickAs(tick int, now float64) {
	s.tick = tick - 1 // the tick counts itself up as it begins (runTick)
	s.TickAt(now)
}

// PlanHandoffs has the next players get these links, in this order: the datagrams of a recording are sealed with its keys.
func (s *Server) PlanHandoffs(handoffs []gamehost.Handoff) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.planned = append(s.planned, handoffs...)
}

// EndRecordings ends the recordings still open; a server that stops ends its own.
func (s *Server) EndRecordings() {
	for _, r := range s.listedRunners() {
		r.safely("recording", func() { r.endRecordings("the server stopped") })
	}
}
