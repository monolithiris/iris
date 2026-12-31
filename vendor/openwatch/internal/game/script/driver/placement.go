// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"
	"openwatch/internal/game/barred"
	"openwatch/internal/game/collision"

	"openwatch/internal/game/placement"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The evaluators the placement graphs read an entity's pose with: its position in the world (0xce62f0 to 0xd22d50) and the
// way it aims (0xce1710 to 0xd20320). HYPOTHESIS for both meanings, from how the graphs use them; refuted by a retail value
// at a known pose that differs.
const (
	visualPosition = stuname.STUConfigVarGetEntityVisualPosition
	visualFacing   = stuname.STUConfigVarGetEntityVisualFacingVector
)

var (
	_ nodes.PlacementWorld = (*BodyWorld)(nil)
	_ nodes.AimWorld       = (*BodyWorld)(nil)
)

// placementNative answers visualPosition and visualFacing: of the body and its partner both, of a made entity its place;
// null for what is not known.
func (w *BodyWorld) placementNative(class string, cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	if class != visualPosition && class != visualFacing {
		return nil, false
	}
	entity := w.body
	if instance != nil {
		entity = expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil))
	}
	self := w.isSelf(entity)
	if class == visualPosition {
		if self && w.Origin != nil {
			return *w.Origin, true
		}
		if w.Made != nil {
			if place, ok := w.Made.Place(entity); ok {
				return place, true
			}
		}
		return nil, true
	}
	if !self {
		return nil, true
	}
	if w.View != nil {
		return *w.View, true
	}
	if yaw, ok := w.yawRadians(); ok {
		return expr.Vec3{X: expr.F32(math.Sin(yaw)), Z: expr.F32(math.Cos(yaw))}, true
	}
	return nil, true
}

// sightHeight is how far over the feet a line of sight ends, m, in place of the model's hard point. HYPOTHESIS: the client
// takes the animated bone (0x1ae5f30, 0xc091d0). It matters only to a line that grazes geometry.
const sightHeight = 1.5

// Place implements nodes.PlacementWorld. It is false, and the state waits, without a collision that sweeps or while the place
// of the entity to be seen is not known.
func (w *BodyWorld) Place(q placement.Query) (placement.Answer, bool) {
	if world, sweeps := w.Collision.(SweptCollision); sweeps {
		if sight, known := w.sightOf(q); known {
			return placement.Compute(world.PlacementScene(), q, sight), true
		}
	}
	return placement.Answer{}, false
}

// sightOf is the line of sight a query asks for; false for an entity that exists at a place that is not known.
func (w *BodyWorld) sightOf(q placement.Query) (placement.Sight, bool) {
	seen := q.Sight
	if seen == 0 {
		return placement.Sight{State: placement.NoSight}, true
	}
	var feet expr.Vec3
	known := false
	if w.Origin != nil && w.isSelf(seen) {
		feet, known = *w.Origin, true
	} else if made := w.Made; made != nil && made.Exists(seen) {
		feet, known = made.Place(seen)
	} else if !w.EntityValid(seen) {
		return placement.Sight{State: placement.MissingSight}, true
	}
	if !known {
		return placement.Sight{}, false
	}
	eyes := placement.Vec{float32(feet.X), float32(feet.Y + sightHeight), float32(feet.Z)}
	return placement.Sight{State: placement.SeenEntity, Entity: seen, Target: eyes}, true
}

// FindAim implements nodes.AimWorld: the aim finder's cast from the body's eye along its view. False without a collision that
// sweeps, and for an entity whose eye and view are not known (Aim): any but the body.
func (w *BodyWorld) FindAim(entity uint32, q placement.AimQuery) (placement.AimAnswer, bool) {
	swept, ok := w.Collision.(SweptCollision)
	if !ok {
		return placement.AimAnswer{}, false
	}
	eye, view, ok := w.Aim(entity)
	if !ok {
		return placement.AimAnswer{}, false
	}
	if q.FromDrawn && w.Drawn != nil { // the eye over the drawn feet (glorp-doom's BodyWorld.DrawnAim)
		eye = expr.Vec3{X: w.Drawn.X, Y: expr.F32(eye.Y - w.Origin.Y + w.Drawn.Y), Z: w.Drawn.Z}
	}
	q.Eye = placement.Vec{float32(eye.X), float32(eye.Y), float32(eye.Z)}
	q.View = placement.Vec{float32(view.X), float32(view.Y), float32(view.Z)}
	q.Barred = func(from, to [3]float64) ([3]float64, bool) {
		return barred.Query(w.barredHeight(), w.barredAreas(), nil, from, to)
	}
	scene := swept.PlacementScene()
	if teamed, ok := w.Collision.(TeamSweptCollision); ok {
		scene = teamed.PlacementSceneAs(teamCategory(w.Filter | w.Team))
	}
	return placement.FindAim(scene, q), true
}

// teamCategory is the team proxy category of a filter word, as the client's 0xBCAA70 reads its team bits: 0x800000
// (team 0) 0x08, 0x1000000 (team 1) 0x10, else 0x18 (an unknown word too: the mover's, both teams'). The finder's queries
// (0xC8EB30 puts it in its query filter's word +0, 0xCA0E50 likewise) so pass a surface whose mask holds only the other
// team's bit, as the body itself does (after glorp-doom's driver.teamCategory).
// shortcut: the queries' other filter words (mask 0x1081, class key 5) are not ported; upgrade with a game run of a slam
// aimed onto an object the server makes.
func teamCategory(filter uint64) int {
	switch {
	case filter&0x800000 != 0:
		return collision.Team0
	case filter&0x1000000 != 0:
		return collision.Team1
	}
	return collision.Team0 | collision.Team1
}
