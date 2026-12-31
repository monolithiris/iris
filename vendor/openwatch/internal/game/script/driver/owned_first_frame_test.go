// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
)

// Catches: the first owner frame of a body a client had plain frames of (a pet whose controls it now drives, Own) with a CmFD at
// or below the packet frame of the last plain chunk it got, which the client skips. The client stamps a plain chunk with the
// frame of the datagram that carried it (writes it at the chunk's +0x44, which the header read resets only for
// an owner chunk), keeps the stamp of each chunk it applies, and drops an owner chunk whose CmFD is
// not past it. A pet's script runs on the set's frames until the controls reach it: with its driver's commands behind
// the ticks the first owner frame went at the hand-over's own frame, the client skipped it, and the RIP-Tire's Attach (0233 n160,
// an owner-only state) rode in that frame alone: its client never began it (live 2026-11-15 00:54, frames 15115-15197, +0x360 0
// against Junkrat for the Attach's 83 frames).
func TestAnOwnedBodysFirstOwnerFrameGoesPastThePacketFrameOfItsLastPlainChunk(t *testing.T) {
	t.Parallel()
	b := loadFixture(t).body(t, guidname.HeroSoldier76, entityID, start)
	stream := driver.NewStream(entityID)
	full := stream.Full(&bits.Writer{}, b.Snapshot())
	stream.SentIn(full.ChunkLast, b.Frame) // the plain full went in the datagram of the script's own frame
	stream.Arrived(full.ChunkLast)
	b.Own(stream)
	if got := frames(t, b); len(got) != 0 {
		t.Fatalf("an owner frame with CmFD %d went after a plain chunk stamped %d: the client skips it", b.Frame, b.Frame)
	}
	command(b, b.Frame+1, 0)
	got := frames(t, b)
	if len(got) != 1 {
		t.Fatalf("%d owner frames after a command past the plain chunk's frame, want 1", len(got))
	}
	if r := b.Reports(); r[len(r)-1].CMFD != start+1 {
		t.Errorf("the first owner frame has CmFD %d, want %d", r[len(r)-1].CMFD, start+1)
	}
}
