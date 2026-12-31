// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// poolWorld holds the one pool a HealthPool state began, as the body's world does, and what it has left.
type poolWorld struct {
	runtime.BaseWorld
	left  float64
	began int
	ended int
	pool  nodes.Pool
}

func (w *poolWorld) BeginPool(_ *runtime.State, p nodes.Pool) { w.began++; w.pool = p }
func (w *poolWorld) EndPool(*runtime.State)                   { w.ended++ }
func (w *poolWorld) PoolNow(*runtime.State) (float64, uint64, bool) {
	return w.left, 1, w.began > w.ended
}

// A temporary HealthPool state ends when its pool is spent. Doomfist's shield 0x0DF3, Sigma's Kinetic Grasp shield 0x1D03
// and Brigitte's Rally armour 0x12C1 have nothing else that ends it: the empty part stayed on the body and its glow effect
// with it (ba2, user: effects on targets do not vanish). A pool that is not temporary (a hero's own) stays at zero.
// Catches: a spent temporary pool whose state is still on, or one that ends while the pool holds something.
func TestASpentTemporaryHealthPoolEnds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		temporary int
		spentEnds bool
	}{{"temporary", 1, true}, {"not temporary", 0, false}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := &poolWorld{left: 30}
			c, inst := rigOn(t, w, []int{0},
				node(0, 0, "STUStatescriptStateHealthPool", `, "m_healthType": 2, "m_amount": `+floatVar(30)+`, "m_transient": `+boolVar(tc.temporary)))
			inst.State(0).Begin(0)
			for f := 1; f <= 20; f++ {
				c.RunFrame(f, nil)
			}
			if !inst.State(0).Active || w.began != 1 {
				t.Fatalf("the pool did not begin or ended while it held 30 (active %v, began %d)", inst.State(0).Active, w.began)
			}
			w.left = 0
			for f := 21; f <= 40; f++ {
				c.RunFrame(f, nil)
			}
			if got := !inst.State(0).Active; got != tc.spentEnds {
				t.Fatalf("spent pool: state ended %v, want %v", got, tc.spentEnds)
			}
			if tc.spentEnds && w.ended != 1 {
				t.Fatalf("EndPool called %d times, want 1", w.ended)
			}
		})
	}
}

// A HealthPool state's four flags are read each into the pool byte of its name: 0x0DF3 n0 names m_transient 1 and
// m_recoverable 0, 0x12F n187 m_recoverable 1 and m_isIntrinsic 0; a state that sets none has an entity's own pool's.
// Catches: m_recoverable or m_actAsUnrecoverable left unread, m_isIntrinsic taken for the recoverable byte.
func TestAHealthPoolStateGivesItsFlags(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		fields string
		want   world.PoolFlags
	}{
		{"0x0DF3 n0", `, "m_transient": ` + boolVar(1) + `, "m_recoverable": ` + boolVar(0), world.PoolFlags{Transient: true, Intrinsic: true}},
		{"0x12F n187", `, "m_recoverable": ` + boolVar(1) + `, "m_isIntrinsic": ` + boolVar(0), world.PoolFlags{Recoverable: true}},
		{"acting", `, "m_actAsUnrecoverable": ` + boolVar(1), world.PoolFlags{Recoverable: true, ActAsUnrecoverable: true, Intrinsic: true}},
		{"none", ``, world.OwnPool},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := &poolWorld{left: 30}
			_, inst := rigOn(t, w, []int{0},
				node(0, 0, "STUStatescriptStateHealthPool", `, "m_healthType": 2, "m_amount": `+floatVar(30)+tc.fields))
			inst.State(0).Begin(0)
			if w.began != 1 {
				t.Fatal("the pool did not begin")
			}
			if got := w.pool.Flags(); got != tc.want {
				t.Fatalf("flags = %+v, want %+v", got, tc.want)
			}
		})
	}
}
