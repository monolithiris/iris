// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

// Catches: a kill cam whose window starts after the other bodies' full statescript frames. The replay world applies a chunk
// only when first <= applied + 1 (script/driver/stream.go), so without a full chunk in the reel's first frame every later delta
// of those bodies is skipped and they run no script in the replay (OPEN.md kc3 item 4). The first frame
// must create every entity a later frame names and give each body it holds a full chunk (first 0) numbered so that the window's
// deltas apply after it; the reel stays within the reader's frame buffer.
func TestAKillCamReelOpensWithAFullFrameOfEveryBody(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	a, ps := deathmatchBench(t, 3, func(d *Deps) { d.Messages = codec })
	acked := map[*Player]int{}
	a.onTick = func() { // every client acknowledges what it is sent, so the other bodies' creates arrive and their chunks go
		for _, p := range ps {
			a.m.RemoteMovements(p)
			box := a.boxes[p]
			for ; acked[p] < len(box.entities); acked[p]++ {
				if u := box.entities[acked[p]]; u.Stream != nil {
					if ar, ok := u.Stream.(interface{ Arrived(int) }); ok {
						ar.Arrived(u.ChunkLast)
					}
				}
			}
		}
	}
	a.run(10) // the window (5 s) starts seconds after every full frame went out
	viewer := ps[0]
	data, err := a.m.KillCam(viewer, viewer.body, 5, codec)
	if err != nil || data == nil {
		t.Fatalf("no reel: %v", err)
	}
	got, err := servertest.ReadReelWith(data, codec)
	if err != nil {
		t.Fatal(err)
	}
	created := map[uint32]bool{}
	applied := map[uint32]int{} // the replay world's last applied chunk per entity
	for _, e := range got.Frames[0].Records {
		if e.Op == world.OpCreate {
			created[e.Entity] = true
		}
		if c := e.Chunk; c != nil && c.First == 0 {
			if !created[e.Entity] {
				t.Errorf("entity %08X: a full chunk before its create", e.Entity)
			}
			applied[e.Entity] = int(c.Span)
		}
	}
	bodies := 0
	for _, p := range ps[1:] {
		if _, ok := applied[p.body]; ok {
			bodies++
		} else {
			t.Errorf("%s's body %08X: no full chunk in the first frame", p.Name(), p.body)
		}
	}
	took, skipped := 0, 0
	for _, f := range got.Frames[1:] {
		for _, e := range f.Records {
			if e.Op == world.OpCreate {
				created[e.Entity] = true
			}
			if !created[e.Entity] && e.Op != world.OpCreate {
				t.Errorf("tick %d: entity %08X is named before any create", f.Tick, e.Entity)
				created[e.Entity] = true
			}
			c := e.Chunk
			if c == nil {
				continue
			}
			last := int(c.First + c.Span)
			if c.First == 0 {
				applied[e.Entity] = last
				continue
			}
			have, ok := applied[e.Entity]
			if ok && int(c.First) <= have+1 && last > have {
				applied[e.Entity] = last
				took++
			} else if !ok || last > have {
				skipped++
				t.Errorf("tick %d: entity %08X's chunk %d..%d is skipped (applied %d, %v)", f.Tick, e.Entity, c.First, last, have, ok)
			}
		}
	}
	if len(data) > len(got.Frames)*(reel.MaxPayload+reel.FrameHeaderSize)+reel.FileHeaderSize+4+reel.SectionSize {
		t.Errorf("a reel of %d bytes", len(data))
	}
	t.Logf("%d frames, %d bytes; first frame %d records, %d bodies with a full chunk; later deltas applied %d, skipped %d",
		len(got.Frames), len(data), len(got.Frames[0].Records), bodies, took, skipped)
}
