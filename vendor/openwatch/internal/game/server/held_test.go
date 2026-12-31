// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"bytes"
	"encoding/binary"
	"hash/fnv"
	"io"
	"math/rand/v2"
	"net"
	"slices"
	"testing"

	"openwatch/internal/game/link"
	"openwatch/internal/game/world"
	"openwatch/internal/logx"
)

func bodyRecord(entity uint32) *world.EntityUpdate {
	return &world.EntityUpdate{Entity: entity, Movement: &world.Movement{Position: [3]float64{1, 2, 3}}, Relative: true}
}

// sentRecord is a frame that carried the record, in flight.
func sentRecord(c *Client, seq, tick uint32, u *world.EntityUpdate) *inFlight {
	f := &inFlight{tick: tick, seq: seq, moved: movedAmong(nil, world.Written{Sent: []int{0}}, []*world.EntityUpdate{u})}
	c.inFlight[seq] = f
	return f
}

// A record goes against the newest record the client acknowledged, not one it was only sent.
func TestARecordGoesAgainstTheNewestAcknowledgedRecord(t *testing.T) {
	c := &Client{inFlight: map[uint32]*inFlight{}}
	first, second := bodyRecord(7), bodyRecord(7)
	f1, f2 := sentRecord(c, 1, 100, first), sentRecord(c, 2, 101, second)

	u := bodyRecord(7)
	c.relate([]*world.EntityUpdate{u}, 102)
	if u.Against != nil {
		t.Fatal("against a record nothing acknowledged")
	}
	c.hold(f2)
	c.hold(f1) // the older one reports after: it is not the newest
	u = bodyRecord(7)
	c.relate([]*world.EntityUpdate{u}, 103)
	if u.Against != second.Movement || u.AgainstFrame != 101 {
		t.Fatalf("against %p at %d, want the record of frame 101", u.Against, u.AgainstFrame)
	}
}

// What the ring may not hold goes whole: a reference out of reach, a state with blocks, a changed break counter, and a record that
// is not marked.
func TestARecordGoesWholeWhenItsReferenceIsNotSure(t *testing.T) {
	cases := map[string]func(u *world.EntityUpdate) uint32{
		"far":     func(*world.EntityUpdate) uint32 { return 100 + heldReach + 1 },
		"block":   func(u *world.EntityUpdate) uint32 { u.Movement.Rope = &world.RopeBlock{}; return 101 },
		"break":   func(u *world.EntityUpdate) uint32 { u.Movement.Break = 1; return 101 },
		"frame":   func(u *world.EntityUpdate) uint32 { u.Movement.Frame = world.FramePtr(99); return 101 },
		"unmoved": func(u *world.EntityUpdate) uint32 { u.Relative = false; return 101 },
	}
	for name, change := range cases {
		c := &Client{inFlight: map[uint32]*inFlight{}}
		c.hold(sentRecord(c, 1, 100, bodyRecord(7)))
		u := bodyRecord(7)
		u.Against = &world.Movement{} // left from an earlier frame: the match may give a record again (MovementsReuser)
		tick := change(u)
		c.relate([]*world.EntityUpdate{u}, tick)
		if u.Against != nil {
			t.Errorf("%s: went against a record", name)
		}
	}
}

// A create is a new ring: neither what is held nor what is in flight from before it can be a reference.
func TestACreateForgetsTheRecordsBeforeIt(t *testing.T) {
	c := &Client{inFlight: map[uint32]*inFlight{}}
	c.hold(sentRecord(c, 1, 100, bodyRecord(7)))
	flying := sentRecord(c, 2, 101, bodyRecord(7))
	other := sentRecord(c, 3, 101, bodyRecord(8))
	c.forgetHeld(7)
	c.hold(flying)
	c.hold(other)
	u, v := bodyRecord(7), bodyRecord(8)
	c.relate([]*world.EntityUpdate{u, v}, 102)
	if u.Against != nil {
		t.Error("the entity's record went against one from before its create")
	}
	if v.Against == nil {
		t.Error("another entity's record lost its reference")
	}
}

// A frame sent after a create can reach the client before it, and the create then wipes its record from the ring: only a frame sent after
// the create's acknowledgement can be a reference.
func TestARecordThatMayHaveComeBeforeItsCreateIsNoReference(t *testing.T) {
	c := &Client{inFlight: map[uint32]*inFlight{}}
	whole := func(tick uint32) bool {
		u := bodyRecord(7)
		c.relate([]*world.EntityUpdate{u}, tick)
		return u.Against == nil
	}
	create := sentRecord(c, 1, 100, bodyRecord(8))
	c.newRingIn(create, 7)
	early := sentRecord(c, 2, 101, bodyRecord(7))
	c.seq = 3
	c.hold(early) // acknowledged while the create is not
	if !whole(102) {
		t.Fatal("against a record the create may wipe yet")
	}
	c.hold(create)
	c.hold(early)
	if !whole(103) {
		t.Fatal("against a record sent before the create's acknowledgement")
	}
	c.hold(sentRecord(c, 3, 104, bodyRecord(7)))
	if whole(105) {
		t.Fatal("a record sent after the create's acknowledgement is no reference")
	}
	if len(c.newRings) != 0 {
		t.Fatalf("the entity's wait stays: %v", c.newRings)
	}
}

func TestALostCreateDoesNotBringBackADestroyedBody(t *testing.T) {
	create := func(entity uint32) *world.EntityUpdate {
		u := world.NewEntityUpdate(entity)
		u.Op = world.OpCreate
		u.Build = func(origin int) (*world.Record, error) {
			return world.Create(origin, 0x300000000000001, nil, world.DefaultCreate())
		}
		return u
	}
	old, live := create(0xA0000101), create(0xA0000201)
	destroy := world.NewEntityUpdate(old.Entity)
	destroy.Op = world.OpDestroy
	reused := create(old.Entity)
	for _, test := range []struct {
		name string
		bits uint64
		next []*world.EntityUpdate
		want []*world.EntityUpdate
	}{
		{"lost creates", 0b011, nil, []*world.EntityUpdate{live}},
		{"lost destroy", 0b101, nil, []*world.EntityUpdate{destroy}},
		{"lost both", 0b001, nil, []*world.EntityUpdate{live, destroy}},
		{"reused id", 0b011, []*world.EntityUpdate{reused}, []*world.EntityUpdate{live}},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, _, _ := frameFitClient(t, nil)
			c.QueueEntities([]*world.EntityUpdate{old, live})
			c.sendFrame(10)
			c.QueueEntities([]*world.EntityUpdate{destroy})
			c.sendFrame(11)
			c.QueueEntities(test.next)
			c.sendFrame(12)
			c.acked(c.seq, test.bits)
			if !slices.Equal(c.entities, test.want) {
				t.Fatalf("queued %s, want %s", recordKinds(c.entities), recordKinds(test.want))
			}
		})
	}
}

// What ends a ring and still waits to go, as after a loss, may go in this frame: nothing held goes against the ring it ends.
func TestAWaitingCreateForgetsTheHeldRecord(t *testing.T) {
	c := &Client{inFlight: map[uint32]*inFlight{}}
	c.hold(sentRecord(c, 1, 100, bodyRecord(7)))
	c.entities = []*world.EntityUpdate{{Entity: 7, Op: world.OpCreate}}
	u := bodyRecord(7)
	c.relate([]*world.EntityUpdate{u}, 101)
	if u.Against != nil {
		t.Fatal("against a record in the frame that may carry the create")
	}
}

// One record in wholeEvery goes whole, which sets right a reference the client lost in a way the server cannot see.
func TestEveryFewRecordsOneGoesWhole(t *testing.T) {
	c := &Client{inFlight: map[uint32]*inFlight{}}
	c.hold(sentRecord(c, 1, 100, bodyRecord(7)))
	whole := 0
	for k := range 2 * wholeEvery {
		u := bodyRecord(7)
		tick := uint32(101 + k)
		c.relate([]*world.EntityUpdate{u}, tick)
		if u.Against == nil {
			whole++
		}
		c.hold(sentRecord(c, tick, tick, u))
	}
	if whole != 2 {
		t.Errorf("%d went whole of %d", whole, 2*wholeEvery)
	}
}

// A client that loses a fifth of its frames and now and then goes silent for seconds (its frames in flight pile up), whose bodies
// die and come back (creates and destroys of entities with records in flight) and whose queue takes bursts (a backlog): every
// datagram sendFrame sends is the one the path before sent, and the records in flight it keeps are those (sendFrameBefore: a create or
// destroy forgot its entity's records in flight one entity at a time).
func TestTheFramesToALossyClientAreWhatTheyWere(t *testing.T) {
	for seed := range uint64(4) {
		want, wantStats := lossyRun(t, seed, true)
		got, gotStats := lossyRun(t, seed, false)
		if len(got) != len(want) {
			t.Fatalf("seed %d: %d datagrams, want %d", seed, len(got), len(want))
		}
		for i := range want {
			if !bytes.Equal(got[i], want[i]) {
				t.Fatalf("seed %d: datagram %d of %d differs", seed, i, len(want))
			}
		}
		if gotStats != wantStats || wantStats.forgot < 50 || wantStats.flying < 120 || wantStats.waiting < 250 {
			t.Fatalf("seed %d: %+v, before %+v: too little of a lossy client's work, or other", seed, gotStats, wantStats)
		}
		h := fnv.New64a()
		for _, d := range got {
			h.Write(d)
		}
		t.Logf("seed %d: %d datagrams, fnv %016x, %+v", seed, len(got), h.Sum64(), gotStats)
	}
}

// lossyStats is what a lossyRun went through: the creates and destroys sent while records of their entities were in flight, the most
// frames in flight and records waiting, and a digest of the frames in flight's movement records after each tick.
type lossyStats struct {
	forgot, flying, waiting int
	held                    uint64
}

// lossyMatch is a match of bodies that move every tick (each its own record against what the client holds), for lossyRun.
type lossyMatch struct {
	Match
	tick  int
	alive [12]bool
}

func (m *lossyMatch) RemoteMovements(Player) []*world.EntityUpdate {
	var out []*world.EntityUpdate
	for i, alive := range m.alive {
		if alive {
			u := world.NewEntityUpdate(0x100 + uint32(i))
			u.Relative = true
			u.Movement = &world.Movement{Position: [3]float64{float64(i) + float64(m.tick%300)*0.07, 2, float64((m.tick*(i+1))%97) * 0.1}}
			out = append(out, u)
		}
	}
	return out
}
func (m *lossyMatch) CommandAck(Player, int) uint32 { return uint32(m.tick) }
func (m *lossyMatch) BreakableField() []byte        { return nil }

// lossyRun sends 6000 ticks of frames to a lossy client made from seed (before: by sendFrameBefore) and returns its datagrams.
func lossyRun(t *testing.T, seed uint64, before bool) ([][]byte, lossyStats) {
	conn := &addrConn{got: map[string][][]byte{}}
	keyIn, keyOut := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	cipher, err := link.NewCipher(keyIn, keyOut)
	if err != nil {
		t.Fatal(err)
	}
	m := &lossyMatch{}
	addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 3074}
	c := &Client{server: &Server{conn: conn, cfg: Config{Log: logx.New(io.Discard)}}, runner: &runner{}, addr: addr, cipher: cipher,
		player: pingPlayer{name: "Lossy"}, match: m, open: true, inFlight: map[uint32]*inFlight{}}
	r := rand.New(rand.NewPCG(seed, 9))
	record := func(entity uint32, op int) *world.EntityUpdate {
		u := world.NewEntityUpdate(entity)
		u.Op = op
		if op != world.OpDestroy {
			size, bits := 20+r.IntN(300), r.Uint64()
			u.Build = func(origin int) (*world.Record, error) {
				out := world.NewRecord(origin)
				for left := size; left > 0; left -= 32 {
					k := min(left, 32)
					out.Bits(bits>>(left%29)&(1<<k-1), k)
				}
				out.Pad()
				return out, out.Err()
			}
		}
		return u
	}
	var stats lossyStats
	var window link.ReceiveWindow
	silent, shots := 0, uint32(0)
	var held []byte
	for tick := 1; tick <= 6000; tick++ {
		m.tick = tick
		var queue []*world.EntityUpdate
		for i := range m.alive {
			if tick == 1 || r.IntN(100) == 0 { // a body comes, dies or comes back
				m.alive[i] = !m.alive[i]
				op := world.OpDestroy
				if m.alive[i] {
					op = world.OpCreate
				}
				queue = append(queue, record(0x100+uint32(i), op))
			}
		}
		for range r.IntN(4) { // shots: each made, and gone a few ticks later
			shots++
			queue = append(queue, record(0x1000+shots, world.OpCreate))
			if shots > 3 {
				queue = append(queue, record(0x1000+shots-3, world.OpDestroy))
			}
		}
		if r.IntN(300) == 0 { // a burst of updates, more than a frame carries
			for k := range 100 + r.IntN(200) {
				queue = append(queue, record(0x2000+uint32(k), world.OpUpdate))
			}
		}
		c.QueueEntities(queue)
		stats.waiting = max(stats.waiting, len(c.entities))
		for _, u := range c.entities { // the creates and destroys that wait while records of their entities are in flight
			if (u.Op == world.OpCreate || u.Op == world.OpDestroy) && u.Entity < 0x100+uint32(len(m.alive)) {
				for _, f := range c.inFlight {
					if slices.ContainsFunc(f.moved, func(v movedRecord) bool { return v.entity == u.Entity }) {
						stats.forgot++
						break
					}
				}
			}
		}
		if before {
			sendFrameBefore(c, tick)
		} else {
			c.sendFrame(tick)
		}
		stats.flying = max(stats.flying, len(c.inFlight))
		held = held[:0] // what the client is taken to hold: each frame in flight's records a later one may go against
		for _, seq := range c.flightOrder {
			held = binary.LittleEndian.AppendUint32(held, seq)
			for _, u := range c.inFlight[seq].moved {
				held = binary.LittleEndian.AppendUint32(held, u.entity)
			}
		}
		h := fnv.New64a()
		h.Write(held)
		stats.held = stats.held*31 + h.Sum64()
		if r.IntN(5) != 0 { // the client has it
			window.Accept(c.seq - 1)
		}
		if silent > 0 {
			silent--
			continue
		}
		if r.IntN(400) == 0 {
			silent = 60 + r.IntN(400) // up to 7 s without a datagram from the client
		}
		c.acked(window.Expected, window.Bits)
	}
	return conn.got[addr.String()], stats
}

// sendFrameBefore, newRingInBefore and forgetHeldBefore are sendFrame's path as it was.
func sendFrameBefore(c *Client, tick int) {
	c.runner.timing.waiting = max(c.runner.timing.waiting, len(c.entities))
	remote := c.match.RemoteMovements(c.player)
	c.relate(remote, uint32(tick))
	ack := c.match.CommandAck(c.player, tick)
	if err := c.stampPongs(); err != nil {
		c.warnf("[!] cannot stamp a pong: %v", err)
		return
	}
	breaks := c.breakBytes()
	var dilation world.Dilation
	if c.server.cfg.ClockSteering {
		dilation = c.match.TimeDilation(c.player, tick)
	}
	written, list, reliable, err := c.fit(uint32(tick), ack, dilation, c.reliable, remote, breaks)
	if err != nil {
		c.warnf("[!] cannot build the frame: %v", err)
		return
	}
	reliable = slices.Clone(reliable)
	c.reliable = c.reliable[len(reliable):]
	sent := c.takeQueued(nil, written, list)
	frame := &inFlight{at: c.server.now(), reliable: reliable, records: sent, moved: movedAmong(nil, written, list), tick: uint32(tick), seq: c.seq}
	c.inFlight[c.seq] = frame
	c.flightOrder = append(c.flightOrder, c.seq)
	for _, k := range written.Sent {
		if s, ok := list[k].Stream.(interface{ SentIn(int, int) }); ok && list[k].Chunk != nil {
			s.SentIn(list[k].ChunkLast, tick)
		}
		switch list[k].Op {
		case world.OpCreate:
			newRingInBefore(c, frame, list[k].Entity)
		case world.OpDestroy:
			forgetHeldBefore(c, list[k].Entity)
			delete(c.newRings, list[k].Entity)
		}
	}
	c.send(link.Packet{Conn: uint32(c.conn), Kind: link.KindFrame, Flags: link.ACK, Payload: written.Payload})
	c.sendPieces()
}

func newRingInBefore(c *Client, f *inFlight, entity uint32) {
	forgetHeldBefore(c, entity)
	if c.newRings == nil {
		c.newRings = map[uint32]newRing{}
	}
	c.newRings[entity] = newRing{seq: f.seq}
	f.ends = append(f.ends, entity)
}

func forgetHeldBefore(c *Client, entity uint32) {
	delete(c.heldRecords, entity)
	for _, f := range c.inFlight {
		f.moved = slices.DeleteFunc(f.moved, func(u movedRecord) bool { return u.entity == entity })
	}
}

// lostFrames is a match that notes the frames it is told were lost, and the newest it is told arrived.
type lostFrames struct {
	Match
	ticks   []uint32
	arrived []uint32
}

func (l *lostFrames) FrameLost(_ Player, tick uint32)    { l.ticks = append(l.ticks, tick) }
func (l *lostFrames) FrameArrived(_ Player, tick uint32) { l.arrived = append(l.arrived, tick) }

// The match hears of a frame the client's acknowledgement shows it missed, and of no other.
func TestTheMatchHearsOfALostFrame(t *testing.T) {
	l := &lostFrames{}
	c := &Client{inFlight: map[uint32]*inFlight{}, match: l, flightOrder: []uint32{1, 2, 3}}
	for seq := uint32(1); seq <= 3; seq++ {
		c.inFlight[seq] = &inFlight{tick: 100 + seq, seq: seq}
	}
	c.acked(4, 0b101) // 3 and 1 came, 2 did not
	if len(l.ticks) != 1 || l.ticks[0] != 102 {
		t.Fatalf("told of %v, want the frame of tick 102", l.ticks)
	}
}

// The match hears, once per acknowledgement, of the newest frame it shows arrived: the frames its client predicted the datagram's
// commands with (match.heldBefore).
func TestTheMatchHearsOfTheNewestFrameThatArrived(t *testing.T) {
	l := &lostFrames{}
	c := &Client{inFlight: map[uint32]*inFlight{}, match: l, flightOrder: []uint32{1, 2, 3, 4}}
	for seq := uint32(1); seq <= 4; seq++ {
		c.inFlight[seq] = &inFlight{tick: 100 + seq, seq: seq}
	}
	c.acked(4, 0b101) // 3 and 1 came, 2 did not, 4 is not acknowledged yet
	c.acked(4, 0b101) // nothing new
	if len(l.arrived) != 1 || l.arrived[0] != 103 {
		t.Fatalf("told of %v, want once the frame of tick 103", l.arrived)
	}
}
