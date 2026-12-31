// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package reel_test

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"openwatch/internal/bits"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stats"
	"openwatch/internal/game/world"
	"openwatch/internal/replays"
)

func TestAReplaySnapshotKeepsFieldsThatLaterUpdatesDoNotSet(t *testing.T) {
	for _, tc := range []struct {
		name             string
		keep, cut, score int
	}{{"after compaction", 4, 40, 39}, {"earlier in the window", 100, 10, 10}} {
		t.Run(tc.name, func(t *testing.T) {
			v := reel.NewViews(tc.keep)
			v.Add(1, 1, placeable(body1))
			add := func(tick int, vals []any) {
				u := world.NewEntityUpdate(body1)
				u.Op = world.OpUpdate
				u.Build = func(origin int) (*world.Record, error) {
					return world.Update(origin, world.Components{{Index: onfire.GMPStats, Values: vals}})
				}
				v.Add(1, tick, u)
			}
			board := make([]any, onfire.Fields())
			board[stats.MedalStat], board[stats.MedalValue] = uint64(guidname.StatEliminations), float32(12)
			add(2, board)
			for tick := 3; tick < 40; tick++ {
				score := float32(tick)
				add(tick, onfire.Stats(&score, nil, nil).Values)
			}
			v.Add(1, 40, moved(body1, 1, 40))
			data, err := reel.Write(reel.World{}, v.Cut(1, tc.cut, tc.cut, nil))
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := servertest.ReadReel(data)
			if err != nil {
				t.Fatal(err)
			}
			var score, eliminations float32
			for _, u := range decoded.Frames[0].Records {
				if u.Entity != body1 {
					continue
				}
				fields := u.Update[onfire.GMPStats]
				if n, ok := fields[onfire.Score].(float32); ok {
					score = n
				}
				if n, ok := fields[stats.MedalValue].(float32); ok {
					eliminations = n
				}
			}
			if score != float32(tc.score) || eliminations != 12 {
				t.Fatalf("snapshot score %g, eliminations %g; want %d and 12", score, eliminations, tc.score)
			}
		})
	}
}

// The entities of the made-up match: two map objects nobody owns, and viewer 1's body.
const (
	objectA = 0x80000001
	objectB = 0x80000002
	body1   = 0xA0000101
)

func placeable(entity uint32) *world.EntityUpdate {
	u := world.NewEntityUpdate(entity)
	u.Op = world.OpCreate
	u.Build = func(origin int) (*world.Record, error) { return world.CreatePlaceable(origin, entity&0xFFFF) }
	return u
}

func destroyOf(entity uint32) *world.EntityUpdate {
	u := world.NewEntityUpdate(entity)
	u.Op = world.OpDestroy
	return u
}

// moved is a movement record whose x names the viewer it was given to, so a frame tells which viewer was its source.
func moved(entity, viewer uint32, tick int) *world.EntityUpdate {
	u := world.NewEntityUpdate(entity)
	u.Movement = &world.Movement{Position: [3]float64{float64(viewer), 0, float64(tick) / 100}, Frame: world.FramePtr(tick)}
	return u
}

func fullFrame() (*bits.Writer, error) {
	w := &bits.Writer{}
	w.Bits(0x5A, 8)
	return w, nil
}

// madeMatch is a match the reels of two viewers saw: viewer 1 owns body1, both see the objects and the body; objectB goes at
// tick 100; the server is late at tick 150 (the next tick is 155); viewer 2 leaves at tick 200.
type madeMatch struct {
	views *reel.Views
	rec   *reel.Recording
	// keyTicks are the ticks the snapshot frames should be at
	flushes time.Duration
	worst   time.Duration
}

func playMadeMatch(t *testing.T, opts reel.RecordOptions, until int) *madeMatch {
	t.Helper()
	v := reel.NewViews(13 * 1000 / 16)
	if opts.Owner == nil {
		opts.Owner = func(e uint32) (uint32, bool) { return 1, e&^0xFF == body1&^0xFF }
	}
	m := &madeMatch{views: v, rec: reel.Record(v, reel.World{Map: 0x0800000000000001, Mode: 0x0230000000000002}, opts)}
	left := false
	for tick := 1; tick <= until; tick++ {
		if tick > 150 && tick < 155 {
			continue
		}
		began := time.Now()
		m.rec.Flush()
		took := time.Since(began)
		m.flushes += took
		m.worst = max(m.worst, took)
		if tick == 30 {
			m.rec.Begin()
		}
		viewers := []uint32{1, 2}
		if tick >= 200 {
			viewers = []uint32{1}
			if !left {
				m.rec.Leave(2) // as the match does before it forgets a viewer
				v.Forget(2)
				left = true
			}
		}
		for _, viewer := range viewers {
			if tick == 1 {
				v.Add(viewer, tick, placeable(objectA), placeable(objectB), placeable(body1))
			}
			if tick == 100 {
				v.Add(viewer, tick, destroyOf(objectB))
			}
			v.Add(viewer, tick, moved(objectA, viewer, tick), moved(body1, viewer, tick))
			if tick%10 == 0 {
				u := world.NewEntityUpdate(body1)
				frame, _ := fullFrame()
				u.Chunk, u.ChunkLast = statescript.Chunk(frame, tick/10, tick/10), tick/10
				v.Add(viewer, tick, u)
				v.Key(viewer, tick, body1, tick/10, reel.FullFunc(fullFrame))
			}
		}
	}
	return m
}

func finished(t testing.TB, rec *reel.Recording) reel.Saved {
	t.Helper()
	var got reel.Saved
	var once sync.WaitGroup
	once.Add(1)
	rec.Finish(func(s reel.Saved) { got = s; once.Done() })
	if !rec.Wait(5 * time.Second) {
		t.Fatal("the recording did not finish within 5 s")
	}
	once.Wait()
	return got
}

func creates(f servertest.ReelFrame) []uint32 {
	var out []uint32
	for _, r := range f.Records {
		if r.Op == world.OpCreate {
			out = append(out, r.Entity)
		}
	}
	slices.Sort(out)
	return out
}

func TestAWholeMatchRecordingReadsBackFrameByFrameAsTheClientReadsAReel(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	m := playMadeMatch(t, reel.RecordOptions{Dir: dir, Name: "made"}, 260)
	saved := finished(t, m.rec)
	if saved.Broken != "" {
		t.Fatalf("broken: %s", saved.Broken)
	}
	if saved.File != filepath.Join(dir, "made.prp") {
		t.Fatalf("file %q", saved.File)
	}
	if _, err := os.Stat(saved.File + ".part"); !os.IsNotExist(err) {
		t.Errorf("the partial file is still there: %v", err)
	}
	data, err := os.ReadFile(saved.File)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(data)) != saved.Bytes {
		t.Errorf("%d bytes on disk, %d said", len(data), saved.Bytes)
	}
	got, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	if got.Flags != reel.FlagReelHeader || got.Quanta != 16 || got.Map != 0x0800000000000001 || got.Mode != 0x0230000000000002 {
		t.Errorf("the header: %+v", got)
	}
	if got.FirstTick != 30 || got.LastTick != 260 || got.FirstFrame != 1 || int(got.LastFrame) != len(got.Frames) {
		t.Errorf("the section: ticks %d..%d, frames %d..%d of %d", got.FirstTick, got.LastTick, got.FirstFrame, got.LastFrame, len(got.Frames))
	}
	if want := uint32((260 - 30 + 1) * 16); got.LengthMS != want || got.SectionMS != uint64(want) {
		t.Errorf("length %d ms, section %d ms, want %d", got.LengthMS, got.SectionMS, want)
	}
	lastKey := -1000
	prevTick := uint32(30)
	var keys []uint32
	for i, f := range got.Frames {
		if f.Number != uint32(i+1) {
			t.Fatalf("frame %d is numbered %d", i+1, f.Number)
		}
		if f.Snapshot {
			keys = append(keys, f.Tick)
			if i > 0 && (got.Frames[i-1].Tick != f.Tick || got.Frames[i-1].Snapshot || f.Step != 0) {
				t.Errorf("the snapshot of tick %d is not after that tick's own frame, at step 0 (step %v)", f.Tick, f.Step)
			}
			if int(f.Tick)-lastKey < reel.KeyEvery {
				t.Errorf("a snapshot at tick %d, %d ticks after the last", f.Tick, int(f.Tick)-lastKey)
			}
			lastKey = int(f.Tick)
			continue
		}
		if want := float32(f.Tick-prevTick) * reel.TickSeconds; f.Step != want {
			t.Errorf("frame %d (tick %d) steps %v, want %v", f.Number, f.Tick, f.Step, want)
		}
		prevTick = f.Tick
	}
	if !got.Frames[0].Snapshot || got.Frames[0].Tick != 30 {
		t.Fatalf("the first frame: snapshot %v tick %d", got.Frames[0].Snapshot, got.Frames[0].Tick)
	}
	if want := []uint32{30, 93, 156, 219}; !slices.Equal(keys, want) {
		t.Errorf("snapshots at ticks %v, want %v (the late server's gap 151..154 counts)", keys, want)
	}
	if saved.Keys != len(keys) || len(saved.Index) != len(keys) || saved.Frames != len(got.Frames) {
		t.Errorf("saved %d frames %d keys, index %d; the file %d frames %d keys", saved.Frames, saved.Keys, len(saved.Index), len(got.Frames), len(keys))
	}
	for _, k := range saved.Index {
		head := data[k.Offset : k.Offset+4]
		if n := uint32(head[0]) | uint32(head[1])<<8 | uint32(head[2])<<16 | uint32(head[3])<<24; n != k.Number|reel.Snapshot {
			t.Errorf("the index's snapshot %d points at frame word %08X", k.Number, n)
		}
	}
	for _, f := range got.Frames {
		if f.Tick == 155 && !f.Snapshot {
			if f.Step != float32(5)*reel.TickSeconds {
				t.Errorf("the frame after the late tick steps %v", f.Step)
			}
		}
	}
}

func TestTheFirstFrameAndEverySnapshotCreateEveryLiveEntityAndTheViewsHoldTheSame(t *testing.T) {
	t.Parallel()
	m := playMadeMatch(t, reel.RecordOptions{Dir: t.TempDir(), Name: "made"}, 160)
	// the snapshot of tick 156 against what viewer 1's own reel would open with at that tick
	cut := m.views.Cut(1, 156, 156, nil)
	saved := finished(t, m.rec)
	data, err := os.ReadFile(saved.File)
	if err != nil {
		t.Fatal(err)
	}
	got, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	var viewSet []uint32
	for _, u := range cut[0].Records {
		if u.Op == world.OpCreate {
			viewSet = append(viewSet, u.Entity)
		}
	}
	slices.Sort(viewSet)
	for _, f := range got.Frames {
		if !f.Snapshot {
			continue
		}
		want := []uint32{objectA, objectB, body1}
		if f.Tick >= 100 {
			want = []uint32{objectA, body1}
		}
		slices.Sort(want)
		if c := creates(f); !slices.Equal(c, want) {
			t.Errorf("the snapshot of tick %d creates %08X, want %08X", f.Tick, c, want)
		}
		if f.Tick == 156 && !slices.Equal(creates(f), viewSet) {
			t.Errorf("the snapshot of tick 156 creates %08X, the views' snapshot %08X", creates(f), viewSet)
		}
		chunked := false
		for _, r := range f.Records {
			if r.Entity == body1 && r.Chunk != nil && r.Chunk.First == 0 {
				chunked = true
			}
		}
		if !chunked {
			t.Errorf("the snapshot of tick %d opens the body's statescript with no full chunk", f.Tick)
		}
	}
}

func TestAKeyGivenOnceOpensEverySnapshotAndItsFullFrameIsBuiltOnce(t *testing.T) {
	t.Parallel()
	v := reel.NewViews(13 * 1000 / 16)
	rec := reel.Record(v, reel.World{}, reel.RecordOptions{Dir: t.TempDir(), Name: "keys"})
	built := 0
	for tick := 1; tick <= 160; tick++ {
		rec.Flush()
		if tick == 30 {
			rec.Begin()
		}
		if tick == 1 {
			v.Add(1, tick, placeable(objectA))
		}
		v.Add(1, tick, moved(objectA, 1, tick))
		if tick == 5 {
			v.Key(1, tick, objectA, 1, reel.FullFunc(func() (*bits.Writer, error) { built++; return fullFrame() }))
		}
	}
	data, err := os.ReadFile(finished(t, rec).File)
	if err != nil {
		t.Fatal(err)
	}
	got, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	snapshots := 0
	for _, f := range got.Frames {
		if !f.Snapshot {
			continue
		}
		snapshots++
		if !slices.ContainsFunc(f.Records, func(r servertest.EntityBlock) bool {
			return r.Entity == objectA && r.Chunk != nil && r.Chunk.First == 0
		}) {
			t.Errorf("the snapshot of tick %d opens the object's statescript with no full chunk", f.Tick)
		}
	}
	if snapshots != 3 || built != 1 {
		t.Errorf("%d snapshots built the key's full frame %d times, want 3 and once", snapshots, built)
	}
}

func TestAnEntityIsTakenFromAViewerThatDoesNotOwnItAndFromAnotherWhenItsSourceLeaves(t *testing.T) {
	t.Parallel()
	m := playMadeMatch(t, reel.RecordOptions{Dir: t.TempDir(), Name: "made"}, 230)
	saved := finished(t, m.rec)
	data, err := os.ReadFile(saved.File)
	if err != nil {
		t.Fatal(err)
	}
	got, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	destroyed, reborn := uint32(0), uint32(0)
	for _, f := range got.Frames {
		for _, r := range f.Records {
			if r.Entity != body1 {
				continue
			}
			switch {
			case r.Op == world.OpDestroy:
				destroyed = f.Tick
			case r.Op == world.OpCreate && !f.Snapshot && f.Tick > 30:
				reborn = f.Tick
			}
			if r.Movement == nil || f.Snapshot {
				continue
			}
			x := r.Movement.Position[0]
			if f.Tick < 200 && x != 2 || f.Tick > 201 && x != 1 {
				t.Fatalf("tick %d: the body's movement is viewer %v's", f.Tick, x)
			}
		}
	}
	if destroyed != 200 || reborn != 201 {
		t.Errorf("the body went at tick %d and came back at %d, want 200 and 201", destroyed, reborn)
	}
}

// TestABodyIsTakenFromItsOwnViewersViews: with Own naming viewer 1 for body1, the body's records are viewer 1's from the start
// (its own views, as the Play of the Game's star's), and viewer 2 leaving does not move it.
func TestABodyIsTakenFromItsOwnViewersViews(t *testing.T) {
	t.Parallel()
	own := func(e uint32) (uint32, bool) { return 1, e == body1 }
	m := playMadeMatch(t, reel.RecordOptions{Dir: t.TempDir(), Name: "own", Own: own}, 230)
	saved := finished(t, m.rec)
	data, err := os.ReadFile(saved.File)
	if err != nil {
		t.Fatal(err)
	}
	got, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	moves := 0
	for _, f := range got.Frames {
		for _, r := range f.Records {
			if r.Entity != body1 {
				continue
			}
			if r.Op == world.OpDestroy {
				t.Fatalf("tick %d: the body was taken up again", f.Tick)
			}
			if r.Movement != nil && !f.Snapshot {
				moves++
				if x := r.Movement.Position[0]; x != 1 {
					t.Fatalf("tick %d: the body's movement is viewer %v's, want its own viewer's", f.Tick, x)
				}
			}
		}
	}
	if moves < 150 {
		t.Errorf("the body moves in %d frames", moves)
	}
}

// slowWrite is what a write of slowSink takes: a flush that waited on one write takes at least this long.
const slowWrite = 100 * time.Millisecond

// slowSink is a disk that takes slowWrite a write.
type slowSink struct{ f *os.File }

func (s slowSink) Write(p []byte) (int, error) {
	time.Sleep(slowWrite)
	return s.f.Write(p)
}
func (s slowSink) WriteAt(p []byte, off int64) (int, error) {
	return s.f.WriteAt(p, off)
}
func (s slowSink) Sync() error  { return s.f.Sync() }
func (s slowSink) Close() error { return s.f.Close() }

func TestASlowDiskBreaksTheRecordingWithoutHoldingTheTick(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	open := func(path string) (reel.FileSink, error) {
		f, err := os.Create(path)
		return slowSink{f}, err
	}
	m := playMadeMatch(t, reel.RecordOptions{Dir: dir, Name: "slow", Open: open, Queue: 4}, 260)
	if m.rec.Broken() == "" {
		t.Fatal("a writer that fell behind left the recording going")
	}
	// a flush that waited on the disk took a whole write; a busy machine's own pauses stay under it (a CI runner's
	// flush took 15 ms against the 10 ms this held before, 2026-11-28, with a 20 ms write)
	if m.worst >= slowWrite {
		t.Errorf("a tick's flush took %v, a write's %v: it waited on the disk", m.worst, slowWrite)
	}
	saved := finished(t, m.rec)
	if saved.Broken == "" || saved.File != "" {
		t.Errorf("saved %+v", saved)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 0 {
		t.Errorf("files left: %v", left)
	}
}

func TestARecordingPastItsCapKeepsAPlayablePrefix(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	full := finished(t, playMadeMatch(t, reel.RecordOptions{Dir: dir, Name: "full"}, 260).rec)
	fullData, err := os.ReadFile(full.File)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Index) < 3 {
		t.Fatalf("the full recording has %d snapshots", len(full.Index))
	}
	end := full.Index[2].Offset
	snapshotBytes := reel.FrameHeaderSize + int64(binary.LittleEndian.Uint32(fullData[end+8:]))
	capBytes := end + snapshotBytes - 1
	m := playMadeMatch(t, reel.RecordOptions{Dir: dir, Name: "capped", MaxBytes: capBytes}, 260)
	saved := finished(t, m.rec)
	if saved.Broken != "" || saved.File != filepath.Join(dir, "capped.prp") {
		t.Fatalf("the capped recording: %+v", saved)
	}
	data, err := os.ReadFile(saved.File)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Bytes != end || int64(len(data)) != end {
		t.Fatalf("the capped recording reports %d bytes and has %d on disk, want %d (cap %d)", saved.Bytes, len(data), end, capBytes)
	}
	head := full.Index[0].Offset
	if !slices.Equal(data[head:], fullData[head:end]) {
		t.Error("the capped recording changed the frames it kept")
	}
	if saved.Keys != 2 || !slices.Equal(saved.Index, full.Index[:2]) {
		t.Errorf("the capped recording has %d snapshots and index %v, want %v", saved.Keys, saved.Index, full.Index[:2])
	}
	decoded, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	last := full.Index[2].Tick
	lastFrame := full.Index[2].Number - 1
	if decoded.LastTick != uint64(last) || decoded.LastFrame != int32(lastFrame) || len(decoded.Frames) != int(lastFrame) ||
		decoded.Frames[len(decoded.Frames)-1].Snapshot || saved.LastTick != last || saved.Frames != int(lastFrame) {
		t.Errorf("the capped recording ended at tick %d frame %d, want tick %d delta frame %d", saved.LastTick, saved.Frames, last, lastFrame)
	}
	if want := (last - full.FirstTick + 1) * 16; decoded.LengthMS != want || decoded.SectionMS != uint64(want) ||
		saved.Seconds != float64(last-full.FirstTick+1)*reel.TickSeconds {
		t.Errorf("the capped recording holds %.3f s, header %d ms, section %d ms, want %d ms", saved.Seconds, decoded.LengthMS, decoded.SectionMS, want)
	}
	if _, err := replays.BuildStream(data, [2]uint64{1, 2}); err != nil {
		t.Errorf("the capped recording cannot stream to Career: %v", err)
	}
	if _, err := os.Stat(saved.File + ".part"); !os.IsNotExist(err) {
		t.Errorf("the partial file is still there: %v", err)
	}
}

func TestARecordingStillNeedsRoomForItsFirstSnapshot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	open := func(path string) (reel.FileSink, error) {
		t.Error("the writer opened a file too small to hold its header")
		return os.Create(path)
	}
	m := playMadeMatch(t, reel.RecordOptions{Dir: dir, Name: "small", MaxBytes: 1, Open: open}, 260)
	if m.rec.Broken() == "" {
		t.Fatal("the cap did not stop the recording")
	}
	saved := finished(t, m.rec)
	if saved.Broken == "" || saved.File != "" {
		t.Errorf("saved %+v", saved)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 0 {
		t.Errorf("files left: %v", left)
	}
}

func TestARecordingThatNeverBeganWritesNothingAndSaysNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	v := reel.NewViews(10)
	rec := reel.Record(v, reel.World{}, reel.RecordOptions{Dir: dir, Name: "none"})
	v.Add(1, 1, placeable(objectA))
	rec.Flush()
	called := false
	rec.Finish(func(reel.Saved) { called = true })
	if !rec.Wait(time.Second) || called {
		t.Errorf("a recording with no frame reported a file (called %v)", called)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 0 {
		t.Errorf("files left: %v", left)
	}
}

func TestTheFileHeadIsTheOneWriteMakes(t *testing.T) {
	t.Parallel()
	w := reel.World{Map: 7, Mode: 9, Quanta: 16}
	frames := []reel.Frame{{Tick: 10}, {Tick: 11}, {Tick: 15}}
	data, err := reel.Write(w, frames)
	if err != nil {
		t.Fatal(err)
	}
	head := reel.FileHead(w, uint64((15-10+1)*16), 10, 15, 3, 0)
	if string(data[:len(head)]) != string(head) {
		t.Errorf("the head differs from Write's:\n%x\n%x", head, data[:len(head)])
	}
}

// BenchmarkTwelveViewersTick is a tick of twelve viewers' reels of twelve bodies' movement, with and without the recording: the
// difference is what the recording adds to a tick (the views are paid today).
func BenchmarkTwelveViewersTick(b *testing.B) {
	for _, on := range []bool{false, true} {
		name := "recording=off"
		if on {
			name = "recording=on"
		}
		b.Run(name, func(b *testing.B) {
			v := reel.NewViews(13 * 1000 / 16)
			var rec *reel.Recording
			if on {
				rec = reel.Record(v, reel.World{}, reel.RecordOptions{Dir: b.TempDir(), Name: "bench", Owner: func(uint32) (uint32, bool) { return 0, false }})
			}
			var bodies []uint32
			for i := range 12 {
				bodies = append(bodies, 0xA0000101+uint32(i)<<8)
			}
			for viewer := uint32(1); viewer <= 12; viewer++ {
				for _, e := range bodies {
					v.Add(viewer, 1, placeable(e))
				}
			}
			if rec != nil {
				rec.Begin()
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := range b.N {
				tick := 2 + i
				if rec != nil {
					rec.Flush()
				}
				for viewer := uint32(1); viewer <= 12; viewer++ {
					for _, e := range bodies {
						v.Add(viewer, tick, moved(e, viewer, tick))
					}
				}
			}
			b.StopTimer()
			if rec != nil {
				if rec.Broken() != "" {
					b.Fatalf("broken: %s", rec.Broken())
				}
				s := finished(b, rec)
				b.ReportMetric(float64(s.Bytes)/float64(b.N), "file-B/tick")
			}
		})
	}
}

// A cut's first frame carries every held entity's key frame after the creates, in the order the entities were made, each its
// own key's (fullFrames makes them side by side); a key that panics panics in the cut, on the caller's goroutine, where the
// match's tick contains it.
func TestACutsKeyFramesComeInTheOrderTheEntitiesWereMade(t *testing.T) {
	t.Parallel()
	const n = 20
	keyed := func(panicAt int) *reel.Views {
		v := reel.NewViews(13 * 1000 / 16)
		for i := range n {
			v.Add(1, 1+i, placeable(objectA+uint32(i)))
		}
		for i := range n {
			e := objectA + uint32(i)
			v.Key(1, 30, e, i+1, reel.FullFunc(func() (*bits.Writer, error) {
				if i == panicAt {
					panic("key")
				}
				w := &bits.Writer{}
				w.Bits(uint64(e), 32)
				return w, nil
			}))
		}
		for tick := 40; tick <= 60; tick++ {
			v.Add(1, tick, moved(objectA, 1, tick))
		}
		return v
	}
	frames := keyed(-1).Cut(1, 50, 60, nil)
	var chunks []uint32
	for _, u := range frames[0].Records {
		if u.Chunk != nil {
			chunks = append(chunks, u.Entity)
			if u.ChunkLast != int(u.Entity-objectA)+1 {
				t.Fatalf("entity %08X carries the key of last %d", u.Entity, u.ChunkLast)
			}
		}
	}
	want := make([]uint32, n)
	for i := range want {
		want[i] = objectA + uint32(i)
	}
	if !slices.Equal(chunks, want) {
		t.Fatalf("key frames of %X, want %X", chunks, want)
	}
	defer func() {
		if r := recover(); r != "key" {
			t.Fatalf("the cut recovered %v, want the key's panic", r)
		}
	}()
	keyed(7).Cut(1, 50, 60, nil)
	t.Fatal("the cut did not ask the key that panics")
}

// countedKey is a key frame maker that counts its builds and compares (reel.Views.PrepareKeys takes a made frame only for the same
// key).
type countedKey struct {
	entity uint32
	built  *sync.Map // entity: builds
}

func (k *countedKey) Full() (*bits.Writer, error) {
	n, _ := k.built.LoadOrStore(k.entity, new(int))
	*n.(*int)++ // each entity's key is built on one goroutine at a time
	w := &bits.Writer{}
	w.Bits(uint64(k.entity), 32)
	return w, nil
}

// A Play of the Game's cut takes the key frames made before it (PrepareKeys, a few a tick) instead of making them in its tick,
// and makes only those of the keys that are not the ones made from: its first frame is the one a cut with none made writes.
func TestACutTakesTheKeyFramesMadeBeforeItForTheSameKeys(t *testing.T) {
	t.Parallel()
	const n = 20
	built := &sync.Map{}
	keys := map[uint32]*countedKey{}
	v := reel.NewViews(13 * 1000 / 16)
	for i := range n {
		v.Add(1, 1+i, placeable(objectA+uint32(i)))
	}
	for i := range n {
		e := objectA + uint32(i)
		keys[e] = &countedKey{e, built}
		v.Key(1, 30, e, i+1, keys[e])
	}
	for tick := 40; tick <= 60; tick++ {
		v.Add(1, tick, moved(objectA, 1, tick))
	}
	builds := func() (sum int) {
		built.Range(func(_, n any) bool { sum += *n.(*int); return true })
		return sum
	}
	chunks := func(frames []reel.Frame) (out [][]byte) {
		for _, u := range frames[0].Records {
			if u.Chunk != nil {
				b, _ := u.Chunk.Bytes()
				out = append(out, append(binary.LittleEndian.AppendUint32(nil, u.Entity), b...))
			}
		}
		return out
	}
	want := chunks(v.CutSaid(1, 1, 50, 60, nil, nil))
	if builds() != n {
		t.Fatalf("a cut built %d key frames, want %d", builds(), n)
	}

	ready := map[uint32]reel.ReadyKey{}
	for round, done := range []bool{false, false, true} {
		if got := v.PrepareKeys(1, 50, 8, ready); got != done {
			t.Fatalf("round %d: all made %v, want %v", round, got, done)
		}
	}
	if builds() != 2*n || len(ready) != n {
		t.Fatalf("preparing built %d key frames into %d, want %d", builds()-n, len(ready), n)
	}
	// a newer key of one entity at or before the first frame: the one made before is not its frame
	stale := uint32(objectA + 3)
	keys[stale] = &countedKey{stale, built}
	v.Key(1, 45, stale, 4, keys[stale])
	got := chunks(v.CutSaid(1, 1, 50, 60, nil, ready))
	if builds() != 2*n+1 {
		t.Fatalf("the cut built %d key frames, want only the newer key's", builds()-2*n)
	}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("the cut's key frames differ from a cut with none made before")
	}
}
