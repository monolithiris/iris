// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

// shotForms are the shot entities a record list holds: the definition of each create, the creates named by a shot record on the
// shooter's body (ch2), and whether a create's entity got a statescript chunk.
type shotForms struct {
	defs    map[uint32]uint64
	bodyCh2 int
	chunked map[uint32]bool
}

func formsOf(updates []*world.EntityUpdate, body uint32) shotForms {
	f := shotForms{defs: map[uint32]uint64{}, chunked: map[uint32]bool{}}
	for _, u := range updates {
		switch {
		case u.Op == world.OpCreate && u.Build != nil:
			if r, err := u.Build(0); err == nil && r != nil {
				f.defs[u.Entity] = r.Definition
			}
		case u.Entity == body && u.Ch2 != nil:
			f.bodyCh2++
		}
		if u.Chunk != nil {
			f.chunked[u.Entity] = true
		}
	}
	return f
}

func (f shotForms) count(def uint64) (n int, chunked int) {
	for e, d := range f.defs {
		if d == def {
			n++
			if f.chunked[e] {
				chunked++
			}
		}
	}
	return n, chunked
}

// TestTheShootersReelsHoldHisShotsAsTheOtherPlayersClientDoes: his client predicts his Helix Rocket and his Biotic Field's
// canister, so it is sent his confirmed copies and the field on his canister, which a replay world (no prediction) never flies
// (measured 2026-11-12: the rocket and canister stood still, the field stood on the canister). His reels take what the other
// player's client is sent instead (projectiles/reels.go): one stand-in rocket named by a shot record on his body, the field where
// it landed with its statescript and its place in a movement block, and none of his confirmed copies; his client is sent what
// it was before.
func TestTheShootersReelsHoldHisShotsAsTheOtherPlayersClientDoes(t *testing.T) {
	t.Parallel()
	a, ps := ackedDeathmatch(t, nil)
	start := soldierShots(t, a, ps)
	shooter, other := ps[0], ps[1]
	views := func(p *Player) []*world.EntityUpdate { return a.m.reels.Records(p.reelKey(), start, a.m.tick) }
	mine, theirs := formsOf(views(shooter), shooter.body), formsOf(views(other), shooter.body)
	for _, f := range []struct {
		name string
		got  shotForms
	}{{"the shooter's reels", mine}, {"the other player's reels", theirs}} {
		rockets, _ := f.got.count(helixRocket)
		fields, live := f.got.count(guidname.EntityField)
		canisters, _ := f.got.count(fieldCanister)
		if rockets != 1 || f.got.bodyCh2 != 1 || fields != 1 || live != 1 || canisters != 0 {
			t.Errorf("%s: %d rockets, %d shot records on the shooter's body, %d fields (%d with a statescript), %d canisters; want 1, 1, 1 (1), 0",
				f.name, rockets, f.got.bodyCh2, fields, live, canisters)
		}
	}
	// the shooter's client: his own confirmed copies (rocket and canister), the field on his canister, no stand-in
	client := formsOf(a.boxes[shooter].entities, shooter.body)
	if n, _ := client.count(helixRocket); n != 1 {
		t.Errorf("the shooter's client was sent %d rocket creates, want his one confirmed copy", n)
	}
	if n, _ := client.count(fieldCanister); n != 1 {
		t.Errorf("the shooter's client was sent %d canister creates, want his one confirmed copy", n)
	}
	for e := range client.defs {
		if _, inReels := mine.defs[e]; inReels && (client.defs[e] == helixRocket || client.defs[e] == fieldCanister) {
			t.Errorf("the shooter's confirmed copy %08X is in his reels", e)
		}
	}
	// a reel cut from his views (his Play of the Game, his kill cam as the killer) holds the rocket and the record that flies it
	data, err := a.m.cutReel(shooter, shooter.entity, start, a.m.tick, nil)
	if err != nil || len(data) == 0 {
		t.Fatalf("a cut of the shooter's views: %v", err)
	}
	r, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	var rocket, named, placed bool
	for _, fr := range r.Frames {
		for _, e := range fr.Records {
			rocket = rocket || e.Op == world.OpCreate && e.Create != nil && e.Create.Definition == helixRocket
			named = named || e.Entity == shooter.body && e.Ch2 != nil
			// the field is placed by its movement component: a create with the transform alone stood it at the map's origin
			placed = placed || e.Op == world.OpCreate && e.Create != nil && e.Create.Definition == guidname.EntityField && e.Create.Movement != nil
		}
	}
	if !rocket || !named || !placed {
		t.Errorf("a cut of the shooter's views: the rocket %v, a shot record on his body %v, the field placed by a movement block %v", rocket, named, placed)
	}
}
