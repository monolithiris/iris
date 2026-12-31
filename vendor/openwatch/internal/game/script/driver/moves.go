// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// KitMove is a move the graphs ask of the body for its mover to walk: a dash (Dash, the blink's configuration), or a rewind to
// the place To (its history keeper's entry) held for Hold seconds.
type KitMove struct {
	Dash *nodes.Blink
	To   [3]float64
	Hold float64
}

var (
	_ nodes.BodyMover    = (*BodyWorld)(nil)
	_ nodes.Placer       = (*BodyWorld)(nil)
	_ nodes.Carrier      = (*BodyWorld)(nil)
	_ nodes.BodyPusher   = (*BodyWorld)(nil)
	_ nodes.HealthKeeper = (*BodyWorld)(nil)
)

// PoolsNow implements nodes.HealthKeeper: the body's own pools as combat last told them (SetPools); none for another entity
// or a body with no pools. The keeper samples its own entity's (after commit fcd879dc, which read
// them through the match's other entities).
func (w *BodyWorld) PoolsNow(entity uint32) ([3]float64, bool) {
	if entity != w.body || !w.HasPools {
		return [3]float64{}, false
	}
	return w.Pools.Now, true
}

// RestorePools implements nodes.HealthKeeper through Restore (nil: nothing is restored).
func (w *BodyWorld) RestorePools(entity uint32, to [3]float64) bool {
	if w.Restore == nil {
		return false
	}
	return w.Restore(entity, to)
}

// Teleport implements nodes.Placer: the feet are at the place at once, and the mover takes them from there (TakeMove). Only the
// script's own body is moved, and only for a host that takes server moves (ServerMoves). The owner's client runs TeleportTo as
// the base action, which moves nothing (nodes.Placer), so the move is Unpredicted: the owner gets its body's state
// (BodyScript.ServerMoves). Another entity is the match's to move (TeleportOther), after commit 91f8bac6.
func (w *BodyWorld) Teleport(entity uint32, to expr.Vec3) bool {
	if entity != w.body {
		return w.TeleportOther != nil && w.TeleportOther(entity, to)
	}
	if !w.ServerMoves || w.Origin == nil {
		return false
	}
	w.Origin = &to
	w.Moved, w.Unpredicted = true, true
	return true
}

// PlaceOwn implements nodes.OwnPlacer: the body goes to the position before its next command's step (Placed); the script's
// view of the body (Origin) stays where the step left it for the rest of the frame, as the owner's client's does. Another
// entity is Teleport's.
func (w *BodyWorld) PlaceOwn(entity uint32, to expr.Vec3) bool {
	if entity != w.body {
		return w.Teleport(entity, to)
	}
	if !w.ServerMoves || w.Origin == nil {
		return false
	}
	w.Placed = &to
	return true
}

// EndedUnpredicted implements nodes.UnpredictedEnder: a state of the body ended that its owner's client ends only when the
// chunk carrying the end arrives (BodyScript.EndInFlight), after commit 085b1968.
func (w *BodyWorld) EndedUnpredicted(entity uint32, graph, node, queued int) {
	if w.isSelf(entity) {
		w.UnpredictedEnd, w.UnpredictedEndGraph, w.UnpredictedEndNode, w.UnpredictedEndQueued = true, graph, node, queued
	}
}

// Carry implements nodes.Carrier: it counts the Attach states that hold the body (Carried).
func (w *BodyWorld) Carry(entity uint32, on bool) bool {
	if !w.ServerMoves || entity != w.body {
		return false
	}
	if on {
		w.Carried++
	} else {
		w.Carried = max(0, w.Carried-1)
	}
	return true
}

// Stands implements nodes.Placer: the body's place is its mover's, a made entity's the one its set holds.
func (w *BodyWorld) Stands(entity uint32) (expr.Vec3, bool) {
	if entity == w.body && w.Origin != nil {
		return *w.Origin, true
	}
	if w.Made != nil {
		if place, ok := w.Made.Place(entity); ok {
			return place, true
		}
	}
	if w.MarkerPlace != nil { // a TeleportTo to a point a search found (the map's markers run nothing: no made entity's place)
		return w.MarkerPlace(entity)
	}
	return expr.Vec3{}, false
}

// Dash implements nodes.BodyMover.
func (w *BodyWorld) Dash(b nodes.Blink) bool {
	if w.Moves == nil {
		return false
	}
	w.Moves(KitMove{Dash: &b})
	return true
}

// Rewind implements nodes.BodyMover.
func (w *BodyWorld) Rewind(at expr.Vec3, length float64) bool {
	if w.Moves == nil {
		return false
	}
	w.Moves(KitMove{To: [3]float64{at.X, at.Y, at.Z}, Hold: length})
	return true
}

// Push implements nodes.BodyPusher through Pushes.
func (w *BodyWorld) Push(entries []mover.VelocityEntry) bool {
	if w.Pushes == nil {
		return false
	}
	w.Pushes(entries)
	return true
}

// RunToward implements nodes.BodyDriver through Drive.
func (w *BodyWorld) RunToward(to expr.Vec3, stop float64) {
	if w.Drive != nil {
		w.Drive.RunToward(to, stop)
	}
}

// HoldInput implements nodes.BodyDriver through Drive.
func (w *BodyWorld) HoldInput(forward, right float64) bool {
	return w.Drive != nil && w.Drive.HoldInput(forward, right)
}

// ReleaseInput implements nodes.BodyDriver through Drive.
func (w *BodyWorld) ReleaseInput() {
	if w.Drive != nil {
		w.Drive.ReleaseInput()
	}
}

// FaceEntity implements nodes.BodyDriver through Drive.
func (w *BodyWorld) FaceEntity(entity uint32, offset expr.Vec3) bool {
	return w.Drive != nil && w.Drive.FaceEntity(entity, offset)
}

// StopFacing implements nodes.BodyDriver through Drive.
func (w *BodyWorld) StopFacing() {
	if w.Drive != nil {
		w.Drive.StopFacing()
	}
}

// FirstTagged implements runtime.TagFinder through FindTagged.
func (w *BodyWorld) FirstTagged(anyOf, allOf, noneOf []uint64) (uint32, bool) {
	if w.FindTagged == nil {
		return 0, false
	}
	return w.FindTagged(anyOf, allOf, noneOf)
}
