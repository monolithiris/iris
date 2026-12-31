// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "math"

// AimBallisticDefaultGravity is the weapon-graph fallback at.
const AimBallisticDefaultGravity = float32(9.8)

// AimBallisticPoint predicts the target at the first positive flight time,
// solves the lower arc and removes the launch direction offset. The weapon
// adds that offset when it fires. See and.
func AimBallisticPoint(target, muzzle, velocity AimVec, speed, gravity, offset float32) (AimVec, bool) {
	delta := aimSub(target, muzzle)
	x, y, z := float64(delta[0]), float64(delta[1]), float64(delta[2])
	distance := math.Sqrt(x*x + y*y + z*z)
	if distance <= 0.004 || speed <= 0 {
		return AimVec{}, false
	}
	g := float64(gravity)
	speedSquared := float64(speed) * float64(speed)
	if velocity != (AimVec{}) {
		vx, vy, vz := float64(velocity[0]), float64(velocity[1]), float64(velocity[2])
		time, ok := ballisticFlightTime([5]float64{
			distance * distance,
			2 * (x*vx + y*vy + z*vz),
			vx*vx + vy*vy + vz*vz + y*g - speedSquared,
			vy * g,
			g * g / 4,
		})
		if !ok {
			return AimVec{}, false
		}
		x, y, z = x+vx*time, y+vy*time, z+vz*time
	}

	horizontal := math.Hypot(x, z)
	pitch := math.Atan2(y, horizontal)
	if g != 0 && horizontal > 0.004 {
		disc := speedSquared*speedSquared - g*(2*y*speedSquared+g*horizontal*horizontal)
		if disc <= 0 {
			return AimVec{}, false
		}
		// The rationalized form avoids cancellation near a flat launch.
		tanLow := (2*y*speedSquared + g*horizontal*horizontal) / (horizontal * (speedSquared + math.Sqrt(disc)))
		pitch = math.Atan(tanLow)
		if g < 0 {
			pitch = min(pitch, math.Atan((speedSquared+math.Sqrt(disc))/(g*horizontal)))
		}
	}

	yaw := math.Atan2(x, z)
	sinYaw, cosYaw := math.Sincos(yaw)
	sinPitch, cosPitch := math.Sincos(pitch)
	lift := sinPitch - float64(offset)
	length := math.Hypot(cosPitch, lift)
	return AimVec{
		muzzle[0] + float32(distance*sinYaw*cosPitch/length),
		muzzle[1] + float32(distance*lift/length),
		muzzle[2] + float32(distance*cosYaw*cosPitch/length),
	}, true
}

func ballisticFlightTime(coeff [5]float64) (float64, bool) {
	end := len(coeff) - 1
	for end > 0 && coeff[end] == 0 {
		end--
	}
	if end == 0 {
		return 0, false
	}
	var bound float64
	for _, c := range coeff[:end] {
		bound = max(bound, math.Abs(c/coeff[end]))
	}
	var storage [4]float64
	roots := flightRoots(coeff[:end+1], bound+1, storage[:0])
	if len(roots) == 0 {
		return 0, false
	}
	return roots[0], true
}

// flightRoots brackets each distinct positive root between extrema of the
// polynomial. The derivative's roots make those intervals monotonic.
func flightRoots(coeff []float64, bound float64, roots []float64) []float64 {
	if len(coeff) == 2 {
		if r := -coeff[0] / coeff[1]; 0 < r && r < bound {
			return append(roots, r)
		}
		return roots
	}
	var derivative, extrema [4]float64
	for i, value := range coeff[1:] {
		derivative[i] = float64(i+1) * value
	}
	stops := flightRoots(derivative[:len(coeff)-1], bound, extrema[:0])
	stops = append(stops, bound)
	left, fLeft := 0.0, coeff[0]
	for _, right := range stops {
		fRight := flightPolynomial(coeff, right)
		if fRight == 0 {
			roots = append(roots, right)
		} else if fLeft != 0 && (fLeft < 0) != (fRight < 0) {
			lo, hi := left, right
			for range 56 {
				mid := (lo + hi) / 2
				if (flightPolynomial(coeff, mid) < 0) == (fLeft < 0) {
					lo = mid
				} else {
					hi = mid
				}
			}
			roots = append(roots, (lo+hi)/2)
		}
		left, fLeft = right, fRight
	}
	return roots
}

func flightPolynomial(coeff []float64, x float64) float64 {
	var value float64
	for i := len(coeff) - 1; i >= 0; i-- {
		value = value*x + coeff[i]
	}
	return value
}
