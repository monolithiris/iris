// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package reel

import (
	"runtime"
	"slices"
	"testing"
	"time"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// The reels keep a record with no Build by its parts: once the live send lets the record go, its stream and send marks go with
// it, and the reels still give a frame the record's entity, chunk and movement.
func TestTheReelsKeepARecordByWhatAFrameReads(t *testing.T) {
	v := NewViews(100)
	chunk := &bits.Writer{}
	chunk.Bits(0x2A, 7)
	state := &world.Movement{Position: [3]float64{1, 2, 3}}
	gone := make(chan struct{})
	func() {
		u := world.NewEntityUpdate(0x101)
		u.Chunk, u.Movement, u.ChunkLast, u.Stream = chunk, state, 9, &struct{ held [1 << 16]byte }{}
		runtime.AddCleanup(u, func(ch chan struct{}) { close(ch) }, gone)
		v.Add(1, 10, u)
	}()
	for deadline := time.Now().Add(5 * time.Second); ; {
		runtime.GC()
		select {
		case <-gone:
		case <-time.After(10 * time.Millisecond):
			if time.Now().Before(deadline) {
				continue
			}
			t.Fatal("the reels hold the record itself")
		}
		break
	}
	got := v.Records(1, 0, 20)
	if len(got) != 1 || got[0].Entity != 0x101 || !got[0].Chunk.Equal(chunk) || !got[0].Movement.Same(state) || got[0].Op != 0 {
		t.Fatalf("the frame's record: %+v", got)
	}
}

// Every kind of record comes back from its kept form with what its parts held, whoever else shares them, and none of them is the next
// tick's: a block holds a part that records share once.
func TestAKeptRecordGivesItsPartsBack(t *testing.T) {
	stream := func(value uint64, count int) *bits.Writer {
		w := &bits.Writer{}
		w.Bits(value, count)
		return w
	}
	frame, crouch := 41, 7
	chunk, long, ch2, marked := stream(0x2A5, 11), stream(0x1234567890ABCDEF, 61), stream(5, 3), stream(1, 1)
	marked.AlignLater()
	marked.Bits(3, 2)
	move := &world.Movement{Position: [3]float64{1, 2, 3}, Frame: &frame, CrouchFrame: &crouch, Yaw: 9, Biped: world.BipedPose{Present: true, Phase: 0.5}}
	held := &world.Movement{Position: [3]float64{4, 5, 6}, Parent: &world.Parent{Entity: 7}}
	build := func(int) (*world.Record, error) { return nil, nil }
	updates := []*world.EntityUpdate{
		{}, {Movement: move}, {Chunk: chunk}, {Ch2: ch2}, {Movement: move, Chunk: chunk}, {Movement: held, Chunk: long}, {Chunk: long}, {Chunk: marked},
		{Movement: move, Ch2: ch2}, {Movement: move, Chunk: long, Ch2: ch2}, {Op: world.OpDestroy}, {Op: world.OpUpdate, Build: build, Movement: move},
	}
	same := func(a, b *bits.Writer) bool { return a == b || a != nil && b != nil && a.Equal(b) }
	v := NewViews(100)
	for tick := 1; tick <= 2; tick++ {
		for viewer := uint32(1); viewer <= 2; viewer++ {
			for i, u := range updates {
				u.Entity = uint32(0x101 + i)
				v.Add(viewer, tick, u)
			}
		}
	}
	blocks := [2]*block{v.packer.last, v.packer.block}
	for i, b := range blocks {
		if len(b.movements) != 1 || len(b.streams) != 2 || i == 1 && b == blocks[0] {
			t.Errorf("the block of tick %d holds %d movements and %d chunks as they came, want 1 and 2", i+1, len(b.movements), len(b.streams))
		}
	}
	if b := v.packer.block; len(b.moves) != 1 || len(b.data) != 2+8 {
		t.Errorf("a tick's block holds %d movements and %d bytes of chunks, want 1 and 10", len(b.moves), len(b.data))
	}
	check := func(viewer uint32, tick int) {
		t.Helper()
		got := v.Records(viewer, tick, tick)
		if len(got) != len(updates) {
			t.Fatalf("%d records, want %d", len(got), len(updates))
		}
		for i, u := range updates {
			g := got[i]
			if u.Build != nil && g != u {
				t.Errorf("%+v: a record with a Build is kept itself", u)
			}
			if g.Entity != u.Entity || g.Op != u.Op || !g.Movement.Same(u.Movement) || !same(g.Chunk, u.Chunk) || !same(g.Ch2, u.Ch2) {
				t.Errorf("%+v came back as %+v", u, g)
			}
			k := v.Entities.window(viewer, tick, tick)[0]
			if m := k.block.movement(k.records[i]); !m.Same(u.Movement) || k.block.hasMovement(k.records[i]) != (u.Movement != nil) {
				t.Errorf("%+v: movement %+v", u, m)
			}
			if one := k.block.record(k.records[i], &world.EntityUpdate{}); one.Entity != u.Entity || one.Op != u.Op || !one.Movement.Same(u.Movement) || !same(one.Chunk, u.Chunk) || !same(one.Ch2, u.Ch2) {
				t.Errorf("%+v alone came back as %+v", u, one)
			}
		}
	}
	for tick := 1; tick <= 2; tick++ {
		check(1, tick)
		check(2, tick)
	}
	v.Add(1, 3, &world.EntityUpdate{Entity: 1})
	v.Add(1, 4, &world.EntityUpdate{Entity: 1})
	for i, b := range blocks {
		if b.movements != nil || b.streams != nil {
			t.Errorf("two ticks on, the block of tick %d still holds the parts as they came", i+1)
		}
	}
	for tick := 1; tick <= 2; tick++ { // from their packed form now
		check(1, tick)
		check(2, tick)
	}
	late := &world.EntityUpdate{Entity: 9, Movement: &world.Movement{Yaw: 77}, Chunk: stream(3, 2)}
	v.Add(2, 2, late) // to a block that has let them go
	got := v.Records(2, 2, 2)
	if g := got[len(got)-1]; g.Entity != 9 || !g.Movement.Same(late.Movement) || !same(g.Chunk, late.Chunk) {
		t.Errorf("%+v came back as %+v", late, g)
	}
}

// A block's room is used again once no viewer's frame has records in it, and not before: over many ticks of viewers that lag, stop, leave
// and come back, every record in every window is the one it was, and the blocks made stay about as many as the ticks kept.
func TestABlockIsUsedAgainOnlyWhenNoFrameNeedsIt(t *testing.T) {
	const keep = 20
	v := NewViews(keep)
	type gave struct{ tick, x int }
	want := map[uint32][]gave{}
	made := map[*block]bool{}
	x := 0
	for tick := 1; tick <= 400; tick++ {
		for viewer := uint32(1); viewer <= 4; viewer++ {
			at := tick
			switch {
			case viewer == 2 && tick%7 < 3, viewer == 3 && tick > 60 && tick < 200: // seldom, and quiet for long
				continue
			case viewer == 4 && tick%50 == 0:
				v.Forget(viewer)
				delete(want, viewer)
			case viewer == 4:
				at = tick - 1 // a tick behind the others
			}
			for range 1 + tick%3 {
				x++
				chunk := &bits.Writer{}
				chunk.Bits(uint64(x), 20)
				v.Add(viewer, at, &world.EntityUpdate{Entity: uint32(x), Movement: &world.Movement{Yaw: x}, Chunk: chunk})
				want[viewer] = append(want[viewer], gave{at, x})
			}
			made[v.packer.block] = true
			for len(want[viewer]) > 0 && want[viewer][0].tick <= at-keep {
				want[viewer] = want[viewer][1:]
			}
		}
		for viewer, list := range want {
			got := v.Records(viewer, 0, tick)
			if len(got) != len(list) {
				t.Fatalf("tick %d, viewer %d: %d records, want %d", tick, viewer, len(got), len(list))
			}
			for i, g := range got {
				chunk := &bits.Writer{}
				chunk.Bits(uint64(list[i].x), 20)
				if g.Entity != uint32(list[i].x) || g.Movement.Yaw != list[i].x || !g.Chunk.Equal(chunk) {
					t.Fatalf("tick %d, viewer %d, record %d: %+v, want number %d", tick, viewer, i, g, list[i].x)
				}
			}
		}
	}
	if len(made) > 250 {
		t.Errorf("%d blocks made in 400 ticks: none is used again", len(made))
	}
}

// The viewers' ticks need not go together: each frame's records are read from the block they were put in, whatever tick another viewer was
// given last, and a record of a tick before the viewer's newest is not kept (Recorder.Add) and leaves the newest frame as it was.
func TestViewersOfOtherTicksKeepTheirRecords(t *testing.T) {
	v := NewViews(100)
	give := func(viewer uint32, tick, x int) {
		u := world.NewEntityUpdate(uint32(x))
		u.Movement = &world.Movement{Yaw: x}
		v.Add(viewer, tick, u)
	}
	give(1, 10, 1)
	give(2, 11, 2)
	give(1, 10, 3)
	give(2, 11, 4)
	give(2, 9, 5) // too late
	give(1, 11, 6)
	for viewer, want := range map[uint32][]int{1: {1, 3, 6}, 2: {2, 4}} {
		got := v.Records(viewer, 0, 20)
		if len(got) != len(want) {
			t.Fatalf("viewer %d has %d records, want %v", viewer, len(got), want)
		}
		for i, x := range want {
			if got[i].Entity != uint32(x) || got[i].Movement.Yaw != x {
				t.Errorf("viewer %d, record %d: entity %d at yaw %d, want %d", viewer, i, got[i].Entity, got[i].Movement.Yaw, x)
			}
		}
	}
}

// A frozen create builds, at any origin and as often as asked, the record the create built when it was frozen, and holds nothing of
// the live send's.
func TestAFrozenCreateBuildsWhatTheCreateBuilt(t *testing.T) {
	value := uint64(0x155)
	u := world.NewEntityUpdate(0x101)
	u.Op, u.Stream = world.OpCreate, &struct{ int }{}
	u.Build = func(origin int) (*world.Record, error) {
		r := world.NewRecord(origin)
		r.Bits(value, 11)
		r.Pad()
		r.AlignLater()
		r.Bits(5, 3)
		r.Declared, r.Definition = []int{1, origin & 1, 74}, 0x3E0000000000001
		return r, nil
	}
	var want [24]*world.Record
	for origin := range want {
		built, _ := u.Build(origin)
		r := &world.Record{Declared: built.Declared}
		r.Append(&built.Writer)
		want[origin] = r
	}
	frozen := NewViews(100).frozenCreates(1, []*world.EntityUpdate{u})[0]
	value = 0 // the match goes on: the frozen create does not see it
	if frozen.Stream != nil || u.Stream == nil {
		t.Errorf("streams: the frozen create's %v, the live one's %v", frozen.Stream, u.Stream)
	}
	for range 2 {
		for origin, w := range want {
			r, err := frozen.Build(origin)
			if err != nil || r.Origin != origin || !r.Writer.Equal(&w.Writer) || !slices.Equal(r.Declared, w.Declared) || r.Definition != 0x3E0000000000001 {
				t.Fatalf("origin %d: %+v (%v), want %+v", origin, r, err, w)
			}
			r.Bits(7, 3) // the caller's own
		}
	}
}

// Catches: a create the whole match's recording froze that a reel freezes again coming out with the padding of another origin.
func TestACreateFrozenTwiceIsTheRecordOfItsOrigin(t *testing.T) {
	for _, marked := range []bool{false, true} { // marked: a record with a place its origin does not pad (a parented movement block)
		build := func(origin int) (*world.Record, error) {
			r := world.NewRecord(origin)
			r.Bits(5, 3)
			if marked {
				r.AlignLater()
			}
			r.Pad()
			r.Bits(9, 5)
			r.Pad()
			r.Bits(3, 2)
			return r, r.Err()
		}
		once := frozenBuild(build)
		twice := frozenBuild(once)
		for origin := range 20 {
			live, _ := build(origin)
			var want world.Record
			want.Append(&live.Writer)
			for _, frozen := range []func(int) (*world.Record, error){once, twice} {
				if got, err := frozen(origin); err != nil || !got.Equal(&want.Writer) {
					t.Fatalf("marked %v, origin %d: %d bits (%v), want %d", marked, origin, got.Len(), err, want.Len())
				}
			}
		}
	}
}

// book is a KeyWhole whose pages are its frames.
type book struct{ pages []page }

type page struct {
	of *book
	at int
}

func (p *page) Full() (*bits.Writer, error) { return nil, nil }
func (p *page) Part() (KeyWhole, int)       { return p.of, p.at }
func (b *book) Frame(at int) KeyFrame       { return &b.pages[at] }

// A key comes back with the very frame it was given, a part of a whole or none, as long as a window can ask for it; and a whole none of
// whose keys is kept is let go.
func TestAKeyComesBackWithItsFrame(t *testing.T) {
	const keep = 10
	v := NewViews(keep)
	var given []Key
	alone := FullFunc(func() (*bits.Writer, error) { return nil, nil })
	var b *book
	for tick := 1; tick <= 200; tick++ {
		if tick%5 == 0 && tick < 150 { // seldom, then not at all for longer than the reels keep
			continue
		}
		var full KeyFrame = &once{full: alone}
		if tick%7 != 0 {
			if b == nil || len(b.pages) == cap(b.pages) {
				b = &book{pages: make([]page, 0, 8)}
			}
			b.pages = append(b.pages, page{b, len(b.pages)})
			full = &b.pages[len(b.pages)-1]
		}
		if tick < 170 || tick > 190 {
			v.Key(1, tick, 7, tick*2, full)
			given = append(given, Key{tick, tick * 2, full})
		}
		for at := tick - keep; at <= tick; at++ {
			var want Key
			for _, k := range given {
				if k.Tick <= at {
					want = k
				}
			}
			if got, ok := v.keyAt(1, 7, at); ok != (want.Frame != nil) || ok && got != want {
				t.Fatalf("tick %d: the key at %d is %+v, want %+v", tick, at, got, want)
			}
		}
		if n := len(v.keys[1][7].wholes); n > keep {
			t.Fatalf("tick %d: %d wholes held", tick, n)
		}
	}
}

// Viewers told an entity in one tick with the same record hold one frozen record; one told another record, or in another tick, holds its own.
func TestATicksEqualCreatesAreFrozenOnce(t *testing.T) {
	v := NewViews(100)
	create := func(viewer uint32, tick int, value uint64, declared, definition int) {
		u := world.NewEntityUpdate(7)
		u.Op = world.OpCreate
		u.Build = func(origin int) (*world.Record, error) {
			r := world.NewRecord(origin)
			r.Bits(value, 9)
			r.Pad()
			r.Declared, r.Definition = []int{declared}, uint64(definition)
			return r, r.Err()
		}
		v.Add(viewer, tick, u)
		for origin := range 9 {
			want, _ := u.Build(origin)
			if got, err := v.live[viewer][7].create.Build(origin); err != nil || !got.Equal(&want.Writer) || !slices.Equal(got.Declared, want.Declared) || got.Definition != want.Definition {
				t.Errorf("viewer %d, origin %d: %+v (%v), want %+v", viewer, origin, got, err, want)
			}
		}
	}
	held := map[*world.Record]bool{}
	for i, c := range [][4]int{{5, 1, 2, 3}, {5, 1, 2, 3}, {5, 2, 2, 3}, {5, 2, 1, 3}, {5, 2, 1, 4}, {6, 2, 1, 4}, {6, 2, 1, 4}} {
		create(uint32(i+1), c[0], uint64(c[1]), c[2], c[3])
		held[v.froze.made[7].record] = true
	}
	if len(held) != 5 {
		t.Errorf("%d records frozen, want 5", len(held))
	}
}

// The list of a dropped tick is used again for a new one: the kept ticks hold what they were given, whatever the lists' sizes were.
func TestTheRecordersUsedListsLeaveTheKeptTicksAlone(t *testing.T) {
	r := NewRecorder[int](5)
	given := map[int][]int{}
	for tick := 1; tick <= 200; tick++ {
		for part := range 1 + tick%3 {
			records := make([]int, tick*7%19)
			for i := range records {
				records[i] = tick*1000 + part*100 + i
			}
			r.Add(9, tick, records...)
			given[tick] = append(given[tick], records...)
		}
		ticks, records := r.Window(9, 0, tick)
		for i, at := range ticks {
			if at <= tick-5 || !slices.Equal(records[i], given[at]) {
				t.Fatalf("at tick %d the recorder holds %v for tick %d, want %v", tick, records[i], at, given[at])
			}
		}
	}
}
