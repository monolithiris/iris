// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"crypto/sha256"
	"encoding/binary"
	encodinghex "encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/replays"
	"openwatch/internal/testutil"
)

// replayedMatch is ackedDeathmatch recorded whole.
func replayedMatch(t *testing.T) (*bench, []*Player, func() []gamehost.ReplaySaved) {
	t.Helper()
	dir := t.TempDir()
	a, ps := ackedDeathmatch(t, func(d *Deps) { d.ReplaysDir = dir })
	var mu sync.Mutex
	var saved []gamehost.ReplaySaved
	a.m.ReplayTo(func(e gamehost.Event) {
		mu.Lock()
		defer mu.Unlock()
		if s, ok := e.(gamehost.ReplaySaved); ok {
			saved = append(saved, s)
		}
	})
	return a, ps, func() []gamehost.ReplaySaved {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(saved)
	}
}

// TestAWholeMatchRecordingCreatesEveryPlayerInEverySnapshot: the match's recording (replay.go) reads back as the client reads a
// reel; it starts at the first tick a player has a body; its first frame and every snapshot frame create both players' player
// entities and bodies; once a body's statescript has had its full frame, every later snapshot opens it in full; the deltas carry
// both bodies' movement.
func TestAWholeMatchRecordingCreatesEveryPlayerInEverySnapshot(t *testing.T) {
	t.Parallel()
	a, ps, saved := replayedMatch(t)
	a.run(5)
	a.m.combat.Kill(ps[1], ps[0])
	a.run(1)
	a.m.EndReplay(5 * time.Second)
	got := saved()
	if len(got) != 1 {
		t.Fatalf("%d ReplaySaved events, want 1", len(got))
	}
	s := got[0]
	if s.Broken || s.File == "" {
		t.Fatalf("the recording: %+v", s)
	}
	data, err := os.ReadFile(s.File)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(data)) != s.Bytes {
		t.Errorf("%d bytes on disk, the event says %d", len(data), s.Bytes)
	}
	r, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	if r.Map != a.m.maps.MapGUID || r.Mode != a.m.maps.ModeGUID || r.Map != s.Map || r.Mode != s.Mode {
		t.Errorf("map %X mode %X, the event's %X %X", r.Map, r.Mode, s.Map, s.Mode)
	}
	want := []uint32{ps[0].entity, ps[0].body, ps[1].entity, ps[1].body}
	slices.Sort(want)
	snapshots := 0
	moved := map[uint32]int{}
	opened := map[uint32]bool{} // a body whose statescript has had its full frame in an earlier frame
	for i, f := range r.Frames {
		if f.Number != uint32(i+1) {
			t.Fatalf("frame %d is numbered %d", i+1, f.Number)
		}
		if !f.Snapshot {
			for _, e := range f.Records {
				if e.Movement != nil {
					moved[e.Entity]++
				}
				if e.Chunk != nil && e.Chunk.First == 0 {
					opened[e.Entity] = true
				}
			}
			continue
		}
		snapshots++
		created := map[uint32]bool{}
		full := map[uint32]bool{}
		for _, e := range f.Records {
			if e.Op == world.OpCreate {
				created[e.Entity] = true
			}
			if e.Chunk != nil && e.Chunk.First == 0 {
				full[e.Entity] = true
			}
		}
		for _, id := range want {
			if !created[id] {
				t.Errorf("the snapshot of tick %d does not create %08X", f.Tick, id)
			}
		}
		for _, p := range ps {
			if opened[p.body] && !full[p.body] {
				t.Errorf("the snapshot of tick %d opens %s's body with no full statescript chunk", f.Tick, p.name)
			}
		}
	}
	for _, p := range ps {
		if !opened[p.body] {
			t.Errorf("%s's body never had its statescript's full frame", p.name)
		}
	}
	if snapshots < 5 {
		t.Errorf("%d snapshots in %d frames", snapshots, len(r.Frames))
	}
	for _, p := range ps {
		if moved[p.body] < len(r.Frames)/2 {
			t.Errorf("%s's body moves in %d of %d frames", p.name, moved[p.body], len(r.Frames))
		}
	}
	t.Logf("%d frames, %d snapshots, %d bytes over %.1f s: %.0f KB a minute", len(r.Frames), snapshots, len(data), s.Seconds, float64(len(data))/1024/s.Seconds*60)
}

// TestEachBodyInTheReplayIsWhatItsOwnPlayersReelHolds: one kill and one scored play; over the Play of the Game's ticks the whole
// match's recording carries, for each body, the statescript chunks and movement a reel cut from that body's own player's views
// carries over the same ticks (cutReel, as the Play of the Game, a kill cam and a highlight are cut): for the star that reel is
// the Play of the Game itself. Taken from the other player's views (the recorder before 2026-11-12), a body carried that
// client's remote chunk stream, numbered apart, where its own player's reels carry its H = 0 frames.
func TestEachBodyInTheReplayIsWhatItsOwnPlayersReelHolds(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	a, ps, saved := replayedMatch(t)
	a.m.deps.Messages = codec
	a.run(11)
	a.m.takeOrder(potgOrder(ps[1].body, 0x0830000000000003, 50))
	a.m.combat.Kill(ps[1], ps[0])
	a.run(3)
	s := &a.m.potg
	if len(s.reel) == 0 || s.star == nil {
		t.Fatal("no Play of the Game cut")
	}
	from, to := s.best.tick-potgBefore, s.best.tick+potgLead
	own := map[*Player][]byte{s.star: s.reel}
	for _, p := range ps {
		if own[p] == nil {
			data, err := a.m.cutReel(p, p.entity, from, to, codec)
			if err != nil || len(data) == 0 {
				t.Fatalf("%s's own reel: %v", p.name, err)
			}
			own[p] = data
		}
	}
	a.m.EndReplay(5 * time.Second)
	got := saved()
	if len(got) != 1 || got[0].File == "" {
		t.Fatalf("the recording: %+v", got)
	}
	data, err := os.ReadFile(got[0].File)
	if err != nil {
		t.Fatal(err)
	}
	wr, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	// a body's records by tick, after the tick of a reel's snapshot head
	type held struct{ chunks, moves []string }
	read := func(frames []servertest.ReelFrame, body uint32, after int) held {
		var h held
		for _, f := range frames {
			if f.Snapshot || int(f.Tick) <= after || int(f.Tick) > to {
				continue
			}
			for _, e := range f.Records {
				if e.Entity != body {
					continue
				}
				if e.Chunk != nil {
					b, _ := e.Chunk.Payload.Bytes()
					h.chunks = append(h.chunks, fmt.Sprintf("%d %d+%d %x", f.Tick, e.Chunk.First, e.Chunk.Span, sha256.Sum256(b)))
				}
				if e.Movement != nil {
					j, _ := json.Marshal(e.Movement)
					h.moves = append(h.moves, fmt.Sprintf("%d %s", f.Tick, j))
				}
			}
		}
		return h
	}
	for _, p := range ps {
		r, err := servertest.ReadReelWith(own[p], codec)
		if err != nil {
			t.Fatal(err)
		}
		head := int(r.Frames[0].Tick) // the own reel's snapshot head: that tick's records are folded into it
		want, have := read(r.Frames, p.body, head), read(wr.Frames, p.body, head)
		if len(want.moves) < 600 || len(want.chunks) == 0 {
			t.Fatalf("%s's own reel holds %d movement records and %d chunks of his body", p.name, len(want.moves), len(want.chunks))
		}
		if !slices.Equal(want.chunks, have.chunks) {
			t.Errorf("%s's body: the replay's statescript chunks are not his own reel's\n own    %v\n replay %v", p.name, want.chunks, have.chunks)
		}
		if !slices.Equal(want.moves, have.moves) {
			i := 0
			for i < len(want.moves) && i < len(have.moves) && want.moves[i] == have.moves[i] {
				i++
			}
			t.Errorf("%s's body: the replay's movement is not his own reel's (%d and %d records), from record %d:\n own    %.120s\n replay %.120s", p.name, len(want.moves), len(have.moves), i, at(want.moves, i), at(have.moves, i))
		}
	}
}

func at(list []string, i int) string {
	if i < len(list) {
		return list[i]
	}
	return "(none)"
}

// TestTheReplayEventCarriesThePlayersAndTheWinner: the game over names the winner; the event names the match, its players with
// their accounts, names, teams (1 or 2, as Winner) and heroes, the length and the start.
func TestTheReplayEventCarriesThePlayersAndTheWinner(t *testing.T) {
	t.Parallel()
	a, ps, saved := replayedMatch(t)
	a.run(2)
	a.m.winner.Set(0)
	a.m.replayGameOver()
	a.run(0.1)
	a.m.EndReplay(5 * time.Second)
	got := saved()
	if len(got) != 1 {
		t.Fatalf("%d ReplaySaved events, want 1", len(got))
	}
	s := got[0]
	if s.Winner != 1 || s.Match != a.m.id || s.Card != a.m.card || s.Seconds < 1.5 || s.Start.IsZero() {
		t.Errorf("the event: winner %d, match %v, card %d, %.2f s, start %v", s.Winner, s.Match, s.Card, s.Seconds, s.Start)
	}
	if len(s.Players) != len(ps) {
		t.Fatalf("%d players, want %d", len(s.Players), len(ps))
	}
	for i, p := range ps {
		w := gamehost.ReplayPlayer{Account: p.account, Name: p.name, Team: p.team + 1, Hero: p.hero.GUID}
		if s.Players[i] != w || w.Hero == 0 {
			t.Errorf("player %d: %+v, want %+v", i, s.Players[i], w)
		}
	}
}

// TestAMatchWithTheSwitchOnRecordsNothing: OW174_NO_REPLAYS (Settings.NoReplays) leaves the match without a recording.
func TestAMatchWithTheSwitchOnRecordsNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, _ := deathmatchBench(t, 1, func(d *Deps) { d.ReplaysDir, d.Settings.NoReplays = dir, true })
	a.run(1)
	a.m.EndReplay(time.Second)
	if a.m.replay.rec != nil {
		t.Error("a recording with the switch on")
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("files: %v", left)
	}
}

// TestARecordedMatchStreamsToTheReplayViewerFromItsFirstSnapshot: the file a match records is the one the Replays tab's View
// streams (replays.BuildStream): the manifest parses with the strict types the client's reader wants, every chunk is named by
// the SHA-256 of its bytes and is one raw-block zstd frame, each chunk opens with a snapshot frame that creates both players
// and their bodies, the frames are numbered 1, 2, ... across the chunks, and the stream holds every frame from its first
// snapshot that holds a player to the match's last frame.
func TestARecordedMatchStreamsToTheReplayViewerFromItsFirstSnapshot(t *testing.T) {
	t.Parallel()
	a, ps, saved := replayedMatch(t)
	a.run(25) // about 25 s of match: past two chunks of at least 10 s
	a.m.combat.Kill(ps[1], ps[0])
	a.run(1)
	a.m.EndReplay(5 * time.Second)
	got := saved()
	if len(got) != 1 || got[0].Broken || got[0].File == "" {
		t.Fatalf("the recording: %+v", got)
	}
	file, err := os.ReadFile(got[0].File)
	if err != nil {
		t.Fatal(err)
	}
	whole, err := servertest.ReadReel(file)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := replays.BuildStream(file, [2]uint64{0x16AC2D93056C83BD, 0x2C51DD562D3823FD})
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Version  int  `json:"version"`
		Final    bool `json:"final"`
		Channels []struct {
			Channel int `json:"channel"`
			Chunks  []struct {
				Offset    int64            `json:"offset"`
				Time      json.Number      `json:"time"`
				End       json.Number      `json:"end"`
				Size      int              `json:"size"`
				Hash      string           `json:"hash"`
				Keyframes []map[string]any `json:"keyframes"`
			} `json:"chunks"`
		} `json:"channels"`
	}
	if err := json.Unmarshal(stream.Manifest, &m); err != nil {
		t.Fatal(err)
	}
	if m.Version != 1 || !m.Final || len(m.Channels) != 1 || m.Channels[0].Channel != 1 {
		t.Fatalf("manifest %s", stream.Manifest)
	}
	chunks := m.Channels[0].Chunks
	if len(chunks) < 2 {
		t.Fatalf("%d chunks for %.1f s", len(chunks), got[0].Seconds)
	}
	want := []uint32{ps[0].entity, ps[0].body, ps[1].entity, ps[1].body}
	head := append([]byte(nil), file[:0xa9]...)
	head[0x48] = 0 // the stream's header: no section
	number, frames := uint32(0), 0
	for i, c := range chunks {
		for _, v := range []json.Number{c.Time, c.End} {
			if !strings.Contains(v.String(), ".") {
				t.Errorf("chunk %d: %s is no float literal (the client's reader takes only floats with a point)", i, v)
			}
		}
		data := stream.Chunks[c.Hash]
		sum := sha256.Sum256(data)
		if data == nil || encodinghex.EncodeToString(sum[:]) != c.Hash || len(data) != c.Size {
			t.Fatalf("chunk %d: %d bytes under %s, the manifest says %d", i, len(data), c.Hash, c.Size)
		}
		body := unzstdRawFrame(t, data)
		r, err := servertest.ReadReel(append(append([]byte(nil), head...), body...))
		if err != nil {
			t.Fatalf("chunk %d: %v", i, err)
		}
		if len(r.Frames) == 0 || !r.Frames[0].Snapshot {
			t.Fatalf("chunk %d does not open with a snapshot", i)
		}
		created := map[uint32]bool{}
		for _, e := range r.Frames[0].Records {
			if e.Op == world.OpCreate {
				created[e.Entity] = true
			}
		}
		for _, id := range want {
			if !created[id] {
				t.Errorf("chunk %d's snapshot does not create %08X", i, id)
			}
		}
		for _, f := range r.Frames {
			number++
			if f.Number != number {
				t.Fatalf("chunk %d: frame numbered %d, want %d", i, f.Number, number)
			}
		}
		frames += len(r.Frames)
	}
	first := -1
	for i, f := range whole.Frames {
		if f.Snapshot {
			first = i
			break
		}
	}
	if first < 0 || frames > len(whole.Frames)-first || frames < len(whole.Frames)/2 {
		t.Errorf("the stream holds %d of the file's %d frames (its first snapshot is frame %d)", frames, len(whole.Frames), first+1)
	}
	t.Logf("%d frames in %d chunks, %d bytes streamed of a %d-byte file", frames, len(chunks), stream.Bytes(), len(file))
}

// unzstdRawFrame reads one zstd frame of raw blocks (RFC 8878), the form the stream's chunks take.
func unzstdRawFrame(t *testing.T, frame []byte) []byte {
	t.Helper()
	if len(frame) < 9 || binary.LittleEndian.Uint32(frame) != 0xFD2FB528 {
		t.Fatal("not a zstd frame")
	}
	size := int(binary.LittleEndian.Uint32(frame[5:]))
	var out []byte
	for pos := 9; ; {
		head := uint32(frame[pos]) | uint32(frame[pos+1])<<8 | uint32(frame[pos+2])<<16
		pos += 3
		if head>>1&3 != 0 {
			t.Fatalf("a block of type %d, not raw", head>>1&3)
		}
		n := int(head >> 3)
		out = append(out, frame[pos:pos+n]...)
		pos += n
		if head&1 == 1 {
			break
		}
	}
	if len(out) != size {
		t.Fatalf("%d bytes in the blocks, the frame says %d", len(out), size)
	}
	return out
}

// TestTheWholeMatchDrawsEachShotOnce: each client's views hold their own copy of a shot, and the recording takes the shooter's
// own (match.replayCopy): one rocket and one field in the file, the rocket named by a shot record on his body.
func TestTheWholeMatchDrawsEachShotOnce(t *testing.T) {
	t.Parallel()
	a, ps, saved := replayedMatch(t)
	start := soldierShots(t, a, ps)
	a.m.EndReplay(5 * time.Second)
	got := saved()
	if len(got) != 1 || got[0].File == "" {
		t.Fatalf("the recording: %+v", got)
	}
	data, err := os.ReadFile(got[0].File)
	if err != nil {
		t.Fatal(err)
	}
	r, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	defs := map[uint32]uint64{}
	var named []uint32
	for _, fr := range r.Frames {
		if fr.Snapshot || int(fr.Tick) < start {
			continue
		}
		for _, e := range fr.Records {
			if e.Op == world.OpCreate && e.Create != nil {
				defs[e.Entity] = e.Create.Definition
			}
			if e.Entity == ps[0].body && e.Ch2 != nil {
				named = append(named, fr.Tick)
			}
		}
	}
	count := func(def uint64) int {
		n := 0
		for _, d := range defs {
			if d == def {
				n++
			}
		}
		return n
	}
	if count(helixRocket) != 1 || count(guidname.EntityField) != 1 || len(named) != 1 {
		t.Errorf("the recording: %d rockets, %d fields, shot records on the shooter's body at %v; want 1, 1, one", count(helixRocket),
			count(guidname.EntityField), named)
	}
}
