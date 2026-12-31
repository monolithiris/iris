// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"net"
	"slices"
	"sort"
	"time"

	"openwatch/internal/bits"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/link"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/logx"
	"openwatch/internal/telemetry"
)

// Message ids on the game link.
const (
	maxPayload = link.MaxDatagram - link.HeaderSize
)

// A reliable message that comes ahead of the next one expected waits for the ones before it. What waits stops at what
// AckWindow datagrams carry, the most the link keeps track of: MaxPerKind messages and maxPayload bytes each. A message
// past either bound is dropped and counted. The pongs owed to a game's pings, queued or sent and not yet taken, stop at
// the same number of messages: a ping past it gets no pong, and is counted.
const (
	parkWindow = link.AckWindow * messages.MaxPerKind
	parkBytes  = link.AckWindow * maxPayload
)

// maxQueuedEntities is the most entity records that may wait for a game's frames. Normal play leaves a few dozen waiting,
// and twelve players of a Control match under random input at most 148; a game with this many waiting is not keeping up
// with its match, or is being fed by its own messages.
const maxQueuedEntities = 2048

// ackSilence is how long a frame may go unacknowledged before the log says so; pilingRecords how many records may wait, and
// pilingWait for how long, before the log says what they are. Both come long before the drop (Silence, maxQueuedEntities), so its
// report shows the moment it began. A game's first world waits in a burst that the link drains at once (a mission's 363 creates,
// down to 21 within a second, before its first update of any of them): only a backlog that stays is said.
const (
	ackSilence    = 2 * time.Second
	pilingRecords = maxQueuedEntities / 8
	pilingWait    = 2 * time.Second
)

var mapLoaded = [...]uint32{messages.MapLoadedID, messages.MapReadyID}

type inFlight struct {
	at       time.Time // when it went
	reliable []messages.Reliable
	records  []*world.EntityUpdate
	pieces   [][]byte // replay piece bodies (one per nibble-15 datagram)
	late     bool     // the pieces are of latePieces
	// moved are the movement records in it that a later record may go against once it arrived, tick its packet frame.
	moved []movedRecord
	tick  uint32
	seq   uint32
	ends  []uint32 // the entities it creates (newRing)
}

// movedRecord is a movement record a frame carried: its entity and its state, as the match uses the record itself again (Match.RemoteMovements).
type movedRecord struct {
	entity uint32
	state  *world.Movement
}

// A movement record goes against the newest record of its entity the client acknowledged (heldRecord): a third of its size in a
// fight. The client drops one whose reference it does not have and says nothing, so what is not known holds it to whole records:
// heldReach is how old a reference may be, within the ring of 64 the client keeps (match.record_ring), and wholeEvery how many
// records may go against one before one goes whole, which sets right whatever the server's picture of the ring missed.
const (
	heldReach  = 48
	wholeEvery = 32
)

// heldRecord is the newest record of an entity the client acknowledged, with its frame: the client takes a record into the ring only
// when it is newer than the ring's newest, so the newest that arrived is always there. since counts the records that
// went against one since one went whole.
type heldRecord struct {
	state *world.Movement
	frame uint32
	since int
}

// newRing is an entity whose create went in the frame seq. A frame sent after it can reach the client before it, and the
// create then wipes that frame's record from the ring although the record was acknowledged (a jittery link, the crowd's stress run). So
// only the frames sent after the acknowledgement of seq can be held: from, while arrived.
type newRing struct {
	seq, from uint32
	arrived   bool
}

// piecesPerTick is the most replay piece datagrams sent per tick: a 7 s kill cam of two heroes is about 70 pieces and must
// arrive within the half second between the reel's making and its showing.
const piecesPerTick = 8

// latePiecesPerTick is that limit for the reels that are not shown at once: the Play of the Game, whose intro starts 6.8 s
// after the send, and the highlights kept for the menu. Both go to all the players of a match in the same tick, some 900 KB
// each, and at the kill cam's rate twelve players' pieces filled the way out for seconds (#647). At this one the Play of the
// Game is there after about 3.5 s.
const latePiecesPerTick = 4

// A full piece fits a datagram: this constant does not compile when it would not.
const _ = uint(maxPayload - reel.PieceHead - reel.PieceMax)

// SecurityEvent reports a high-confidence server-side anti-cheat or abuse signal for one player.
type SecurityEvent struct {
	Account string
	Kind    string // "cheat_group" | "pace_abuse" | "view_delay_spoof"
	Detail  string
}

const (
	securityWindow       = 5 * time.Second
	securityCooldown     = 30 * time.Second
	paceAbuseThreshold   = 30
	viewDelaySpoofExcess = 150 // ms past viewDelayLimit
	viewDelaySpoofTicks  = 20
)

type alertSample struct {
	at    time.Time
	count int
}

// sustainedAlert tracks a sliding window of abuse counts with a per-player emit cooldown.
// It performs no allocations during normal play when add is never called.
type sustainedAlert struct {
	samples  []alertSample
	lastEmit time.Time
}

func (a *sustainedAlert) add(now time.Time, n, threshold int, window, cooldown time.Duration) (int, bool) {
	if n <= 0 {
		return 0, false
	}
	keep := a.samples[:0]
	total := 0
	for _, s := range a.samples {
		if age := now.Sub(s.at); age >= 0 && age <= window {
			keep = append(keep, s)
			total += s.count
		}
	}
	a.samples = append(keep, alertSample{at: now, count: n})
	total += n
	if total < threshold {
		return total, false
	}
	if !a.lastEmit.IsZero() && now.Sub(a.lastEmit) < cooldown && !now.Before(a.lastEmit) {
		return total, false
	}
	a.lastEmit = now
	a.samples = a.samples[:0]
	return total, true
}

// Client is one connected game: the transport state and the queues of what to send.
type Client struct {
	server *Server
	runner *runner // the goroutine that owns this link
	addr   *net.UDPAddr
	conn   uint64
	cipher *link.Cipher
	player Player
	// written is room for a frame's payload and its sent indexes (frameFit), list for the entities it is fitted from (fit), sealed for a
	// datagram (send): a frame is sent before the next is made. landed are the frames in flight that were judged, for the next ones.
	written world.Written
	list    []*world.EntityUpdate
	sealed  []byte
	landed  []*inFlight
	match   Match

	window link.ReceiveWindow
	seq    uint32 // of our next datagram
	open   bool
	closed bool
	// held are the sealed datagrams the match's minimum latency keeps back, in order; sent, lastAck, roundTrips and
	// nextTrip measure the link's round trip (latency.go, main's).
	held          []heldDatagram
	early         []earlyDatagram // the game's datagrams that wait for their tick, oldest first (waits)
	sent          [sentKept]leftAt
	lastAck       uint32
	probeAnswer   uint32 // the sequence number of our ACK that answered the client's last LATENCY probe (Client.received)
	roundTrips    [tripsKept]time.Duration
	tripPeaks     [peakSeconds]tripPeak // the highest round trip of each of the last whole seconds (viewDelayLimit)
	ping          pingWatch             // this window's, for the log
	nextTrip      int
	heard         time.Time
	addrHeard     time.Time    // the last datagram from addr, which a move to another address waits on (roam)
	other         *net.UDPAddr // another address the game's datagrams came from: a new route, or a launcher's copies
	otherRun      int          // the new datagrams in a row from other, with none from addr between (roam)
	otherHeard    time.Time    // other's last datagram: while it is fresh (copyFresh), each datagram also goes there
	nextReliable  uint32
	reliable      []messages.Reliable // waiting to go out, oldest first
	entities      []*world.EntityUpdate
	waitingDeltas map[uint32][]waitingDelta // by entity, oldest first: the deltas in entities a newer delta of their stream may replace (takesWaitingPlace)
	overfull      bool                      // more records waited than a game may have: it is dropped at the next tick
	// unacked: the oldest frame in flight went longer ago than ackSilence and the line saying so was written; piling: the
	// records waiting stayed past pilingRecords for pilingWait and the line was written. Each is said again after it ends
	// (watchLink). pilingSince is when the records waiting last went past pilingRecords (zero: they are not past it).
	unacked, piling bool
	pilingSince     time.Time
	inFlight        map[uint32]*inFlight // datagram seq -> what it carried
	flightOrder     []uint32
	expectedIn      uint32 // the client's next reliable message
	// parkedIn holds the reliable messages that came ahead of the next one expected, by seq, as they came.
	parkedIn     map[uint32][]byte
	parkedBytes  int        // their bytes
	leavingSince *time.Time // when GoHome sent 20304
	// pongs are the pongs queued or in flight by their reliable seq: every frame that carries one writes its send stamp
	// anew (pong.go).
	pongs map[uint32]jamcodec.Message
	// turn is where the other bodies' movement records start in the next frame that cannot carry them all; yieldTurn the same
	// for the records that yield (world.EntityUpdate.Yields), which go after them.
	turn, yieldTurn int
	// frameBits: the match wants the bits after this game's commands logged (FrameLogger), asked once when the game connects.
	frameBits bool
	// refused counts the input records refused: the log tells of the first and then of each power of two.
	refused logx.Limiter
	// breakSent is the breakable field as the frames last said it (a byte not here is 0xFF, all intact); breakLeft the frames each
	// changed byte is still to ride in: the frames are not reliable, so a byte goes in several. breakWorld: the field was said
	// again with the world's state (breaksAgain).
	breakSent  []byte
	breakLeft  [256]uint8
	breakWorld bool
	// pieces are replay piece bodies waiting to go, each alone in a datagram of header nibble 15 (reel.Nibble).
	// Those of latePieces go only when none waits here (latePiecesPerTick).
	pieces, latePieces [][]byte

	heldRecords map[uint32]*heldRecord // by entity
	newRings    map[uint32]newRing     // by entity, those whose records cannot be held yet

	live    map[uint32]bool // the entities the game has from the server (restart.go trackLive)
	restart *handover       // the restarted match the link goes to (RestartMatch); nil for none

	paceAlert      sustainedAlert
	viewDelayAlert sustainedAlert
	lastSpoofFrame uint32
	hasSpoofFrame  bool
}

// QueuePiece implements reel.Sender: a replay piece body (reel.Split) goes alone in a nibble-15 datagram, in the link's
// sequence and acknowledgement window, and goes again in a new datagram when its datagram is judged lost; the client drops a
// repeated index.
func (c *Client) QueuePiece(body []byte, urgent bool) {
	switch {
	case c.closed:
	case urgent:
		c.pieces = append(c.pieces, body)
	default:
		c.latePieces = append(c.latePieces, body)
	}
}

// sendPieces sends up to piecesPerTick waiting replay pieces, or up to latePiecesPerTick late ones when no other waits.
func (c *Client) sendPieces() {
	queue, most, late := &c.pieces, piecesPerTick, len(c.pieces) == 0
	if late {
		queue, most = &c.latePieces, min(latePiecesPerTick*max(c.runner.pace.every, 1), piecesPerTick) // a frame goes every pace.every ticks (EnvSendEvery)
	}
	n := min(len(*queue), most)
	for _, body := range (*queue)[:n] {
		c.inFlight[c.seq] = &inFlight{pieces: [][]byte{body}, late: late}
		c.flightOrder = append(c.flightOrder, c.seq)
		c.send(link.Packet{Conn: uint32(c.conn), Kind: reel.Nibble, Flags: link.ACK, Payload: body})
	}
	*queue = (*queue)[n:]
}

// breakResend is how many frames repeat a changed byte of the breakable field.
const breakResend = 16

// breaksAgain makes every byte of the breakable field that is not intact ride its frames again. A byte's frames begin when the
// link opens, so for a game that joins a match in which props are broken they go while it still loads the map, a quarter of a
// second of the seconds that takes, and nothing said the byte again once the game had the map and its props. The client breaks
// a prop when its bit goes from 1 to 0 in a frame (world.BreakByte); what it makes of a byte that came before it had the props
// is not known here. So the field is said again at the two moments the game is known to have the map: when it reports the map
// loaded, and with the frame that carries the world's state (the player is spawned: breakBytes). Then the byte finds the props,
// and to a client that had kept it, it says nothing new. Without it a late joiner could see, and be stopped by, a prop the
// server no longer has.
func (c *Client) breaksAgain() {
	for i, value := range c.breakSent {
		if value != 0xFF && i < 256 {
			c.breakLeft[uint8(i)] = breakResend
		}
	}
}

// breakBytes are the bytes of the breakable field this frame carries.
func (c *Client) breakBytes() []world.BreakByte {
	field := c.match.BreakableField()
	if len(field) == 0 {
		return nil
	}
	for len(c.breakSent) < len(field) {
		c.breakSent = append(c.breakSent, 0xFF)
	}
	for i, value := range field {
		if i < 256 && c.breakSent[i] != value {
			c.breakSent[i] = value
			c.breakLeft[uint8(i)] = breakResend
		}
	}
	if !c.breakWorld && c.player.Spawned() {
		c.breakWorld = true
		c.breaksAgain()
	}
	var out []world.BreakByte
	for i := 0; i < len(field) && i < 256 && len(out) < world.MaxBreakBytes; i++ {
		if c.breakLeft[uint8(i)] > 0 {
			c.breakLeft[uint8(i)]--
			out = append(out, world.BreakByte{Index: uint8(i), Value: c.breakSent[i]})
		}
	}
	return out
}

// logsFrameBits reports whether the match wants the bits after its games' commands logged.
func logsFrameBits(m Match) bool {
	l, ok := m.(FrameLogger)
	return ok && l.LogFrameBits()
}

func (c *Client) logf(format string, args ...any) {
	c.server.cfg.Log.Infof("[game %s %s] "+format, append([]any{c.addr.String(), c.player.Name()}, args...)...)
}

func (c *Client) warnf(format string, args ...any) {
	c.server.cfg.Log.Warnf("[game %s %s] "+format, append([]any{c.addr.String(), c.player.Name()}, args...)...)
}

// goHome sends 20304 with 0 = leave for good: the game goes back to the menu and closes its link.
// The tick drops it after LeaveGrace if it does not.
func (c *Client) goHome(now time.Time) {
	if c.leavingSince == nil {
		c.QueueReliable(messages.LeaveGameID, jamcodec.Message{"+0x78": 0, "+0x79": false})
		c.leavingSince = &now
	}
}

// QueueReliable implements outbox.Outbox.
// A message that cannot be encoded, or that is too big for a datagram, is logged and dropped before it takes a seq: the
// client would wait for it forever.
func (c *Client) QueueReliable(msgID uint32, value jamcodec.Message) {
	encoded, err := c.server.cfg.Messages.Encode(msgID, value)
	if err != nil {
		c.warnf("cannot encode %d: %v", msgID, err)
		return
	}
	m := messages.Reliable{Seq: c.nextReliable, Message: encoded, TailBits: c.server.cfg.Messages.TailBitsOf(encoded)}
	if !fitsAlone(m) {
		c.warnf("[!] message %d dropped: %d bytes fit no datagram", msgID, len(encoded))
		return
	}
	c.reliable = append(c.reliable, m)
	c.nextReliable++
	switch msgID {
	case messages.PongID:
		c.pongs[m.Seq] = value
		return
	case messages.DamageTakenID, messages.HitMessageID, messages.VoiceLineID:
		return // one for each hit and voice line: a quarter of a served server's log (the match logs each voice line)
	}
	c.logf("[>>>] %d (reliable #%d)", msgID, c.nextReliable-1)
}

// QueueReliableRaw queues a reliable message whose fields are already encoded: the popup bench uses it to vary an encoding.
func (c *Client) QueueReliableRaw(msgID uint32, fields []byte) {
	loc, err := messages.Locate(msgID)
	if err != nil {
		c.warnf("cannot queue %d: %v", msgID, err)
		return
	}
	encoded := append([]byte{byte(loc.Index), byte(loc.Offset)}, fields...)
	c.reliable = append(c.reliable, messages.Reliable{Seq: c.nextReliable, Message: encoded})
	c.nextReliable++
	c.logf("[>>>] %d (reliable #%d, %d raw bytes)", msgID, c.nextReliable-1, len(fields))
}

// QueueEntities implements outbox.Outbox: the updates wait for the next datagrams. A long statescript chunk goes in parts, which the client
// puts together (statescript.Parts). A game with more than maxQueuedEntities records waiting loses its queue at once and gets nothing more;
// the next tick drops it.
//
// A delta takes the place of its stream's older delta that still waits (see waitingDeltas).
func (c *Client) QueueEntities(updates []*world.EntityUpdate) {
	if c.closed || c.overfull {
		return
	}
	for _, u := range updates {
		parts, err := statescript.Parts(u, maxPayload)
		if err != nil {
			c.warnf("[!] error: the chunk of entity 0x%08X (%d bits) cannot be cut and goes whole, lost if no datagram holds it: %v", u.Entity, u.Chunk.Len(), err)
			parts = []*world.EntityUpdate{u}
		} else if len(parts) > 1 {
			c.logf("the chunk to %d of entity 0x%08X (%d bits) goes in %d parts", u.ChunkLast, u.Entity, u.Chunk.Len(), len(parts))
		}
		c.trackLive(u)
		c.queueDelta(u, parts)
	}
	if len(c.entities) > maxQueuedEntities {
		c.warnf("[!] %d entity records wait to be sent, past the %d a game may have waiting, dropping the game: %s", len(c.entities), maxQueuedEntities, recordKinds(c.entities))
		c.overfull, c.entities, c.waitingDeltas = true, nil, nil
		c.server.drops.add(dropQueueFull)
	}
}

// waitingDelta is a delta in entities that a newer delta of its stream may replace: its first frame and its records, side by side
// in the queue (one, or the parts of its chunk), none of them gone yet.
type waitingDelta struct {
	stream  any
	first   int
	records []*world.EntityUpdate
	at      int // where its records began in the queue when inPlace last looked
}

// queueDelta queues an update's records (parts: the update as it goes on the wire, statescript.Parts). A delta takes the place
// of its stream's older deltas whose records all still wait and that it covers (takesWaitingPlace), else it goes at the end, and
// a newer delta of its entity may replace it.
//
// A delta carries every key of the chunks the client has not acknowledged, sent or not (Stream.Touched), from what the client last
// acknowledged, with the values of now: the older one says nothing the newer does not, as when a delta's datagram is lost, which is
// never sent again for that reason (Resend). In a fight more records came each tick than a frame takes, and each waited behind all
// the others: 1800 chunks of 300 KB waiting for each game, seconds of a world already over and a game dropped at 2048, with every
// frame going through them all (load run, 2026-11-02). It keeps the older one's place, not the queue's end: there a stream that
// sends each tick would never reach the front.
//
// A delta in parts is replaced the same way while none of its parts has gone: the client joins only the parts of one chunk's range
// (statescript.Parts), and a newer chunk's range holds the older one's. One with a part gone keeps its other parts, so the client
// gets the whole of it. A frame carries one datagram's worth, so a delta of two datagrams each tick, behind its older one, grew
// the queue by a record a tick: Mei's owner body under Blizzard at 230 ms, 9.6 kbit a tick, dropped at 2048 30 s later (live
// 2026-11-03 13:01:17); the deltas waiting so long were acknowledged by nothing, so each carried the whole state and stayed long.
func (c *Client) queueDelta(u *world.EntityUpdate, parts []*world.EntityUpdate) {
	if !replaceable(u) {
		delete(c.waitingDeltas, u.Entity) // what comes next goes after this
		c.entities = append(c.entities, parts...)
		return
	}
	if c.takesWaitingPlace(u, parts) {
		return
	}
	if c.waitingDeltas == nil {
		c.waitingDeltas = map[uint32][]waitingDelta{}
	}
	c.waitingDeltas[u.Entity] = append(c.waitingDeltas[u.Entity], waitingDelta{stream: u.Stream, first: u.ChunkFirst, records: parts})
	c.entities = append(c.entities, parts...)
}

// replaceable reports whether an update is a delta a newer delta of its stream may replace while it waits: a chunk alone, not one
// that must arrive (Resend).
func replaceable(u *world.EntityUpdate) bool {
	return !u.Resend && u.Stream != nil && u.Chunk != nil && u.Op == 0 && u.Movement == nil && u.Ch2 == nil
}

// takesWaitingPlace puts a delta's records in the place of its stream's older deltas that wait whole and that it covers (it begins
// at or before them: the client's enqueue would delete them), and reports whether it did. One that begins past a
// waiting one (driver.Stream.Join) goes after it: the client takes both.
func (c *Client) takesWaitingPlace(u *world.EntityUpdate, parts []*world.EntityUpdate) bool {
	waiting := c.waitingDeltas[u.Entity]
	if len(waiting) == 0 {
		return false
	}
	live := waiting[:0] // in place
	for _, older := range waiting {
		if older.stream == u.Stream && len(older.records) > 0 && c.inPlace(&older) { // else it goes after: not side by side any more
			live = append(live, older)
		}
	}
	clear(waiting[len(live):])
	c.waitingDeltas[u.Entity] = live
	if ackOnly(u) && slices.ContainsFunc(live, func(w waitingDelta) bool { return !ackOnly(w.records[0]) }) {
		// an owner ack (C = 0, nothing in it) begins past the data delta that waits, so a client that lacks that one cannot take it
		// either: the ack goes unsent, the data delta keeps its place
		for _, item := range parts {
			tellLost(item)
		}
		return true
	}
	var room [4]waitingDelta
	covered := room[:0]
	live = slices.DeleteFunc(live, func(w waitingDelta) bool {
		if u.ChunkFirst > w.first {
			return false
		}
		covered = append(covered, w)
		return true
	})
	if len(covered) == 0 {
		return false // nothing left the list
	}
	at := covered[0].at
	for _, older := range covered {
		for _, item := range older.records {
			tellLost(item) // the newer delta carries its keys again, but not what was the older chunk's own (a controller's C = 1)
		}
	}
	gone := map[*world.EntityUpdate]bool{}
	for _, older := range covered[1:] {
		for _, item := range older.records {
			gone[item] = true
		}
	}
	c.entities = slices.Replace(c.entities, at, at+len(covered[0].records), parts...)
	if len(gone) > 0 {
		c.entities = slices.DeleteFunc(c.entities, func(item *world.EntityUpdate) bool { return gone[item] })
	}
	c.waitingDeltas[u.Entity] = append(live, waitingDelta{stream: u.Stream, first: u.ChunkFirst, records: parts})
	return true
}

// inPlace reports whether a waiting delta's records are still side by side in the queue, and notes where they begin (at).
func (c *Client) inPlace(w *waitingDelta) bool {
	w.at = slices.Index(c.entities, w.records[0])
	end := w.at + len(w.records)
	return w.at >= 0 && end <= len(c.entities) && slices.Equal(c.entities[w.at:end], w.records)
}

// recordKinds says what a queue of records holds, for the line that drops a game over them.
func recordKinds(records []*world.EntityUpdate) string {
	var chunks, resends, parts, creates, destroys, others, chunkBits int
	entities := map[uint32]bool{}
	for _, u := range records {
		entities[u.Entity] = true
		switch {
		case u.Chunk != nil:
			chunks++
			chunkBits += u.Chunk.Len()
			if u.Resend {
				resends++
			}
			if u.ChunkLast == 0 {
				parts++
			}
		case u.Op == world.OpCreate:
			creates++
		case u.Op == world.OpDestroy:
			destroys++
		default:
			others++
		}
	}
	return fmt.Sprintf("%d of %d entities: %d chunks of %d bytes (%d full, %d without a number), %d creates, %d destroys, %d others",
		len(records), len(entities), chunks, chunkBits/8, resends, parts, creates, destroys, others)
}

func (c *Client) sendControl(flags uint8) {
	c.send(link.Packet{Conn: uint32(c.conn), Kind: link.KindControl, Flags: flags})
}

// send seals and sends a datagram. A sequence number the cipher refuses ends the link: the number is the nonce, so
// it is never sealed again, and nothing more is sent on it.
func (c *Client) send(p link.Packet) {
	if c.closed {
		return
	}
	p.Seq = c.seq
	p.Ack = c.window.Expected
	p.AckBits = c.window.Bits
	c.seq++
	datagram, err := c.cipher.SealInto(c.sealed, p)
	if err != nil {
		c.warnf("[!] cannot seal datagram %d (%v), dropping the game", p.Seq, err)
		c.runner.drop(c)
		return
	}
	c.sealed = datagram
	c.runner.recordOut(c, p, datagram)
	now := time.Now()
	if !c.holdBack(p.Seq, datagram, now) {
		c.write(p.Seq, datagram, now)
	}
}

// sendFrame sends this tick's world frame: the queued messages and entity updates, and the movement records of the
// other bodies. The messages that fit go first, oldest first, then the entities that fit (fit); what does not fit waits
// for a later frame.
func (c *Client) sendFrame(tick int) {
	c.runner.timing.waiting = max(c.runner.timing.waiting, len(c.entities))
	remote := c.match.RemoteMovements(c.player)
	if r, ok := c.match.(MovementsReuser); ok {
		defer r.MovementsSent(c.player) // what a frame keeps of them are their states (movedRecord)
	}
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
	frame := c.newFlight()
	frame.at, frame.tick, frame.seq = c.server.now(), uint32(tick), c.seq
	frame.reliable = append(frame.reliable, reliable...)
	c.reliable = c.reliable[len(reliable):]
	frame.records = c.takeQueued(frame.records, written, list)
	frame.moved = movedAmong(frame.moved, written, list)
	c.inFlight[c.seq] = frame
	c.flightOrder = append(c.flightOrder, c.seq)
	var ends []uint32 // the entities the frame creates or destroys
	for _, k := range written.Sent {
		if s, ok := list[k].Stream.(interface{ SentIn(int, int) }); ok && list[k].Chunk != nil {
			s.SentIn(list[k].ChunkLast, tick) // the client stamps a plain chunk with the datagram's frame (driver.Stream.SentIn)
		}
		switch list[k].Op {
		case world.OpCreate:
			c.newRingIn(frame, list[k].Entity)
			ends = append(ends, list[k].Entity)
		case world.OpDestroy:
			delete(c.newRings, list[k].Entity)
			ends = append(ends, list[k].Entity)
		}
	}
	c.forgetHeld(ends...)
	c.send(link.Packet{Conn: uint32(c.conn), Kind: link.KindFrame, Flags: link.ACK, Payload: written.Payload})
	c.sendPieces()
}

// newFlight is an empty inFlight, with the room of one that was judged when there is one.
func (c *Client) newFlight() *inFlight {
	n := len(c.landed)
	if n == 0 {
		return &inFlight{}
	}
	f := c.landed[n-1]
	c.landed = c.landed[:n-1]
	return f
}

// land takes back a frame that was judged and is in inFlight no more. Its lists are its own: what goes again was copied out of them.
func (c *Client) land(f *inFlight) {
	clear(f.reliable)
	clear(f.records)
	clear(f.moved)
	*f = inFlight{reliable: f.reliable[:0], records: f.records[:0], moved: f.moved[:0], ends: f.ends[:0]}
	c.landed = append(c.landed, f)
}

// relate points this frame's movement records at the records they can go against.
func (c *Client) relate(remote []*world.EntityUpdate, tick uint32) {
	for _, u := range c.entities { // what ends a ring waits, or goes again after a loss: it may go in this frame, ahead of the record
		if u.Op == world.OpCreate || u.Op == world.OpDestroy {
			delete(c.heldRecords, u.Entity)
		}
	}
	for _, u := range remote {
		h := c.heldRecords[u.Entity]
		if !u.Relative || h == nil || tick <= h.frame || tick-h.frame > heldReach || !world.GoesAgainst(u.Movement, h.state) {
			u.Against = nil // the match may give a record it gave before (MovementsReuser)
			continue
		}
		if h.since++; h.since >= wholeEvery {
			h.since, u.Against = 0, nil
			continue
		}
		u.Against, u.AgainstFrame = h.state, h.frame
	}
}

// movedAmong appends to moved a frame's records that a later one may go against.
func movedAmong(moved []movedRecord, written world.Written, list []*world.EntityUpdate) []movedRecord {
	for _, k := range written.Sent {
		if u := list[k]; u.Relative && world.PlainMovement(u.Movement) {
			moved = append(moved, movedRecord{u.Entity, u.Movement})
		}
	}
	return moved
}

// hold takes the records of a frame that arrived as the newest of their entities.
func (c *Client) hold(f *inFlight) {
	for _, e := range f.ends {
		if r, ok := c.newRings[e]; ok && r.seq == f.seq {
			r.arrived, r.from = true, c.seq
			c.newRings[e] = r
		}
	}
	for _, u := range f.moved {
		if r, ok := c.newRings[u.entity]; ok {
			if !r.arrived || f.seq < r.from {
				continue
			}
			delete(c.newRings, u.entity)
		}
		h := c.heldRecords[u.entity]
		if h == nil {
			if c.heldRecords == nil {
				c.heldRecords = map[uint32]*heldRecord{}
			}
			h = &heldRecord{}
			c.heldRecords[u.entity] = h
		}
		if f.tick > h.frame {
			h.state, h.frame = u.state, f.tick
		}
	}
}

// newRingIn notes that the frame carries the create of an entity; sendFrame forgets what is held of it (forgetHeld).
func (c *Client) newRingIn(f *inFlight, entity uint32) {
	if c.newRings == nil {
		c.newRings = map[uint32]newRing{}
	}
	c.newRings[entity] = newRing{seq: f.seq}
	f.ends = append(f.ends, entity)
}

// forgetHeld lets go of what is known of the entities' records: a create makes it a new ring in the client, and a record still in
// flight from before it says nothing of that ring. A frame's creates and destroys go in one walk of the frames in flight: one walk
// each cost a silent client 0.17 ms a frame at 625 frames in flight and 5 of them (probe, 2026-11-30).
func (c *Client) forgetHeld(entities ...uint32) {
	if len(entities) == 0 {
		return
	}
	for _, e := range entities {
		delete(c.heldRecords, e)
	}
	for _, f := range c.inFlight {
		f.moved = slices.DeleteFunc(f.moved, func(u movedRecord) bool { return slices.Contains(entities, u.entity) })
	}
}

// watchLink writes a line when the game stops acknowledging our frames for ackSilence while it still sends, and when the records
// waiting for it stay past pilingRecords for pilingWait, and again when either ends: the drop comes much later (Silence, maxQueuedEntities).
func (c *Client) watchLink(now time.Time) {
	var oldest time.Time
	if len(c.flightOrder) > 0 {
		if f := c.inFlight[c.flightOrder[0]]; f != nil {
			oldest = f.at
		}
	}
	switch late := !oldest.IsZero() && now.Sub(oldest) > ackSilence; {
	case late && !c.unacked:
		c.unacked = true
		c.warnf("[!] the game has acknowledged none of our frames for %.1f s (%d in flight, the oldest #%d; last datagram from it %.1f s ago, %d records wait)",
			now.Sub(oldest).Seconds(), len(c.flightOrder), c.flightOrder[0], now.Sub(c.heard).Seconds(), len(c.entities))
	case !late && c.unacked:
		c.unacked = false
		c.logf("the game acknowledges our frames again")
	}
	switch n := len(c.entities); {
	case n > pilingRecords && c.pilingSince.IsZero():
		c.pilingSince = now
	case n <= pilingRecords/4 && !c.pilingSince.IsZero():
		c.pilingSince = time.Time{}
		if c.piling {
			c.piling = false
			c.logf("the entity records waiting are down to %d", n)
		}
	}
	if n := len(c.entities); n > pilingRecords && !c.piling && now.Sub(c.pilingSince) > pilingWait {
		c.piling = true
		c.warnf("[!] %d entity records wait to be sent, past %d for %.1f s (the game is dropped past %d): %s", n, pilingRecords,
			now.Sub(c.pilingSince).Seconds(), maxQueuedEntities, recordKinds(c.entities))
	}
}

// fitsAlone tells whether a reliable message fits a frame with nothing else in it, whatever its tick and ack: one that
// does not could never be sent.
// ReliableFits reports whether a reliable message encodes and fits a datagram alone (QueueReliable drops one that does not).
func ReliableFits(codec *messages.Codec, msgID uint32, value jamcodec.Message) bool {
	encoded, err := codec.Encode(msgID, value)
	return err == nil && fitsAlone(messages.Reliable{Message: encoded, TailBits: codec.TailBitsOf(encoded)})
}

func fitsAlone(m messages.Reliable) bool {
	_, err := world.FrameFit(math.MaxUint32, math.MaxUint32, 0, []messages.Reliable{m}, nil, nil, maxPayload)
	return err == nil
}

// fit writes the frame with the messages and entities it has room for. It returns the reliable prefix and the entity
// list its Sent indexes count in.
//
// The entities go in their usual order when they all fit. When they do not, the queued updates come first, then the
// movement records from where the last cut frame stopped, so that every body gets its turn, then the queued deltas that give
// way to them (world.EntityUpdate.Late). The records that yield (world.EntityUpdate.Yields: the map's objects that stand still)
// come after every other one, by a turn of their own: they take the room that is left, and neither a body's record nor the
// owner's own waits behind one.
func (c *Client) fit(tick, ack uint32, dilation world.Dilation, reliable []messages.Reliable, remote []*world.EntityUpdate, breaks []world.BreakByte) (world.Written, []*world.EntityUpdate, []messages.Reliable, error) {
	list := remote
	if len(c.entities) != 0 {
		held := len(c.list)
		list = append(append(c.list[:0], c.entities...), remote...)
		if held > len(list) {
			clear(list[len(list):held]) // the last frame's
		}
		c.list = list
	}
	reliable = reliable[:min(len(reliable), messages.MaxPerKind)]
	written, err := c.frameFit(tick, ack, dilation, reliable, list, breaks)
	for len(reliable) > 0 && errors.Is(err, world.ErrNoRoom) {
		reliable = reliable[:len(reliable)-1]
		written, err = c.frameFit(tick, ack, dilation, reliable, list, breaks)
	}
	if err != nil || len(written.Sent) == len(list) {
		return written, list, reliable, err
	}
	first, yielding := c.byTurn(remote)
	queued, late := c.splitLate()
	list = slices.Concat(queued, first, late, yielding)
	written, err = c.frameFit(tick, ack, dilation, reliable, list, breaks)
	c.turn += sentAmong(written.Sent, len(queued), len(queued)+len(first))
	c.yieldTurn += sentAmong(written.Sent, len(list)-len(yielding), len(list))
	return written, list, reliable, err
}

// frameFit is world.FrameFitBreaks with the payload and the sent indexes in the client's own room, which the next call writes over: sendFrame seals
// the payload of the last call at once.
func (c *Client) frameFit(tick, ack uint32, dilation world.Dilation, reliable []messages.Reliable, list []*world.EntityUpdate, breaks []world.BreakByte) (world.Written, error) {
	written, err := world.FrameFitInto(c.written, tick, ack, dilation, reliable, nil, list, breaks, maxPayload)
	if err == nil {
		c.written = written
	}
	return written, err
}

// splitLate is the queue without its late records, and those. A late record that a later record of its entity must not overtake
// (a destroy, a full frame) stays in its place: only the order between an entity's delta and its movement changes.
func (c *Client) splitLate() (queued, late []*world.EntityUpdate) {
	// by entity with a late record (few: the other bodies'), whether a record of it that is not late comes later in the queue
	behind := map[uint32]bool{}
	for _, item := range c.entities {
		if item.Late {
			behind[item.Entity] = false
		}
	}
	for i := len(c.entities) - 1; i >= 0; i-- {
		item := c.entities[i]
		if item.Late && !behind[item.Entity] {
			late = append(late, item)
		} else {
			queued = append(queued, item)
		}
		if _, ok := behind[item.Entity]; ok && !item.Late {
			behind[item.Entity] = true
		}
	}
	slices.Reverse(queued)
	slices.Reverse(late)
	return queued, late
}

// byTurn returns the movement records in the order of a frame that cannot carry them all: the ones that do not yield
// from where the last cut frame stopped among them, and the ones that yield from where it stopped among those.
func (c *Client) byTurn(remote []*world.EntityUpdate) (first, yielding []*world.EntityUpdate) {
	for _, item := range remote {
		if item.Yields {
			yielding = append(yielding, item)
		} else {
			first = append(first, item)
		}
	}
	c.turn, first = fromTurn(first, c.turn)
	c.yieldTurn, yielding = fromTurn(yielding, c.yieldTurn)
	return first, yielding
}

// fromTurn is the list from its turn on and round to where it began, with the turn as a place in the list.
func fromTurn(list []*world.EntityUpdate, turn int) (int, []*world.EntityUpdate) {
	if len(list) == 0 {
		return turn, nil
	}
	turn %= len(list)
	return turn, slices.Concat(list[turn:], list[:turn])
}

// sentAmong counts the sent indexes in [from, to).
func sentAmong(sent []int, from, to int) int {
	n := 0
	for _, k := range sent {
		if from <= k && k < to {
			n++
		}
	}
	return n
}

// takeQueued takes the sent queued updates off the queue and appends the ones that are done with once sent to done. A queued
// update no datagram holds would wait for ever: it goes too, as an error, since a chunk goes in parts, and its stream hears of it
// (Dropped), or something would go on waiting for the chunk.
func (c *Client) takeQueued(done []*world.EntityUpdate, written world.Written, list []*world.EntityUpdate) []*world.EntityUpdate {
	gone := map[*world.EntityUpdate]bool{}
	for _, k := range written.Sent {
		if s, ok := list[k].Stream.(interface{ Sent(int) }); ok && list[k].Chunk != nil {
			s.Sent(list[k].ChunkLast) // the stream chains its next owner delta on it (driver.Stream.chainOn)
		}
		if leavesQueue(list[k]) && slices.Contains(c.entities, list[k]) {
			done = append(done, list[k])
			gone[list[k]] = true
		}
	}
	for _, k := range written.Oversized {
		if slices.Contains(c.entities, list[k]) {
			gone[list[k]] = true
			c.warnf("[!] error: entity 0x%08X dropped: its update fits no datagram", list[k].Entity)
			if s, ok := list[k].Stream.(interface{ Dropped(int) }); ok {
				s.Dropped(list[k].ChunkLast)
			}
		}
	}
	for item := range gone {
		if waiting, ok := c.waitingDeltas[item.Entity]; ok {
			// it went, or a part of it: a newer delta goes after it
			c.waitingDeltas[item.Entity] = slices.DeleteFunc(waiting, func(w waitingDelta) bool { return slices.Contains(w.records, item) })
		}
	}
	c.entities = slices.DeleteFunc(c.entities, func(item *world.EntityUpdate) bool { return gone[item] })
	return done
}

// leavesQueue reports whether an update is done with once it is in a frame: a create, an update or a chunk, and a shot
// record (ch2). A shot record left in the queue would go again in every frame, and the queue would grow by one per shot
// until a frame held more entities than it can (world.MaxEntities), which drops the client.
func leavesQueue(item *world.EntityUpdate) bool {
	return item.Op != 0 || item.Chunk != nil || item.Ch2 != nil
}

// tellLost tells a record's stream that its chunk never reaches the client (a Lost(last) hook): a lost datagram's record that is not
// sent again, or a waiting delta a newer one replaced. A wait for one chunk's own acknowledgement ends on it, as on the
// acknowledgement, at any round trip (driver.Stream.Watch).
// ackOnly reports whether an update is an owner ack of its stream (driver.Stream.AckOnly).
func ackOnly(u *world.EntityUpdate) bool {
	s, ok := u.Stream.(interface{ AckOnly(int) bool })
	return ok && s.AckOnly(u.ChunkLast)
}

func tellLost(item *world.EntityUpdate) {
	if s, ok := item.Stream.(interface{ Lost(int) }); ok && item.Stream != nil {
		s.Lost(item.ChunkLast)
	}
}

// acked takes back what the client did not get: its reliable messages and entity records go out again.
func (c *Client) acked(ack uint32, ackBits uint64) {
	var lostReliable []messages.Reliable
	var lostRecords []*world.EntityUpdate
	var lostPieces, lostLate [][]byte
	newest := uint32(0) // the newest frame this acknowledgement shows arrived (FrameArriver)
	kept := c.flightOrder[:0]
	for _, seq := range c.flightOrder {
		arrived, known := link.Delivery(seq, ack, ackBits)
		if !known {
			kept = append(kept, seq)
			continue
		}
		f := c.inFlight[seq]
		delete(c.inFlight, seq)
		if arrived {
			newest = max(newest, f.tick)
			c.hold(f)
			for _, m := range f.reliable {
				delete(c.pongs, m.Seq)
			}
			for _, item := range f.records {
				if s, ok := item.Stream.(interface{ Arrived(int) }); ok && item.Stream != nil {
					s.Arrived(item.ChunkLast)
				}
			}
			c.land(f)
			continue
		}
		c.ping.lost++
		if l, ok := c.match.(FrameLoser); ok && f.tick != 0 {
			l.FrameLost(c.player, f.tick)
		}
		lostReliable = append(lostReliable, f.reliable...)
		if f.late {
			lostLate = append(lostLate, f.pieces...)
		} else {
			lostPieces = append(lostPieces, f.pieces...)
		}
		for _, item := range f.records {
			resend := item.Resend
			if item.Op == world.OpCreate {
				// A destroy or a new create ended this ring. A retry would bring the old body back.
				ring, ok := c.newRings[item.Entity]
				resend = resend && ok && ring.seq == seq
			}
			if resend {
				lostRecords = append(lostRecords, item)
			} else {
				tellLost(item) // goes no more: what waits for that chunk itself learns it now, not by a timer
			}
		}
		c.land(f)
	}
	c.flightOrder = kept
	if a, ok := c.match.(FrameArriver); ok && newest != 0 {
		a.FrameArrived(c.player, newest)
	}
	if len(lostReliable) > 0 {
		c.reliable = append(lostReliable, c.reliable...)
		sort.SliceStable(c.reliable, func(i, j int) bool { return c.reliable[i].Seq < c.reliable[j].Seq })
		c.logf("[!] resending %d reliable message(s)", len(lostReliable))
	}
	if lost := len(lostPieces) + len(lostLate); lost > 0 {
		c.pieces = append(lostPieces, c.pieces...)
		c.latePieces = append(lostLate, c.latePieces...)
		c.logf("[!] resending %d replay piece(s)", lost)
	}
	if len(lostRecords) > 0 {
		c.entities = append(lostRecords, c.entities...)
		c.logf("[!] resending %d entity record(s)", len(lostRecords))
	}
}

// received handles one datagram of this game.
//
// The client's LATENCY figure is the round trip of one of its datagrams at a time: the first it sends after the last
// sample is the probe, and the sample ends when a header of ours acks it. The probe gets a
// kind-0 ACK at once (the client runs the ack path for kind 0 too), instead of waiting up to a tick (or the ticks between
// datagrams, OW174_SEND_EVERY) for the next frame. It is the first datagram whose ack covers our answer to the last probe:
// the client's sample ended no sooner than that answer arrived, and it sends its next probe after. The rule this replaces,
// a datagram whose ack covers our newest one, never held on a link with a round trip over the ticks' interval (one of our
// datagrams is always on the way), so a far player's figure had up to a tick's wait in it, more while sends were spaced.
func (c *Client) received(p link.Packet, now time.Time) {
	if !c.window.Accept(p.Seq) {
		return
	}
	probe := int32(p.Ack-c.probeAnswer) > 0 && p.Flags&(link.SYN|link.FIN) == 0
	c.heard = now
	if c.waits(p) {
		c.sampleRoundTrip(p.Ack, now)
		if probe {
			c.probeAnswer = c.seq
			c.sendControl(link.ACK)
		}
		return
	}
	c.takeEarly(0, true)
	c.acked(p.Ack, p.AckBits)
	if p.Flags&link.FIN != 0 {
		// no round trip is sampled from it: a game that is leaving held its last ack back, which is no ping of the link
		c.logf("[<<<] FIN: the game left")
		c.sendControl(link.FIN | link.ACK)
		c.runner.drop(c)
		return
	}
	c.sampleRoundTrip(p.Ack, now)
	if p.Flags&link.SYN != 0 {
		c.sendControl(link.SYN | link.ACK)
		if c.closed {
			return
		}
	}
	if !c.open && p.Flags&link.ACK != 0 {
		c.open = true
		c.logf("[+] connected")
		if c.player.Gone() || c.runner.goingHome(c.player) || gameOver(c.match) && c.match.Ranked() {
			c.goHome(now) // taken out of the match before its game connected (TakeOut)
		} else {
			if m, ok := c.match.(Connector); ok {
				m.Connected(c.player)
			}
			c.QueueReliable(messages.InstanceID, c.match.InstanceMessage(c.player))
			var mapGUID, mode uint64
			if match, ok := c.match.(interface{ MapAndMode() (uint64, uint64) }); ok {
				mapGUID, mode = match.MapAndMode()
			}
			custom, _ := c.match.(CustomGame)
			c.server.emit(gamehost.Joined{
				Account: c.player.Account(), Name: c.player.Name(), Match: c.match.ID(), Ranked: c.match.Ranked(), Card: c.match.Card(),
				Team: c.player.Team(), Map: mapGUID, Mode: mode, Custom: custom != nil && custom.IsCustom(),
			})
		}
	}
	if p.Kind == link.KindFrame && len(p.Payload) > 0 && !c.player.Gone() {
		c.payloadIn(p.Payload, now)
	}
	if probe && c.open {
		c.probeAnswer = c.seq
		c.sendControl(link.ACK)
	}
}

func (c *Client) payloadIn(payload []byte, now time.Time) {
	reader := bits.NewReader(payload)
	reliable, unreliable, err := c.server.cfg.Messages.ReadChannel(reader)
	if err != nil {
		c.warnf("[<<<] undecodable messages in %d bytes: %v", len(payload), err)
		return
	}
	for _, m := range reliable {
		c.reliableIn(m, now)
	}
	for _, m := range unreliable {
		c.message(m.ID, m.Value, now)
	}
	before := reader.Left()
	input, err := commands.ReadInto(reader, c.runner.commandScratch[:0])
	if err != nil {
		if n := c.refused.Hit("input"); n > 0 {
			// the payload goes with it: the record starts where the messages end, and their lengths come from their schemas only, so
			// a message read to the wrong length misplaces the record (one refusal, live w131 Tutorial 16:52:42, had no bytes to tell)
			c.warnf("[<<<] input record refused (x%d): %v; record at bit %d of payload %x", n, err, len(payload)*8-before, payload)
		}
		return
	}
	if c.frameBits && len(input) > 0 && reader.Left() > 0 {
		// OW174_FRAME_BITS=on: what the client puts after its commands that nothing reads (a shot's local projectile ids?)
		c.logf("[frame] %d commands (%d..%d), %d of %d bits left after them", len(input), input[0].Frame, input[len(input)-1].Frame, reader.Left(), before)
	}
	if len(input) > 0 && c.player.Spawned() {
		if limit, ok := c.viewDelayLimit(); ok {
			quanta := quantaOf(c.player)
			c.checkViewDelaySpoof(input, quanta, limit, now)
			if n := commands.LimitViewDelay(input, quanta, limit); n > 0 && c.refused.Hit("view delay") > 0 {
				c.warnf("[<<<] %d commands claimed a view delay over %d ms; held to it", n, limit)
			}
		}
		c.player.TakeCommands(input)
		if pr, ok := c.player.(PaceReporter); ok {
			if rejected := pr.TakePaceRejects(); rejected > 0 {
				c.notePaceRejects(rejected, now)
			}
		}
	}
}

func (c *Client) reliableIn(m messages.ReliableIn, now time.Time) {
	switch ahead := m.Seq - c.expectedIn; {
	case ahead >= 1<<31:
		return // a repeat
	case ahead > 0:
		c.park(m)
		return
	}
	c.expectedIn++
	c.deliver(m.ID, m.Value, now)
	for {
		raw, ok := c.parkedIn[c.expectedIn]
		if !ok {
			return
		}
		delete(c.parkedIn, c.expectedIn)
		c.parkedBytes -= len(raw)
		c.expectedIn++
		id, value, err := c.server.cfg.Messages.ReadMessage(raw)
		if err != nil {
			c.warnf("[!] a message held for its turn cannot be read again: %v", err)
			continue
		}
		c.deliver(id, value, now)
	}
}

// deliver hands a reliable message to its handler. A panic in the handler loses that message only, as a panic in a
// datagram loses that datagram: it is logged the same way, and the messages held behind it are delivered all the same.
func (c *Client) deliver(id uint32, value jamcodec.Message, now time.Time) {
	if p := contained(func() { c.message(id, value, now) }); p != nil {
		c.server.failed("datagram", p)
	}
}

// park holds a message that came ahead of the next one expected, as its bytes: what is held is what was sent.
func (c *Client) park(m messages.ReliableIn) {
	if _, held := c.parkedIn[m.Seq]; held {
		return // a repeat
	}
	if m.Seq-c.expectedIn >= parkWindow || c.parkedBytes+len(m.Raw) > parkBytes {
		c.server.drops.add(dropReliableAhead)
		return
	}
	c.parkedIn[m.Seq] = bytes.Clone(m.Raw)
	c.parkedBytes += len(m.Raw)
}

func (c *Client) message(id uint32, value jamcodec.Message, now time.Time) {
	if id == messages.PingID {
		if len(c.pongs) >= parkWindow {
			c.server.drops.add(dropPongsFull)
			return
		}
		c.QueueReliable(messages.PongID, pong(value, c.server.clock.atNS(c.server.now())))
		return
	}
	wall := c.server.clock.at(now)
	if slices.Contains(mapLoaded[:], id) {
		c.match.MapLoaded(c.player, wall)
		c.breaksAgain()
	}
	if id == messages.GameMessageID {
		c.match.GameMessage(c.player, value, wall)
		return
	}
	if id == messages.WheelChoiceID {
		if w, ok := c.match.(WheelTaker); ok {
			w.WheelChoice(c.player, value)
		}
		return
	}
	if id == messages.HeroOptionsID {
		if h, ok := c.match.(HeroOptionsTaker); ok {
			h.HeroOptions(c.player, value)
		}
		return
	}
	if id == messages.PauseID {
		on := value["+0x78"] == true
		c.logf("[<<<] %d %v", id, on) // its one flag
		if p, ok := c.match.(Pauser); ok {
			p.Pause(c.player, on)
		}
		return
	}
	if id == messages.SettingID {
		if s, ok := c.match.(SettingTaker); ok {
			s.ChangeSetting(c.player, value)
		}
		return
	}
	if id == messages.SaveCameraID {
		if s, ok := c.match.(CameraSaver); ok {
			s.SaveCamera(c.player, value)
		}
		return
	}
	if id == messages.SpectateOptionsID {
		if s, ok := c.match.(SpectateOptionsTaker); ok {
			s.SpectateOptions(c.player, value)
		}
		return
	}
	if id == messages.HighlightRequestID {
		if h, ok := c.match.(HighlightRequester); ok {
			h.RequestHighlight(c.player, value)
		}
		return
	}
	if id == messages.CardVoteID {
		if v, ok := c.match.(CardVoter); ok {
			v.CardVote(c.player, value)
		}
		return
	}
	if id == messages.PauseAFKID {
		if a, ok := c.match.(AFKPauseTaker); ok {
			a.PauseAFK(c.player, jamcodec.FloatAt(value, "+0x78"))
		}
		return
	}
	if id == messages.MovieCompleteID {
		if h, ok := c.match.(MovieCompletionTaker); ok {
			owner := jamcodec.UintAt(jamcodec.MessageAt(value, "+0x78"), "+0x0")
			h.MovieComplete(c.player, uint32(owner), jamcodec.UintAt(value, "+0x80"))
		}
	}
	c.logf("[<<<] %d", id) // by its id only: what a client sends is not logged
	if !slices.Contains(mapLoaded[:], id) && id != messages.MovieCompleteID {
		c.report(id, value)
	}
}

// report keeps a message that no handler took. ClientOutCheats is the client's name for its debug commands; no code of the
// client builds its messages or those of 741EC7B2 and 398E145E but their own classes'.
func (c *Client) report(id uint32, value jamcodec.Message) {
	var group string
	if at, err := messages.Locate(id); err == nil {
		if group = messages.Protocols()[at.Index].Name; group == "" {
			group = fmt.Sprintf("%08X", at.CRC)
		}
	}
	if group == "ClientOutCheats" || group == "741EC7B2" || group == "398E145E" {
		if n := c.refused.Hit(group); n > 0 {
			c.warnf("[<<<] %d of %s (x%d)", id, group, n)
		}
		c.emitSecurity("cheat_group", fmt.Sprintf("msg=%d group=%s", id, group))
	}
	c.server.cfg.Telemetry.Add(telemetry.Report{Source: "game", Account: c.player.Name(), Group: group, ID: id, Value: value})
}

func (c *Client) notePaceRejects(rejected int, now time.Time) {
	if total, fire := c.paceAlert.add(now, rejected, paceAbuseThreshold, securityWindow, securityCooldown); fire {
		c.emitSecurity("pace_abuse", fmt.Sprintf("%d commands rejected by pace in %s", total, securityWindow))
	}
}

func (c *Client) emitSecurity(kind, detail string) {
	if c == nil || c.server == nil || c.server.cfg.OnSecurityEvent == nil {
		return
	}
	account := ""
	if c.player != nil {
		account = c.player.Name()
	}
	ev := SecurityEvent{Account: account, Kind: kind, Detail: detail}
	if c.runner != nil {
		c.runner.emitSecurity(ev)
		return
	}
	c.server.safely("security event", func() { c.server.cfg.OnSecurityEvent(ev) })
}
