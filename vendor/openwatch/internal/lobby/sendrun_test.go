// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/content"
	"openwatch/internal/jamcipher"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamframe"
	"openwatch/internal/jamgroups"
	"openwatch/internal/jamhandshake"
	"openwatch/internal/testutil"
)

func TestSendRunUsesEachClientsWireAndLeavesFullQueueAlone(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(testutil.DataDir(t), "schemas_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := jamcodec.Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{Schemas: schemas}
	const crc, id = jamgroups.CustomGames, 23316
	client := func(wire byte) (*Session, *jamframe.Reader) {
		key := make([]byte, jamcipher.KeySize)
		key[0] = wire
		tx, err := jamcipher.New(key)
		if err != nil {
			t.Fatal(err)
		}
		rx, err := jamcipher.New(key)
		if err != nil {
			t.Fatal(err)
		}
		session := &Session{
			Server: server, channel: &jamhandshake.Channel{Tx: tx},
			out: newOutbox(), wireOf: map[uint32]int{crc: int(wire)},
		}
		return session, jamframe.NewReader(rx)
	}
	first, readerA := client(3)
	second, readerB := client(70)
	full, readerC := client(42)
	full.out.frames = make([][]byte, maxQueuedFrames-runReserveFrames)
	values := []content.Message{
		{"+0x1C8": uint64(3), "+0x1D1": true},
		{"+0x1C8": uint64(4), "+0x1D1": true},
	}
	if skipped := server.SendRun([]*Session{first, full, second}, crc, id, values); skipped != 1 {
		t.Fatalf("%d sessions skipped, want 1", skipped)
	}
	full.out.frames = full.out.single[:0]
	if skipped := server.SendRun([]*Session{full}, crc, id, values); skipped != 0 {
		t.Fatalf("%d sessions skipped after draining, want 0", skipped)
	}
	for _, c := range []struct {
		session *Session
		reader  *jamframe.Reader
		wire    byte
	}{{first, readerA, 3}, {second, readerB, 70}, {full, readerC, 42}} {
		if n, _ := c.session.out.waiting(); n != len(values) {
			t.Fatalf("wire %d: got %d queued frames", c.wire, n)
		}
		for _, expected := range values {
			encoded, _ := c.session.out.next()
			frames := c.reader.Feed(encoded)
			if len(frames) != 1 || len(frames[0]) == 0 || frames[0][0] != c.wire {
				t.Fatalf("wire %d: wrong frame %x", c.wire, frames)
			}
			msgID, body, err := schemas.Split(crc, frames[0])
			if err != nil || msgID != id {
				t.Fatalf("wire %d: message %d: %v", c.wire, msgID, err)
			}
			got, err := schemas.Decode(crc, id, body, true)
			if err != nil || got["+0x1C8"] != expected["+0x1C8"] {
				t.Fatalf("wire %d: got %v: %v", c.wire, got, err)
			}
			c.session.out.written()
		}
	}
}
