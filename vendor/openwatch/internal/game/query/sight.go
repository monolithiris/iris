// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// The points of a target the client's sight test casts to after the rays a search lists, after
// commit f10286ad (query/sight.go).
const (
	// hardPointsField is m_lineOfSightExtraRayCastHardPoints (+0x190): hard points of the candidate, a ray to each first.
	hardPointsField = stuname.M_lineOfSightExtraRayCastHardPoints
	// placesField is m_lineOfSightExtraRayCastPoints (+0x1A0): world places (evaluated with the candidate), a ray to each after the hard points.
	placesField = stuname.M_lineOfSightExtraRayCastPoints
	// offsetsField is m_lineOfSightExtraRayCastOffsets (+0x198): places in the candidate's frame, a ray to each after those. No state of the install
	// sets it (vm's MEASURED, every TrackTargets).
	offsetsField = stuname.M_lineOfSightExtraRayCastOffsets
	// sidesField is m_lineOfSightExtraRayCasts (+0x21C): two more rays across the line at the end.
	sidesField = stuname.M_lineOfSightExtraRayCasts
)

// HardPoints is a world that places its entities' hard points: where a hard point (by its whole id) of an entity's model is in
// the world; false for an entity whose model it does not know, or a node its model lacks.
type HardPoints interface {
	HardPoint(entity uint32, node uint64) ([3]float64, bool)
}

// namedAsker is an asker that knows the version tables' names (an instance's: runtime.Component.Names).
type namedAsker interface {
	Names() *expr.Names
}

// seesPoints reports whether a ray from the origin to one of the target's own points is clear, in the client's order (CODE
// , when the target has a model whose hard points it can pose, r12): each hard point of the list m_lineOfSightExtraRayCastHardPoints
// , each place of m_lineOfSightExtraRayCastPoints, each offset of m_lineOfSightExtraRayCastOffsets turned and placed by the
// target's transform; the centre hard point unless the list named it; then the
// target's base plus the low share of its height up, then the high hard point,
// else the base plus the high share of the height; and with m_lineOfSightExtraRayCasts two rays at the side height share
// of the height, across the line by the side width share of the width either way (: the side is up x (the
// low point - the origin), normalised). The numbers and the two hard points are expr.Names.Sight's.
//
// This tree's reading keeps the rays of m_secondaryLosChecks and the point m_lineOfSightOverrideEndPos under the flag m_useLineOfSightOverrideEndPos before these
// (visible), where vm's sends the low ray to m_lineOfSightOverrideEndPos whenever it is set and models no m_secondaryLosChecks (docs/KNOWN-GAPS.md,
// gap-sight-points). HYPOTHESIS, the bounds: the base is the feet, the height the body's, the width its
// diameter; a side ray off by a radius would show it. A hard point is placed in the target's bind pose (the world's
// HardPoint). UNKNOWN, not modelled: the component the centre hard point waits on; a target with
// component 0x80 casts its default ray by instead; m_lineOfSightBlockedByAllTeamCollision (+0x21B) casts first to the default point
// with the low-level flags 0x1081.
func seesPoints(w World, fields data.Object, a Asker, c Facts, from [3]float64, s expr.SightNames, clear func(to [3]float64) bool) bool {
	value := func(cfg any) expr.Value { return a.EvaluateForTarget(cfg, c.Entity) }
	points, _ := w.(HardPoints)
	hardPoint := func(node uint64) ([3]float64, bool) {
		if points == nil || node == 0 {
			return [3]float64{}, false
		}
		return points.HardPoint(c.Entity, node)
	}
	named := false
	for _, cfg := range items(fields[hardPointsField]) {
		hp, ok := value(cfg).(expr.Asset)
		if !ok {
			continue
		}
		named = named || hp.GUID == s.Centre
		if at, ok := hardPoint(hp.GUID); ok && clear(at) {
			return true
		}
	}
	for _, cfg := range items(fields[placesField]) {
		if at, ok := vectorOf(value(cfg)); ok && clear(at) {
			return true
		}
	}
	for _, cfg := range items(fields[offsetsField]) {
		if off, ok := vectorOf(value(cfg)); ok && clear(add(c.Position, turn(off, c.Yaw))) {
			return true
		}
	}
	if !named {
		if at, ok := hardPoint(s.Centre); ok && clear(at) {
			return true
		}
	}
	up := func(share float64) [3]float64 { return add(c.base(), [3]float64{0, c.Height * share, 0}) }
	low := up(s.Low)
	if clear(low) {
		return true
	}
	high, ok := hardPoint(s.High)
	if !ok {
		high = up(s.HighShare)
	}
	if clear(high) {
		return true
	}
	if !data.Truthy(fields[sidesField]) {
		return false
	}
	gap := sub(low, from)
	side := [3]float64{1, 0, 0}
	if across := [3]float64{gap[2], 0, -gap[0]}; length(across) > tiny {
		side = normal(across)
	}
	half := 2 * c.Radius * s.SideWidth
	mid := up(s.SideHeight)
	return clear(along(mid, side, half)) || clear(along(mid, side, -half))
}

// items are the config vars of a list config var (STUConfigVarArray's m_configVars), or the one config var given.
func items(cfg any) []any {
	o := data.Obj(cfg)
	if o == nil {
		return nil
	}
	if list, ok := o["m_configVars"].([]any); ok && o["m_expression"] == nil {
		return list
	}
	return []any{cfg}
}
