// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package replays

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	"openwatch/internal/bits"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/world"
)

// keyEvery is the recorder's snapshot spacing: a snapshot frame every 63 ticks and as the first frame.
const keyEvery = 63

// reelFile is a reel file of ticks frames from tick 1000, written by reel.Write, with every keyEvery-th frame marked a
// snapshot as the match recorder marks them. Frame k holds entities(k) entity records, each a small Statescript chunk.
func reelFile(t testing.TB, ticks int, entities func(k int) int) []byte {
	t.Helper()
	frames := make([]reel.Frame, ticks)
	for k := range frames {
		frames[k].Tick = uint32(1000 + k)
		for e := range entities(k) {
			chunk := &bits.Writer{}
			chunk.Bits(uint64(k), 7)
			frames[k].Records = append(frames[k].Records, &world.EntityUpdate{Entity: 0x100 + uint32(e), Chunk: chunk})
		}
	}
	file, err := reel.Write(reel.World{Map: 0x080000000000066D, Mode: 0x0230000000000017}, frames)
	if err != nil {
		t.Fatal(err)
	}
	// mark the snapshots in the frame records' number field (bit 31)
	pos := reel.FileHeaderSize + 4 + reel.SectionSize
	for k := 0; pos < len(file); k++ {
		if k%keyEvery == 0 {
			binary.LittleEndian.PutUint32(file[pos:], binary.LittleEndian.Uint32(file[pos:])|reel.Snapshot)
		}
		pos += reel.FrameHeaderSize + int(binary.LittleEndian.Uint32(file[pos+8:]))
	}
	return file
}

// heroSelect is a recording whose first two snapshots hold only the map (2 records) and whose players come at tick 150.
func heroSelect(k int) int {
	if k < 150 {
		return 2
	}
	return 5
}

// writeReel writes a reel file to a new file in dir and returns its path.
func writeReel(t testing.TB, dir string, file []byte) string {
	t.Helper()
	f, err := os.CreateTemp(dir, "recording-*.reel")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(file); err != nil {
		t.Fatal(err)
	}
	return f.Name()
}

// match is the entry of a match of these players (each on team 1) that ended at end.
func match(id uint64, end time.Time, players ...uint64) Entry {
	e := Entry{Match: [2]uint64{id, id << 8}, Map: 0x080000000000066D, Mode: 0x0230000000000017, Instance: 1,
		Start: end.Add(-3 * time.Minute), End: end, Seconds: 180, Winner: 1}
	for _, p := range players {
		e.Players = append(e.Players, Player{Account: p, Name: "Player", Team: 1})
	}
	return e
}

// fileMatch files a small reel as the replay of e.
func fileMatch(t testing.TB, s *Store, e Entry) Entry {
	t.Helper()
	src := writeReel(t, filepath.Dir(s.Dir()), reelFile(t, 70, func(int) int { return 1 }))
	stored, _, err := s.File(e, src, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

func openStore(t testing.TB, maxBytes int64) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "replays"), maxBytes, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
