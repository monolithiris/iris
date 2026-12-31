// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package projectiles

import (
	"bytes"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
)

// Catches: a player's shot that ends on a body, whose copies hold their hits (the visual's m_delayCollisionEffectsBasedOnLatency, Soldier's Helix 0x03CE,
// Zarya's grenade 0x03DB, Sticky Bombs 0x2CBA among them), finishing with no body named: drops a held hit no state
// names, so the shooter never sees the hit's look. A projectile that does not hold its hits (Tracer's Pulse Bomb) names none.
func TestAFinishNamesTheBodyForCopiesThatHoldTheirHits(t *testing.T) {
	t.Parallel()
	const body = 0x80000123
	p := New(Config{Names: &expr.Names{}, Graphs: scripttest.Graphs(t)})
	at := Vec{1, 2, 3}
	for _, c := range []struct {
		definition uint64
		struck     []uint32
	}{
		{guidname.EntityTankShell, []uint32{body}},
		{guidname.EntityStickyBomb, []uint32{body}},
		{0x0400000000000000, nil},
	} {
		shot := &Shot{Definition: c.definition, HasHit: true, Hit: at, Struck: body}
		got, _ := p.finishing(shot, 50, false).Bytes()
		want, _ := Finish(uint32(50+p.t.TurnAhead), at, 0, p.flags(), c.struck).Bytes()
		if !bytes.Equal(got, want) {
			t.Fatalf("definition %X finishes %x, want %x", c.definition, got, want)
		}
	}
}

// Catches: a player's plain projectile (no explosion: Mei's icicle) that lands ending with a count of 1, one more impact than its
// copy played, so the client played a second one at the hit.
func TestAPlayersPlainShotEndsWithNoImpactCount(t *testing.T) {
	t.Parallel()
	p := New(Config{Names: &expr.Names{}, Graphs: scripttest.Graphs(t)})
	at := Vec{1, 2, 3}
	got, _ := p.finishing(&Shot{HasHit: true, Plain: true, Hit: at}, 50, true).Bytes()
	want, _ := Finish(uint32(50+p.t.TurnAhead), at, 0, p.flags(), nil).Bytes()
	if !bytes.Equal(got, want) {
		t.Fatalf("a plain shot that landed finishes %x, want %x", got, want)
	}
	got, _ = p.finishing(&Shot{HasHit: true, Hit: at}, 50, true).Bytes()
	want, _ = Finish(uint32(50+ReleaseAhead), at, 1, p.flags(), nil).Bytes()
	if !bytes.Equal(got, want) {
		t.Fatalf("a rocket that landed finishes %x, want %x", got, want)
	}
}

// Catches (s154, user: a Zenyatta bot's orbs explode where they hit): a server shot (a hero or training bot's) with no explosion
// that ends on a body finishing with a count of 1, one more impact than the watching clients' copies played, so
// Orb of Destruction 0x0236 burst twice on the body. It still names the body; one that holds an explosion keeps its count.
func TestAServerShotsPlainHitEndsWithNoImpactCount(t *testing.T) {
	t.Parallel()
	const body = 0x80000123
	p := New(Config{Names: &expr.Names{}, Graphs: scripttest.Graphs(t)})
	at := Vec{1, 2, 3}
	for _, c := range []struct {
		plain bool
		count uint32
	}{{true, 0}, {false, 1}} {
		shot := &Shot{Server: true, Definition: guidname.EntityOrbOfDestruction, HasHit: true, Plain: c.plain, Hit: at, Struck: body}
		got, _ := p.finishing(shot, 50, false).Bytes()
		want, _ := Finish(uint32(50+p.t.TurnAhead), at, c.count, p.flags(), []uint32{body}).Bytes()
		if !bytes.Equal(got, want) {
			t.Errorf("a server shot (plain %v) that met a body finishes %x, want %x (count %d)", c.plain, got, want, c.count)
		}
	}
}

// Catches: a player's shot whose visual holds only its entity hit (m_delayTargetEffectBasedOnLatency, +0xFF: Junkrat's frag
// 0x0385, Sigma's spheres 0x32B4 and 0x2D35) finishing on a body with no body named. The client holds that hit by its kind's flag
// and plays it only for a state naming the body, so the shooter never saw it.
func TestAFinishNamesTheBodyForCopiesThatHoldOnlyTheirEntityHits(t *testing.T) {
	t.Parallel()
	const body = 0x80000123
	p := New(Config{Names: &expr.Names{}, Graphs: scripttest.Graphs(t)})
	at := Vec{1, 2, 3}
	for _, d := range []uint64{0x0400000000000385, 0x04000000000032B4, 0x0400000000002D35} {
		if p.HoldsHits(d) {
			t.Fatalf("definition %X holds every hit; this test is for the entity hit's own flag", d)
		}
		if !p.holdsHit(d, true) {
			t.Fatalf("definition %X does not hold its entity hit", d)
		}
		shot := &Shot{Definition: d, HasHit: true, Hit: at, Struck: body}
		got, _ := p.finishing(shot, 50, false).Bytes()
		want, _ := Finish(uint32(50+p.t.TurnAhead), at, 0, p.flags(), []uint32{body}).Bytes()
		if !bytes.Equal(got, want) {
			t.Fatalf("definition %X finishes %x, want %x", d, got, want)
		}
	}
}

// Catches: a shot whose flight ran out and that rests as its entity's look (Sigma's spheres) ending with a destroy that carries no
// state, so the owner's copy never played its held expire. The stock expiry
// finishes the state with its expiry byte, which also takes the finish's own impact away.
func TestAnExpiredShotThatRestsFinishesWithTheExpiryByte(t *testing.T) {
	t.Parallel()
	p := New(Config{Names: &expr.Names{}, Graphs: scripttest.Graphs(t)})
	at := Vec{1, 2, 3}
	shot := &Shot{Definition: 0x04000000000032B4}
	if got := p.finishing(shot, 50, false); got != nil {
		t.Fatalf("a shot that neither hit nor ran out finishes %v", got)
	}
	p.Rests(shot, at)
	p.Expired(shot, at)
	got, _ := p.finishing(shot, 50, false).Bytes()
	flags := p.flags()
	want, _ := Finish(uint32(50+p.t.TurnAhead), at, 0, [2]bool{true, flags[1]}, nil).Bytes()
	if !bytes.Equal(got, want) {
		t.Fatalf("an expired resting shot finishes %x, want %x", got, want)
	}
}

// Catches: a resting shot that ran out (Orisa's Halt! orb 0x0CCC stops at its range and stays for its graphs) finishing at the
// place of its stop when its entity's graph moved it after (StuckMoved -> holdCopy): its end comes with the entity (Drop), and the
// copies stood at the entity's place by then.
func TestAnExpiredRestingShotFinishesWhereItsEntityStands(t *testing.T) {
	t.Parallel()
	p := New(Config{Names: &expr.Names{}, Graphs: scripttest.Graphs(t)})
	stop, moved := Vec{1, 2, 3}, Vec{4, 5, 6}
	shot := &Shot{Definition: 0x0400000000000CCC}
	p.Rests(shot, stop)
	p.Expired(shot, stop)
	p.StuckMoved(shot, moved, 40)
	got, _ := p.finishing(shot, 50, false).Bytes()
	flags := p.flags()
	want, _ := Finish(uint32(50+p.t.TurnAhead), moved, 0, [2]bool{true, flags[1]}, nil).Bytes()
	if !bytes.Equal(got, want) {
		t.Fatalf("an expired resting shot moved by its entity finishes %x, want %x (at %v)", got, want, moved)
	}
}
