// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// translocatorState is Sombra's Translocator volley (graph 0C19 node 7: speed 25, gravity motion 20, muzzle STUStatescriptWeaponVolleyLaunchBasic
// with m_verticalOffset = 0.1 * min(1, #9573 or 1)).
func translocatorState(t *testing.T) *runtime.State {
	t.Helper()
	g := scripttest.Graphs(t).Graph(0x0C19)
	if g == nil {
		t.Fatal("no graph 0C19")
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	return inst.NodeState(g.Node(7))
}

// Catches: the launch model's y offset (m_verticalOffset) added only for ring volleys. The client's spawn context adds the
// model's +0x08 to every model's direction and normalizes it, so a level Translocator throw leaves at
// (0.1, 1) normalized: y 0.0995. Without lifted the beacon left level (y 0).
func TestATranslocatorThrowLeavesAboveTheAimByItsLaunchOffset(t *testing.T) {
	t.Parallel()
	state := translocatorState(t)
	c := &Combat{cfg: Config{Names: scripttest.Names()}}
	rays := c.shotRays(state, Vec{-1, 0, 0}, 1, 0)
	want := 0.1 / math.Sqrt(1.01)
	if len(rays) != 1 || math.Abs(rays[0][1]-want) > 1e-6 || math.Abs(rays[0][0]+1/math.Sqrt(1.01)) > 1e-6 {
		t.Fatalf("rays %v, want (-%.6f, %.6f, 0)", rays, 1/math.Sqrt(1.01), want)
	}
}

// Catches: the server's beacon arc under the client's copy. The client copy of a level throw on Workshop Expanse (batch
// 20261101-012024-sb5_tl_flat, entxf of A00C0000) starts at y 1.403 and still flies at y 0.914 0.37 s (23 ticks) later; the
// server beacon (no lift) was on the floor by then. Flown by the server's own step (plan/settle) from the client's first
// sample, the lifted throw is within 5 cm of the copy's last sample; the level one is 0.9 m under it.
func TestATranslocatorBeaconFliesTheClientCopysArc(t *testing.T) {
	t.Parallel()
	state := translocatorState(t)
	flight := ReadFlight(state)
	if flight.Speed != 25 || flight.G(0) != 20 {
		t.Fatalf("flight speed %v gravity %v, want 25 and 20", flight.Speed, flight.G(0))
	}
	c := &Combat{cfg: Config{Names: scripttest.Names()}}
	ray := c.shotRays(state, Vec{-1, 0, 0}, 1, 0)[0]
	r := &Rocket{Position: Vec{22.051, 1.403, 0.48}, Velocity: Vec{ray[0] * 25, ray[1] * 25, ray[2] * 25}, Flight: flight, Left: 999}
	for range 23 {
		r.settle(r.plan())
	}
	if got := r.Position[1]; math.Abs(got-0.914) > 0.05 {
		t.Errorf("beacon y after 23 ticks %.3f, want the client copy's 0.914 +-0.05", got)
	}
}

// The census of the volleys whose launch model has a y offset (m_verticalOffset), logged with what lifted changes for them: every
// such volley's projectiles (or rays) leave above the aim. A ring muzzle had it before (ringPattern); the others are new.
func TestLaunchOffsetCensus(t *testing.T) {
	t.Parallel()
	graphs := scripttest.Graphs(t)
	n := 0
	for i := range 0x4000 {
		g := graphs.Graph(i)
		if g == nil {
			continue
		}
		for _, node := range g.Nodes {
			if node == nil {
				continue
			}
			muzzle, _ := node.Field(stuname.M_projectileLaunch).(data.Object)
			if muzzle == nil || muzzle[launchYOffset] == nil {
				continue
			}
			n++
			entity, _ := node.Field("m_projectileEntity").(data.Object)
			t.Logf("graph %04X n%d model %v lift %v speed %v motions %v entity %v", i, node.Pos, muzzle["$"], muzzle[launchYOffset],
				node.Field("m_projectileSpeed"), node.Field("m_projectileMotions") != nil, entity["m_entityDef"])
		}
	}
	if n == 0 {
		t.Fatal("no volley with a launch offset; the Translocator (0C19 n7) has one")
	}
}

func TestProjectileGravitySettingScalesTheFlight(t *testing.T) {
	t.Parallel()
	state := translocatorState(t)
	for _, setting := range []float64{0.25, 0, 2} {
		state.Inst.Comp.Set(projectileGravitySetting, setting)
		if got, want := ReadFlight(state).G(0), 20*setting; got != want {
			t.Errorf("projectile gravity factor %g gives %g, want %g", setting, got, want)
		}
	}
}
