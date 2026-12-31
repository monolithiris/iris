// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"slices"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// Aspects are the movement aspects a world's graphs hold (nodes.MovementAspect), in the order they came on: the heights its entity's
// way may drop and jump up by. The zero value holds none.
type Aspects struct {
	on []nodes.MovementAspect
}

// File keeps an aspect that is on (again, with its height now) or lets one go.
func (a *Aspects) File(m nodes.MovementAspect, on bool) {
	a.on = slices.DeleteFunc(a.on, func(x nodes.MovementAspect) bool { return x.Key == m.Key })
	if on {
		a.on = append(a.on, m)
	}
}

// Height is the height of the aspect of the class that came on last; false for none on. INFERRED (no client code reads either class): when
// two of one class are on, the latest decides, as the engine reads the latest of a kind of request (AIEngine.Intent).
func (a *Aspects) Height(class string) (float64, bool) {
	for i := len(a.on) - 1; i >= 0; i-- {
		if a.on[i].Class == class {
			return a.on[i].Height, true
		}
	}
	return 0, false
}

// Leaps are the drop and jump heights the lists' aspects give, metres: for each class the first list that holds one decides (a controller's
// graphs before its pawn's: INFERRED, no unit of the data holds the same class in both); none of the class gives 0.
func Leaps(lists ...*Aspects) (down, up float64) {
	pick := func(class string) float64 {
		for _, l := range lists {
			if l == nil {
				continue
			}
			if h, ok := l.Height(class); ok {
				return h
			}
		}
		return 0
	}
	return pick(nodes.JumpDownClass), pick(nodes.JumpUpClass)
}

// PathConstraintClass is STUStatescriptStatePathConstraint_DistanceFromTarget (role ai.target_area): m_targetPos, m_radius, m_height,
// m_minExtraCost, m_maxExtraCost, m_rejectInside and m_usage (STUAIPathEvalUsage: PATHFIND 0, POINTFIND 1; DATA, the enum the client
// registers).
const PathConstraintClass = "STUStatescriptStatePathConstraint_DistanceFromTarget"

// PathConstraint is one distance-from-target constraint that is on for the way search (m_usage PATHFIND): the cylinder of Radius round
// Center (an entity or a point), Height up and down, whose inside costs MinExtra to MaxExtra more or is not entered (Reject). What the
// search makes of it is nav.Constraint's reading (INFERRED: no client code).
type PathConstraint struct {
	Center             expr.Value
	Radius, Height     float64
	MinExtra, MaxExtra float64
	Reject             bool
}

// PathConstraints are the way search's constraints that are on, in the order they came on. One for the destination (POINTFIND) is not
// the way's: no instance of the data names one.
func (e *AIEngine) PathConstraints() []PathConstraint {
	var out []PathConstraint
	for _, k := range e.order {
		s := e.on[k]
		if s.Class != PathConstraintClass || expr.Int(s.Fields["usage"]) != 0 {
			continue
		}
		out = append(out, PathConstraint{
			Center: s.Fields["targetPos"], Radius: expr.Float(s.Fields["radius"]), Height: expr.Float(s.Fields["height"]),
			MinExtra: expr.Float(s.Fields["minExtraCost"]), MaxExtra: expr.Float(s.Fields["maxExtraCost"]), Reject: expr.Truthy(s.Fields["rejectInside"]),
		})
	}
	return out
}

var _ nodes.AspectWorld = (*BodyWorld)(nil)

// MovementAspect implements nodes.AspectWorld.
func (w *BodyWorld) MovementAspect(m nodes.MovementAspect, on bool) { w.Aspects.File(m, on) }
