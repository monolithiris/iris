// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
)

type arrival interface{ Arrived(int) }
type sentIn interface{ SentIn(int, int) }

// apply reads the chunks into the client's body in the order they went.
func apply(t *testing.T, client *decode.ClientBody, updates ...*world.EntityUpdate) {
	t.Helper()
	for _, u := range updates {
		raw, err := u.Chunk.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.Apply(raw, u.Chunk.Len()); err != nil {
			t.Fatalf("chunk [%d..%d] does not read: %v", u.ChunkFirst, u.ChunkLast, err)
		}
	}
}

// Catches: a new body whose full frame waited for its create's acknowledgement and whose first owner frame waited for the full
// frame's: two round trips in which the owner's client had the body with no statescript and then with no values, its ultimate's
// meter blank, the cannot-use symbol or the ready glow (LIVE 2026-11-29, 95 ms: 8 of 8 respawns, 230 to 600 ms each). The full
// frame goes behind the queued create, the first owner frame at the next command past the full frame's packet frame (the client
// skips one at or below it), begun past the full frame,
// and the client has the kept charge from the two chunks with no acknowledgement between.
func TestANewBodysValuesGoACommandAfterItsCreateWithNoAcknowledgement(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	b := f.body(t, guidname.HeroSoldier76, entityID, start, func(c *driver.Config) { c.Charge = 400 })
	create := b.Created(world.NewEntityUpdate(entityID))
	full := frames(t, b)
	if len(full) != 1 || full[0].Chunk == nil || full[0].ChunkFirst != 0 {
		t.Fatalf("%d updates behind the queued create, want the full frame", len(full))
	}
	full[0].Stream.(sentIn).SentIn(full[0].ChunkLast, b.Frame) // in the datagram of the script's own frame
	if got := frames(t, b); len(got) != 0 {
		t.Fatalf("an owner frame at CmFD %d, the full frame's packet frame: the client skips it", b.Frame)
	}
	command(b, b.Frame+1, 0)
	owner := frames(t, b)
	if len(owner) != 1 || owner[0].ChunkFirst != full[0].ChunkLast+1 {
		t.Fatalf("%d owner frames a command after the full frame (first %v), want one begun past it", len(owner), owner)
	}
	client, err := f.decoder.BodyForHero(guidname.HeroSoldier76)
	if err != nil {
		t.Fatal(err)
	}
	apply(t, client, full[0], owner[0])
	if got := expr.Float(client.Vars[[2]int{0, 342}]); got != 400 {
		t.Fatalf("the client's #342e is %v after the full frame and the first owner frame, want the kept 400", client.Vars[[2]int{0, 342}])
	}
	command(b, b.Frame+1, 0)
	if got := frames(t, b); len(got) != 0 {
		t.Fatal("a second owner frame before the full frame's acknowledgement")
	}
	create.Stream.(arrival).Arrived(0)
	owner[0].Stream.(arrival).Arrived(owner[0].ChunkLast) // the datagrams' acknowledgements may come in one
	if b.Stream.BaseLast() != 0 {
		t.Fatalf("base %d from the owner frame's acknowledgement alone, want none: the client takes it after the full frame", b.Stream.BaseLast())
	}
	full[0].Stream.(arrival).Arrived(full[0].ChunkLast)
	if b.Stream.BaseLast() != owner[0].ChunkLast {
		t.Fatalf("base %d after the full frame's acknowledgement, want the owner frame's %d", b.Stream.BaseLast(), owner[0].ChunkLast)
	}
}

// Catches: a full frame acknowledged while its body's create's datagram was lost taken as the client's. The client drops what
// names an entity it lacks, yet acknowledges the datagram: the stream's deltas would go from a full frame the client never had,
// and the body would keep no values. The full frame goes again,
// numbered past every chunk, and the first owner frame after it.
func TestAFullFrameAcknowledgedBeforeItsCreateGoesAgain(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	b := f.body(t, guidname.HeroSoldier76, entityID, start, func(c *driver.Config) { c.Charge = 400 })
	create := b.Created(world.NewEntityUpdate(entityID))
	full := frames(t, b)
	full[0].Stream.(sentIn).SentIn(full[0].ChunkLast, b.Frame)
	command(b, b.Frame+1, 0)
	owner := frames(t, b)
	full[0].Stream.(arrival).Arrived(full[0].ChunkLast) // the create's datagram was lost, the full frame's came
	if b.Stream.Base() != nil {
		t.Fatal("the stream took a full frame the client read with no body")
	}
	again := frames(t, b)
	if len(again) != 1 || again[0].ChunkFirst != 0 || again[0].ChunkLast <= owner[0].ChunkLast {
		t.Fatalf("after the lost create: %d updates, want a full frame numbered past %d", len(again), owner[0].ChunkLast)
	}
	again[0].Stream.(sentIn).SentIn(again[0].ChunkLast, b.Frame+1)
	create.Stream.(arrival).Arrived(0) // the create's resend
	command(b, b.Frame+2, 0)
	next := frames(t, b)
	if len(next) != 1 || next[0].ChunkFirst != again[0].ChunkLast+1 {
		t.Fatalf("%d owner frames after the second full frame, want the first owner frame again, begun past it", len(next))
	}
	again[0].Stream.(arrival).Arrived(again[0].ChunkLast)
	owner[0].Stream.(arrival).Arrived(owner[0].ChunkLast) // late: the client dropped it (it ends below the full frame it applied)
	if b.Stream.BaseLast() != again[0].ChunkLast {
		t.Fatalf("base %d, want the second full frame %d", b.Stream.BaseLast(), again[0].ChunkLast)
	}
	client, _ := f.decoder.BodyForHero(guidname.HeroSoldier76)
	apply(t, client, again[0], next[0])
	if got := expr.Float(client.Vars[[2]int{0, 342}]); got != 400 {
		t.Fatalf("#342e %v, want 400", client.Vars[[2]int{0, 342}])
	}
}

// Catches: the first owner frame of a new body taken as applied though its full frame went again in a later datagram: the client
// stamps the resent full frame with the new datagram's packet frame and skips every owner chunk behind it whose CmFD is not past
// that, yet acknowledges the datagram. The owner frame never arrives and the first owner frame goes again past the stamp.
func TestAFirstOwnerFrameBehindAResentFullFrameGoesAgain(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	b := f.body(t, guidname.HeroSoldier76, entityID, start, func(c *driver.Config) { c.Charge = 400 })
	create := b.Created(world.NewEntityUpdate(entityID))
	full := frames(t, b)
	full[0].Stream.(sentIn).SentIn(full[0].ChunkLast, b.Frame)
	command(b, b.Frame+1, 0)
	owner := frames(t, b)
	create.Stream.(arrival).Arrived(0)
	resent := b.Frame + 3 // the full frame's datagram was lost: it goes again (Resend), stamped later
	full[0].Stream.(sentIn).SentIn(full[0].ChunkLast, resent)
	if !b.Stream.NeverArrives(owner[0].ChunkLast) {
		t.Fatal("the owner frame behind the resent full frame is still taken as on its way: the client skips it")
	}
	owner[0].Stream.(arrival).Arrived(owner[0].ChunkLast)
	full[0].Stream.(arrival).Arrived(full[0].ChunkLast)
	if b.Stream.BaseLast() != full[0].ChunkLast {
		t.Fatalf("base %d, want the full frame %d: the skipped owner frame gave the client nothing", b.Stream.BaseLast(), full[0].ChunkLast)
	}
	command(b, resent, 0)
	if got := frames(t, b); len(got) != 0 {
		t.Fatalf("an owner frame at CmFD %d, the resent full frame's stamp", resent)
	}
	command(b, resent+1, 0)
	again := frames(t, b)
	if len(again) != 1 {
		t.Fatalf("%d owner frames past the stamp, want the first owner frame again", len(again))
	}
	client, _ := f.decoder.BodyForHero(guidname.HeroSoldier76)
	apply(t, client, full[0], again[0])
	if got := expr.Float(client.Vars[[2]int{0, 342}]); got != 400 {
		t.Fatalf("#342e %v, want 400", client.Vars[[2]int{0, 342}])
	}
}

// Catches: a first owner frame taken as applied when its acknowledgement comes in the same pass as the loss of its full frame's
// datagram (server.Client.acked): it waits for the full frame (early), the full frame goes again stamped later, and the client
// skips the owner frame behind it. The full frame's acknowledgement must not take the owner frame from the early list.
func TestAFirstOwnerFrameAcknowledgedBeforeItsFullFramesResendIsSkipped(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	b := f.body(t, guidname.HeroSoldier76, entityID, start, func(c *driver.Config) { c.Charge = 400 })
	create := b.Created(world.NewEntityUpdate(entityID))
	full := frames(t, b)
	full[0].Stream.(sentIn).SentIn(full[0].ChunkLast, b.Frame)
	command(b, b.Frame+1, 0)
	owner := frames(t, b)
	create.Stream.(arrival).Arrived(0)
	owner[0].Stream.(arrival).Arrived(owner[0].ChunkLast) // the full frame's datagram was lost in the same pass: it goes again
	if b.Stream.BaseLast() != 0 {
		t.Fatalf("base %d from the owner frame's acknowledgement alone", b.Stream.BaseLast())
	}
	resent := b.Frame + 3
	full[0].Stream.(sentIn).SentIn(full[0].ChunkLast, resent)
	full[0].Stream.(arrival).Arrived(full[0].ChunkLast)
	if b.Stream.BaseLast() != full[0].ChunkLast {
		t.Fatalf("base %d, want the full frame %d: the client skipped the owner frame behind its resend", b.Stream.BaseLast(), full[0].ChunkLast)
	}
	if _, early := b.Stream.Unacked(); early != 0 {
		t.Fatalf("%d acknowledgements still wait for an earlier chunk", early)
	}
	command(b, resent+1, 0)
	again := frames(t, b)
	if len(again) != 1 {
		t.Fatalf("%d owner frames past the stamp, want the first owner frame again", len(again))
	}
	client, _ := f.decoder.BodyForHero(guidname.HeroSoldier76)
	apply(t, client, full[0], again[0])
	if got := expr.Float(client.Vars[[2]int{0, 342}]); got != 400 {
		t.Fatalf("#342e %v, want 400", client.Vars[[2]int{0, 342}])
	}
}

// Catches: a script whose create the caller does not hook (a controller, a camera: AssumeCreated) sent the new body's order: its
// first owner frame goes only after its full frame's acknowledgement, and its chunks keep the stream's own hooks.
func TestAnAssumedCreateKeepsTheFullFramesAcknowledgementFirst(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	b := f.body(t, guidname.HeroSoldier76, entityID, start)
	b.AssumeCreated()
	full := frames(t, b)
	if len(full) != 1 || full[0].Stream != b.Stream {
		t.Fatalf("%d updates, want the full frame on the stream's own hook", len(full))
	}
	full[0].Stream.(sentIn).SentIn(full[0].ChunkLast, b.Frame)
	command(b, b.Frame+1, 0)
	if got := frames(t, b); len(got) != 0 {
		t.Fatal("an owner frame before the full frame's acknowledgement")
	}
	full[0].Stream.(arrival).Arrived(full[0].ChunkLast)
	command(b, b.Frame+1, 0)
	owner := frames(t, b)
	if len(owner) != 1 || owner[0].Stream != b.Stream {
		t.Fatalf("%d owner frames after the full frame's acknowledgement, want one on the stream's own hook", len(owner))
	}
}

// Catches: an owner chunk acknowledged while its body's create was not taken as applied. The client had no entity for it (the
// create's datagram came before its own and was lost), so it never arrives.
func TestAChunkAcknowledgedBeforeItsCreateNeverArrives(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	b := f.body(t, guidname.HeroSoldier76, entityID, start)
	b.Created(world.NewEntityUpdate(entityID))
	full := frames(t, b)
	full[0].Stream.(sentIn).SentIn(full[0].ChunkLast, b.Frame)
	command(b, b.Frame+1, 0)
	owner := frames(t, b)
	full[0].Stream.(arrival).Arrived(full[0].ChunkLast)
	owner[0].Stream.(arrival).Arrived(owner[0].ChunkLast)
	if !b.Stream.NeverArrives(owner[0].ChunkLast) || !b.Stream.NeverArrives(full[0].ChunkLast) {
		t.Fatal("a chunk acknowledged before its body's create is taken as on its way or applied")
	}
	if b.Stream.BaseLast() != 0 || b.Stream.Confirmed() != 0 {
		t.Fatalf("base %d, confirmed %d: the client had no body", b.Stream.BaseLast(), b.Stream.Confirmed())
	}
}

// Catches: a create that never arrives making its full frame go again forever. Each full frame acknowledged before the create
// makes another (the client had no body), and the chunks of the one before are let go of; a create that fits no datagram stops
// the full frame and every frame after it.
func TestAFullFrameWithNoCreateKeepsNoOldChunksAndStopsWithADroppedCreate(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	b := f.body(t, guidname.HeroSoldier76, entityID, start)
	create := b.Created(world.NewEntityUpdate(entityID))
	var full []*world.EntityUpdate
	for i := 0; i < 20; i++ {
		full = frames(t, b)
		if len(full) != 1 || full[0].ChunkFirst != 0 {
			t.Fatalf("round %d: %d updates, want a full frame", i, len(full))
		}
		full[0].Stream.(sentIn).SentIn(full[0].ChunkLast, b.Frame)
		command(b, b.Frame+1, 0)
		owner := frames(t, b)
		full[0].Stream.(arrival).Arrived(full[0].ChunkLast) // the create's datagram was lost again
		owner[0].Stream.(arrival).Arrived(owner[0].ChunkLast)
		if pending, early := b.Stream.Unacked(); pending > 2 || early != 0 {
			t.Fatalf("round %d: %d chunks kept, %d acknowledgements waiting, want at most this round's two", i, pending, early)
		}
	}
	full = frames(t, b)
	create.Stream.(interface{ Dropped(int) }).Dropped(0)
	if full[0].Resend {
		t.Fatal("the full frame of a dropped create still goes again when its datagram is lost")
	}
	for i := 0; i < 10; i++ {
		if i == 5 {
			full[0].Stream.(arrival).Arrived(full[0].ChunkLast)
		}
		command(b, b.Frame+1, 0)
		if got := frames(t, b); len(got) != 0 {
			t.Fatalf("%d updates after the create was dropped", len(got))
		}
	}
	if pending, _ := b.Stream.Unacked(); pending > 1 {
		t.Fatalf("%d chunks kept after the create was dropped", pending)
	}
}

// Catches: an owner delta built from a full frame the client will never apply: dropped (it fits no datagram) or acknowledged
// before the body's create (lost).
func TestFromIsNoneOnceTheFullFrameIsLost(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	for _, lose := range []string{"dropped", "acknowledged before the create"} {
		b := f.body(t, guidname.HeroSoldier76, entityID, start)
		b.Created(world.NewEntityUpdate(entityID))
		full := frames(t, b)
		if b.Stream.From() == nil {
			t.Fatal("no snapshot to go from behind the queued full frame")
		}
		if lose == "dropped" {
			full[0].Stream.(interface{ Dropped(int) }).Dropped(full[0].ChunkLast)
		} else {
			full[0].Stream.(arrival).Arrived(full[0].ChunkLast)
		}
		if b.Stream.From() != nil {
			t.Fatalf("a full frame %s: From still gives its snapshot", lose)
		}
	}
}
