// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package messages_test

import (
	"encoding/hex"
	"encoding/json"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/jamcodec"
	"openwatch/internal/testutil"
)

type channelCase struct {
	Lead     int        `json:"lead"`
	Reliable [][]any    `json:"reliable"`
	Unrel    []string   `json:"unreliable"`
	Bits     int        `json:"bits"`
	Hex      string     `json:"hex"`
	ReadRel  [][2]int64 `json:"read_reliable"`
	ReadUn   []uint32   `json:"read_unreliable"`
	End      int        `json:"end"`
}

type vectors struct {
	Messages []struct {
		ID  uint32 `json:"id"`
		Hex string `json:"hex"`
	} `json:"messages"`
	Channels []channelCase `json:"channels"`
}

func load(t *testing.T) (*messages.Codec, vectors) {
	t.Helper()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	testutil.LoadJSONNumbers(t, "gamewire", &v)
	return codec, v
}

// Each message the vectors hold, with every field at its default, encodes to the vectors' bytes: the protocol index, the
// message index and the fields. The vectors were made by an implementation, the retired Python server, so a pass holds
// Codec.Empty and Codec.Encode to that implementation's output and says nothing of the client.
// Catches: a message whose bytes are not the other implementation's.
// Oracle: gamewire.json of ow-private-server@0ce61e97d6, made by the Python server it has since removed (docs/MERGE-LEDGER.md).
func TestEveryEmptyMessageEncodesLikeTheVectors(t *testing.T) {
	codec, v := load(t)
	if len(v.Messages) < 192 {
		t.Fatalf("only %d messages in the vectors", len(v.Messages))
	}
	for _, m := range v.Messages {
		empty, err := codec.Empty(m.ID)
		if err != nil {
			t.Fatalf("message %d: %v", m.ID, err)
		}
		got, err := codec.Encode(m.ID, empty)
		if err != nil {
			t.Fatalf("message %d: %v", m.ID, err)
		}
		if hex.EncodeToString(got) != m.Hex {
			t.Errorf("message %d encodes to %x, the vectors have %s", m.ID, got, m.Hex)
		}
	}
	t.Logf("%d messages encoded as the vectors have them", len(v.Messages))
}

// WriteChannel writes the vectors' reliable and unreliable messages, after their 0 to 9 leading bits, with the bits and
// bytes the vectors hold; ReadChannel reads the vectors' bytes back to the same sequence numbers and message ids and
// stops at the same bit. The messages are whole-byte (TailBits 0), as the vectors were made. The vectors were made by an
// implementation, the retired Python server, so a pass holds the channel to that implementation's output and says
// nothing of the client.
// Catches: a datagram whose message channel the client would misread.
// Oracle: the channels of the same gamewire.json.
func TestTheChannelIsWrittenAndReadLikeTheVectors(t *testing.T) {
	codec, v := load(t)
	if len(v.Channels) < 60 {
		t.Fatalf("only %d channels in the vectors", len(v.Channels))
	}
	var messagesWritten int
	for i, c := range v.Channels {
		var reliable []messages.Reliable
		for _, r := range c.Reliable {
			if len(r) != 2 {
				t.Fatalf("case %d: a reliable message of the vectors is not a sequence number and bytes: %v", i, r)
			}
			seq, isNumber := r[0].(json.Number)
			text, isText := r[1].(string)
			if !isNumber || !isText {
				t.Fatalf("case %d: a reliable message of the vectors is not a sequence number and bytes: %v", i, r)
			}
			n, err := seq.Int64()
			if err != nil {
				t.Fatalf("case %d: %v", i, err)
			}
			body, err := hex.DecodeString(text)
			if err != nil {
				t.Fatalf("case %d: %v", i, err)
			}
			reliable = append(reliable, messages.Reliable{Seq: uint32(n), Message: body})
		}
		var unreliable [][]byte
		for _, text := range c.Unrel {
			body, err := hex.DecodeString(text)
			if err != nil {
				t.Fatalf("case %d: %v", i, err)
			}
			unreliable = append(unreliable, body)
		}
		w := &bits.Writer{}
		w.Bits(0, c.Lead)
		if err := messages.WriteChannel(w, reliable, unreliable); err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		data, err := w.Bytes()
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if w.Len() != c.Bits || hex.EncodeToString(data) != c.Hex {
			t.Errorf("case %d: wrote %d bits %x, the vectors have %d bits %s", i, w.Len(), data, c.Bits, c.Hex)
		}
		messagesWritten += len(reliable) + len(unreliable)

		vectorBytes, err := hex.DecodeString(c.Hex)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		r := bits.NewReader(vectorBytes)
		r.Bits(c.Lead)
		gotRel, gotUn, err := codec.ReadChannel(r)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if len(gotRel) != len(c.ReadRel) || len(gotUn) != len(c.ReadUn) {
			t.Fatalf("case %d: read %d+%d messages, the vectors %d+%d", i, len(gotRel), len(gotUn), len(c.ReadRel), len(c.ReadUn))
		}
		for k, m := range gotRel {
			if int64(m.Seq) != c.ReadRel[k][0] || int64(m.ID) != c.ReadRel[k][1] {
				t.Errorf("case %d reliable %d = %d/%d, the vectors have %d/%d", i, k, m.Seq, m.ID, c.ReadRel[k][0], c.ReadRel[k][1])
			}
		}
		for k, m := range gotUn {
			if m.ID != c.ReadUn[k] {
				t.Errorf("case %d unreliable %d = %d, the vectors have %d", i, k, m.ID, c.ReadUn[k])
			}
		}
		// The vectors' reader (the retired Python server) went on at the byte after the last message; the client goes on at
		// the bit after its last bit, inside the last byte when the message ends in bools (a real datagram proves it:
		// TestTheInputRecordStartsAtTheBitAfterAMessageEndingInBools), so the reader may end up to 7 bits before the vectors.
		if r.Pos() > c.End || r.Pos() < c.End-7 {
			t.Errorf("case %d: the reader ends at bit %d, the vectors at %d", i, r.Pos(), c.End)
		}
	}
	t.Logf("%d channels (%d messages) written and read back as the vectors have them", len(v.Channels), messagesWritten)
}

// A real client datagram (autotest 20261030-200323, 20:04:40.802, Soldier: 76 on spawn): reliable 21603 (no fields) and
// 21604 hero options {+0x78 list (u32 count 0), +0x90 bool, +0x91 bool}, then the input record. 21604 is 34 bits of
// fields and ends inside its last byte (0x6f: bools 1, 1); the client's writer goes on at the next bit, so the record
// starts at bit 146. Read to the byte (bit 152), the record's length was 1140850690 bits and the record was refused.
// Catches: the channel reader rounding the last message up to a byte; 21604 read to the wrong layout.
func TestTheInputRecordStartsAtTheBitAfterAMessageEndingInBools(t *testing.T) {
	codec, _ := load(t)
	payload, err := hex.DecodeString("05180d00000001030e0000000104000000006f05000088020010403b00001800000000000000401480040010")
	if err != nil {
		t.Fatal(err)
	}
	r := bits.NewReader(payload)
	rel, un, err := codec.ReadChannel(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(rel) != 2 || len(un) != 0 || rel[0].ID != messages.HeroOptionsID-1 || rel[1].ID != messages.HeroOptionsID {
		t.Fatalf("read %d reliable (%v) and %d unreliable messages, want 21603 and 21604", len(rel), rel, len(un))
	}
	if list := jamcodec.ListAt(rel[1].Value, "+0x78"); len(list) != 0 {
		t.Errorf("21604 holds %d options, the datagram 0", len(list))
	}
	if r.Pos() != 146 {
		t.Fatalf("the channel ends at bit %d, the datagram's record starts at bit 146", r.Pos())
	}
	input, err := commands.Read(r)
	if err != nil {
		t.Fatalf("the record is refused: %v", err)
	}
	if len(input) == 0 {
		t.Fatal("no commands in the record")
	}
	t.Logf("%d commands from frame %d, %d bits left", len(input), input[0].Frame, r.Left())
}

// 21604 with an option (Lúcio, an option identifier, a value) and its two bools, written as the server's WriteChannel
// writes a message ending in bools (TailBits 2), then the real datagram's input record: the reader takes the option back
// and starts the record at the bit the writer left it at.
// Catches: the reader and the writer disagreeing on where a channel ending in bools stops.
func TestHeroOptionsFollowedByAnInputRecordReadBack(t *testing.T) {
	codec, _ := load(t)
	value, err := codec.Empty(messages.HeroOptionsID)
	if err != nil {
		t.Fatal(err)
	}
	value["+0x78"] = []any{jamcodec.Message{"+0x0": uint64(guidname.HeroLucio), "+0x8": uint64(0x01C0000000002501), "+0x10": uint64(1)}}
	value["+0x90"], value["+0x91"] = true, false
	body, err := codec.Encode(messages.HeroOptionsID, value)
	if err != nil {
		t.Fatal(err)
	}
	if tail := codec.TailBits(messages.HeroOptionsID); tail != 2 {
		t.Fatalf("21604's tail is %d bits, its schema ends in 2 bools", tail)
	}
	real, _ := hex.DecodeString("05180d00000001030e0000000104000000006f05000088020010403b00001800000000000000401480040010")
	src := bits.NewReader(real)
	src.Seek(146)
	w := &bits.Writer{}
	if err := messages.WriteChannel(w, []messages.Reliable{{Seq: 7, Message: body, TailBits: 2}}, nil); err != nil {
		t.Fatal(err)
	}
	start := w.Len()
	for src.Left() > 0 {
		w.Bit(src.Bit())
	}
	data, err := w.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	r := bits.NewReader(data)
	rel, _, err := codec.ReadChannel(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(rel) != 1 || len(jamcodec.ListAt(rel[0].Value, "+0x78")) != 1 {
		t.Fatalf("read %v, want one 21604 with one option", rel)
	}
	if r.Pos() != start {
		t.Fatalf("the channel ends at bit %d, the writer put the record at %d", r.Pos(), start)
	}
	if input, err := commands.Read(r); err != nil || len(input) == 0 {
		t.Fatalf("the record after 21604: %d commands, %v", len(input), err)
	}
}
