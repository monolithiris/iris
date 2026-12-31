// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

func burstOf(t *testing.T, graph, pos int, set func(*runtime.State)) *burstBlock {
	t.Helper()
	g := scripttest.Graphs(t).Graph(graph)
	if g == nil {
		t.Fatalf("no graph %04X", graph)
	}
	names := scripttest.Names()
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: names})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	state := inst.NodeState(g.Node(pos))
	if set != nil {
		set(state)
	}
	return (&Combat{cfg: Config{Names: names}}).readBurst(state)
}

// Catches: a burst block read with other triggers than the data's: Scrap Gun's on its expiry alone, Hanzo's on a hit only while
// its variable #18944 is set (0x00B9 n5: (#18944 ? 1 : 0) on the three world flags).
func TestABurstBlockFiresOnTheDatasTriggers(t *testing.T) {
	t.Parallel()
	scrap := burstOf(t, 0x01C6, 29, nil)
	if scrap == nil || !scrap.Expiry || scrap.Entity || scrap.World != [3]bool{} || scrap.count != 25 {
		t.Fatalf("Scrap Gun's burst reads %+v", scrap)
	}
	if got := scrap.aim(Vec{0, 0, 60}, 7); got != (Vec{0, 0, 1}) {
		t.Fatalf("Scrap Gun's burst aims %v along a shell flying (0,0,60)", got)
	}
	arrow := burstOf(t, 0x00B9, 5, nil)
	if arrow == nil || arrow.Expiry || arrow.World != [3]bool{} {
		t.Fatalf("Hanzo's burst with #18944 unset reads %+v", arrow)
	}
	lit := burstOf(t, 0x00B9, 5, func(s *runtime.State) {
		target, ok := expr.Lvalue(data.Object{"$": "STUConfigVarDynamic", stuname.M_global: 0, stuname.M_jitPtr: 0, "m_identifier": 18944})
		if !ok {
			t.Fatal("no variable")
		}
		s.Inst.Write(target, true, 1.0)
	})
	if lit == nil || lit.World != [3]bool{true, true, true} || !lit.on(rocketHit{category: 1}) {
		t.Fatalf("Hanzo's burst with #18944 set reads %+v", lit)
	}
	if plain := burstOf(t, 0x01C6, 26, nil); plain != nil {
		t.Fatalf("the primary, which has no block, reads %+v", plain)
	}
}

// Catches: a burst's fragments flying their aim times speed alone, when the block names a share of the projectile's velocity
// (m_inheritVelocityScalar_Min..m_inheritVelocityScalar_Max, block +0x2C..+0x30): the client draws the share at the seed + 4 and adds the projectile's
// velocity times it to every fragment. The install's three blocks all name 0, so
// they keep flying aim times speed; a block given a fixed 0.5 must add half the shell's velocity.
func TestABurstsFragmentsTakeTheBlocksShareOfTheProjectilesVelocity(t *testing.T) {
	t.Parallel()
	for _, at := range [][2]int{{0x01C6, 29}, {0x00B9, 5}, {0x00B9, 114}} {
		if b := burstOf(t, at[0], at[1], nil); b == nil || b.Inherit != [2]float32{} {
			t.Fatalf("%04X n%d: the install's block reads a share %+v, the data has 0", at[0], at[1], b)
		}
	}
	shellBlock := func() *burstBlock {
		return burstOf(t, 0x01C6, 29, func(s *runtime.State) {
			n := *s.Node
			fields := data.Object{}
			for k, v := range n.Fields {
				fields[k] = v
			}
			block := data.Object{}
			for k, v := range n.Fields[stuname.M_projectileSubVolley].(data.Object) {
				block[k] = v
			}
			half := data.Object{"$": "STUConfigVarFloat", "m_value": 0.5}
			block[stuname.M_inheritVelocityScalar_Min], block[stuname.M_inheritVelocityScalar_Max] = half, half
			fields[stuname.M_projectileSubVolley] = block
			n.Fields = fields
			s.Node = &n
		})
	}
	b := shellBlock()
	if b == nil {
		t.Fatal("no block")
	}
	b.accuracy = false
	if b.direct == nil || b.direct.Amount <= 0 { // a fragment's damage is read from the hero's kit, which this bare state has not
		b.direct = &HitDef{Amount: 1}
	}
	shell := Vec{0, 0, 60}
	c := &Combat{cfg: Config{}}
	c.burst(&Rocket{Burst: b, Velocity: shell}, Vec{})
	if len(c.rockets) == 0 { // the amount names #476, unset on this bare state: one fragment
		t.Fatal("the burst fired nothing")
	}
	for i, n := range c.rockets {
		want := Vec{n.Direction[0] * n.Speed, n.Direction[1] * n.Speed, n.Direction[2]*n.Speed + 30}
		for k := range want {
			if d := n.Velocity[k] - want[k]; d > 1e-4 || d < -1e-4 {
				t.Fatalf("fragment %d flies %v, the client's aim times speed plus half the shell's (0,0,60) is %v", i, n.Velocity, want)
			}
		}
	}
}

// Catches: a burst's fragments made with no Maker, so the entity a fragment leaves where it lands (leave) was made by the
// shooter's own body: a Storm Arrow bounce from Echo's copy of Hanzo left an arrow made by Echo's parked body, not the copy.
func TestABurstsFragmentsKeepTheProjectilesMaker(t *testing.T) {
	t.Parallel()
	b := burstOf(t, 0x01C6, 29, nil)
	if b == nil {
		t.Fatal("no block")
	}
	b.accuracy = false
	if b.direct == nil || b.direct.Amount <= 0 {
		b.direct = &HitDef{Amount: 1}
	}
	c := &Combat{cfg: Config{}}
	c.burst(&Rocket{Burst: b, Body: 0x10, Maker: 0x20, Velocity: Vec{0, 0, 60}}, Vec{})
	if len(c.rockets) == 0 {
		t.Fatal("the burst fired nothing")
	}
	for i, n := range c.rockets {
		if n.Maker != 0x20 {
			t.Fatalf("fragment %d has maker %#x, the projectile's is 0x20", i, n.Maker)
		}
	}
}

// Catches (p110_hashsweep): the block's spread (STUStatescriptWeaponProjectileSubVolley +0x88) read as "m_spread", a hash the type table names m_spread,
// so the read never hit and every burst's random spread was 0. The install's three blocks leave it null; a block given 4 must
// spread its fragments by 4 ring degrees.
func TestABurstBlockReadsItsSpreadByTheNameTheDataUses(t *testing.T) {
	t.Parallel()
	b := burstOf(t, 0x01C6, 29, func(s *runtime.State) {
		n := *s.Node
		fields := data.Object{}
		for k, v := range n.Fields {
			fields[k] = v
		}
		block := data.Object{}
		for k, v := range n.Fields[stuname.M_projectileSubVolley].(data.Object) {
			block[k] = v
		}
		block["m_spread"] = data.Object{"$": "STUConfigVarFloat", "m_value": 4.0}
		fields[stuname.M_projectileSubVolley] = block
		n.Fields = fields
		s.Node = &n
	})
	if b == nil || b.Spread != 4*ringDegree {
		t.Fatalf("a block with m_spread 4 reads %+v, want spread %v", b, 4*ringDegree)
	}
	if plain := burstOf(t, 0x01C6, 29, nil); plain == nil || plain.Spread != 0 {
		t.Fatalf("the install's block (m_spread null) reads %+v", plain)
	}
}

// The burst's two indices are the client's arithmetic on the projectile's words: the
// weights' base uint16(5 * w28 + 41 * w) ^ wD8 and the volley's seed uint16(0x83 * w) ^ wD8, on chosen words.
// No present data is affected: the server takes w28 and w as 0, which makes both
// the frame, as before, and no burst block of the install draws anything from the weights' base (ranges of one value, no share
// of the velocity).
// Catches: the weights drawn at the volley's seed, or either sum kept past 16 bits.
func TestABurstsIndicesAreTheClientsArithmetic(t *testing.T) {
	t.Parallel()
	for _, v := range []struct {
		w28, w, wD8     uint16
		weights, volley uint16
	}{
		{0, 0, 1234, 1234, 1234},
		{1, 0, 0, 5, 0},
		{0, 1, 0, 41, 0x83},
		{3, 2, 0x00FF, (15 + 82) ^ 0xFF, 0x106 ^ 0xFF},
		{0x4000, 0x0800, 0xBEEF, (0x28800 & 0xFFFF) ^ 0xBEEF, (0x41800 & 0xFFFF) ^ 0xBEEF},
	} {
		weights, volley := burstSeeds(v.w28, v.w, v.wD8)
		if weights != v.weights || volley != v.volley {
			t.Errorf("words %#x, %#x, %#x: indices %#x and %#x, want %#x and %#x", v.w28, v.w, v.wD8, weights, volley, v.weights, v.volley)
		}
	}
}
