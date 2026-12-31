// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package replays

// Streaming a stored replay to the replay viewer (VIEW on a Replays row):
//
// - VIEW requests <51804 root for region K128 +0x8> + K128 +0x30 + "manifest.json". The base path needs a '/'
// separator, and the viewer reads the replay instance ID from the folder "<id +0 as 16 hex>-<id +8 as 16 hex>"
// (StreamPath).
// - manifest.json is version 1 JSON with strict numeric types: floats ("time", "end", keyframe "t") must carry a
// decimal point, and u32 fields must be non-negative integers. Its "header" mirrors the reel file's 0xA9-byte header
// with instance_id matching the folder ID.
// - Only channel 1 is loaded; its chunks are sorted by "time", identified by hex SHA-256 "hash", and fetched from
// the manifest folder + hash. Each chunk is one zstd frame of raw reel frame records (no file header or section).
// Each keyframe {t, o} marks a seek point at byte offset o inside the decompressed chunk.
// - Streamed frames must carry strictly increasing frame numbers (renumber) so the viewer queues operations separately.
// - The stream begins at the first snapshot that contains a player body (firstPlayerKeyframe).

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The reel file's layout as reel.Write makes it (internal/game/reel/file.go): a FileHeaderSize header, the section when
// flag 0x02 is set ([u32 length][length bytes]), then frame records [u32 number | bit 31 snapshot][u32 tick][u32 payload
// length][u32 records][f32 seconds since the previous frame] and the payload.
const (
	fileHeaderSize   = 0xa9
	frameHeaderSize  = 20
	flagSection      = 0x02
	snapshotBit      = 1 << 31
	maxFramePayload  = 0x40000 - frameHeaderSize
	zstdBlockMost    = 128 << 10
	ChunkSeconds     = 10 // the match time one chunk holds at least; a chunk always starts at a snapshot
	ClientBuild      = 104319
	manifestFileName = "manifest.json"
)

// Stream is a replay as the viewer streams it: the manifest and its chunks by name (the hex SHA-256 of each).
type Stream struct {
	Manifest []byte
	Chunks   map[string][]byte
}

// Bytes is what the stream holds.
func (s *Stream) Bytes() int {
	n := len(s.Manifest)
	for _, c := range s.Chunks {
		n += len(c)
	}
	return n
}

// StreamPath is the base path VIEW asks for (K128 +0x30): "r/<id +0 as 16 hex>-<id +8 as 16 hex>/".
func StreamPath(match [2]uint64) string { return fmt.Sprintf("r/%016x-%016x/", match[0], match[1]) }

// ParseStreamPath splits a request path "/r/<a>-<b>/<name>" into the replay's match and the file name; false for any other
// path.
func ParseStreamPath(p string) (match [2]uint64, name string, ok bool) {
	rest, found := strings.CutPrefix(strings.TrimLeft(p, "/"), "r/")
	if !found {
		return match, "", false
	}
	folder, name, found := strings.Cut(rest, "/")
	if !found || name == "" || strings.Contains(name, "/") {
		return match, "", false
	}
	a, b, found := strings.Cut(folder, "-")
	if !found || len(a) != 16 || len(b) != 16 {
		return match, "", false
	}
	var err error
	if match[0], err = strconv.ParseUint(a, 16, 64); err != nil {
		return match, "", false
	}
	if match[1], err = strconv.ParseUint(b, 16, 64); err != nil {
		return match, "", false
	}
	return match, name, true
}

// frame is one frame record of a reel file; its payload is the file's own bytes.
type frame struct {
	number   uint32 // without the snapshot bit
	snapshot bool
	tick     uint32
	records  uint32
	step     float32
	payload  []byte
}

func (f frame) size() int { return frameHeaderSize + len(f.payload) }

func (f frame) appendTo(out []byte) []byte {
	number := f.number &^ snapshotBit
	if f.snapshot {
		number |= snapshotBit
	}
	out = binary.LittleEndian.AppendUint32(out, number)
	out = binary.LittleEndian.AppendUint32(out, f.tick)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(f.payload)))
	out = binary.LittleEndian.AppendUint32(out, f.records)
	out = binary.LittleEndian.AppendUint32(out, math.Float32bits(f.step))
	return append(out, f.payload...)
}

// readReel splits a reel file into its header and frames.
func readReel(file []byte) (header []byte, frames []frame, err error) {
	if len(file) < fileHeaderSize || !bytes.Equal(file[:3], []byte("prp")) || file[3] != 9 {
		return nil, nil, errors.New("not a reel file of version 9")
	}
	if file[0x48]&0x01 != 0 {
		return nil, nil, errors.New("a compressed reel body, which the server never writes")
	}
	pos := fileHeaderSize
	if file[0x48]&flagSection != 0 {
		if len(file)-pos < 4 {
			return nil, nil, errors.New("the reel's section is cut short")
		}
		n := int(binary.LittleEndian.Uint32(file[pos:]))
		if n > len(file)-pos-4 {
			return nil, nil, errors.New("the reel's section is longer than the file")
		}
		pos += 4 + n
	}
	for pos < len(file) {
		if len(file)-pos < frameHeaderSize {
			return nil, nil, fmt.Errorf("frame %d: %d bytes left, under a frame header", len(frames)+1, len(file)-pos)
		}
		h := file[pos : pos+frameHeaderSize]
		number := binary.LittleEndian.Uint32(h)
		n := int(binary.LittleEndian.Uint32(h[8:]))
		if n > maxFramePayload || n > len(file)-pos-frameHeaderSize {
			return nil, nil, fmt.Errorf("frame %d: a payload of %d bytes", len(frames)+1, n)
		}
		start := pos + frameHeaderSize
		frames = append(frames, frame{number: number &^ snapshotBit, snapshot: number&snapshotBit != 0,
			tick: binary.LittleEndian.Uint32(h[4:]), records: binary.LittleEndian.Uint32(h[12:]),
			step: math.Float32frombits(binary.LittleEndian.Uint32(h[16:])), payload: file[start : start+n : start+n]})
		pos = start + n
	}
	if len(frames) == 0 || !frames[0].snapshot {
		return nil, nil, errors.New("a reel that does not start with a snapshot")
	}
	return file[:fileHeaderSize], frames, nil
}

// firstPlayerKeyframe is the index of the first snapshot that holds more entity records than the recording's first one: a
// recording starts in the hero select, its first snapshot holding the mode and the map's objects, and a player's records come
// with its body. INFERRED that the count rises with the first body in this server's recordings as in the ones it was
// measured on; 0 when it never rises.
func firstPlayerKeyframe(frames []frame) int {
	base := -1
	for k, f := range frames {
		if !f.snapshot {
			continue
		}
		if base < 0 {
			base = int(f.records)
			continue
		}
		if int(f.records) > base {
			return k
		}
	}
	return 0
}

// renumber gives every streamed frame its own increasing number, 1, 2, ...; the snapshot bit and the tick stay.
func renumber(frames []frame) []frame {
	out := make([]frame, len(frames))
	for k, f := range frames {
		f.number = uint32(k + 1)
		out[k] = f
	}
	return out
}

type chunk struct {
	frames    []frame
	time, end float64
	offset    int64        // where the chunk starts in the whole frame stream
	keyframes [][2]float64 // {t, byte offset in the chunk}
	data      []byte       // the zstd frame as served
	name      string       // lower hex SHA-256 of data
}

// BuildStream turns a reel file into the manifest and chunks of the replay of match. The stream starts at the first
// snapshot that holds a player, its time at 0; each chunk starts at a snapshot and holds at least ChunkSeconds.
func BuildStream(file []byte, match [2]uint64) (*Stream, error) {
	header, frames, err := readReel(file)
	if err != nil {
		return nil, err
	}
	chunks := cutChunks(renumber(frames[firstPlayerKeyframe(frames):]), ChunkSeconds)
	out := &Stream{Chunks: map[string][]byte{}}
	for _, c := range chunks {
		out.Chunks[c.name] = c.data
	}
	out.Manifest = manifest(header, match, chunks)
	return out, nil
}

// cutChunks groups the frames into chunks of at least seconds of match time, each starting at a snapshot.
func cutChunks(frames []frame, seconds float64) []*chunk {
	var chunks []*chunk
	var cur *chunk
	t, offset, in := 0.0, int64(0), 0
	for _, f := range frames {
		if cur == nil || f.snapshot && t-cur.time >= seconds {
			if cur != nil {
				cur.end = t
			}
			cur = &chunk{time: t, offset: offset}
			chunks = append(chunks, cur)
			in = 0
		}
		if f.snapshot {
			cur.keyframes = append(cur.keyframes, [2]float64{t, float64(in)})
		}
		cur.frames = append(cur.frames, f)
		in += f.size()
		offset += int64(f.size())
		t += float64(f.step)
	}
	cur.end = t
	for _, c := range chunks {
		body := make([]byte, 0, int(c.endOffset()))
		for _, f := range c.frames {
			body = f.appendTo(body)
		}
		c.data = zstdRaw(body)
		sum := sha256.Sum256(c.data)
		c.name = hex.EncodeToString(sum[:])
		c.frames = nil
	}
	return chunks
}

func (c *chunk) endOffset() int64 {
	n := int64(0)
	for _, f := range c.frames {
		n += int64(f.size())
	}
	return n
}

// zstdRaw is data as one zstd frame of raw blocks (RFC 8878: magic, a frame header with a 4-byte content size and a single
// segment, blocks of at most 128 KiB, the last one marked): zstd framing without compression, which the client's
// decompressor reads like any other frame.
func zstdRaw(data []byte) []byte {
	out := make([]byte, 0, len(data)+9+3*(len(data)/zstdBlockMost+1))
	out = append(out, 0x28, 0xB5, 0x2F, 0xFD, 2<<6|1<<5)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(data)))
	if len(data) == 0 {
		return append(out, 1, 0, 0)
	}
	for pos := 0; pos < len(data); pos += zstdBlockMost {
		end := min(pos+zstdBlockMost, len(data))
		head := uint32(end-pos) << 3 // block type 0: raw
		if end == len(data) {
			head |= 1
		}
		out = append(out, byte(head), byte(head>>8), byte(head>>16))
		out = append(out, data[pos:end]...)
	}
	return out
}

// unzstdRaw reads a frame zstdRaw wrote.
func unzstdRaw(frame []byte) ([]byte, error) {
	if len(frame) < 9 || binary.LittleEndian.Uint32(frame) != 0xFD2FB528 || frame[4] != 2<<6|1<<5 {
		return nil, errors.New("not a raw-block zstd frame")
	}
	size := int(binary.LittleEndian.Uint32(frame[5:]))
	out := make([]byte, 0, size)
	for pos := 9; ; {
		if len(frame)-pos < 3 {
			return nil, errors.New("a zstd block header is cut short")
		}
		head := uint32(frame[pos]) | uint32(frame[pos+1])<<8 | uint32(frame[pos+2])<<16
		n, last := int(head>>3), head&1 != 0
		if head>>1&3 != 0 || n > len(frame)-pos-3 {
			return nil, errors.New("not a raw zstd block")
		}
		out = append(out, frame[pos+3:pos+3+n]...)
		pos += 3 + n
		if last {
			if pos != len(frame) || len(out) != size {
				return nil, errors.New("a zstd frame whose size does not add up")
			}
			return out, nil
		}
	}
}

// manifest writes manifest.json version 1 directly so floats always keep a decimal point. The header clears the
// section flag (chunks carry no section) and fills ClientBuild when the file header has 0.
func manifest(header []byte, match [2]uint64, chunks []*chunk) []byte {
	u32 := func(off int) uint32 { return binary.LittleEndian.Uint32(header[off:]) }
	low := func(off int) uint32 { return uint32(binary.LittleEndian.Uint64(header[off:])) }
	build := u32(4)
	if build == 0 {
		build = ClientBuild
	}
	var b bytes.Buffer
	b.WriteString(`{"version":1,"epoch":1,"final":true,"paused":false,"desc_hi":0,"desc_lo":0,"header":{`)
	fmt.Fprintf(&b, `"magic":%d,"build":%d,"map":%d,"mode":%d,"param":%d,"flags":%d,"tickMS":%d,"stepMS":%d,`,
		u32(0), build, low(0x08), low(0x10), low(0x18), header[0x48]&^flagSection, u32(0x20), u32(0x24))
	fmt.Fprintf(&b, `"team0_color":%d,"team1_color":%d,`, low(0x28), low(0x30))
	fmt.Fprintf(&b, `"instance_id":{"seq_hi":%d,"seq_lo":%d,"src_hi":%d,"src_lo":%d}`,
		uint32(match[0]>>32), uint32(match[0]), uint32(match[1]>>32), uint32(match[1]))
	if key := header[0x49 : 0x49+32]; !bytes.Equal(key, make([]byte, 32)) {
		fmt.Fprintf(&b, `,"signature":"%s"`, hex.EncodeToString(key))
	}
	b.WriteString(`},"channels":[{"channel":1,"chunks":[`)
	for k, c := range chunks {
		if k > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"offset":%d,"time":%s,"end":%s,"size":%d,"hash":"%s","keyframes":[`,
			c.offset, jsonFloat(c.time), jsonFloat(c.end), len(c.data), c.name)
		for i, kf := range c.keyframes {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `{"t":%s,"o":%d}`, jsonFloat(kf[0]), uint32(kf[1]))
		}
		b.WriteString(`]}`)
	}
	b.WriteString(`]}]}`)
	return b.Bytes()
}

// jsonFloat is a float literal with a decimal point: "12.0", never "12".
func jsonFloat(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return s
}
