// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package reel_test

import (
	"bytes"
	"compress/zlib"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

// A compressed reel is the written reel with flag 0x01 added and the bytes after its section one zlib stream: the client's
// reader inflates them and reads the same frames. Checked on both golden reels: the header but its flag
// byte and the section are the reel's, the stream inflates to the reel's frame bytes, and servertest.ReadReel (which inflates as
// does) reads the same frames from both. The sizes before and after are logged.
func TestACompressedReelReadsBackAsTheSameFrames(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	for _, name := range []string{"killcam.prp", "practice.prp"} {
		file, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		packed, err := reel.Compress(file)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		body := reel.FileHeaderSize + 4 + reel.SectionSize
		if packed[0x48] != reel.FlagReelHeader|reel.FlagCompressed {
			t.Fatalf("%s: flags %#x", name, packed[0x48])
		}
		if !bytes.Equal(packed[:0x48], file[:0x48]) || !bytes.Equal(packed[0x49:body], file[0x49:body]) {
			t.Fatalf("%s: the header or the section changed", name)
		}
		z, err := zlib.NewReader(bytes.NewReader(packed[body:]))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		frames, err := io.ReadAll(z)
		if err != nil || !bytes.Equal(frames, file[body:]) {
			t.Fatalf("%s: the stream inflates to %d bytes (%v), want the reel's %d frame bytes", name, len(frames), err, len(file)-body)
		}
		plain, err := servertest.ReadReelWith(file, codec)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		read, err := servertest.ReadReelWith(packed, codec)
		if err != nil {
			t.Fatalf("%s compressed: %v", name, err)
		}
		read.Flags = plain.Flags
		if !reflect.DeepEqual(read, plain) {
			t.Fatalf("%s: the compressed reel reads back other frames", name)
		}
		t.Logf("%s: %d bytes, %d compressed (%.1f%%); frames %d to %d", name, len(file), len(packed),
			100*float64(len(packed))/float64(len(file)), len(file)-body, len(packed)-body)
	}
}

// Compress takes only a reel Write made: a second compression, or a file that is no reel, is refused.
func TestCompressRefusesWhatIsNotAPlainReel(t *testing.T) {
	t.Parallel()
	file, err := reel.Write(reel.World{Map: 1, Mode: 2, View: 3}, []reel.Frame{{Tick: 10}, {Tick: 11}})
	if err != nil {
		t.Fatal(err)
	}
	packed, err := reel.Compress(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reel.Compress(packed); err == nil {
		t.Error("a compressed reel was compressed again")
	}
	if _, err := reel.Compress([]byte("not a reel")); err == nil {
		t.Error("a file that is no reel was compressed")
	}
}

// A record's Build builds from the match's state, so Write calls it on the caller's goroutine (the match's) while it writes the
// other frames on its own.
func TestARecordIsBuiltOnTheCallersGoroutine(t *testing.T) {
	t.Parallel()
	goroutine := func() string { // "goroutine N [running]:", the first line of the goroutine's stack
		buf := make([]byte, 64)
		buf = buf[:runtime.Stack(buf, false)]
		return string(buf[:bytes.IndexByte(buf, '[')])
	}
	var frames []reel.Frame
	for tick := 100; tick < 300; tick++ {
		f := reel.Frame{Tick: uint32(tick)}
		for e := 1; e <= 4; e++ {
			u := world.NewEntityUpdate(uint32(0x100 + e))
			u.Movement = &world.Movement{Position: [3]float64{float64(e), float64(tick), 3}}
			f.Records = append(f.Records, u)
		}
		frames = append(frames, f)
	}
	var builtOn []string
	for _, at := range []int{0, 99, 150, 199} {
		made := world.NewEntityUpdate(0x200 + uint32(at))
		made.Op = world.OpCreate
		made.Build = func(int) (*world.Record, error) {
			builtOn = append(builtOn, goroutine())
			return nil, errors.New("built")
		}
		frames[at].Records = append(frames[at].Records, made)
	}
	if _, err := reel.Write(reel.World{Map: 1, Mode: 2, View: 3}, frames); err == nil {
		t.Fatal("Write did not call the Builds")
	}
	if want := goroutine(); len(builtOn) != 1 || builtOn[0] != want {
		t.Fatalf("built on %q, want the first frame's Build alone, on the caller's %q", builtOn, want)
	}
}

// WriteReady writes Write's bytes with the payloads made before (PrepareFrame): for the frames that are the ones prepared, for
// frames that changed since (another movement state, a record more, another notice, another view), and with a frame that
// builds a record, which is never prepared.
func TestWriteReadyWritesWhatWriteWrites(t *testing.T) {
	t.Parallel()
	w := reel.World{Map: 1, Mode: 2, View: 0x103}
	var frames []reel.Frame
	for tick := 100; tick < 400; tick++ {
		f := reel.Frame{Tick: uint32(tick)}
		for e := 1; e <= 6; e++ {
			u := world.NewEntityUpdate(uint32(0x100 + e))
			u.Movement = &world.Movement{Position: [3]float64{float64(e), float64(tick*e) / 97, 3}, Yaw: tick * e & 0xFFFF}
			f.Records = append(f.Records, u)
		}
		if tick%50 == 0 {
			f.Notices = []reel.Notice{{Bytes: []byte{byte(tick), 2, 3}}}
		}
		frames = append(frames, f)
	}
	made := world.NewEntityUpdate(0x200)
	made.Op = world.OpCreate
	made.Build = func(origin int) (*world.Record, error) { return world.CreatePlaceable(origin, 0x200) }
	frames[10].Records = append(frames[10].Records, made)
	frames[60].Carried = []reel.Carried{{Entity: 0x101, Body: 0x102, Notices: []reel.Notice{{Bytes: []byte{4, 5}}}}}
	ready := map[uint32]reel.Ready{}
	for _, f := range frames {
		if r, ok := reel.PrepareFrame(f, w.View, w.ViewBody); ok {
			ready[f.Tick] = r
		}
	}
	if _, ok := ready[frames[10].Tick]; ok || len(ready) != len(frames)-1 {
		t.Fatalf("%d frames prepared of %d, the one that builds among them: %v", len(ready), len(frames), ok)
	}
	// since: a frame with another state, one with a record more, one with another notice
	frames[20].Records[2] = world.NewEntityUpdate(0x103)
	frames[20].Records[2].Movement = &world.Movement{Position: [3]float64{9, 9, 9}}
	frames[30].Records = append(slices.Clone(frames[30].Records), frames[31].Records[0])
	frames[150].Notices = []reel.Notice{{Bytes: []byte{7}}}
	// and changes in place, to records and notices the prepared frames hold too
	frames[40].Records[1].Movement = &world.Movement{Position: [3]float64{4, 4, 4}}
	frames[41].Records[3].Entity = 0x1FF
	frames[42].Records[0].Chunk = &bits.Writer{}
	frames[42].Records[0].Chunk.Bits(5, 3)
	frames[43].Records[2].Movement.Yaw ^= 0x100
	frames[100].Notices[0].Bytes[1] = 9
	frames[60].Carried[0].Notices[0].Bytes[1] = 6
	frames[61].Carried = []reel.Carried{{Entity: 0x101, Body: 0x102, Notices: []reel.Notice{{Bytes: []byte{4}}}}}
	frames[70].Breaks = []world.BreakByte{{Index: 3, Value: 0}}
	want, err := reel.Write(w, frames)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := reel.WriteReady(w, frames, ready); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("WriteReady: %d bytes (%v), Write %d", len(got), err, len(want))
	}
	w.View = 0x104 // the same frames seen from another player's records: the notices go elsewhere
	want, _ = reel.Write(w, frames)
	if got, _ := reel.WriteReady(w, frames, ready); !bytes.Equal(got, want) {
		t.Fatal("WriteReady took payloads made for another view")
	}
}

// WriteCompressed is Compress(Write) byte for byte, and Write's movement parts and payloads made on other goroutines are the
// ones made in place: the zlib stream made while the frames are written changes no byte, in a reel of many zlib windows; a reel Write
// refuses (a movement state of a later frame than its packet's) is refused with Write's error.
func TestWriteCompressedIsCompressOfWrite(t *testing.T) {
	t.Parallel()
	w := reel.World{Map: 1, Mode: 2, View: 3}
	var frames []reel.Frame
	for tick := 100; tick < 700; tick++ {
		f := reel.Frame{Tick: uint32(tick)}
		for e := 1; e <= 12; e++ {
			u := world.NewEntityUpdate(uint32(0x100 + e))
			u.Movement = &world.Movement{Position: [3]float64{float64(e), float64(tick*e) / 97, 3}, Velocity: [3]float64{1, float64(e), 0},
				Yaw: tick * e & 0xFFFF, Biped: world.BipedPose{Present: true, Phase: float32(tick%50) / 50, Ground: e%2 == 0}}
			f.Records = append(f.Records, u)
		}
		frames = append(frames, f)
	}
	plain, err := reel.Write(w, frames)
	if err != nil {
		t.Fatal(err)
	}
	want, err := reel.Compress(plain)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reel.WriteCompressed(w, frames)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("WriteCompressed: %d bytes (%v), Compress(Write) %d", len(got), err, len(want))
	}
	if !reel.SameMadeBefore(frames, w.View, w.ViewBody) {
		t.Fatal("a frame's movement parts made before are not the ones made in place")
	}
	if len(plain) < 4<<16 {
		t.Fatalf("a reel of %d bytes: too few zlib windows to test", len(plain))
	}
	late := 650
	frames[300].Records[5].Movement = &world.Movement{Frame: &late}
	_, want0 := reel.Write(w, frames)
	_, got0 := reel.WriteCompressed(w, frames)
	if want0 == nil || got0 == nil || got0.Error() != want0.Error() {
		t.Fatalf("a late state: WriteCompressed %v, Write %v", got0, want0)
	}
}

// A frame that builds a record is made around its Builds on other goroutines and put together with them on the cut's
// (framePieces): the payload is the one made in place, byte for byte, with the messages after a Build padded to the payload's
// bytes, streams that mark their own paddings (a projectile channel's), records of every length and a Build's error.
func TestAFrameMadeAroundItsBuildsIsTheOneMadeInPlace(t *testing.T) {
	t.Parallel()
	built := func(e, tick int) func(int) (*world.Record, error) {
		return func(origin int) (*world.Record, error) {
			r := &world.Record{Origin: origin}
			r.Bits(uint64(origin), 16) // a record that reads where it goes, as a component's aligned fields do
			r.Bits(uint64(e*tick), (e*tick)%29+1)
			return r, nil
		}
	}
	marked := func(n int) *bits.Writer { // a stream that pads to the payload's byte where it is put, as wire.go's
		w := &bits.Writer{}
		w.Bits(uint64(n), n%7+1)
		w.AlignLater()
		w.Bits(0x5A, 8)
		return w
	}
	notice := func(n int) reel.Notice {
		return reel.Notice{Bytes: []byte{byte(n), byte(n >> 8), 0xA5}, TailBits: n % 9}
	}
	w := reel.World{Map: 1, Mode: 2, View: 0x101, ViewBody: 0x102}
	var frames []reel.Frame
	for tick := 100; tick < 160; tick++ {
		f := reel.Frame{Tick: uint32(tick), Notices: []reel.Notice{notice(tick)}}
		for e := 1; e <= 8; e++ {
			u := world.NewEntityUpdate(uint32(0x100 + e))
			switch (tick + e) % 4 {
			case 0:
				u.Op, u.Build = world.OpUpdate, built(e, tick)
			case 1:
				u.Ch2 = marked(tick + e)
			case 2:
				u.Chunk = marked(tick * e)
			}
			if e%3 != 0 {
				u.Movement = &world.Movement{Position: [3]float64{float64(e), float64(tick) / 7, 1}, Yaw: tick * e & 0xFFFF}
			}
			f.Records = append(f.Records, u)
		}
		if tick%5 == 0 { // the viewer's records come after a Build: their messages go after it
			f.Records[0].Op, f.Records[0].Build = world.OpUpdate, built(1, tick)
			f.Records[0], f.Records[1] = f.Records[1], f.Records[0]
		}
		frames = append(frames, f)
	}
	if !reel.SameMadeBefore(frames, w.View, w.ViewBody) {
		t.Fatal("a frame made around its Builds is not the one made in place")
	}
	frames[7].Records[3].Op, frames[7].Records[3].Build = world.OpUpdate, func(int) (*world.Record, error) { return nil, errors.New("no board") }
	frames[9].Records[4].Op, frames[9].Records[4].Build = world.OpUpdate, func(int) (*world.Record, error) {
		r := &world.Record{}
		r.Bits(0, 1<<14)
		return r, nil
	}
	if !reel.SameMadeBefore(frames, w.View, w.ViewBody) {
		t.Fatal("a frame whose Build fails is not refused as in place")
	}
	if _, err := reel.Write(w, frames); err == nil {
		t.Fatal("Write took a Build's error")
	}
}
