// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package reel

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/jamcodec"
)

// le is a little-endian byte builder for the layouts the tests spell out field by field.
type le []byte

func (b le) u64(v uint64) le  { return binary.LittleEndian.AppendUint64(b, v) }
func (b le) u32(v uint32) le  { return binary.LittleEndian.AppendUint32(b, v) }
func (b le) f32(v float32) le { return b.u32(math.Float32bits(v)) }
func (b le) raw(v ...byte) le { return append(b, v...) }
func (b le) str(s string) le  { return append(append(b, s...), 0) }

var testUUID = [2]uint64{0x7FE150DFA8A6800F, 0x690F4C7700080BCA}

// The layout of 25014 {+0x78 UUID, +0x88 HeroData} the client's takes, field by field in offset order: the UUID's two
// u64, the hero, the skin, weapon skin and intro as u32 (the low bits of their GUIDs), three counted u32 lists (sprays, voice
// lines, emotes), a last i32. The bytes are written out here from the schema's layout, not from the encoder.
func TestAHighlightHeroEncodesToTheClientsLayout(t *testing.T) {
	t.Parallel()
	codec := loadCodec(t)
	hero := HeroData{Hero: 0x02E0000000000042, Skin: 0x16C7, Intro: 0x227, VoiceLines: []uint32{0x11, 0x12}, Emotes: []uint32{0x21}}
	raw, err := codec.Encode(HighlightHeroID, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{testUUID[0], testUUID[1]}}, "+0x88": hero.Value()})
	if err != nil {
		t.Fatal(err)
	}
	want := le{}.u64(testUUID[0]).u64(testUUID[1]).u64(0x02E0000000000042).u32(0x16C7).u32(0).u32(0x227).
		u32(0).u32(2).u32(0x11).u32(0x12).u32(1).u32(0x21).u32(0)
	if got := raw[2:]; !bytes.Equal(got, want) {
		t.Fatalf("25014 body\n got %s\nwant %s", hex.EncodeToString(got), hex.EncodeToString(want))
	}
	// the section's entry is the same record coded the same way (WithHeroes)
	if got := hero.appendJAM(nil); !bytes.Equal(got, want[16:]) {
		t.Fatalf("section entry\n got %s\nwant %s", hex.EncodeToString(got), hex.EncodeToString(want[16:]))
	}
}

// The layout of 25015's 0xE0 record (+0x78) as the client's and the highlight screens read it: +0x0 the UUID, +0x10 the
// hero, +0x18 the skin theme, +0x38 the intro, +0x40 the type, +0x48 the Unix timestamp, the three vec3 of the intro's pose,
// +0x74 the player entity, +0x7C the score, +0x84 the replay id, the bools +0x8C (Play of the Game) +0x8D +0x8E (capture) as
// bits of one byte, then the name at +0x90 and +0xB8. Written out here from the layout, not from the encoder.
func TestAHighlightEncodesToTheClientsLayout(t *testing.T) {
	t.Parallel()
	codec := loadCodec(t)
	h := Highlight{UUID: testUUID, Type: 0x0830000000000003, Time: 1762616186, Score: 300, Manual: true,
		Info: Candidate{Hero: 0x02E0000000000042, Skin: 0x0A500000000016C7, Intro: 0x0250000000000227, Name: "Alpha", POTG: true,
			Entity: 0xA0000100, ReplayID: 7, Pose: &Pose{At: [3]float64{1.5, 2, -3}, Forward: [3]float64{0, 0, 1}, Up: [3]float64{0, 1, 0}}}}
	m, err := h.Message()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := codec.Encode(HighlightID, m)
	if err != nil {
		t.Fatal(err)
	}
	want := le{}.u64(testUUID[0]).u64(testUUID[1]).
		u64(0x02E0000000000042).u64(0x0A500000000016C7).u64(0).u64(0).u64(0).u64(0x0250000000000227).
		u64(0x0830000000000003).u64(1762616186).
		f32(1.5).f32(2).f32(-3).f32(0).f32(0).f32(1).f32(0).f32(1).f32(0).
		u32(0xA0000100).u32(0).f32(300).f32(0).u32(7).u32(0).
		raw(0b101).str("Alpha").str("Alpha")
	if got := raw[2:]; !bytes.Equal(got, want) {
		t.Fatalf("25015 body\n got %s\nwant %s", hex.EncodeToString(got), hex.EncodeToString(want))
	}
	// a Top 5 highlight leaves +0x8E clear
	h.Manual, h.Info.POTG = false, false
	m, _ = h.Message()
	raw, _ = codec.Encode(HighlightID, m)
	if flags := raw[2+len(want)-2*len("Alpha\x00")-1]; flags != 0 { // the byte before the two names
		t.Fatalf("a Top 5 highlight's bools are %#b, want 0", flags)
	}
	if _, err := (Highlight{Info: Candidate{Hero: 1}}).Message(); err == nil {
		t.Error("a highlight without a UUID was made")
	}
}

// A highlight goes 25015, 25014 for each hero, then 25010 kind 3 keyed by the UUID (the arrival finds the pending
// highlight by it) and its pieces: the order the client needs, the pending highlight before the transfer completes.
func TestAHighlightGoesInfoHeroesThenItsKeyedReel(t *testing.T) {
	t.Parallel()
	s := &keptSender{}
	r := testReel(2100)
	h := Highlight{UUID: testUUID, Info: Candidate{Hero: 0x02E0000000000042, ReplayID: 9}, Score: 10}
	heroes := []HeroData{{Hero: 0x02E0000000000042}, {Hero: 0x02E0000000000043}}
	if _, err := SendHighlight(s, &IDs{}, h, heroes, r); err != nil {
		t.Fatal(err)
	}
	want := []uint32{HighlightID, HighlightHeroID, HighlightHeroID, AnnouncementID}
	if len(s.ids) != len(want) || len(s.pieces) != 3 || s.order[len(s.order)-1] != "piece" {
		t.Fatalf("sent %v, %d pieces, order %v", s.ids, len(s.pieces), s.order)
	}
	if s.urgent != 0 {
		t.Fatalf("%d of the highlight's pieces are urgent", s.urgent)
	}
	for i, id := range want {
		if s.ids[i] != id {
			t.Fatalf("sent %v, want %v", s.ids, want)
		}
	}
	for _, v := range s.values[1:3] {
		if words := field(v, "+0x78", "+0x0").([]any); words[0] != testUUID[0] || words[1] != testUUID[1] {
			t.Fatalf("25014 names %v, not the highlight's UUID", words)
		}
	}
	a := s.values[3]
	if words := field(a, "+0x78", "+0x0").([]any); words[0] != testUUID[0] || words[1] != testUUID[1] {
		t.Fatalf("25010 key %v, want the UUID", words)
	}
	if a["+0x94"] != int64(KindHighlight) || a["+0x98"] != int64(9) {
		t.Fatalf("25010 kind %v id %v", a["+0x94"], a["+0x98"])
	}
	if got, err := Assemble(len(r), 3, s.pieces); err != nil || !bytes.Equal(got, r) {
		t.Fatalf("pieces do not assemble: %v", err)
	}
}

type keptSender struct {
	order  []string
	ids    []uint32
	values []jamcodec.Message
	pieces [][]byte
	urgent int // pieces that were
}

func (s *keptSender) QueueReliable(id uint32, v jamcodec.Message) {
	s.order, s.ids, s.values = append(s.order, "msg"), append(s.ids, id), append(s.values, v)
}
func (s *keptSender) QueuePiece(b []byte, urgent bool) {
	if urgent {
		s.urgent++
	}
	s.order, s.pieces = append(s.order, "piece"), append(s.pieces, b)
}

// A highlight's reel carries the hero list in its section: the u32 count, each entry in the client's HeroData coding (the
// params' HeroData, table), then the section's own fields unchanged; the size before it grows by the list. Every
// other byte is the reel's, and taking the list out again gives the reel back byte for byte. Checked on the golden kill cam
// (testdata/killcam.prp), a reel Write made.
func TestAHighlightReelsSectionCarriesTheHeroList(t *testing.T) {
	t.Parallel()
	file, err := os.ReadFile(filepath.Join("testdata", "killcam.prp"))
	if err != nil {
		t.Fatal(err)
	}
	heroes := []HeroData{{Hero: 0x02E0000000000042, Skin: 0x16C7, Intro: 0x227, Emotes: []uint32{0x21}}, {Hero: 0x02E0000000000043, Last: 1}}
	with, err := WithHeroes(file, heroes)
	if err != nil {
		t.Fatal(err)
	}
	section := le{}.u32(2).
		u64(0x02E0000000000042).u32(0x16C7).u32(0).u32(0x227).u32(0).u32(0).u32(1).u32(0x21).u32(0).
		u64(0x02E0000000000043).u32(0).u32(0).u32(0).u32(0).u32(0).u32(0).u32(1)
	at := FileHeaderSize
	if size := binary.LittleEndian.Uint32(with[at:]); int(size) != len(section)+sectionTail {
		t.Fatalf("section size %d, want %d", size, len(section)+sectionTail)
	}
	if got := with[at+4 : at+4+len(section)]; !bytes.Equal(got, section) {
		t.Fatalf("section entries\n got %s\nwant %s", hex.EncodeToString(got), hex.EncodeToString(section))
	}
	if !bytes.Equal(with[:at], file[:at]) || !bytes.Equal(with[at+4+len(section):], file[at+8:]) {
		t.Fatal("a byte outside the entry array changed")
	}
	back, err := Heroes(with)
	if err != nil || len(back) != 2 || back[0].Hero != heroes[0].Hero || back[1].Last != 1 || back[0].Emotes[0] != 0x21 {
		t.Fatalf("hero list read back %+v %v", back, err)
	}
	plain, err := WithHeroes(with, nil)
	if err != nil || !bytes.Equal(plain, file) {
		t.Fatalf("taking the list out gave %d bytes (err %v), not the reel", len(plain), err)
	}
	if _, err := WithHeroes(file, make([]HeroData, 60)); err == nil {
		t.Error("a section over the reader's bound was written")
	}
}

// The kill cam and the Play of the Game are untouched: Write still makes the golden kill cam's section, an empty entry array
// of SectionSize bytes, and a reel's hero list is empty unless WithHeroes set one.
func TestTheKillCamAndPlayOfTheGameKeepAnEmptyHeroList(t *testing.T) {
	t.Parallel()
	file, err := os.ReadFile(filepath.Join("testdata", "killcam.prp"))
	if err != nil {
		t.Fatal(err)
	}
	if size := binary.LittleEndian.Uint32(file[FileHeaderSize:]); size != SectionSize {
		t.Fatalf("the golden's section is %d bytes, want %d", size, SectionSize)
	}
	if heroes, err := Heroes(file); err != nil || len(heroes) != 0 {
		t.Fatalf("the golden kill cam holds heroes %v (%v)", heroes, err)
	}
	made, err := Write(World{Map: 1, Mode: 2, View: 3}, []Frame{{Tick: 10}, {Tick: 11}})
	if err != nil {
		t.Fatal(err)
	}
	want := le{}.u32(SectionSize).u32(0).u64(32).u64(10).u64(11).u32(1).u32(2).u32(0)
	if got := made[FileHeaderSize : FileHeaderSize+4+SectionSize]; !bytes.Equal(got, want) {
		t.Fatalf("Write's section\n got %s\nwant %s", hex.EncodeToString(got), hex.EncodeToString(want))
	}
}

// The layout of 25018, the answer to a capture request, field by field from the schema: the request's id (i32), an i32, the
// capture's UUID (two u64), then the bools +0x90 (requested) +0x91 +0x92 (unavailable) as bits of one byte. The limit's answer
// sets neither flag.
func TestACaptureAnswerEncodesToTheClientsLayout(t *testing.T) {
	t.Parallel()
	codec := loadCodec(t)
	for _, c := range []struct {
		a    Answer
		bits byte
	}{
		{Answer{Request: 7, UUID: testUUID, Requested: true}, 0b001},
		{Answer{Request: 8, Unavailable: true}, 0b100},
		{Answer{Request: 9}, 0},
	} {
		raw, err := codec.Encode(HighlightAnswerID, c.a.Message())
		if err != nil {
			t.Fatal(err)
		}
		want := le{}.u32(uint32(c.a.Request)).u32(0).u64(c.a.UUID[0]).u64(c.a.UUID[1]).raw(c.bits)
		if got := raw[2:]; !bytes.Equal(got, want) {
			t.Fatalf("25018 body\n got %s\nwant %s", hex.EncodeToString(got), hex.EncodeToString(want))
		}
	}
}
