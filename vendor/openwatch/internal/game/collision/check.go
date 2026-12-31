// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"errors"
	"fmt"
	"math"

	"openwatch/internal/game/props"
)

// rotationSlack is how far from 1 the length of a placement's rotation may be (the maps' are within 1e-6).
const rotationSlack = 1e-3

// check refuses contents that do not hold together, so that the world build and the engine can trust every index
// they follow: the meshes' corners and wings; the polytopes' half edges, faces and planes, with twins side by side
// and each face's loop coming back to its first half edge through half edges of that face; the shape kinds; the
// placements' models and groups. And the numbers: all finite, no radius below zero, rotations of unit length, and no
// coordinate of a point the world can be built from, its props placed for any game mode, beyond MaxCoordinate.
func (c *Cache) check() error {
	for i, m := range c.Meshes {
		if err := checkShape(m); err != nil {
			return failf("mesh %d: %v", i, err)
		}
	}
	for i, h := range c.Hulls {
		if err := checkShape(h); err != nil {
			return failf("polytope %d: %v", i, err)
		}
	}
	for i, shapes := range c.Models {
		for k, s := range shapes {
			if err := checkShape(s); err != nil {
				return failf("model %d, shape %d: %v", i, k, err)
			}
		}
	}
	single := func(p [3]float64) props.Vec { return props.Vec{float32(p[0]), float32(p[1]), float32(p[2])} }
	for i, t := range c.OutOfWorld {
		if err := checkPoints(single(t.A), single(t.B), single(t.C)); err != nil {
			return failf("out-of-world triangle %d: %v", i, err)
		}
	}
	placed := map[int][]props.Triangle{}
	for i, p := range c.Placements {
		if err := c.checkPlacement(p, placed); err != nil {
			return failf("placement %d: %v", i, err)
		}
	}
	return nil
}

// checkShape refuses a shape whose indexes leave it or whose numbers are not a shape's.
func checkShape(s props.Shape) error {
	switch s.Kind {
	case props.Mesh:
		return checkMesh(s)
	case props.Hull:
		return checkHull(s)
	case props.Capsule:
		if err := checkPoints(s.A, s.B); err != nil {
			return err
		}
		return checkRadius(s.Radius)
	case props.Sphere:
		if err := checkPoints(s.Centre); err != nil {
			return err
		}
		return checkRadius(s.Radius)
	}
	return fmt.Errorf("a shape of kind %d", s.Kind)
}

func checkMesh(s props.Shape) error {
	if err := checkPoints(s.Vertices...); err != nil {
		return err
	}
	n := len(s.Vertices)
	for k, r := range s.Records {
		for _, corner := range [3]int32{r.A, r.B, r.C} {
			if corner < 0 || int(corner) >= n {
				return fmt.Errorf("triangle %d has corner %d of %d vertices", k, corner, n)
			}
		}
		for _, wing := range [3]int32{r.W0, r.W1, r.W2} {
			if wing < -1 || int(wing) >= n {
				return fmt.Errorf("triangle %d has wing %d of %d vertices", k, wing, n)
			}
		}
	}
	return nil
}

func checkHull(s props.Shape) error {
	vertices, faces, edges := len(s.Vertices), len(s.Faces), len(s.Half)
	if vertices == 0 {
		return errors.New("a polytope without vertices")
	}
	if len(s.Planes) != faces {
		return fmt.Errorf("%d planes for %d faces", len(s.Planes), faces)
	}
	if err := checkPoints(s.Centroid); err != nil {
		return err
	}
	if err := checkPoints(s.Vertices...); err != nil {
		return err
	}
	for k, p := range s.Planes {
		for _, x := range p {
			if !finite(x) {
				return fmt.Errorf("plane %d %v is not finite", k, p)
			}
		}
	}
	if edges%2 != 0 {
		return fmt.Errorf("%d half edges, not pairs", edges)
	}
	for k, e := range s.Half {
		switch {
		case e.Twin != 1-2*(k%2):
			return fmt.Errorf("half edge %d has its twin at %+d, not beside it", k, e.Twin)
		case e.Origin < 0 || e.Origin >= vertices:
			return fmt.Errorf("half edge %d starts at vertex %d of %d", k, e.Origin, vertices)
		case e.Face < 0 || e.Face >= faces:
			return fmt.Errorf("half edge %d is on face %d of %d", k, e.Face, faces)
		case e.Next < 0 || e.Next >= edges:
			return fmt.Errorf("half edge %d goes on to half edge %d of %d", k, e.Next, edges)
		}
	}
	for f, first := range s.Faces {
		if first < 0 || first >= edges {
			return fmt.Errorf("face %d starts at half edge %d of %d", f, first, edges)
		}
		edge := first
		for steps := 0; ; steps++ {
			if steps == edges {
				return fmt.Errorf("face %d's loop does not come back to its first half edge", f)
			}
			if face := s.Half[edge].Face; face != f {
				return fmt.Errorf("face %d's loop goes over half edge %d of face %d", f, edge, face)
			}
			if edge = s.Half[edge].Next; edge == first {
				break
			}
		}
	}
	return nil
}

func finite(x float32) bool { return !math.IsNaN(float64(x)) && !math.IsInf(float64(x), 0) }

// checkPoints refuses a point with a coordinate that is not finite or lies beyond MaxCoordinate.
func checkPoints(points ...props.Vec) error {
	for _, p := range points {
		for _, x := range p {
			switch {
			case !finite(x):
				return fmt.Errorf("a point %v that is not finite", p)
			case math.Abs(float64(x)) > MaxCoordinate:
				return fmt.Errorf("a point %v beyond %g m", p, MaxCoordinate)
			}
		}
	}
	return nil
}

func checkRadius(r float32) error {
	if !finite(r) || r < 0 || float64(r) > MaxCoordinate {
		return fmt.Errorf("a radius of %v", r)
	}
	return nil
}

// checkPlacement refuses a placement of a model or a group the cache does not have, of numbers that are not finite
// or a rotation that is not of unit length, and one that puts a corner of its model's shapes (as the world build
// makes their triangles) beyond MaxCoordinate. placed keeps each model's triangles for the next placements.
func (c *Cache) checkPlacement(p Placement, placed map[int][]props.Triangle) error {
	if p.Model < 0 || p.Model >= len(c.Models) {
		return fmt.Errorf("names model %d of %d", p.Model, len(c.Models))
	}
	if p.Group < 0 || p.Group > len(c.Header.Identifiers) {
		return fmt.Errorf("names group %d of %d", p.Group, len(c.Header.Identifiers))
	}
	if err := checkPoints(p.Translation); err != nil {
		return err
	}
	for _, x := range p.Scale {
		if !finite(x) {
			return fmt.Errorf("a scale %v that is not finite", p.Scale)
		}
	}
	q := p.Rotation
	length := math.Sqrt(float64(q[0])*float64(q[0]) + float64(q[1])*float64(q[1]) + float64(q[2])*float64(q[2]) + float64(q[3])*float64(q[3]))
	if !(math.Abs(length-1) <= rotationSlack) {
		return fmt.Errorf("a rotation %v of length %v", q, length)
	}
	tris, ok := placed[p.Model]
	if !ok {
		for _, s := range c.Models[p.Model] {
			tris = append(tris, props.ShapeTriangles(s)...)
		}
		placed[p.Model] = tris
	}
	for _, t := range tris {
		for _, corner := range [3][3]float64{t.A, t.B, t.C} {
			at := props.Place(corner, p.Translation, p.Scale, p.Rotation)
			for _, x := range at {
				if !(math.Abs(x) <= MaxCoordinate) {
					return fmt.Errorf("puts its model's corner %v at %v, beyond %g m", corner, at, MaxCoordinate)
				}
			}
		}
	}
	return nil
}
