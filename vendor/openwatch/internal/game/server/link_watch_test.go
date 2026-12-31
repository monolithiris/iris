// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"openwatch/internal/game/world"
)

type linesLog struct{ lines []string }

func (l *linesLog) Infof(f string, a ...any) { l.lines = append(l.lines, fmt.Sprintf(f, a...)) }
func (l *linesLog) Warnf(f string, a ...any) { l.lines = append(l.lines, fmt.Sprintf(f, a...)) }

// A game that stops acknowledging our frames is said once, ackSilence after the oldest frame in flight went, and again when it
// acknowledges: the drop comes only at Silence or at maxQueuedEntities, 30 s later in the live Blizzard drop.
func TestTheLogSaysWhenAGameStopsAcknowledging(t *testing.T) {
	log := &linesLog{}
	s := &Server{cfg: Config{Log: log}}
	c := &Client{server: s, runner: &runner{server: s}, addr: &net.UDPAddr{}, player: namedPlayer{}, inFlight: map[uint32]*inFlight{}}
	t0 := time.Unix(1000, 0)
	c.inFlight[7] = &inFlight{at: t0}
	c.flightOrder = []uint32{7}
	c.heard = t0
	c.watchLink(t0.Add(ackSilence / 2))
	if len(log.lines) != 0 {
		t.Fatalf("said early: %q", log.lines)
	}
	c.watchLink(t0.Add(ackSilence + time.Millisecond))
	c.watchLink(t0.Add(2 * ackSilence))
	if len(log.lines) != 1 || !strings.Contains(log.lines[0], "acknowledged none of our frames") {
		t.Fatalf("lines %q, want one about the acknowledgements", log.lines)
	}
	c.flightOrder, c.inFlight = nil, map[uint32]*inFlight{}
	c.watchLink(t0.Add(3 * ackSilence))
	if len(log.lines) != 2 || !strings.Contains(log.lines[1], "again") {
		t.Fatalf("lines %q, want the end said", log.lines)
	}
}

// Catches: a game's first world, which waits in a burst the link drains at once (Retribution's 363 creates, down to 21 within a
// second, none updated before its create left), was said as records piling up, on every join. Only a backlog that stays past
// pilingRecords for pilingWait is said, and its end after it.
func TestTheLogSaysABacklogThatStaysNotABurst(t *testing.T) {
	log := &linesLog{}
	s := &Server{cfg: Config{Log: log}}
	c := &Client{server: s, runner: &runner{server: s}, addr: &net.UDPAddr{}, player: namedPlayer{}, inFlight: map[uint32]*inFlight{}}
	t0 := time.Unix(1000, 0)
	c.heard = t0
	burst := make([]*world.EntityUpdate, pilingRecords+107)
	for i := range burst {
		burst[i] = &world.EntityUpdate{Entity: uint32(i + 1)}
	}
	c.entities = burst
	c.watchLink(t0)
	c.watchLink(t0.Add(pilingWait / 2))
	c.entities = burst[:20]
	c.watchLink(t0.Add(pilingWait))
	c.entities = burst
	c.watchLink(t0.Add(pilingWait + time.Second))
	if len(log.lines) != 0 {
		t.Fatalf("a burst drained within pilingWait was said: %q", log.lines)
	}
	c.watchLink(t0.Add(2*pilingWait + 2*time.Second))
	if len(log.lines) != 1 || !strings.Contains(log.lines[0], "wait to be sent") {
		t.Fatalf("lines %q, want one about the backlog that stayed", log.lines)
	}
	c.entities = burst[:20]
	c.watchLink(t0.Add(3 * pilingWait))
	if len(log.lines) != 2 || !strings.Contains(log.lines[1], "down to") {
		t.Fatalf("lines %q, want the end said", log.lines)
	}
}

// A pile of records that drains within ackSilence is no game falling behind: a join's creates of a large map (Retribution's
// Rialto, 363 at once: the end-to-end check's clean_log) wait a few frames and go. One that lasts past it is said once, and its end.
func TestTheLogSaysOnlyARecordPileThatLasts(t *testing.T) {
	log := &linesLog{}
	s := &Server{cfg: Config{Log: log}}
	c := &Client{server: s, runner: &runner{server: s}, addr: &net.UDPAddr{}, player: namedPlayer{}, inFlight: map[uint32]*inFlight{}}
	t0 := time.Unix(1000, 0)
	pile := func(n int) {
		c.entities = nil
		for range n {
			c.entities = append(c.entities, &world.EntityUpdate{Op: world.OpCreate})
		}
	}
	pile(pilingRecords + 100)
	c.watchLink(t0)
	c.watchLink(t0.Add(ackSilence / 2))
	pile(10)
	c.watchLink(t0.Add(ackSilence))
	if len(log.lines) != 0 {
		t.Fatalf("a burst that drained was said: %q", log.lines)
	}
	pile(pilingRecords + 100)
	c.watchLink(t0.Add(2 * ackSilence))
	c.watchLink(t0.Add(3*ackSilence + time.Millisecond))
	c.watchLink(t0.Add(4 * ackSilence))
	if len(log.lines) != 1 || !strings.Contains(log.lines[0], "entity records wait to be sent") {
		t.Fatalf("lines %q, want one about the pile", log.lines)
	}
	pile(10)
	c.watchLink(t0.Add(5 * ackSilence))
	if len(log.lines) != 2 || !strings.Contains(log.lines[1], "down to") {
		t.Fatalf("lines %q, want the end said", log.lines)
	}
}
