// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"

	"openwatch/internal/game/clientmath"
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The ring volley pattern (STUStatescriptWeaponVolleyLaunchShotgun; the Enforcer's volley, graph 13EB node 24, has one): the directions of a
// shot's projectiles in rings about the aim, as the 1.74 PC client lays them. The
// volley factory (this pattern's branch is, its parent's fields
//) builds the pattern into an object whose slot 6 is the evaluator at
// . The projectile spawner asks for projectile i of shot k with seed s: it
// quantizes the aim, runs the evaluator, adds the pattern's y offset and normalizes. It is all float32, in the client's
// order of operations: every value the client rounds is an explicit float32() here, so that no expression can be fused
// into an FMA. The agree with the role table's own notes on this model (data/statescript_roles_174.json, spread_rings:
// the evaluator, the builder); the rest of the source's reading of the client (the aspect, the second
// turn, the quantization, the table's index) was not read again here and stands as the source's CODE; the tests check the
// table's words against the dump's and the pattern's data against the installed graph.

// The pattern's STU class is the role table's spread_rings (expr.SpreadNames.Rings), its fields its rings, spread, jitter
// and start and a ring's radius and count (the same names). The rest is registered at (class info,
// 0x60 bytes): m_rings at 0x38, m_spread (0x3C5E3E62) at 0x48, m_jitter at 0x50 and m_overrideRotationInDegrees at 0x58. Its
// parent, STUStatescriptWeaponVolleyLaunch, has m_verticalOffset at 0x18 and m_spreadRatio at 0x30; a ring, STUStatescriptWeaponVolleyShotgunRing (
// , 0x10 bytes), has m_spreadRatio at 0 and m_numProjectiles at 8.

// The fields of the parent that every launch model has (the role table's note on spread_random: +0x0C from m_spreadRatio, 1
// when absent, +0x08 from m_verticalOffset), by their names.
const (
	launchYOffset = stuname.M_verticalOffset
	launchAspect  = stuname.M_spreadRatio
)

// f32 is the float32 with these bits.
func f32(bits uint32) float32 { return math.Float32frombits(bits) }

// The client's constants, by their bits.
var (
	ringTwoPi       = f32(0x40C90FDB) // 2pi
	ringDegree      = f32(0x3C8EFA35) // pi/180
	ringInvTwoPi    = f32(0x3E22F983) // 1/2pi
	ringTwoNeg32    = f32(0x2F800000) // 2^-32
	ringNormFloor   = f32(0x03C80000) // the least squared length the client normalizes
	ringJitterFloor = f32(0x37480000) // the jitter (radians) the second turn needs more than
	ringAspectFloor = f32(0x34000000) // 2^-23, the least aspect
	aimPole         = f32(0x3F7FF5E0) // past +-this height the pitch is +-pi/2
	aimHalfPi       = f32(0x3FC90FDB) // pi/2
	aimYawScale     = f32(0x4622F983) // 32768/pi
	aimPitchScale   = f32(0x46A2F983) // 65536/pi
	aimYawStep      = f32(0x38C90FDB) // pi/32768
	aimPitchStep    = f32(0x38490FDB) // pi/65536
)

// ringPattern is a ring volley pattern as the factory stores it (the pattern object's offsets in brackets).
type ringPattern struct {
	rings   []ringSpec // [0x38, count at 0x40] m_rings, in order
	spread  float32    // [0x28] S in degrees: m_spread, 0 when absent
	jitter  float32    // [0x2C] J in degrees: m_jitter, 0 when absent
	start   float32    // [0x30] each ring's first projectile's turn in radians: m_overrideRotationInDegrees; -1 when absent (random)
	yOffset float32    // [0x08] added to the direction's height: the parent's m_verticalOffset, 0 when absent
	aspect  float32    // [0x0C] the squash across the aim (see direction): the parent's m_spreadRatio, 1 when absent
}

// ringSpec is a ring (STUStatescriptWeaponVolleyShotgunRing): its radius (m_spreadRatio) scales S-J into the tilt of its projectiles from the aim,
// and it has count (m_numProjectiles) projectiles spread evenly around.
type ringSpec struct {
	radius float32
	count  int32
}

// newRingPattern is the pattern of a volley's muzzle data (its m_projectileLaunch) as the factory builds it, the config vars
// evaluated with the volley's state; ok is false when the data is not a ring pattern. The factory reads S, J and the
// start, then each ring's radius and count, then the parent's y offset and aspect; a config var that is absent, or that
// evaluates to nothing, gives the default. The start is stored in radians; with no
// m_overrideRotationInDegrees it is -1.
func newRingPattern(state *runtime.State, n expr.SpreadNames, muzzle data.Object) (*ringPattern, bool) {
	if data.Str(muzzle["$"]) != n.Rings {
		return nil, false
	}
	p := &ringPattern{start: -1}
	p.spread = ringFloat(state, muzzle[n.RingSpread], 0)
	p.jitter = ringFloat(state, muzzle[n.RingJitter], 0)
	if cfg := muzzle[n.RingOffset]; cfg != nil {
		p.start = ringStart(ringFloat(state, cfg, 0))
	}
	for _, item := range data.Lst(muzzle[n.RingList]) {
		ring := data.Obj(item)
		radius := ringFloat(state, ring[n.RingShare], 0)
		p.rings = append(p.rings, ringSpec{radius: radius, count: ringInt(state, ring[n.RingCount])})
	}
	p.yOffset = ringFloat(state, muzzle[launchYOffset], 0)
	p.aspect = ringFloat(state, muzzle[launchAspect], 1)
	return p, true
}

// ringFloat is a config var read as the factory reads a float (the parent's fields take the same steps
// inline): def when it is absent or evaluates to nothing, else the value as a float (: a bool 1 or 0, an
// int converted, an array its first element, def for anything else).
func ringFloat(state *runtime.State, cfg any, def float32) float32 {
	if cfg == nil {
		return def
	}
	v := state.Evaluate(cfg, false)
	if v == nil {
		return def
	}
	return float32(expr.ToFloat(v, float64(def)))
}

// ringInt is a ring's count as the factory reads it: 0 when the config var is absent or evaluates to nothing, else
// valueInt of its value.
func ringInt(state *runtime.State, cfg any) int32 {
	if cfg == nil {
		return 0
	}
	return valueInt(state.Evaluate(cfg, false))
}

// valueInt is a value as an int: a bool 1 or 0, an int as it is, a float rounded half
// away from zero (0.5 added or taken in float32, then truncated), an array its first element, 0 for anything else.
func valueInt(v expr.Value) int32 {
	switch x := v.(type) {
	case bool:
		if x {
			return 1
		}
	case int:
		return int32(x)
	case float64:
		f := float32(x)
		if f >= 0 {
			return cvtt(float32(f + 0.5))
		}
		return cvtt(float32(f - 0.5))
	case expr.Array:
		if len(x) > 0 {
			return valueInt(x[0])
		}
	}
	return 0
}

// ringStart is the start the factory stores for m_overrideRotationInDegrees's degrees: in radians, and a negative turn (or NaN) wrapped
// by its whole turns, truncated, plus one.
func ringStart(degrees float32) float32 {
	start := float32(degrees * ringDegree)
	if !(start >= 0) {
		turns := float32(cvtt(float32(start * ringInvTwoPi)))
		start = float32(float32(start-float32(turns*ringTwoPi)) + ringTwoPi)
	}
	return start
}

// directions are the directions of count projectiles of shot number shot, seeded with seed, about aim (its components
// taken as the client's float32 lanes): element i is the client's projectile i. Each direction depends on its own index
// only; the spawner steps the index by 1 or, in some cases, by 2 and spawns only those it steps on.
func (p *ringPattern) directions(aim Vec, seed uint16, shot uint32, count int) []Vec {
	if count <= 0 {
		return nil
	}
	a := ringAim(aim)
	out := make([]Vec, count)
	for i := range out {
		d := p.direction(a, seed, shot, int32(i))
		out[i] = Vec{float64(d[0]), float64(d[1]), float64(d[2])}
	}
	return out
}

// direction is projectile i about the quantized aim a: the evaluator, then the context's y offset and
// normalization.
func (p *ringPattern) direction(a vec32, seed uint16, shot uint32, i int32) vec32 {
	// The ring: the rings in order, each taking its count off the index, the last taking what
	// is left. Its j-th projectile is turned j/n of a turn about the aim and tilted max(0, S-J) degrees times the
	// radius: S read from the pattern's 0x28, J from 0x2C, the tilt kept in xmm13 until
	// it is added to j1 for the first turn's angle. With no rings both are 0.
	var theta, polar float32
	if n := len(p.rings); n > 0 {
		r, j := 0, i
		for r < n-1 && j >= p.rings[r].count {
			j -= p.rings[r].count
			r++
		}
		ring := p.rings[r]
		theta = float32(float32(float32(j)/float32(ring.count)) * ringTwoPi)
		tilt := float32(float32(p.spread-p.jitter) * ringDegree)
		if 0 > tilt {
			tilt = 0
		}
		polar = float32(tilt * ring.radius)
	}
	// The start: the pattern's, or a random turn from table word s + 7k.
	jitter := float32(p.jitter * ringDegree)
	start := p.start
	if !(start >= 0) {
		start = tableRand(uint32(uint16(7*uint32(uint16(shot)))+seed), 0, ringTwoPi)
	}
	theta = float32(theta + start)
	// The jitter: J in radians; two randoms within +-J from the
	// pick of (s, k, i) and the word after it.
	q := uint32(tablePick(seed, shot, uint32(i)))
	j1 := tableRand(q, -jitter, jitter)
	j2 := tableRand(q+1, -jitter, jitter)
	// The axis: the aim crossed with the world's up ((1,0,0) when it has no length; the
	// client's axis table), turned theta about the aim. The direction is the aim tilted polar+j1 about
	// it, then, with more than a trace of jitter, turned j2 about the aim crossed with the axis ((0,0,1)
	// when that has no length).
	up := vec32{0, 1, 0}
	u, ok := norm32(cross32(a, up))
	if !ok {
		u = vec32{1, 0, 0}
	}
	axis := rotate32(u, a, sinf(theta), cosf(theta))
	angle := float32(j1 + polar)
	d := rotate32(a, axis, sinf(angle), cosf(angle))
	if jitter > ringJitterFloor {
		n, ok := norm32(cross32(a, axis))
		if !ok {
			n = vec32{0, 0, 1}
		}
		d = rotate32(d, n, sinf(j2), cosf(j2))
	}
	// The aspect, skipped for 1: d is taken apart along R (the world's up crossed with the
	// aim, normalized; (1,0,0) when that has no length), U = a x R and the aim, and put back with the U part times the
	// aspect when it is below 1, else the R part divided by it. Nothing is normalized there.
	aspect := p.aspect
	if ringAspectFloor > aspect {
		aspect = ringAspectFloor
	}
	if aspect != 1 && aspect > 0 {
		right, ok := norm32(cross32(up, a))
		if !ok {
			right = vec32{1, 0, 0}
		}
		upward := cross32(a, right)
		scaleU, scaleR := float32(1), float32(1)
		if aspect > 1 {
			scaleR = float32(1 / aspect)
		} else {
			scaleU = aspect
		}
		alongR, alongU, alongA := dot32(d, right), dot32(d, upward), dot32(d, a)
		partU, partR := float32(alongU*scaleU), float32(alongR*scaleR)
		for k := range d {
			d[k] = float32(float32(float32(upward[k]*partU)+float32(right[k]*partR)) + float32(a[k]*alongA))
		}
	}
	// The context: the y offset (the pattern's 0x08) added to the height, then the direction
	// normalized; one with no length is straight down, (-0, -1, -0): the axis table's up with its sign
	// bits flipped.
	d[1] = float32(p.yOffset + d[1])
	out, ok := norm32(d)
	if !ok {
		negZero := float32(math.Copysign(0, -1))
		return vec32{negZero, -1, negZero}
	}
	return out
}

// ringAim is the aim as the context hands it to the pattern: quantized to 16-bit yaw and pitch
// and turned back into a vector.
func ringAim(aim Vec) vec32 {
	return aimOf(quantizeAim(vec32{float32(aim[0]), float32(aim[1]), float32(aim[2])}))
}

// recordAim is the aim a shot record hands the other clients' spawner: the record carries the direction as
// projectiles.Direction16 writes it (a 16-bit yaw and pitch), and its reader turns those back into a
// vector with, which the spawner's context quantizes and rebuilds once more (ringAim).
func recordAim(direction Vec) Vec {
	yaw, pitch := projectiles.Direction16(direction)
	a := aimOf(uint16(yaw), uint16(pitch))
	return Vec{float64(a[0]), float64(a[1]), float64(a[2])}
}

// quantizeAim is the aim's 16-bit yaw and pitch. The yaw is atan2f(x, z), 0 when x and z are both 0 (a
// NaN counts as 0:. The pitch is asinf(y) (clamped to -1..1 first), pi/2 above aimPole and -pi/2 below its
// negation (and for a NaN). Each is scaled to 16 bits (32768/pi, 65536/pi), rounded half away from zero, offset by
// 0x8000 and saturated to 0..0xFFFF.
func quantizeAim(a vec32) (yaw, pitch uint16) {
	x, y, z := a[0], a[1], a[2]
	var turn float32
	if x < 0 || x > 0 || z < 0 || z > 0 {
		turn = atan2f(x, z)
	}
	var tilt float32
	switch {
	case y > aimPole:
		tilt = aimHalfPi
	case y >= -aimPole:
		c := y
		if !(c < 1) {
			c = 1
		}
		if !(c > -1) {
			c = -1
		}
		tilt = asinf(c)
	default:
		tilt = -aimHalfPi
	}
	return quantize16(float32(turn * aimYawScale)), quantize16(float32(tilt * aimPitchScale))
}

// quantize16 is the rounding of: v plus 0.5 (minus 0.5 when below 0, or NaN) truncated, plus 0x8000 in 32
// bits, then 0 below 0 and 0xFFFF above it.
func quantize16(v float32) uint16 {
	if v >= 0 {
		v = float32(v + 0.5)
	} else {
		v = float32(v - 0.5)
	}
	n := int32(uint32(cvtt(v)) + 0x8000)
	switch {
	case n < 0:
		return 0
	case n > 0xFFFF:
		return 0xFFFF
	}
	return uint16(n)
}

// aimOf is the vector of a 16-bit yaw and pitch: with Y = (yaw-0x8000)*pi/32768 and
// P = (pitch-0x8000)*pi/65536, (sinf Y * cosf P, sinf P, cosf Y * cosf P).
func aimOf(yaw, pitch uint16) vec32 {
	turn := float32(float32(int32(yaw)-0x8000) * aimYawStep)
	tilt := float32(float32(int32(pitch)-0x8000) * aimPitchStep)
	c := cosf(tilt)
	return vec32{float32(sinf(turn) * c), sinf(tilt), float32(cosf(turn) * c)}
}

// vec32 is a direction in the client's float32 lanes x, y, z.
type vec32 [3]float32

// dot32 is the client's dot product: the lanes' products, then y + x, then + z.
func dot32(p, q vec32) float32 {
	return float32(float32(float32(p[1]*q[1])+float32(p[0]*q[0])) + float32(p[2]*q[2]))
}

// cross32 is p x q as the client's shuffles take it (shufps 0xC9 and 0xD2): each product rounded, then their
// difference.
func cross32(p, q vec32) vec32 {
	return vec32{
		float32(float32(p[1]*q[2]) - float32(p[2]*q[1])),
		float32(float32(p[2]*q[0]) - float32(p[0]*q[2])),
		float32(float32(p[0]*q[1]) - float32(p[1]*q[0])),
	}
}

// norm32 is v at unit length as the client normalizes it; ok is false when
// the squared length, (x*x + y*y) + z*z, is below ringNormFloor (or NaN), where the caller takes its fallback. The
// client's r is rsqrtps refined by one Newton step, r' = (3 - r*r*l2) * (0.5*r), with rsqrt's start.
func norm32(v vec32) (vec32, bool) {
	l2 := float32(float32(float32(v[0]*v[0])+float32(v[1]*v[1])) + float32(v[2]*v[2]))
	if !(l2 >= ringNormFloor) {
		return vec32{}, false
	}
	r := rsqrt(l2)
	r = float32(float32(3-float32(float32(r*r)*l2)) * float32(0.5*r))
	if !(float32(r*l2) >= 0) {
		return vec32{}, false
	}
	return vec32{float32(v[0] * r), float32(v[1] * r), float32(v[2] * r)}, true
}

// rsqrt is the float32 reciprocal-sqrt starting value (whose refined result for 0x3A83126F is
// 0x3D0186E2 from this start and 0x3D0186E3 from the once-rounded 1/sqrt). A processor's own approximation is coarser (12
// bits), so after the step the last bit can differ from the client's on that processor.
func rsqrt(x float32) float32 { return float32(1 / float32(math.Sqrt(float64(x)))) }

// clientSqrt is the client's square root: 0 for x at or below ringNormFloor, else x times its
// .5); not the
// correctly rounded root, it can differ from it in the last bit.
func clientSqrt(x float32) float32 {
	if !(x > ringNormFloor) {
		return 0
	}
	r := rsqrt(x)
	r = float32(float32(3-float32(x*float32(r*r))) * float32(r*0.5))
	return float32(x * r)
}

// rotate32 is v turned about the unit axis n by the angle whose sine and cosine are s and c, right-handed (
// ; the evaluator's first turn is the same steps inline): (c*v + ((1-c)*(n.v))*n) - (v x n)*s.
func rotate32(v, n vec32, s, c float32) vec32 {
	k := float32(float32(1-c) * dot32(n, v))
	w := cross32(v, n)
	var out vec32
	for i := range out {
		out[i] = float32(float32(float32(c*v[i])+float32(k*n[i])) - float32(w[i]*s))
	}
	return out
}

// sinf, cosf, atan2f and asinf are the client's CRT functions as the
// package clientmath has them: asinf to the bit, the others as the float64 function rounded once.
func sinf(x float32) float32      { return clientmath.Sinf(x) }
func cosf(x float32) float32      { return clientmath.Cosf(x) }
func atan2f(y, x float32) float32 { return clientmath.Atan2f(y, x) }
func asinf(x float32) float32     { return clientmath.Asinf(x) }

// cvtt is.
func cvtt(x float32) int32 {
	if !(x >= -2147483648 && x < 2147483648) {
		return math.MinInt32
	}
	return int32(x)
}

// tableRand is a random in lo..hi from the client's table, a port of, every draw of the spread models, the
// bursts and the wave: word n&0x3FFF as a float,
// times hi-lo, times 2^-32, plus lo, each step rounded to float32 as the client's
// . Each step is an explicit float32 because the language lets a compiler fuse a multiply and an
// add into one rounding unless a conversion stands between them (Go's compiler for arm64 makes w*(hi-lo)*k + lo one FMADDS).
// Here the fused multiply is by 2^-32, which is exact, so a fusion would not change a draw today; the conversions keep the
// client's steps for any change of the expression.
func tableRand(n uint32, lo, hi float32) float32 {
	w := clientRandoms()[n&0x3FFF]
	return float32(float32(float32(float32(w)*float32(hi-lo))*ringTwoNeg32) + lo)
}

// tablePick is the index a projectile's jitter is drawn at:
// clientRandomIndex of the volley's seed, shot number and projectile.
func tablePick(seed uint16, shot, i uint32) uint16 {
	return uint16(clientRandomIndex(seed, int(shot), int(i)))
}
