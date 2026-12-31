// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"net"
	"sync"
	"sync/atomic"

	"openwatch/internal/logx"
)

// EnvSendQueue is the switch of the send goroutine (openwatch admin switch OW174_SEND_QUEUE off): on or not set, the runners hand
// each sealed datagram to one goroutine of the server that writes it to the socket, so a send the system holds up (a 42 ms one in a
// 12-player match, 2026-11-28) holds up no tick; off, each runner writes its own, as before. Read on every datagram.
const EnvSendQueue = "OW174_SEND_QUEUE"

// EnvRouteProbes is the switch of the launchers' route probes (openwatch admin switch OW174_ROUTE_PROBES off): on or not
// set, the server sends each probe back, so a joining launcher picks the fastest of its routes and carries the game's
// datagrams through it (internal/gameroute); off, no probe is answered and every game comes straight to the server, as
// before. Read on every probe.
const EnvRouteProbes = "OW174_ROUTE_PROBES"

// sendQueueSize is how many datagrams may wait for the send goroutine; past it they are lost, as a full socket buffer loses them
// (dropSendFull). Twelve games of a match take 750 a second.
const sendQueueSize = 4096

// outDatagram is a sealed datagram that waits for the send goroutine. Its bytes are the goroutine's own copy, in a buffer that goes
// back to the queue's free ones once they are written.
type outDatagram struct {
	data *[]byte
	to   net.Addr // the link's address when it was sealed: a game that moves gets a new one, the old is never changed
	name string   // the player's, for the line a failed send writes
}

// sendQueue is the server's send goroutine and what waits for it. Datagrams leave in the order they were handed over, so each
// link's in the order its runner sealed them; the switch going off sends directly only once nothing waits.
type sendQueue struct {
	conn    net.PacketConn
	on      func() string // EnvSendQueue's value (nil: on)
	log     logx.Logger
	drops   *drops
	out     chan outDatagram
	free    sync.Pool    // *[]byte: the buffers written out, for hand to fill again
	pending atomic.Int32 // handed over and not yet written: written after the send, so a direct send that sees 0 goes after them
	stop    chan struct{}
	done    chan struct{}
}

func newSendQueue(conn net.PacketConn, on func() string, log logx.Logger, d *drops) *sendQueue {
	q := &sendQueue{conn: conn, on: on, log: log, drops: d, out: make(chan outDatagram, sendQueueSize),
		stop: make(chan struct{}), done: make(chan struct{})}
	go q.run()
	return q
}

// takes says whether the next datagram goes to the send goroutine (hand); false: the caller writes it (the switch is off and
// nothing waits, the server stopped, or a server with no goroutines).
func (q *sendQueue) takes() bool {
	if q == nil || (q.on != nil && q.on() == "off" && q.pending.Load() == 0) {
		return false
	}
	select {
	case <-q.stop: // a runner left behind: its writes fail on the closed port, as they did
		return false
	default:
		return true
	}
}

// hand gives a copy of a datagram to the send goroutine, once takes said so.
func (q *sendQueue) hand(data []byte, to net.Addr, name string) {
	q.pending.Add(1)
	kept, _ := q.free.Get().(*[]byte)
	if kept == nil {
		kept = new([]byte)
	}
	*kept = append((*kept)[:0], data...)
	select {
	case q.out <- outDatagram{kept, to, name}:
	default:
		q.free.Put(kept)
		q.pending.Add(-1)
		q.drops.add(dropSendFull)
	}
}

// run writes what is handed over, in order; at the stop, what still waits.
func (q *sendQueue) run() {
	defer close(q.done)
	for {
		select {
		case d := <-q.out:
			q.write(d)
		case <-q.stop:
			for {
				select {
				case d := <-q.out:
					q.write(d)
				default:
					return
				}
			}
		}
	}
}

func (q *sendQueue) write(d outDatagram) {
	if _, err := q.conn.WriteTo(*d.data, d.to); err != nil {
		q.log.Warnf("[game %s %s] [!] send failed: %v", d.to.String(), d.name, err)
	}
	q.free.Put(d.data)
	q.pending.Add(-1)
}

// close sends what waits and ends the goroutine; the server's runners have ended (Server.run), so the port closes after it.
func (q *sendQueue) close() {
	if q == nil {
		return
	}
	close(q.stop)
	<-q.done
}
