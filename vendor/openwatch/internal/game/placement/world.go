// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package placement

import (
	"math"
	"slices"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/contacts"
)

// OnWorld is the scene of a map's static geometry: all its shapes of the category collision.Kept, which stands for every filter asset the
// state can name. HYPOTHESIS: refuted by a map where a shape the cache leaves out, or a mask bit it does not carry, decides a placement.
func OnWorld(w *collision.World) Scene { return worldScene{w: w} }

// Objects are the posed shapes of the standing map objects whose boxes come within reach of a sweep of the points (radius
// radius) from start to end, where the client has them now.
type Objects func(start, end contacts.V3, points []contacts.V3, radius float64) []*contacts.StaticShape

// OnWorldWith is OnWorld whose sweeps also meet the standing map objects' shapes, as the client's scene sweep
// walks every broadphase shape the category meets, the objects' with the map's (CODE, after commit
// 58b6b68a match/physics.go sweep; MEASURED there, Session R match 17BF: the 21 refused aim presses 20899..22424 at platform
// 0x80000081 went through its deck while the map alone was swept). A sweep's hit names the object that carries what stands
// on the shape met (Hit.Entity: contacts.StaticShape.Owner, 0 for the map and for an object that carries nothing).
func OnWorldWith(w *collision.World, objects Objects) Scene {
	return worldScene{w: w, objects: objects}
}

// OnWorldAs is OnWorldWith whose casts query as one category (a body's team proxy: collision.Team0, Team1 or both), as
// the client's target search does, so it
// passes a surface only the other team meets (glorp-doom's CastsAsTeam). 0 is collision.Kept. stepped, when not nil, are the
// objects where a player's client poses them for its predicted step, which SteppedSphere meets.
func OnWorldAs(w *collision.World, objects, stepped Objects, category int) Scene {
	return worldScene{w: w, objects: objects, stepped: stepped, category: category}
}

// PassingProps is the scene whose rays with PassProps are cast on passing, the world with the standing breakable props left
// out of its objects (the sweeps leave them out of the objects' shapes, Cast.PassProps); without it such rays meet them.
// unscened is the same for PassUnscened.
func PassingProps(scene Scene, passing, unscened *collision.World) Scene {
	if s, ok := scene.(worldScene); ok {
		s.passing, s.unscened = passing, unscened
		return s
	}
	return scene
}

type worldScene struct {
	w        *collision.World
	objects  Objects
	stepped  Objects
	category int              // the casts' category; 0: collision.Kept
	passing  *collision.World // the world less the standing breakable props, for a ray with PassProps (PassingProps)
	unscened *collision.World // the world less those of them not of the scene category, for a ray with PassUnscened
}

func (s worldScene) cat() int {
	if s.category == 0 {
		return collision.Kept
	}
	return s.category
}

// extra are the objects' shapes within reach of a sweep; none for a scene of the map alone.
func (s worldScene) extra(start, end contacts.V3, points []contacts.V3, radius float32) []*contacts.StaticShape {
	if s.objects == nil {
		return nil
	}
	return s.objects(start, end, points, float64(radius))
}

// Ray is the map's first triangle on the ray, its normal turned toward the caster and its walkable bit the surface's. A ray that ends
// exactly on a surface hits it: the snap ray relies on that.
func (s worldScene) Ray(c Cast) (Hit, bool) {
	var origin, delta [3]float64
	for i := range origin {
		origin[i] = float64(c.Start[i])
		delta[i] = float64(c.End[i]) - origin[i]
	}
	length := math.Sqrt(delta[0]*delta[0] + delta[1]*delta[1] + delta[2]*delta[2])
	if length == 0 {
		return Hit{}, false
	}
	direction := [3]float64{delta[0] / length, delta[1] / length, delta[2] / length}
	w := s.w
	if c.PassProps && s.passing != nil {
		w = s.passing
	} else if c.PassUnscened && s.unscened != nil {
		w = s.unscened
	}
	distance, tri, ok := w.RayHit(origin, direction, length, s.cat(), nil)
	if !ok {
		return Hit{}, false
	}
	n := collision.TriangleNormal(tri, direction)
	return Hit{
		Point:       Vec{float32(origin[0] + direction[0]*distance), float32(origin[1] + direction[1]*distance), float32(origin[2] + direction[2]*distance)},
		Normal:      Vec{float32(n[0]), float32(n[1]), float32(n[2])},
		Entity:      tri.Owner, // the object that carries what stands on the face met (0: the map, or one that carries nothing)
		NotWalkable: tri.Surface&collision.NotGround != 0,
		Fraction:    float32(distance / length),
	}, true
}

// Sphere is the engine's sphere sweep through the map; a sphere that starts in contact is a hit at fraction 0. It meets the
// objects where the client's step poses them, when the scene has them so (OnWorldAs).
func (s worldScene) Sphere(c Cast) (Hit, bool) {
	return s.sphere(c, s.objects)
}

// SteppedSphere implements StepSweeper: Sphere with the objects where the client's step poses them.
func (s worldScene) SteppedSphere(c Cast) (Hit, bool) {
	if s.stepped == nil {
		return Hit{}, false
	}
	return s.sphere(c, s.stepped)
}

func (s worldScene) sphere(c Cast, objects Objects) (Hit, bool) {
	points := []contacts.V3{{}}
	if c.Segment != (Vec{}) {
		points = append(points, contacts.V3(c.Segment))
	}
	start, end := contacts.V3(c.Start), contacts.V3(c.End)
	var extra []*contacts.StaticShape
	if objects != nil {
		extra = objects(start, end, points, float64(c.Radius))
		if c.PassProps || c.PassUnscened {
			extra = slices.DeleteFunc(slices.Clone(extra), func(sh *contacts.StaticShape) bool { return sh.Unscened || c.PassProps && sh.Breakable })
		}
	}
	hit, ok := contacts.SceneSweepWith(s.w.Engine(), extra, start, end, points, c.Radius,
		s.cat(), contacts.CastOptions{HitTouching: true})
	if !ok {
		return Hit{}, false
	}
	walkable := true
	if hit.Shape != nil && hit.Triangle >= 0 {
		if mesh, ok := hit.Shape.Geometry.(*contacts.MeshShape); ok {
			walkable = mesh.Records()[hit.Triangle].Surface&collision.NotGround == 0
		}
	}
	var carrier uint32
	if hit.Shape != nil {
		carrier = hit.Shape.Owner
	}
	object := hit.Shape != nil && carrier == 0 && slices.Contains(extra, hit.Shape)
	return Hit{Point: Vec(hit.Point), Normal: Vec(hit.Normal), NotWalkable: !walkable, Fraction: hit.Fraction, Entity: carrier, Object: object}, true
}

// FacesNear implements FaceProber: the map's triangles within the radius of the point (collision.World.FacesNear).
func (s worldScene) FacesNear(at Vec, radius float32) ([]Face, bool) {
	if s.w == nil {
		return nil, false
	}
	near := s.w.FacesNear([3]float64{float64(at[0]), float64(at[1]), float64(at[2])}, float64(radius), s.cat())
	out := make([]Face, len(near))
	for i, f := range near {
		out[i] = Face{UpY: f.Normal[1], NotWalkable: f.Surface&collision.NotGround != 0, Distance2: f.Distance2}
	}
	return out, true
}

// Capsule sweeps the capsule by nothing, so the engine reports what it touches where it stands.
func (s worldScene) Capsule(c Cast) bool {
	axis := sub(c.End, c.Start)
	start, points := contacts.V3(c.Start), []contacts.V3{{}, contacts.V3(axis)}
	_, met := contacts.SceneSweepWith(s.w.Engine(), s.extra(start, start, points, c.Radius), start, start, points, c.Radius,
		s.cat(), contacts.CastOptions{HitTouching: true})
	return met
}
