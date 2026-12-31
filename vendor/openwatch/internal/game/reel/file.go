// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package reel

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// The reel file ("prp"), as the stock client's reader takes it (kill-cam-and-highlights.md sections 5, 13, 16, 17.2;
// docs/DESIGN.md "Replays"): a 0xa9-byte file header, the reel-header section of flag 0x02
// , then the frames, each a 20-byte record header and a payload
// that ReplayController_apply_frame reads as one LSB-first bit stream.
const (
	FileHeaderSize = 0xa9
	FileVersion    = 9
	// FlagReelHeader is file header +0x48 bit 1: the reel-header section follows the file header. Write leaves bit 0 (a compressed body) off; Compress sets it.
	FlagReelHeader = 0x02
	// FlagCompressed is file header +0x48 bit 0: the bytes after the sections are one compressed stream (Compress). Without
	// bit 3 it is zlib, with bit 3 zstd; Compress writes zlib.
	FlagCompressed = 0x01
	// SectionSize is the reel-header section with an empty array: [u32 count 0][u64 ms][u64 a][u64 b][i32 c][i32 d][i32 e].
	SectionSize = 0x28
	// FrameHeaderSize is the frame record header: [u32 snapshot bit 31 | frame][u32 tick][u32 payload length][u32 records][f32 step].
	FrameHeaderSize = 20
	// MaxPayload is the reader's frame buffer minus the record header.
	MaxPayload = 0x40000 - FrameHeaderSize
	// Snapshot is the frame record's bit 31: result 8, applied only as the reel's first snapshot.
	Snapshot = 1 << 31
	// TickSeconds is one server tick.
	TickSeconds = 0.016
)

var fileMagic = [3]byte{'p', 'r', 'p'}

// World is the replay world's identity in the file header, the live world's as our 20300 states it (17.2): the map GUID at
// +0x08, the mode at +0x10, the "mission" at +0x18 (0: our 20300 sends none), Quanta the u32 at +0x20 (1..1000; its low 16 bits
// become the game struct's +0x274, which our 20300 sets to 16). The 32-byte key at +0x49 and the index list at +0x69 stay zero: an
// all-zero key skips the content lookup, and our 20300 sends no index list.
type World struct {
	Map, Mode, Mission uint64
	Quanta             uint32
	// View is the viewpoint entity (the kill cam's killer, 25011): channel 0's entity part is delivered only in its record
	// (16.3), so a frame's notices go there.
	View uint32
	// ViewBody is the body View possesses, 0 for none. The client delivers an entity part only in the record whose id is the one
	// it answers for the replay admin's view entity, and
	// that view is the body View possesses. A message in any other record is released unread, so the notices go in
	// both records: one of the two is delivered.
	ViewBody uint32
}

// Frame is one tick of a reel: the records the viewer was given at that tick.
type Frame struct {
	Tick    uint32
	Records []*world.EntityUpdate
	// Notices are the ordered messages the viewer was given at that tick (the kill feed), written in World.View's record.
	Notices []Notice
	// Carried are the messages of a frame with no one viewpoint (the whole match's replay): each player's own, written in his
	// player entity's record and his body's, so a playback that follows him is given what his client was.
	Carried []Carried
	// Breaks are bytes of the map's breakable field (1 intact): in the first frame every broken byte, after that the changes.
	Breaks []world.BreakByte
}

// Carried is one player's messages of a frame: what his client was given, for the records of his player entity and his body
// (World's View and ViewBody, for him).
type Carried struct {
	Entity, Body uint32
	Notices      []Notice
}

// ClearLead is the ticks ClearFirst's frame comes before the reel's first.
const ClearLead = 2

// ClearFirst is frames with one before them, ClearLead ticks earlier, that destroys every entity they create; Write makes it the
// snapshot and the frame that creates them a delta. The client's replay world can still hold a kill cam's entities when the
// next comes: a playback the respawn cut is unloaded only in part, and the next reel's create of an id it holds goes
// to the reuse branch, which fails when the entity it finds is another kind ("Failed to add movement state.",
// , error 0x40136); every record error but 0x40137 is the error leave. The destroys free them
// first. MEASURED 2026-11-29 (local game, Dorado Escort, saved live reels, kill cams the respawn cut): 3 of 3 rows left at the
// first plain reel that met a held id; no game left at any of 12 reels with the destroys (10 of them after a cut one), and they
// showed the killer's view, after a cut reel or a whole one. Frames with nothing to create, or too early, stay as they are.
func ClearFirst(frames []Frame) []Frame {
	if len(frames) == 0 || frames[0].Tick < ClearLead {
		return frames
	}
	seen := map[uint32]bool{}
	var clear []*world.EntityUpdate
	for _, f := range frames {
		for _, u := range f.Records {
			if u.Op == world.OpCreate && !seen[u.Entity] {
				seen[u.Entity] = true
				clear = append(clear, &world.EntityUpdate{Entity: u.Entity, Op: world.OpDestroy})
			}
		}
	}
	if len(clear) == 0 {
		return frames
	}
	return append([]Frame{{Tick: frames[0].Tick - ClearLead, Records: clear}}, frames...)
}

// ErrEmpty is the error of a reel with no frame: the client refuses a reel without a snapshot.
var ErrEmpty = errors.New("reel: no frame")

// Write makes a reel file from a window of frames, oldest first. The first frame is the snapshot the replay world starts
// from, so it has to create what the view needs (13.4, 16.4); the others are deltas.
func Write(w World, frames []Frame) ([]byte, error) { return write(w, frames, nil, nil) }

// WriteReady is Write with payloads made before (PrepareFrame, by tick): a frame that is the one a ready payload was made
// from, seen from the same view, takes it instead of being written again.
func WriteReady(w World, frames []Frame, ready map[uint32]Ready) ([]byte, error) {
	return write(w, frames, nil, ready)
}

// WriteCompressed is Compress(Write(w, frames)), byte for byte, with the zlib stream made on another goroutine while the
// frames are written, so a cut takes about the longer of the two, not their sum. The bytes are the same: a zlib stream's
// bytes depend only on the bytes written to it, not on how the writes split them (compress/flate encodes whole windows of
// its own size), and Write's frames are what Compress reads after the section.
func WriteCompressed(w World, frames []Frame) ([]byte, error) {
	parts := make(chan []byte, 64)
	done := make(chan *bytes.Buffer, 1)
	go func() {
		out := &bytes.Buffer{}
		out.Write(<-parts) // the file header and the section, as they are
		z := zlib.NewWriter(out)
		for p := range parts {
			z.Write(p) // a bytes.Buffer write does not fail
		}
		if z.Close() != nil {
			out = nil
		}
		done <- out
	}()
	_, err := func() ([]byte, error) {
		defer close(parts) // on a panic of a record's Build too, so the other goroutine ends
		return write(w, frames, func(p []byte) { parts <- p }, nil)
	}()
	out := <-done
	if err != nil {
		return nil, err
	}
	if out == nil {
		return nil, errors.New("reel: the zlib stream did not close")
	}
	b := out.Bytes()
	b[0x48] |= FlagCompressed
	return b, nil
}

// compressPart is the most frame bytes write holds before it gives them to its sink: one zlib window, so the other goroutine
// is woken about ten times a kill cam.
const compressPart = 1 << 16

const recordingHeaderSize = FileHeaderSize + 4 + SectionSize

func fileHead(w World, ms uint64, first, last, frames uint32, frameBytes int) []byte {
	out := make([]byte, FileHeaderSize, recordingHeaderSize+frameBytes)
	copy(out, fileMagic[:])
	out[3] = FileVersion
	binary.LittleEndian.PutUint64(out[0x08:], w.Map)
	binary.LittleEndian.PutUint64(out[0x10:], w.Mode)
	binary.LittleEndian.PutUint64(out[0x18:], w.Mission)
	quanta := w.Quanta
	if quanta == 0 {
		quanta = 16
	}
	binary.LittleEndian.PutUint32(out[0x20:], quanta)
	binary.LittleEndian.PutUint32(out[0x24:], uint32(ms)) // x0.001 -> reader +0x254, the seconds the frames' context carries
	out[0x48] = FlagReelHeader

	// the reel-header section (16.1): the length in ms (+0x18, the play request's length), the first and last tick (+0x20 <= +0x28,
	// error 17), the first and last frame number (+0x30 <= +0x34, error 18), 0. What a..e mean beyond their order is HYPOTHESIS.
	// The entry array is empty here; a highlight's hero list goes in with WithHeroes.
	out = binary.LittleEndian.AppendUint32(out, SectionSize)
	out = binary.LittleEndian.AppendUint32(out, 0) // the 0x68-byte entry array: empty
	out = binary.LittleEndian.AppendUint64(out, ms)
	out = binary.LittleEndian.AppendUint64(out, uint64(first))
	out = binary.LittleEndian.AppendUint64(out, uint64(last))
	out = binary.LittleEndian.AppendUint32(out, 1)
	out = binary.LittleEndian.AppendUint32(out, frames)
	out = binary.LittleEndian.AppendUint32(out, 0)
	return out
}

// write is Write; sink, when not nil, is given the file's bytes in order as they are made, the header and section first, then
// the frames in parts. A part is never written again after it is given.
func write(w World, frames []Frame, sink func([]byte), ready map[uint32]Ready) ([]byte, error) {
	if len(frames) == 0 {
		return nil, ErrEmpty
	}
	first, last := frames[0].Tick, frames[len(frames)-1].Tick
	if last < first {
		return nil, fmt.Errorf("reel: ticks go back (%d after %d)", last, first)
	}
	ms := uint64(math.Round(float64(last-first+1) * TickSeconds * 1000))
	out := fileHead(w, ms, first, last, uint32(len(frames)), len(frames)*64)

	given := len(out)
	if sink != nil {
		sink(out)
	}
	made := madeFrames(frames, w.View, w.ViewBody, ready)
	if sink == nil { // the file's room at once: a Play of the Game's 1.4 MB grew it some 20 times (2026-12-19)
		size := len(out) + len(frames)*frameHeadSize
		for i := range made {
			size += len(made[i].payload)
			if p := made[i].pieces; p != nil {
				size += p.bytes()
			}
		}
		out = slices.Grow(out, size-len(out))
	}
	var writer bits.Writer
	prev := first
	for i, f := range frames {
		if f.Tick < prev {
			return nil, fmt.Errorf("reel: frame %d goes back to tick %d", i+1, f.Tick)
		}
		payload, count, err := made[i].payload, made[i].count, made[i].err
		switch {
		case made[i].done:
		case made[i].pieces != nil:
			payload, count, err = made[i].pieces.payload(&writer)
		default:
			payload, count, err = framePayload(&writer, f, w.View, w.ViewBody, made[i].moves)
		}
		if err != nil {
			return nil, fmt.Errorf("reel: frame %d (tick %d): %w", i+1, f.Tick, err)
		}
		number := uint32(i + 1) // never below the previous frame's; it stands where a live body's datagram sequence does (13.2)
		if i == 0 {
			number |= Snapshot
		}
		out = binary.LittleEndian.AppendUint32(out, number)
		out = binary.LittleEndian.AppendUint32(out, f.Tick)
		out = binary.LittleEndian.AppendUint32(out, uint32(len(payload)))
		out = binary.LittleEndian.AppendUint32(out, uint32(count))
		out = binary.LittleEndian.AppendUint32(out, math.Float32bits(float32(f.Tick-prev)*TickSeconds))
		out = append(out, payload...)
		prev = f.Tick
		if sink != nil && (len(out)-given >= compressPart || i == len(frames)-1) {
			sink(out[given:]) // appends write past it, or into a new array
			given = len(out)
		}
	}
	return out, nil
}

// madeMovement is a record's movement part made before its frame is written (madeFrames).
type madeMovement struct {
	record *bits.Writer
	err    error
}

// madeFrame is a frame's part of the cut made before write's loop (madeFrames): its records' movement parts and, for a frame
// with no record to build, its payload (done).
type madeFrame struct {
	moves   []madeMovement
	pieces  *framePieces // a frame that builds a record: its payload around the Builds (makeFrame)
	payload []byte
	count   int
	err     error
	done    bool
}

// madeFrames makes the frames' movement parts and the payloads of the frames that build no record, on up to 8 goroutines while
// the caller waits: they are most of a cut's time (a Play of the Game of 750 ticks and 12 players: 1.4 MB in 10 to 18 ms on
// the tick, 2026-12-19; the movement parts alone were 6 of 10 ms of a 7 s kill cam, 2026-11-29). A movement part is
// world.MovementRecord of the record's state at its frame's tick, which reads only that state, and no state changes during
// the cut (a body's state is a new one each tick, match.shownMovement). A payload reads only its frame and starts at bit 0 of
// its own stream (framePayload), so it is the one the loop makes. A record's Build builds a component from the match's state,
// so a frame with one is written in the loop, on the match's goroutine, in frame order, as before.
func madeFrames(frames []Frame, view, body uint32, ready map[uint32]Ready) []madeFrame {
	made := make([]madeFrame, len(frames))
	workers := min(runtime.GOMAXPROCS(0), 8)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			var out bits.Writer
			for i := w; i < len(frames); i += workers {
				if r, ok := ready[frames[i].Tick]; ok && r.view == view && r.body == body && r.madeFrom(frames[i]) {
					made[i] = madeFrame{payload: r.payload, count: r.count, done: true}
					continue
				}
				made[i] = makeFrame(&out, frames[i], view, body)
			}
		})
	}
	wg.Wait()
	return made
}

// makeFrame is a frame's part of madeFrames: the payload of a frame that builds no record, else its payload around the records'
// Builds (framePieces), or its movement parts alone when that fails; not done when the frame builds a record or a part panics,
// so the loop puts it together, or makes it, on the match's goroutine.
func makeFrame(out *bits.Writer, f Frame, view, body uint32) (m madeFrame) {
	if slices.ContainsFunc(f.Records, builds) {
		if p := piecesOf(f, view, body); p != nil {
			m.pieces = p
			return m
		}
		m.moves = movementsOf(f)
		return m
	}
	defer func() {
		if recover() != nil {
			m.payload, m.count, m.err, m.done = nil, 0, nil, false
		}
	}()
	// the movement parts made in place, as the loop makes them without moves: no stream of its own for each to copy
	m.payload, m.count, m.err = framePayload(out, f, view, body, nil)
	m.done = true
	return m
}

// framePieces is the payload of a frame that builds a record, made but for the records' Builds: pieces[0], builds[0]'s record,
// pieces[1], and so on. A Build builds from the match's state, so only it waits for the match's goroutine (payload); the rest is
// made beside it (madeFrames: 3 of a Play of the Game cut's 3.5 ms of frames that build, the Builds 0.5, 2026-12-19). A piece
// marks its byte paddings (AlignLater) for the place payload puts it at, so it is the bits framePayload writes there.
type framePieces struct {
	pieces []*bits.Writer
	builds []*world.EntityUpdate
	count  int
}

// bytes is about the payload's size: its pieces' and some room for each record a Build makes.
func (p *framePieces) bytes() int {
	n := 0
	for _, piece := range p.pieces {
		n += (piece.Len() + 7) / 8
	}
	return n + len(p.builds)*64
}

// frameHeadSize is a frame's head in the file: its number, tick, payload length, record count and seconds since the last frame.
const frameHeadSize = 20

// cut ends the piece out at a record to build, and is the next piece.
func (p *framePieces) cut(item *world.EntityUpdate) *bits.Writer {
	next := &bits.Writer{}
	p.pieces, p.builds = append(p.pieces, next), append(p.builds, item)
	return next
}

// piecesOf is f's framePieces; nil when a part fails or panics, so the frame is made in the loop as before.
func piecesOf(f Frame, view, body uint32) (p *framePieces) {
	defer func() {
		if recover() != nil {
			p = nil
		}
	}()
	p = &framePieces{pieces: []*bits.Writer{{}}}
	if _, count, err := framePayloadSplit(p.pieces[0], f, view, body, nil, p); err != nil {
		return nil
	} else {
		p.count = count
	}
	return p
}

// payload puts the pieces together in out with the records their Builds make, in order, on the match's goroutine: what
// framePayload makes of the frame.
func (p *framePieces) payload(out *bits.Writer) ([]byte, int, error) {
	out.Reset()
	for i, piece := range p.pieces {
		out.AppendAt(piece, 0)
		if i == len(p.builds) {
			break
		}
		item := p.builds[i]
		record, err := item.Build(out.Len() + 14) // aligned to the payload (16.2)
		if err == nil && record.Len() >= 1<<14 {
			err = errors.New("an entity record over 16383 bits")
		}
		if err != nil {
			return nil, 0, fmt.Errorf("entity %08X: %w", item.Entity, err)
		}
		out.Bits(uint64(record.Len()), 14)
		out.Append(&record.Writer)
	}
	payload, err := out.Bytes()
	if err != nil {
		return nil, 0, err
	}
	if len(payload) > MaxPayload {
		return nil, 0, fmt.Errorf("a payload of %d bytes (at most %d)", len(payload), MaxPayload)
	}
	return payload, p.count, nil
}

// builds reports whether writeRecord calls the record's Build.
func builds(item *world.EntityUpdate) bool { return item.Op != 0 && item.Op != world.OpDestroy }

// Ready is a frame's payload made before its reel is cut (PrepareFrame), with the frame and view it was made for.
type Ready struct {
	frame      Frame
	records    []readyRecord
	view, body uint32
	payload    []byte
	count      int
}

// readyRecord is what a record held when its frame's payload was made (PrepareFrame): its fields, its movement state and its
// streams' bits, copies a later change to the record in place does not reach. The movement state's blocks (Climb, Ledge, ...)
// are its pointers: nothing writes a recorded state (match.shownMovement).
type readyRecord struct {
	entity   uint32
	op       int
	moves    bool // movement is the record's
	movement world.Movement
	chunk    *bits.Writer
	ch2      *bits.Writer
}

// PrepareFrame makes the payload of a frame that builds no record, seen from view and body, for a later WriteReady; false for a
// frame that builds one (its Build reads the match's state at the cut), or whose payload fails or panics (the cut writes those).
// The payload is the one Write makes of the same frame: it reads only the frame (madeFrames), whose movement states nothing
// writes once recorded (match.shownMovement), and WriteReady takes it only for a frame whose every part framePayload reads is
// the same as when it was made (Ready.madeFrom).
func PrepareFrame(f Frame, view, body uint32) (r Ready, ok bool) {
	if slices.ContainsFunc(f.Records, builds) {
		return Ready{}, false
	}
	defer func() {
		if recover() != nil {
			r, ok = Ready{}, false
		}
	}()
	payload, count, err := framePayload(&bits.Writer{}, f, view, body, nil)
	if err != nil {
		return Ready{}, false
	}
	// what the frame holds now, copied, so that a later change to the caller's lists or records, in place too, is seen (madeFrom)
	records := make([]readyRecord, len(f.Records))
	for i, u := range f.Records {
		records[i] = readyRecord{entity: u.Entity, op: u.Op, moves: u.Movement != nil, chunk: cloneStream(u.Chunk), ch2: cloneStream(u.Ch2)}
		if u.Movement != nil {
			records[i].movement = *u.Movement
		}
	}
	f.Records = nil
	f.Notices, f.Breaks = cloneNotices(f.Notices), slices.Clone(f.Breaks)
	f.Carried = slices.Clone(f.Carried)
	for i := range f.Carried {
		f.Carried[i].Notices = cloneNotices(f.Carried[i].Notices)
	}
	return Ready{frame: f, records: records, view: view, body: body, payload: payload, count: count}, true
}

// cloneStream is a copy of a stream's bits; nil for nil.
func cloneStream(w *bits.Writer) *bits.Writer {
	if w == nil {
		return nil
	}
	c := &bits.Writer{}
	c.Append(w)
	return c
}

// cloneNotices is a copy of notices and their bytes.
func cloneNotices(ns []Notice) []Notice {
	out := slices.Clone(ns)
	for i := range out {
		out[i].Bytes = slices.Clone(out[i].Bytes)
	}
	return out
}

// madeFrom reports whether f holds what the frame the payload was made from held: then the payload is the one Write makes of f.
func (r Ready) madeFrom(f Frame) bool {
	a := r.frame
	if a.Tick != f.Tick || len(r.records) != len(f.Records) || !slices.Equal(a.Breaks, f.Breaks) ||
		!slices.EqualFunc(a.Notices, f.Notices, sameNotice) ||
		!slices.EqualFunc(a.Carried, f.Carried, func(x, y Carried) bool {
			return x.Entity == y.Entity && x.Body == y.Body && slices.EqualFunc(x.Notices, y.Notices, sameNotice)
		}) {
		return false
	}
	for i := range r.records {
		h, v := &r.records[i], f.Records[i]
		if h.entity != v.Entity || h.op != v.Op || h.moves != (v.Movement != nil) ||
			v.Movement != nil && !h.movement.Same(v.Movement) || !sameStream(h.chunk, v.Chunk) || !sameStream(h.ch2, v.Ch2) || builds(v) {
			return false
		}
	}
	return true
}

func sameNotice(a, b Notice) bool { return a.TailBits == b.TailBits && bytes.Equal(a.Bytes, b.Bytes) }

func sameStream(a, b *bits.Writer) bool { return a == b || a != nil && b != nil && a.Equal(b) }

// movementsOf is a frame's movement parts (madeFrames); nil when one panics, so writeRecord makes them in place, on the match's
// goroutine, as Write did.
func movementsOf(f Frame) (row []madeMovement) {
	defer func() {
		if recover() != nil {
			row = nil
		}
	}()
	row = make([]madeMovement, len(f.Records))
	for j, item := range f.Records {
		if item.Movement != nil {
			row[j].record, row[j].err = world.MovementRecord(item.Movement, &f.Tick)
		}
	}
	return row
}

// Compress is a reel Write made (with or without WithHeroes) whose frames are one zlib stream, flag 0x01 added: the bytes the
// client reads compressed. The client's reader reads the file header, the flag-0x02 section
// and the flag-0x04 section from the file as they are; then, for flag bit 0,
// inflates everything from there to the end into a memory stream
// and reads the frames from it. Without flag bit 3 the inflate is: zlib 1.2.11 (inflateInit2_ checks
// version "1" and a z_stream of 88 bytes) with windowBits 15 + 32 (format 3: a zlib or gzip header, found by
// itself), 64 KB of input at a time, Z_FINISH when the input is out; a negative result other than Z_BUF_ERROR refuses the
// reel. No size of the inflated frames is read: none is written.
func Compress(file []byte) ([]byte, error) {
	at, size, err := sectionAt(file)
	if err != nil {
		return nil, err
	}
	if file[0x48] != FlagReelHeader {
		return nil, fmt.Errorf("reel: flags %#x, want %#x", file[0x48], FlagReelHeader)
	}
	body := at + 4 + size
	out := bytes.NewBuffer(make([]byte, 0, body+len(file[body:])/2))
	out.Write(file[:body])
	// MEASURED 2026-11-28 on 7 s cuts of four recorded matches (local/replays): the default level keeps 13 to 49% of the frames'
	// bytes (43 to 49% on three), level 1 28 to 55%, level 9 under 1% less than the default; about 1 to 3 ms for 300 KB.
	z := zlib.NewWriter(out)
	z.Write(file[body:]) // a bytes.Buffer write does not fail
	if err := z.Close(); err != nil {
		return nil, err
	}
	b := out.Bytes()
	b[0x48] |= FlagCompressed
	return b, nil
}

// SectionMost is the most bytes a reel-header section may hold: the bound the client's reader is held to here (servertest.ReadReel).
// HYPOTHESIS that refuses a longer one (not read); a hero list of twelve players with four voice lines and four emotes
// each is 0x330 bytes, well inside it.
const SectionMost = 0x800

// sectionTail is the section's bytes after its entry array: ms, first and last tick, first and last frame, 0.
const sectionTail = SectionSize - 4

// WithHeroes is a written reel whose section's entry array is heroes in place of the one it holds (Write leaves it empty), so a
// highlight's file carries the heroes of the players in it; every other byte is the reel's. The array is the replay params'
// HeroData, JAM coded as 25014 +0x88 is: each entry's fields in offset order, a u32 count
// before each list (HeroData.appendJAM). MEASURED (a client run, 2026-11-08): a Top 5 highlight whose reel carried this list,
// with 25014 for every hero, played in full from Career > Highlights; without both, the menu showed the loading logo and went
// back (2026-11-04). That run's body was compressed (flags 0x0B), this file's is not (0x02): gap-highlight-menu-playback.
// HYPOTHESIS: the section's list is the one the menu needs; retail OW2 highlight files hold a count of 0 there and the list in
// the highlight file's body only, which the client fills from 25014.
func WithHeroes(file []byte, heroes []HeroData) ([]byte, error) {
	at, size, err := sectionAt(file)
	if err != nil {
		return nil, err
	}
	section := file[at+4 : at+4+size]
	_, tail, err := readHeroes(section)
	if err != nil {
		return nil, err
	}
	body := binary.LittleEndian.AppendUint32(nil, uint32(len(heroes)))
	for _, h := range heroes {
		body = h.appendJAM(body)
	}
	body = append(body, tail...)
	if len(body) > SectionMost {
		return nil, fmt.Errorf("reel: a section of %d bytes with %d heroes (at most %d)", len(body), len(heroes), SectionMost)
	}
	out := make([]byte, 0, len(file)-size+len(body))
	out = append(out, file[:at]...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(body)))
	out = append(out, body...)
	return append(out, file[at+4+size:]...), nil
}

// Heroes is the hero list a reel's section holds (WithHeroes); none for a reel Write made.
func Heroes(file []byte) ([]HeroData, error) {
	at, size, err := sectionAt(file)
	if err != nil {
		return nil, err
	}
	heroes, _, err := readHeroes(file[at+4 : at+4+size])
	return heroes, err
}

// sectionAt is where a reel's section starts (its u32 size) and its size.
func sectionAt(file []byte) (int, int, error) {
	if len(file) < FileHeaderSize+4 || string(file[:3]) != string(fileMagic[:]) || file[3] != FileVersion {
		return 0, 0, errors.New("reel: not a reel file")
	}
	if file[0x48]&FlagReelHeader == 0 {
		return 0, 0, errors.New("reel: a reel without a reel-header section")
	}
	size := int(binary.LittleEndian.Uint32(file[FileHeaderSize:]))
	if size < SectionSize || size > len(file)-FileHeaderSize-4 {
		return 0, 0, fmt.Errorf("reel: a section of %d bytes", size)
	}
	return FileHeaderSize, size, nil
}

// readHeroes splits a section into its entry array and the bytes after it.
func readHeroes(section []byte) ([]HeroData, []byte, error) {
	if len(section) < 4 {
		return nil, nil, errors.New("reel: a section without its entry count")
	}
	n := int(binary.LittleEndian.Uint32(section))
	rest := section[4:]
	var heroes []HeroData
	for i := 0; i < n; i++ {
		h, left, err := readHeroData(rest)
		if err != nil {
			return nil, nil, fmt.Errorf("reel: section entry %d: %w", i, err)
		}
		heroes, rest = append(heroes, h), left
	}
	if len(rest) != sectionTail {
		return nil, nil, fmt.Errorf("reel: %d bytes after the section's entries, want %d", len(rest), sectionTail)
	}
	return heroes, rest, nil
}

// framePayload is a frame's payload (13.3): the channels' frame parts (channel 0's messages: a 0 bit; queue 5: the breakable field, writeBreaks), 32
// bits the reader skips, then one record per entity update. Component bytes are aligned to the payload's bytes (16.2): every
// create or update is built again at the bit it lands on. moves are the records' movement parts made before (madeFrames),
// nil to make them here.
func framePayload(out *bits.Writer, f Frame, view, body uint32, moves []madeMovement) ([]byte, int, error) {
	return framePayloadSplit(out, f, view, body, moves, nil)
}

// framePayloadSplit is framePayload; with split, the payload goes in split's pieces around the records' Builds (framePieces), and
// no bytes are given.
func framePayloadSplit(out *bits.Writer, f Frame, view, body uint32, moves []madeMovement, split *framePieces) ([]byte, int, error) {
	out.Reset()
	out.Bit(false) // channel 0: no group-0 message
	writeBreaks(out, f.Breaks)
	out.Bits(0, 32) // read and dropped
	created := map[uint32]bool{}
	for _, item := range f.Records {
		if item.Op == world.OpCreate {
			created[item.Entity] = true
		}
	}
	count := 0
	tick := f.Tick
	if len(f.Notices) > 0 && view == 0 {
		return nil, 0, errors.New("notices without a viewpoint entity")
	}
	// the records still to carry their messages, in the order they are first named (a record with none of its own this tick
	// is written for them at the end)
	owed := map[uint32][]Notice{}
	var order []uint32
	owe := func(id uint32, said []Notice) {
		if id == 0 || len(said) == 0 {
			return
		}
		if _, ok := owed[id]; !ok {
			order = append(order, id)
		}
		owed[id] = append(owed[id], said...)
	}
	owe(view, f.Notices)
	if body != view {
		owe(body, f.Notices)
	}
	for _, c := range f.Carried {
		owe(c.Entity, c.Notices)
		owe(c.Body, c.Notices)
	}
	for i, item := range f.Records {
		said, owes := owed[item.Entity]
		empty := item.Op == 0 && item.Chunk == nil && item.Ch2 == nil && (item.Movement == nil || created[item.Entity])
		if empty && !owes {
			continue
		}
		delete(owed, item.Entity)
		var move *madeMovement
		if moves != nil {
			move = &moves[i]
		}
		if split != nil {
			out = split.pieces[len(split.pieces)-1]
		}
		if err := writeRecord(out, item, &tick, created[item.Entity], said, move, split); err != nil {
			return nil, 0, fmt.Errorf("entity %08X: %w", item.Entity, err)
		}
		count++
	}
	for _, id := range order { // no record this tick: one that carries only the messages
		said, owes := owed[id]
		if !owes {
			continue
		}
		delete(owed, id)
		if split != nil {
			out = split.pieces[len(split.pieces)-1]
		}
		if err := writeRecord(out, &world.EntityUpdate{Entity: id}, &tick, false, said, nil, split); err != nil {
			return nil, 0, fmt.Errorf("entity %08X: %w", id, err)
		}
		count++
	}
	if split != nil {
		return nil, count, split.pieces[len(split.pieces)-1].Err()
	}
	// Bytes copies the payload before the next frame reuses out.
	payload, err := out.Bytes()
	if err != nil {
		return nil, 0, err
	}
	if len(payload) > MaxPayload {
		return nil, 0, fmt.Errorf("a payload of %d bytes (at most %d)", len(payload), MaxPayload)
	}
	return payload, count, nil
}

// writeBreaks writes queue 5 of a frame as the byte list of, the same list as the live frames.
// The client reads no u16 count first, because the reel header bit 0x20 is off.
func writeBreaks(out *bits.Writer, breaks []world.BreakByte) {
	if len(breaks) == 0 {
		out.Bit(false)
		return
	}
	out.Bit(true)
	out.Bit(false) // a byte list, not the whole field as words
	world.WriteBreakList(out, breaks)
}

// writeRecord writes one entity record in the reel's channel order (13.3: no presence bit between parts, and the entities part
// before the movement part, where a live body has movement before entities): the id, channel 0's
// entity part, Statescript, queue 2, entities, movement. Each part is what a live body carries after that channel's run bit
// (world.writeEntity), because the replay parts share the live readers. move is the movement part made before, nil to make it
// here. With split, the record goes in split's pieces: a Build ends the piece (framePieces), and paddings are marked for the place
// the piece is put at.
func writeRecord(out *bits.Writer, item *world.EntityUpdate, tick *uint32, createdHere bool, notices []Notice, move *madeMovement, split *framePieces) error {
	out.EntityID(item.Entity)
	writeNotices(out, notices, split != nil)
	appendStream := out.Append
	if split != nil {
		appendStream = out.AppendKeep
	}
	if item.Chunk != nil {
		out.Bit(true)
		out.Bit(false) // the bit the reader skips
		appendStream(item.Chunk)
	} else {
		out.Bit(false)
	}
	if item.Ch2 != nil {
		appendStream(item.Ch2)
	} else {
		out.Bits(0, 2) // queue 2: no event, no state
	}
	switch item.Op {
	case 0:
		out.Bits(0, 2) // the entities part always reads its op; 0 = nothing
	case world.OpDestroy:
		out.Bits(world.OpDestroy, 2)
	default:
		out.Bits(uint64(item.Op), 2)
		if item.Build == nil {
			return errors.New("an operation with nothing to build")
		}
		if split != nil {
			if err := out.Err(); err != nil {
				return err
			}
			out = split.cut(item) // the record's length and bits: framePieces.payload
			break
		}
		record, err := item.Build(out.Len() + 14) // aligned to the payload (16.2)
		if err != nil {
			return err
		}
		if record.Len() >= 1<<14 {
			return errors.New("an entity record over 16383 bits")
		}
		out.Bits(uint64(record.Len()), 14)
		out.Append(&record.Writer)
	}
	// movement (reads the presence bit itself; the 12-bit length only for an entity that already holds its snapshot
	// component, so never in the frame that creates it, 17.2)
	if item.Movement != nil && !createdHere {
		out.Bit(true)
		if move != nil {
			if move.err != nil {
				return move.err
			}
			appendStream(move.record)
		} else if _, err := world.AppendMovementRecord(out, item.Movement, tick); err != nil {
			return err
		}
	} else {
		out.Bit(false)
	}
	out.Bit(false) // no 16-bit milliseconds
	return out.Err()
}

// writeNotices is channel 0's entity part: a 0 bit when empty; else a 1 bit, the
// count as 32 bits, then from the next whole byte of the payload each message's bytes; the bits after the part start right after
// the last message's last byte, or inside it when that message ends in bools (its TailBits).
func writeNotices(out *bits.Writer, notices []Notice, later bool) {
	if len(notices) == 0 {
		out.Bit(false)
		return
	}
	out.Bit(true)
	out.Bits(uint64(len(notices)), 32)
	if later { // a piece of a payload, padded where it is put (framePieces)
		out.AlignLater()
	} else {
		out.Align()
	}
	for i, n := range notices {
		if i == len(notices)-1 && n.TailBits > 0 && n.TailBits < 8 && len(n.Bytes) > 0 {
			last := len(n.Bytes) - 1
			out.Raw(n.Bytes[:last])
			out.Bits(uint64(n.Bytes[last])&(1<<n.TailBits-1), n.TailBits)
			continue
		}
		out.Raw(n.Bytes)
	}
}
