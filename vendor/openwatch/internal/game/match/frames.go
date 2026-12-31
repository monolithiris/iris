// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "openwatch/internal/game/props"

// nodeFramePose is the pose of a node of an object: the object's pose with the node's frame (translation scaled by the object's scale, then turned
// by the object) composed after it; the object's own pose when there is no node frame.
func nodeFramePose(at [3]float64, rotation props.Quat, scale [3]float64, frame props.Frame, has bool) ([3]float64, props.Quat, bool) {
	if !has {
		return at, rotation, true
	}
	t := [3]float64{float64(frame.T[0]) * scale[0], float64(frame.T[1]) * scale[1], float64(frame.T[2]) * scale[2]}
	turned := rotateVec(rotation, t)
	return [3]float64{at[0] + turned[0], at[1] + turned[1], at[2] + turned[2]}, mulQuat(rotation, frame.Q), true
}

// rotateVec turns v by the unit quaternion q (x y z w).
func rotateVec(q props.Quat, v [3]float64) [3]float64 {
	x, y, z, w := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
	cx, cy, cz := y*v[2]-z*v[1], z*v[0]-x*v[2], x*v[1]-y*v[0]
	dx, dy, dz := y*cz-z*cy, z*cx-x*cz, x*cy-y*cx
	return [3]float64{v[0] + 2*(w*cx+dx), v[1] + 2*(w*cy+dy), v[2] + 2*(w*cz+dz)}
}

// mulQuat is a then b: the rotation that turns by b and then by a (x y z w).
func mulQuat(a, b props.Quat) props.Quat {
	ax, ay, az, aw := float64(a[0]), float64(a[1]), float64(a[2]), float64(a[3])
	bx, by, bz, bw := float64(b[0]), float64(b[1]), float64(b[2]), float64(b[3])
	return props.Quat{
		float32(aw*bx + ax*bw + ay*bz - az*by),
		float32(aw*by - ax*bz + ay*bw + az*bx),
		float32(aw*bz + ax*by - ay*bx + az*bw),
		float32(aw*bw - ax*bx - ay*by - az*bz),
	}
}
