// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// ledgeWorld is a hook world with a ledge finder that turns the aim to a fixed direction, keeping what it was asked and the
// rays cast.
type ledgeWorld struct {
	hookWorld
	aim   expr.Vec3
	ledge expr.Vec3
	found bool
	asked []nodes.LedgeQuery
	rays  []nodes.RayQuery
}

func (w *ledgeWorld) LedgeAim(_, _ expr.Vec3, q nodes.LedgeQuery) (expr.Vec3, expr.Vec3, bool) {
	w.asked = append(w.asked, q)
	return w.aim, w.ledge, w.found
}

// An assisted throw writes the finder's ledge point (its fourth output, the candidate's +0x20) to m_out_HangPos and the unit way
// to it from the throw's start to m_out_ToLedgeHangDir, as the client's begin does; the pull of graph 0x5A moves to
// that point when the throw was assisted. An unassisted throw writes both as zero. dc3: before, an assisted begin left the
// point alone, so the server's pull had no target where the client caught the ledge and mantled (live flag 0x20).
func TestTheAssistedHookWritesTheLedgePointAndWay(t *testing.T) {
	t.Parallel()
	const hookAssisted, ledgeWay, ledgePoint = 1221, 1219, 1220
	ledge := expr.Vec3{X: 3, Y: 4.5, Z: 9}
	for _, c := range []struct {
		name   string
		assist float64
		found  bool
	}{
		{"assist on, ledge found", 1, true},
		{"assist on, no ledge", 1, false},
		{"assist off", 0, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := &ledgeWorld{aim: expr.Vec3{X: 0.6, Z: 0.8}, ledge: ledge, found: c.found}
			_, inst := hookRig(t, w, `, "m_findLedgeOverrideMaxDistance": `+floatVar(22)+`, "m_findLedgeAngleDegrees": `+floatVar(c.assist)+
				`, "m_out_HasLedge": `+dynamicVar(hookAssisted)+`, "m_out_ToLedgeHangDir": `+dynamicVar(ledgeWay)+
				`, "m_out_HangPos": `+dynamicVar(ledgePoint))
			if len(w.rays) == 0 {
				t.Fatal("the hook cast no ray")
			}
			want, wantWay := expr.Vec3{}, expr.Vec3{}
			if c.assist > 0 && c.found {
				start := w.rays[0].Origin
				v := expr.Vec3{X: ledge.X - start.X, Y: ledge.Y - start.Y, Z: ledge.Z - start.Z}
				s := math.Sqrt(v.X*v.X + v.Y*v.Y + v.Z*v.Z)
				want, wantWay = ledge, expr.Vec3{X: v.X / s, Y: v.Y / s, Z: v.Z / s}
			}
			point, ok := varOf(inst, ledgePoint).(expr.Vec3)
			if !ok || point != want {
				t.Errorf("ledge point %#v, want %v", varOf(inst, ledgePoint), want)
			}
			way, ok := varOf(inst, ledgeWay).(expr.Vec3)
			if !ok || math.Abs(way.X-wantWay.X) > 1e-6 || math.Abs(way.Y-wantWay.Y) > 1e-6 || math.Abs(way.Z-wantWay.Z) > 1e-6 {
				t.Errorf("ledge way %#v, want %v", varOf(inst, ledgeWay), wantWay)
			}
		})
	}
}

func (w *ledgeWorld) CastRay(q nodes.RayQuery) nodes.RayResult {
	w.rays = append(w.rays, q)
	return w.hookWorld.CastRay(q)
}

// The hook's begin asks the ledge finder only when the assist amount (m_findLedgeAngleDegrees, the player's grapple setting) is above zero,
// with the cone (the amount in degrees) and the range m_findLedgeOverrideMaxDistance, and casts along the aim it answers over that range, writing
// the throw assisted; a throw the finder does not turn keeps the view and the length. After commit
// ab904ec2 (its TestTheHookTurnsToTheLedgeTheFinderGivesWhenAssisted).
func TestTheHookTurnsToTheLedgeTheFinderGivesWhenAssisted(t *testing.T) {
	t.Parallel()
	const hookAssisted = 1221
	aim := expr.Vec3{X: 0.6, Z: 0.8}
	for _, c := range []struct {
		name   string
		assist float64
		found  bool
		turned bool
		length float64
	}{
		{"assist off", 0, true, false, 20},
		{"assist on, ledge found", 1, true, true, 22},
		{"assist on, no ledge", 1, false, false, 20},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := &ledgeWorld{aim: aim, found: c.found}
			_, inst := hookRig(t, w, `, "m_findLedgeOverrideMaxDistance": `+floatVar(22)+`, "m_findLedgeAngleDegrees": `+floatVar(c.assist)+
				`, "m_out_HasLedge": `+dynamicVar(hookAssisted))
			if c.assist == 0 && len(w.asked) != 0 {
				t.Fatalf("the finder was asked with the assist off: %v", w.asked)
			}
			if c.assist > 0 {
				if len(w.asked) != 1 {
					t.Fatalf("the finder was asked %d times, want 1", len(w.asked))
				}
				if got, want := w.asked[0].Angle, c.assist*math.Pi/180; math.Abs(got-want) > 1e-9 {
					t.Errorf("cone %v, want %v", got, want)
				}
				if w.asked[0].Range != 22 {
					t.Errorf("range %v, want 22", w.asked[0].Range)
				}
			}
			if len(w.rays) == 0 {
				t.Fatal("the hook cast no ray")
			}
			q := w.rays[0]
			d := expr.Vec3{X: q.End.X - q.Origin.X, Y: q.End.Y - q.Origin.Y, Z: q.End.Z - q.Origin.Z}
			length := math.Sqrt(d.X*d.X + d.Y*d.Y + d.Z*d.Z)
			if math.Abs(length-c.length) > 1e-3 {
				t.Errorf("ray length %v, want %v", length, c.length)
			}
			turned := math.Abs(d.X/length-aim.X) < 1e-4 && math.Abs(d.Z/length-aim.Z) < 1e-4
			if turned != c.turned {
				t.Errorf("ray along %v: turned %v, want %v", d, turned, c.turned)
			}
			if v := varOf(inst, hookAssisted); v != c.turned {
				t.Errorf("assisted %#v, want %v", v, c.turned)
			}
		})
	}
}
