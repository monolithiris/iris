// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import (
	"math"
	"math/bits"
	"sort"

	"openwatch/internal/game/clientmath"
)

// The ledge finder: what the client's grapple-type states run at their begin to turn an aim that passes close to a ledge into
// an aim at the ledge (finds, collects the candidates of one cell, is its cast,
// sorts), after commit ab904ec2 (nav/ledge.go), its readings taken as given. It reads the walkable voxels' leaves flagged as the face of a ledge, keeps those a cone around the aim holds and
// that have open air beyond their edge, orders them by how near the aim line they are on the screen of a camera set on the
// aim, and takes the first whose edge can be seen from the aim's origin: the wall point under the edge is the new aim.

// Caster casts a segment against the map's detailed hull (the category 0x40 of the client's cast) and says whether it is
// blocked, and where.
type Caster interface {
	Cast(from, to [3]float32) (hit, normal [3]float32, blocked bool)
}

// BarredCaster is a Caster that also answers the client's query with its cast on (barred.Query).
type BarredCaster interface {
	Barred(from, to [3]float32) bool
}

// ledgeBarred says a candidate is dropped because the way down from beyond its edge is barred: from a
// point out from it along the face's normal by a cell of four voxels' diagonal,
// 20 m down.
func ledgeBarred(cast Caster, q, normal v3, voxel float32) bool {
	b, ok := cast.(BarredCaster)
	if !ok {
		return false
	}
	from := add(q, scale(normal, voxel*4*1.4142135))
	return b.Barred(from, v3{from[0], from[1] - 20, from[2]})
}

// Params are the finder's numbers (the state's record: Range m_findLedgeOverrideMaxDistance or m_maxDistance, Angle the assist's 10 degrees times
// the player's setting, AngleScale m_findLedgeVerticalBias, and the two angles of the sort camera at their defaults).
type Params struct {
	Range      float32 // how far a ledge may be from the origin
	Angle      float32 // the cone's half angle, radians
	AngleScale float32 // the pitch's allowance over the yaw's
	FovV, FovH float32 // the sort camera's vertical and horizontal field of view, radians
	// Spheres and Sights are the constraints a FindGrapple state gives the finder (its search fills the lists at
	// +0x20 and +0xF0 of the parameters; the 's search and finder): none for the grapple's
	// assist.
	Spheres []Sphere
	Sights  []Sight
}

// The rules of a sphere constraint (the record's +0x20).
const (
	SphereOutside = 0 // a candidate inside is dropped (m_acceptInsideRadius false)
	SphereInside  = 1 // a candidate outside is dropped (m_acceptInsideRadius true)
	SphereAny     = 2 // a markup sphere: a candidate inside none of them is dropped
)

// Sphere is a sphere constraint: its centre, radius and rule.
type Sphere struct {
	Center [3]float32
	Radius float32
	Rule   int
}

// Sight is a line-of-sight constraint: the line from the candidate's point moved by From to the point To must be clear.
type Sight struct {
	From, To [3]float32
}

// admits is the finder's test of the constraints, on a candidate's point less 0.6 m up (the point its range is measured from),
// right after the range: the spheres in order, the
// markup ones needing at least one that holds the point, then a cast along each sight, a blocked one dropping the candidate.
// The sights' cast is Caster's (the client's filter word 0x10810040 is not modelled: HYPOTHESIS that the map's hull stands
// for it).
func (p Params) admits(cast Caster, at v3) bool {
	inside := -1
	for _, s := range p.Spheres {
		in := len2(sub(v3(s.Center), at)) < s.Radius*s.Radius
		switch s.Rule {
		case SphereOutside:
			if in {
				return false
			}
		case SphereInside:
			if !in {
				return false
			}
		case SphereAny:
			if in {
				inside = 1
			} else if inside < 0 {
				inside = 0
			}
		}
	}
	if inside == 0 {
		return false
	}
	for _, s := range p.Sights {
		if _, _, blocked := cast.Cast(add(at, v3(s.From)), v3(s.To)); blocked {
			return false
		}
	}
	return true
}

// DefaultParams are the values of the client's constructor of the parameters.
func DefaultParams() Params {
	return Params{Range: 30, Angle: 0.1745, AngleScale: 1, FovV: 1.59685, FovH: 1.0472}
}

// Result is what the finder found.
type Result struct {
	// Hit is the point on the wall under the ledge's edge, the new aim point; Anchor is the ledge's own point.
	Hit, Anchor [3]float32
	// Candidate is the leaf's point the ledge was found at.
	Candidate [3]float32
}

type v3 = [3]float32

func sub(a, b v3) v3           { return v3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func add(a, b v3) v3           { return v3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func scale(a v3, s float32) v3 { return v3{a[0] * s, a[1] * s, a[2] * s} }
func dot(a, b v3) float32      { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func len2(a v3) float32        { return dot(a, a) }

// tiny is the client's smallest length squared that it normalises.
const tiny float32 = 1.17549435e-38

// The faces of a ledge a leaf's bits 26 to 29 name, as the vectors the client tests the aim against (+z, +x, -z, -x).
var faces = [4]v3{{0, 0, 1}, {1, 0, 0}, {0, 0, -1}, {-1, 0, 0}}

const faceBits = 0x3C000000

// candidate is a ledge point found in a cell: its point, the point 0.6 m under it, the point out from its face, how far it is
// from the aim's origin squared, and the sort key.
type candidate struct {
	point, under, anchor v3
	d2                   float32
	key                  float32
}

// Find is the ledge the aim (origin, dir: a unit vector) is near.
func (g *Grid) Find(cast Caster, origin, dir v3, p Params) (Result, bool) {
	if dir[0]*dir[0]+dir[2]*dir[2] < tiny {
		return Result{}, false
	}
	// the aim's yaw and pitch, and its horizontal unit vector
	hx, hz := dir[0], dir[2]
	hl := float32(math.Sqrt(float64(hx*hx + hz*hz)))
	flat := v3{hx / hl, 0, hz / hl}
	var yaw float32
	if abs32(dir[0]) > 0 || abs32(dir[2]) > 0 {
		yaw = float32(math.Atan2(float64(dir[0]), float64(dir[2])))
	}
	pitch := clientmath.Asinf(clamp32(-dir[1], -1, 1))

	vx, vy := VoxelXZ, VoxelY
	tol := vx * 4 * 1.4142135
	tol2 := tol * tol
	radius := p.Range * 1.33
	cosCone := float32(math.Cos(float64(maxf(p.Angle*p.AngleScale, p.Angle))))
	cone := cosCone * 0.85
	cam := newCamera(origin, dir, p.FovH, p.FovV)

	var list []candidate
	for _, c := range g.cells {
		// the cell's box meets the cube round the origin
		if c.Max[0] < origin[0]-radius || origin[0]+radius < c.Min[0] ||
			c.Max[1] < origin[1]-radius || origin[1]+radius < c.Min[1] ||
			c.Max[2] < origin[2]-radius || origin[2]+radius < c.Min[2] {
			continue
		}
		if boxAlong(c.Min, c.Max, dir, origin) < 0 {
			continue
		}
		list = g.collect(list, c, cast, origin, dir, flat, yaw, pitch, p, cosCone, cone, cam)
	}
	if len(list) == 0 {
		return Result{}, false
	}
	// every candidate's key is its distance from the aim's point on the camera's screen
	centre, _ := cam.project(add(origin, scale(dir, 10)))
	for i := range list {
		sx, ok := cam.project(list[i].under)
		if !ok {
			list[i].key = 50000
			continue
		}
		dx, dy := centre[0]-sx[0], centre[1]-sx[1]
		d := dx*dx + dy*dy
		if d > tiny {
			list[i].key = float32(math.Sqrt(float64(d)))
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].key < list[j].key })

	step := tol * 0.25
	validate := func(cand candidate) (Result, bool) {
		q := cand.point
		hit, _, blocked := cast.Cast(origin, q)
		if blocked {
			// the ledge point is seen only when the cast is stopped within a tolerance of it, from a point a little back
			if len2(sub(q, hit)) > tol2 {
				return Result{}, false
			}
			seen := false
			back := scale(flat, tol)
			for i := 0; i < 4; i++ {
				p1 := sub(q, back)
				if _, _, b1 := cast.Cast(origin, p1); !b1 {
					if _, _, b2 := cast.Cast(p1, q); !b2 {
						seen = true
						break
					}
				}
				back = sub(back, scale(flat, step))
			}
			if !seen {
				return Result{}, false
			}
		}
		s0 := sub(q, scale(flat, tol))
		if _, _, b := cast.Cast(s0, q); b {
			return Result{}, false
		}
		if _, _, b := cast.Cast(origin, add(cand.anchor, v3{0, -1, 0})); b {
			return Result{}, false
		}
		s0[1] -= vy
		probe := scale(flat, tol*1.3333)
		for i := 0; i < 12; i++ {
			end := add(s0, probe)
			if h, n, b := cast.Cast(s0, end); b {
				if len2(sub(h, origin)) < p.Range*p.Range {
					past := add(h, scale(n, 0.1))
					if _, _, b2 := cast.Cast(origin, past); !b2 {
						return Result{Hit: h, Anchor: cand.anchor, Candidate: q}, true
					}
				}
			}
			s0[1] -= vy * 0.16666667
		}
		return Result{}, false
	}
	for _, cand := range list {
		if r, ok := validate(cand); ok {
			return r, true
		}
	}
	return Result{}, false
}

// collect is the client's collection of one cell: the candidates its walkable leaves give, appended to list.
func (g *Grid) collect(list []candidate, c *Cell, cast Caster, origin, dir, flat v3, yaw, pitch float32, p Params, cosCone, cone float32, cam *camera) []candidate {
	vx, vy := VoxelXZ, VoxelY
	r := g.rd()
	_ = r
	rangeSq := p.Range * p.Range
	top := c.top
	for top != 0 {
		bit := bits.TrailingZeros64(top)
		top &= top - 1
		bx, bz, by := bit>>4&3, bit>>2&3, bit&3
		ox := c.Min[0] + float32(bx*16)*vx
		oy := c.Min[1] + float32(by*16)*vy
		oz := c.Min[2] + float32(bz*16)*vx
		for _, item := range g.blockItems(c, bit) {
			if item&(0xF<<45) == 0 {
				continue
			}
			// the layer's representative point must be ahead, inside the cone
			px, py, pz := g.blockPoint(c, item)
			pt := v3{float32(px)*vx + vx*0.5 + ox, float32(py)*vy + 0.004 + oy, float32(pz)*vx + vx*0.5 + oz}
			d := sub(pt, origin)
			if dot(d, dir) <= 0 {
				continue
			}
			l2 := len2(d)
			if l2 < tiny {
				continue
			}
			inv := float32(1 / math.Sqrt(float64(l2)))
			if l2*inv <= 0 {
				continue
			}
			if dot(scale(d, inv), dir) <= cone {
				continue
			}
			mask := g.blockMask(c, item)
			for mask != 0 {
				brick := bits.TrailingZeros64(mask)
				mask &= mask - 1
				kx, kz, ky := brick>>4&3, brick>>2&3, brick&3
				for _, leaf := range g.brickLeaves(c, item, kx, ky, kz) {
					if leaf&faceBits == 0 {
						continue
					}
					sx, sy, sz := g.leafPoint(c, leaf)
					q := v3{
						float32(kx*4)*vx + ox + float32(sx)*vx,
						float32(ky*4)*vy + oy + (float32(sy)+1)*vy,
						float32(kz*4)*vx + oz + float32(sz)*vx,
					}
					rr := v3{q[0], q[1] - 0.6, q[2]}
					d2 := len2(sub(rr, origin))
					if d2 > rangeSq || !p.admits(cast, rr) {
						continue
					}
					// the aim must face the ledge: against one of its faces within 45 degrees
					facing := false
					var normal v3
					var n int
					for f := 0; f < 4; f++ {
						if leaf&(1<<uint(26+f)) == 0 {
							continue
						}
						if dot(flat, faces[f]) <= -0.70710677 {
							facing = true
						}
					}
					if !facing {
						continue
					}
					for f := 0; f < 4; f++ {
						if leaf&(1<<uint(26+f)) != 0 && dot(flat, faces[f]) < 0 {
							normal = add(normal, faces[f])
							n++
						}
					}
					if n > 0 {
						if l := len2(normal); l >= tiny {
							normal = scale(normal, float32(1/math.Sqrt(float64(l))))
						}
					}
					if ledgeBarred(cast, q, normal, vx) {
						continue
					}
					// the point must be inside the aim's cone, in yaw and pitch
					dd := sub(rr, origin)
					l2d := len2(dd)
					if l2d < tiny {
						continue
					}
					nd := scale(dd, float32(1/math.Sqrt(float64(l2d))))
					if dot(dir, nd) <= cosCone {
						continue
					}
					var y2 float32
					if abs32(nd[0]) > 0 || abs32(nd[2]) > 0 {
						y2 = float32(math.Atan2(float64(nd[0]), float64(nd[2])))
					}
					if abs32(angleDelta(y2, yaw)) > p.Angle {
						continue
					}
					p2 := clientmath.Asinf(clamp32(-nd[1], -1, 1))
					if abs32(angleDelta(p2, pitch)) > p.Angle*p.AngleScale {
						continue
					}
					// open air beyond the edge: a cast down from the point out from the face finds no ground
					out := add(q, normal)
					open := false
					for i := 0; i < 2; i++ {
						if _, _, b := cast.Cast(out, add(out, v3{0, -2.5, 0})); !b {
							open = true
							break
						}
						out = add(out, scale(normal, 0.5))
					}
					if !open {
						continue
					}
					list = append(list, candidate{point: q, under: rr, anchor: add(q, normal), d2: d2})
				}
			}
		}
	}
	return list
}

// boxAlong is the client's test of a box against the aim's half space: the distance along dir of the box's nearer
// corner when both corners are ahead, 0 when they straddle the origin, and the far corner's (not positive) when both are
// behind.
func boxAlong(min, max, dir, origin v3) float32 {
	var p0, p1 v3
	for i := 0; i < 3; i++ {
		if 0 >= dir[i] {
			p0[i], p1[i] = max[i], min[i]
		} else {
			p0[i], p1[i] = min[i], max[i]
		}
	}
	t0 := dot(sub(p0, origin), dir)
	t1 := dot(sub(p1, origin), dir)
	if t0 > 0 {
		if t1 > 0 {
			return t0
		}
		return 0
	}
	if t1 > 0 {
		return 0
	}
	return t1
}

func clamp32(x, lo, hi float32) float32 {
	if x < lo {
		return lo
	}
	if x > hi {
		return hi
	}
	return x
}

func maxf(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

// angleDelta is b - a brought into [-pi, pi].
func angleDelta(a, b float32) float32 {
	d := float64(b - a)
	if math.Abs(d) <= math.Pi {
		return float32(d)
	}
	for d > math.Pi {
		d -= 2 * math.Pi
	}
	for d < -math.Pi {
		d += 2 * math.Pi
	}
	return float32(d)
}

// camera is the camera the client sets on the aim to sort the candidates: the
// distance of a point from the aim's on its screen (a viewport of 0..1).
type camera struct {
	pos, right, up, fwd v3
	tanH, tanV          float32
}

func newCamera(pos, dir v3, fovH, fovV float32) *camera {
	cam := &camera{pos: pos, fwd: dir}
	worldUp := v3{0, 1, 0}
	r := cross(worldUp, dir)
	l := len2(r)
	if l < tiny {
		r = v3{1, 0, 0}
	} else {
		r = scale(r, float32(1/math.Sqrt(float64(l))))
	}
	cam.right = r
	cam.up = cross(dir, r)
	cam.tanH = float32(math.Tan(float64(fovH) / 2))
	cam.tanV = float32(math.Tan(float64(fovV) / 2))
	return cam
}

func cross(a, b v3) v3 {
	return v3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

// project is the point's place on the screen and whether it is in front of the camera.
func (c *camera) project(p v3) ([2]float32, bool) {
	d := sub(p, c.pos)
	z := dot(d, c.fwd)
	if z < 0.1 {
		return [2]float32{}, false
	}
	x := dot(d, c.right) / (z * c.tanH)
	y := dot(d, c.up) / (z * c.tanV)
	return [2]float32{x*0.5 + 0.5, 0.5 - y*0.5}, true
}
