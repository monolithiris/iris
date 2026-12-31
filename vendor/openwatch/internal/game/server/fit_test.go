// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/link"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/world"
	"openwatch/internal/logx"
)

func fitDelta(entity uint32, bytes int, late bool) *world.EntityUpdate {
	chunk := &bits.Writer{}
	for range bytes {
		chunk.Bits(0x55, 8)
	}
	return &world.EntityUpdate{Entity: entity, Chunk: chunk, ChunkLast: 1, Late: late}
}

func fitMoves(from uint32, n int) []*world.EntityUpdate {
	var out []*world.EntityUpdate
	for i := range n {
		out = append(out, &world.EntityUpdate{Entity: from + uint32(i), Movement: &world.Movement{}, Resend: true})
	}
	return out
}

type frameFitMatch struct {
	Match
	remote []*world.EntityUpdate
}

func (m frameFitMatch) RemoteMovements(Player) []*world.EntityUpdate { return m.remote }
func (frameFitMatch) CommandAck(Player, int) uint32                  { return 412 }
func (frameFitMatch) BreakableField() []byte                         { return nil }
func (frameFitMatch) TimeDilation(Player, int) world.Dilation        { return world.Faster }

func frameFitClient(t testing.TB, remote []*world.EntityUpdate) (*Client, *countConn, *link.Cipher) {
	t.Helper()
	in, out := [32]byte{1}, [32]byte{2}
	cipher, err := link.NewCipher(in[:], out[:])
	if err != nil {
		t.Fatal(err)
	}
	peer, err := link.NewCipher(out[:], in[:])
	if err != nil {
		t.Fatal(err)
	}
	conn := &countConn{written: make([][]byte, 0, 1)}
	s := &Server{cfg: Config{ClockSteering: true, Log: logx.New(io.Discard)}, conn: conn}
	c := &Client{
		server: s, runner: &runner{server: s}, match: &frameFitMatch{remote: remote}, conn: 1, cipher: cipher,
		addr: &net.UDPAddr{}, player: &s103Player{},
		inFlight: map[uint32]*inFlight{}, flightOrder: make([]uint32, 0, 1),
	}
	return c, conn, peer
}

func TestAFrameKeepsTheReliableMessagesThatFit(t *testing.T) {
	remote := fitMoves(0x300, 1)
	c, conn, peer := frameFitClient(t, remote)
	queued := []messages.Reliable{
		{Seq: 11, Message: bytes.Repeat([]byte{0xAC}, 640), TailBits: 4},
		{Seq: 12, Message: bytes.Repeat([]byte{0xBC}, 640)},
		{Seq: 13, Message: []byte{0xCC}, TailBits: 4},
	}
	c.reliable = queued

	c.sendFrame(733)

	if len(conn.written) != 1 {
		t.Fatalf("wrote %d datagrams, want one", len(conn.written))
	}
	packet, ok := peer.Open(conn.written[0])
	if !ok {
		t.Fatal("cannot open the frame")
	}
	want, err := world.FrameFit(733, 412, world.Faster, queued[:1], nil, remote, maxPayload)
	if err != nil {
		t.Fatal(err)
	}
	if len(want.Sent) != 1 || !bytes.Equal(packet.Payload, want.Payload) {
		t.Fatal("frame differs from the payload with the first message and the movement record")
	}
	if len(c.reliable) != 2 || c.reliable[0].Seq != 12 || c.reliable[1].Seq != 13 {
		t.Fatalf("reliable messages left: %v", c.reliable)
	}
	queued[0] = messages.Reliable{}
	c.acked(1, 0)
	if len(c.reliable) != 3 || c.reliable[0].Seq != 11 || c.reliable[1].Seq != 12 || c.reliable[2].Seq != 13 {
		t.Fatalf("reliable messages after loss: %v", c.reliable)
	}
}

func TestFrameSendAllocationBudget(t *testing.T) {
	for _, frame := range []struct {
		name         string
		moves, limit int
	}{{"idle", 0, 4}, {"movement", 11, 6}} {
		t.Run(frame.name, func(t *testing.T) {
			c, conn, _ := frameFitClient(t, fitMoves(0x300, frame.moves))
			allocs := testing.AllocsPerRun(100, func() {
				c.sendFrame(733)
				delete(c.inFlight, c.seq-1)
				c.flightOrder = c.flightOrder[:0]
				conn.written = conn.written[:0]
			})
			if allocs > float64(frame.limit) {
				t.Fatalf("frame send: %.0f allocs, want at most %d", allocs, frame.limit)
			}
		})
	}
}

func BenchmarkFrameSend(b *testing.B) {
	for _, tt := range []struct {
		name     string
		moves    int
		reliable []messages.Reliable
	}{
		{name: "idle"},
		{name: "movement", moves: 11},
		{name: "reliable", moves: 11, reliable: []messages.Reliable{
			{Seq: 11, Message: make([]byte, 40)},
		}},
		{name: "reliable-overflow", moves: 11, reliable: []messages.Reliable{
			{Seq: 11, Message: make([]byte, 640)},
			{Seq: 12, Message: make([]byte, 640)},
			{Seq: 13, Message: make([]byte, 40)},
		}},
	} {
		b.Run(tt.name, func(b *testing.B) {
			c, conn, _ := frameFitClient(b, fitMoves(0x300, tt.moves))
			b.ReportAllocs()
			for b.Loop() {
				c.reliable = tt.reliable
				c.sendFrame(733)
				delete(c.inFlight, c.seq-1)
				c.flightOrder = c.flightOrder[:0]
				conn.written = conn.written[:0]
			}
		})
	}
}

// In a frame that cannot carry every record the bodies' movement goes ahead of the other bodies' deltas, and a delta that did
// not fit stays queued; the owner's own delta stays first.
func TestAFullFrameCarriesTheMovementBeforeTheLateDeltas(t *testing.T) {
	own := fitDelta(0x100, 200, false)
	c := &Client{entities: []*world.EntityUpdate{fitDelta(0x200, 500, true), fitDelta(0x201, 500, true), fitDelta(0x202, 500, true), own}}
	remote := fitMoves(0x300, 11)
	written, list, _, err := c.fit(1, 0, 0, nil, remote, nil)
	if err != nil {
		t.Fatal(err)
	}
	var sent []*world.EntityUpdate
	for _, k := range written.Sent {
		sent = append(sent, list[k])
	}
	if sent[0] != own {
		t.Errorf("first record is entity %#x, want the owner's delta", sent[0].Entity)
	}
	for _, m := range remote {
		if !slices.Contains(sent, m) {
			t.Errorf("the movement of %#x did not go", m.Entity)
		}
	}
	c.takeQueued(nil, written, list)
	if len(c.entities) == 0 || slices.Contains(c.entities, own) || !c.entities[0].Late {
		t.Errorf("%d records left queued, want the late deltas that did not fit", len(c.entities))
	}
	for _, m := range remote {
		if slices.Contains(c.entities, m) {
			t.Errorf("movement of %#x went into the queue", m.Entity)
		}
	}
}

// A frame with room for everything keeps the usual order: queued records first.
func TestAFrameWithRoomKeepsItsOrder(t *testing.T) {
	late := fitDelta(0x200, 50, true)
	c := &Client{entities: []*world.EntityUpdate{late}}
	remote := fitMoves(0x300, 2)
	_, list, _, err := c.fit(1, 0, 0, nil, remote, nil)
	if err != nil {
		t.Fatal(err)
	}
	if list[0] != late {
		t.Errorf("first is %#x, want the queued delta", list[0].Entity)
	}
}

// A destroy never overtakes its entity's delta, even in a cut frame: the client would get a chunk for an entity it let go.
func TestALateDeltaStaysAheadOfItsEntitysDestroy(t *testing.T) {
	late := fitDelta(0x200, 700, true)
	gone := &world.EntityUpdate{Entity: 0x200, Op: world.OpDestroy, Resend: true}
	c := &Client{entities: []*world.EntityUpdate{fitDelta(0x201, 700, true), late, gone}}
	_, list, _, err := c.fit(1, 0, 0, nil, fitMoves(0x300, 11), nil)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := slices.Index(list, late), slices.Index(list, gone); a < 0 || b < 0 || a > b {
		t.Errorf("delta at %d, destroy at %d", a, b)
	}
}

// The queue's paths read the queue once (splitLate) and look a waiting delta up once (takesWaitingPlace). With 16 to 2048 records
// waiting (deltas that take each other's place, some in parts, full chunks, creates, updates, destroys, losses), each tick queues,
// fits, sends and keeps the same records in the same order, builds and tells the streams the same, as the paths before.
// Oracle: fitBefore, splitLateBefore and queueDeltaBefore, those paths.
func TestTheQueuePathsDoWhatTheyDidInAPileUp(t *testing.T) {
	t.Parallel()
	for seed := range uint64(10) {
		for _, n := range []int{16, 256, 2048} {
			plain, fast := newPileUp(seed, true), newPileUp(seed, false)
			most := 0
			for tick := range uint32(12) {
				want, got := plain.tick(tick+1, n), fast.tick(tick+1, n)
				if got != want {
					w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
					k := 0
					for k < min(len(w), len(g))-1 && w[k] == g[k] {
						k++
					}
					t.Fatalf("seed %d, %d waiting, tick %d:\n got  %.400s\n want %.400s", seed, n, tick, g[k], w[k])
				}
				most = max(most, fast.waited)
			}
			if most < n {
				t.Fatalf("seed %d: at most %d records waited, want %d", seed, most, n)
			}
		}
	}
}

// pileUp is a game whose records pile up, made from a seed: the paths before (plain) and the client's make the same one.
type pileUp struct {
	c       *Client
	r       *rand.Rand
	plain   bool
	told    []string // what the streams were told and the builds, in order
	number  map[*world.EntityUpdate]int
	streams []*pileStream
	waited  int // the records waiting before the last frame
}

type pileStream struct {
	told        *[]string
	n           int
	entity      uint32
	late        bool
	first, last int
}

func (s *pileStream) tell(what string, last int) {
	*s.told = append(*s.told, fmt.Sprint(what, " ", s.n, " ", last))
}
func (s *pileStream) Sent(last int)         { s.tell("sent", last) }
func (s *pileStream) Lost(last int)         { s.tell("lost", last) }
func (s *pileStream) Dropped(last int)      { s.tell("dropped", last) }
func (s *pileStream) AckOnly(last int) bool { return last%7 == 0 }

func newPileUp(seed uint64, plain bool) *pileUp {
	p := &pileUp{r: rand.New(rand.NewPCG(seed, 2)), plain: plain, number: map[*world.EntityUpdate]int{}}
	p.c = &Client{server: &Server{cfg: Config{Log: &linesLog{}}}, addr: &net.UDPAddr{}, player: namedPlayer{}}
	for i := range 1 + p.r.IntN(60) {
		p.streams = append(p.streams, &pileStream{told: &p.told, n: i, entity: p.entity(), late: p.r.IntN(4) != 0})
	}
	return p
}

func (p *pileUp) entity() uint32 { return 0x100 + p.r.Uint32N(80) }

func (p *pileUp) name(u *world.EntityUpdate) *world.EntityUpdate {
	if _, ok := p.number[u]; !ok {
		p.number[u] = len(p.number)
	}
	return u
}

func (p *pileUp) numbers(list []*world.EntityUpdate) []int {
	out := make([]int, len(list))
	for i, u := range list {
		out[i] = p.number[u]
	}
	return out
}

func (p *pileUp) chunk() *bits.Writer {
	size := 100 + p.r.IntN(600)
	switch p.r.IntN(12) {
	case 0:
		size = 1 + p.r.IntN(30)
	case 1:
		size = 10000 + p.r.IntN(3000) // more than a frame holds
	}
	out := &bits.Writer{}
	for ; size > 0; size -= 32 {
		k := min(size, 32)
		out.Bits(p.r.Uint64N(1<<k), k)
	}
	return out
}

func (p *pileUp) build() func(int) (*world.Record, error) {
	n, size, seed := len(p.number), 20+p.r.IntN(800), p.r.Uint64()
	return func(origin int) (*world.Record, error) {
		p.told = append(p.told, fmt.Sprint("build ", n, " at ", origin))
		out, r := world.NewRecord(origin), rand.New(rand.NewPCG(seed, 3))
		for left := size; left > 0; left -= 32 {
			k := min(left, 32)
			out.Bits(r.Uint64N(1<<k), k)
		}
		out.Pad()
		return out, out.Err()
	}
}

// fill queues updates until n records wait: deltas of the streams (some in parts, some owner acks), full chunks, creates, updates
// and destroys.
func (p *pileUp) fill(n int) {
	for range 4 * n {
		if len(p.c.entities) >= n {
			return
		}
		u := p.name(world.NewEntityUpdate(p.entity()))
		parts := []*world.EntityUpdate{u}
		switch x := p.r.IntN(10); {
		case x < 5:
			s := p.streams[p.r.IntN(len(p.streams))]
			switch s.last++; p.r.IntN(8) {
			case 0, 1:
				s.first = s.last // it begins past what waits
			case 2:
				s.first = p.r.IntN(s.first + 1) // it covers more of what waits
			}
			u.Entity, u.Chunk, u.ChunkFirst, u.ChunkLast, u.Stream, u.Late, u.Resend = s.entity, p.chunk(), s.first, s.last, s, s.late, false
			if p.r.IntN(6) == 0 {
				parts = nil
				for range 2 + p.r.IntN(2) {
					parts = append(parts, p.name(&world.EntityUpdate{Entity: u.Entity, Chunk: p.chunk(), ChunkLast: u.ChunkLast, Late: u.Late, Stream: s}))
				}
			}
		case x < 7:
			u.Chunk, u.ChunkLast, u.Late = p.chunk(), 1+p.r.IntN(1000), p.r.IntN(2) == 0 // a full frame: it waits whatever comes
			u.Stream = p.streams[p.r.IntN(len(p.streams))]
		case x == 7:
			u.Op = world.OpDestroy
		default:
			u.Op, u.Build = world.OpCreate+p.r.IntN(2), p.build()
		}
		if p.plain {
			queueDeltaBefore(p.c, u, parts)
		} else {
			p.c.queueDelta(u, parts)
		}
	}
}

// tick fills the queue to n records, fits a frame with the other bodies' movement records, takes what went off the queue and
// loses some of it, as a lost datagram does. It returns all it did and the queue after.
func (p *pileUp) tick(tick uint32, n int) string {
	p.fill(n)
	p.waited = len(p.c.entities)
	var remote []*world.EntityUpdate
	for i := range p.r.IntN(30) {
		u := world.NewEntityUpdate(0x300 + uint32(i))
		if p.r.IntN(8) == 0 {
			u.Entity = p.entity() // a body whose records wait
		}
		u.Movement, u.Yields = &world.Movement{}, p.r.IntN(3) == 0
		remote = append(remote, p.name(u))
	}
	var written world.Written
	var list []*world.EntityUpdate
	var err error
	if p.plain {
		written, list, err = fitBefore(p.c, tick, 0, 0, nil, remote, nil)
	} else {
		written, list, _, err = p.c.fit(tick, 0, 0, nil, remote, nil)
	}
	var done, lost []*world.EntityUpdate
	if err == nil {
		done = p.c.takeQueued(nil, written, list)
	}
	for _, u := range done {
		if p.r.IntN(4) == 0 {
			if u.Resend {
				lost = append(lost, u)
			} else {
				tellLost(u)
			}
		}
	}
	p.c.entities = append(lost, p.c.entities...)
	var b strings.Builder
	fmt.Fprintf(&b, "error %v\nsent %v oversized %v\npayload %x\nlist %v\ndone %v\nqueue %v\nturns %d %d\n", err, written.Sent, written.Oversized,
		written.Payload, p.numbers(list), p.numbers(done), p.numbers(p.c.entities), p.c.turn, p.c.yieldTurn)
	for _, e := range slices.Sorted(maps.Keys(p.c.waitingDeltas)) {
		fmt.Fprintf(&b, "waiting %d:", e)
		for _, w := range p.c.waitingDeltas[e] {
			fmt.Fprintf(&b, " %d from %d %v", w.stream.(*pileStream).n, w.first, p.numbers(w.records))
		}
		b.WriteByte('\n')
	}
	log := p.c.server.cfg.Log.(*linesLog)
	fmt.Fprintf(&b, "told %q\nlog %q\n", p.told, log.lines)
	p.told, log.lines = nil, nil
	return b.String()
}

// fitBefore, splitLateBefore, queueDeltaBefore, takesWaitingPlaceBefore and inPlaceBefore are the client's paths as they were.
func fitBefore(c *Client, tick, ack uint32, dilation world.Dilation, reliable []messages.Reliable, remote []*world.EntityUpdate, breaks []world.BreakByte) (world.Written, []*world.EntityUpdate, error) {
	list := slices.Concat(c.entities, remote)
	written, err := world.FrameFitBreaks(tick, ack, dilation, reliable, nil, list, breaks, maxPayload)
	if err != nil || len(written.Sent) == len(list) {
		return written, list, err
	}
	first, yielding := c.byTurn(remote)
	queued, late := splitLateBefore(c)
	list = slices.Concat(queued, first, late, yielding)
	written, err = world.FrameFitBreaks(tick, ack, dilation, reliable, nil, list, breaks, maxPayload)
	c.turn += sentAmong(written.Sent, len(queued), len(queued)+len(first))
	c.yieldTurn += sentAmong(written.Sent, len(list)-len(yielding), len(list))
	return written, list, err
}

func splitLateBefore(c *Client) (queued, late []*world.EntityUpdate) {
	for i, item := range c.entities {
		if item.Late && !slices.ContainsFunc(c.entities[i+1:], func(next *world.EntityUpdate) bool { return next.Entity == item.Entity && !next.Late }) {
			late = append(late, item)
		} else {
			queued = append(queued, item)
		}
	}
	return queued, late
}

func queueDeltaBefore(c *Client, u *world.EntityUpdate, parts []*world.EntityUpdate) {
	if !replaceable(u) {
		delete(c.waitingDeltas, u.Entity)
		c.entities = append(c.entities, parts...)
		return
	}
	if takesWaitingPlaceBefore(c, u, parts) {
		return
	}
	if c.waitingDeltas == nil {
		c.waitingDeltas = map[uint32][]waitingDelta{}
	}
	c.waitingDeltas[u.Entity] = append(c.waitingDeltas[u.Entity], waitingDelta{stream: u.Stream, first: u.ChunkFirst, records: parts})
	c.entities = append(c.entities, parts...)
}

func takesWaitingPlaceBefore(c *Client, u *world.EntityUpdate, parts []*world.EntityUpdate) bool {
	waiting := c.waitingDeltas[u.Entity]
	if len(waiting) == 0 {
		return false
	}
	var live, covered []waitingDelta
	for _, older := range waiting {
		if older.stream == u.Stream && len(older.records) > 0 && inPlaceBefore(c, older) {
			live = append(live, older)
		}
	}
	c.waitingDeltas[u.Entity] = live
	if ackOnly(u) && slices.ContainsFunc(live, func(w waitingDelta) bool { return !ackOnly(w.records[0]) }) {
		for _, item := range parts {
			tellLost(item)
		}
		return true
	}
	live = slices.DeleteFunc(live, func(w waitingDelta) bool {
		if u.ChunkFirst > w.first {
			return false
		}
		covered = append(covered, w)
		return true
	})
	if len(covered) == 0 {
		return false
	}
	at := slices.Index(c.entities, covered[0].records[0])
	for _, older := range covered {
		for _, item := range older.records {
			tellLost(item)
		}
	}
	gone := map[*world.EntityUpdate]bool{}
	for _, older := range covered[1:] {
		for _, item := range older.records {
			gone[item] = true
		}
	}
	c.entities = slices.Replace(c.entities, at, at+len(covered[0].records), parts...)
	c.entities = slices.DeleteFunc(c.entities, func(item *world.EntityUpdate) bool { return gone[item] })
	c.waitingDeltas[u.Entity] = append(live, waitingDelta{stream: u.Stream, first: u.ChunkFirst, records: parts})
	return true
}

func inPlaceBefore(c *Client, w waitingDelta) bool {
	at := slices.Index(c.entities, w.records[0])
	end := at + len(w.records)
	return at >= 0 && end <= len(c.entities) && slices.Equal(c.entities[at:end], w.records)
}
