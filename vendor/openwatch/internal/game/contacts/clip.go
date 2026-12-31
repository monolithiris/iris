// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

// The velocity left after the move.

const (
	clipParallel    float32 = 0.998782039
	clipQPTolerance float32 = 3.04617416e-08
)

// ClipVelocity is the requested velocity without what goes into the contact planes: one plane v - n min(0, v.n);
// up to eight: each plane alone, then each pair; zero when none leaves the others alone.
func ClipVelocity(v V3, planes []Plane) V3 {
	count := len(planes)
	if count <= 0 {
		return v
	}
	if count == 1 {
		n := planes[0].Normal
		return sub(v, scale(n, minps(dot(n, v), 0)))
	}
	if count > 8 { // Unverified: not traced in full; the QP alone
		return clipQP(v, planes)
	}
	result, zero := clipIterative(v, planes)
	if zero && v != (V3{}) {
		return clipQP(v, planes)
	}
	return result
}

// clipQP is projected Gauss-Seidel on the velocity, at most 64 passes.
func clipQP(v V3, planes []Plane) V3 {
	tolerance := float32(dot(v, v) * clipQPTolerance)
	impulses := make([]float32, len(planes))
	out := v
	for pass := 0; pass < 64; pass++ {
		var worst float32
		for i, p := range planes {
			old := impulses[i]
			next := maxps(old-dot(p.Normal, out), 0)
			impulses[i] = next
			delta := next - old
			out = add(scale(p.Normal, delta), out)
			worst = maxps(worst, float32(delta*delta))
		}
		if worst < tolerance {
			break
		}
	}
	return out
}

// othersLeaveAlone reports whether no plane but the ones skipped is pushed into by w.
func othersLeaveAlone(planes []Plane, w V3, skip ...int) bool {
next:
	for j, p := range planes {
		for _, s := range skip {
			if j == s {
				continue next
			}
		}
		if dot(p.Normal, w) < 0 {
			return false
		}
	}
	return true
}

// clipIterative is: the velocity and whether it came out as the zero vector.
func clipIterative(v V3, planes []Plane) (V3, bool) {
	if float64(dot(v, v)) < tiny {
		return v, false
	}
	u := normalize(v)
	moved := false
	count := len(planes)
	for i := 0; i < count; i++ {
		n := planes[i].Normal
		if dot(n, u) < 0 {
			moved = true
			w := sub(v, scale(n, dot(v, n)))
			if othersLeaveAlone(planes, w, i) {
				return w, false
			}
		}
	}
	if !moved {
		return v, false
	}
	for i := 0; i < count-1; i++ {
		ni := planes[i].Normal
		di := dot(v, ni)
		if di >= 0 {
			continue
		}
		for j := i + 1; j < count; j++ {
			nj := planes[j].Normal
			dj := dot(v, nj)
			if dj >= 0 {
				continue
			}
			c := dot(ni, nj)
			c2 := float32(c * c)
			if c2 > clipParallel {
				continue
			}
			inverse := 1.0 / (1.0 - c2)
			a := float32(float32(c*dj)-di) * inverse
			b := float32(float32(c*di)-dj) * inverse
			if a < 0 || b < 0 {
				continue
			}
			w := add(add(scale(ni, a), v), scale(nj, b))
			if othersLeaveAlone(planes, w, i, j) {
				return w, false
			}
		}
	}
	return V3{}, true
}
