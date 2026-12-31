// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
)

// The client's left axis facing -90 degrees (s16 -16384) is x = -2^-23 (0xB4000000), the DLL's v0C780005 client value at Mei's
// Ice Wall press (p110_pingrb, runs 20261103-153913/154325); the plain cos(yaw) was -4.37e-8 (0xB33BBD2E).
func TestTheLeftAxisIsTheClientsRowToTheBit(t *testing.T) {
	w := &BodyWorld{Facing: &[2]int{-16384, 0}}
	v, ok := w.axisNative(leftAxis, nil, nil)
	left, _ := v.(expr.Vec3)
	if !ok {
		t.Fatal("no left axis of the body's own")
	}
	if got := math.Float32bits(float32(left.X)); got != 0xB4000000 || left.Y != 0 || left.Z != 1 {
		t.Fatalf("left axis at yaw -16384 = %v (x bits %08X), the client's is (-2^-23, 0, 1)", left, got)
	}
	for _, yaw := range []int16{0, 1, 4096, 8192, 16384, -32768, 32767, -12345} {
		l, f := clientAxis(leftAxis, yaw), clientAxis(forwardAxis, yaw)
		a := float64(yaw) * 2 * math.Pi / 65536
		if math.Abs(f.X-math.Sin(a)) > 1e-6 || math.Abs(f.Z-math.Cos(a)) > 1e-6 || math.Abs(l.X-math.Cos(a)) > 1e-6 || math.Abs(l.Z+math.Sin(a)) > 1e-6 {
			t.Errorf("yaw %d: left %v forward %v, not the turn's rows", yaw, l, f)
		}
	}
}

// Catches: the view direction (STUConfigVarGetEntityFacingVector) as float64 sin/cos products rounded once. The client's turns
// (0, sinf(-pitch), cosf(-pitch)) by the rotation quaternion in float32 (t = q x v + w v, v + 2 q x t). MEASURED (live
// Brigitte_primary 20261115-013252, 0x1248 n68 #1724 = eye + view * 6): facing -90 degrees the client's view z is -2^-23, so the
// hit point's z was 0x3F9B9FFA against the server's 0x3F9BA000 on every flail swing.
func TestTheViewIsTheClientsQuaternionTurnToTheBit(t *testing.T) {
	v := ViewVector(-16384, 0)
	if got := [3]uint32{math.Float32bits(float32(v.X)), math.Float32bits(float32(v.Y)), math.Float32bits(float32(v.Z))}; got != [3]uint32{0xBF800000, 0x80000000, 0xB4000000} {
		t.Errorf("view at yaw -16384 = %08X, the client's is BF800000 80000000 B4000000", got)
	}
	// run under on the SSE2 sinf/cosf path: pitch, quaternion (x, y, z, w) at +0x50, view.
	for _, c := range []struct {
		pitch int16
		q     [4]uint32
		want  [3]uint32
	}{
		{0, [4]uint32{0x00000000, 0xBF3504F3, 0x00000000, 0x3F3504F3}, [3]uint32{0xBF7FFFFF, 0x80000000, 0x33800000}},
		{0, [4]uint32{0x00000000, 0x3F2E0DD0, 0x00000000, 0x3F3BB9F9}, [3]uint32{0x3F7F4510, 0x00000000, 0x3D9A9388}},
		{1200, [4]uint32{0x00000000, 0xBEA89989, 0x00000000, 0x3F71B8D6}, [3]uint32{0xBF1E24DA, 0xBDEB199B, 0x3F4727C6}},
		{8192, [4]uint32{0x00000000, 0x3F3504F3, 0x00000000, 0x3F3504F3}, [3]uint32{0x3F3504F2, 0xBF3504F3, 0x33800000}},
		{-3000, [4]uint32{0x00000000, 0x3F800000, 0x00000000, 0x38490FDB}, [3]uint32{0x38C0CD76, 0x3E913D7A, 0xBF757BDE}},
		{15059, [4]uint32{0x00000000, 0x3EE5150E, 0x00000000, 0x3F64F236}, [3]uint32{0x3DCFA524, 0xBF7DEFEC, 0x3D9B945F}},
	} {
		var q [4]float32
		for i, b := range c.q {
			q[i] = math.Float32frombits(b)
		}
		v := viewTurn(q, c.pitch)
		if got := [3]uint32{math.Float32bits(v[0]), math.Float32bits(v[1]), math.Float32bits(v[2])}; got != c.want {
			t.Errorf("pitch %d q %08X: view %08X, the client's %08X", c.pitch, c.q, got, c.want)
		}
	}
}
