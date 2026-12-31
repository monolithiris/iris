// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

// AllyHost is a Host that knows the living allies of the querying pawn (its own team, itself left out), as FoeHost its foes.
type AllyHost interface {
	Allies(entity uint32) []uint32
}

// KindHost is a Host that knows what kind of entity a target is: a character (a hero's or a unit's body) and a game
// participant (a player's or an AI player's body), the record bits GetNumVisibleAITargets filters on (expr.AITargetRecord).
type KindHost interface {
	Kind(entity uint32) (character, participant bool)
}

// perceive tells a controller's engine what its pawn perceives this tick (driver.AIEngine.Perceive): its foes, its allies
// unless a DoNotPerceiveAllies state is on, and the entries of its perception allow list, each seen when the sight ray from the
// pawn reaches it past barriers (seesTarget), within the controller's perception range (perceptionPass), and no
// SuspendAIPerception state is on for the controller or its pawn (INFERRED from the name: while one is on the pawn sees nothing,
// and what it knew stays in its table).
func (s *Set) perceive(c *Entity) {
	p := s.byID[c.Pawn]
	foes, known := s.cfg.Host.(FoeHost)
	if p == nil || !known {
		return
	}
	radius, allowed := c.ai.PerceptionRange(c.ID, defaultPerceptionRange)
	if !allowed { // a SuspendAIPerception request answers no range: the suspension keeps the records it holds, in any range
		radius = defaultPerceptionRange
	}
	pass := perceptionPass{pawn: p.Position, radius: radius, suspended: !allowed || s.perceptionSuspended(c), held: map[uint32]bool{}}
	records, _ := c.ai.Records()
	for _, r := range records {
		pass.held[r.Entity] = true
	}
	kinds, _ := s.cfg.Host.(KindHost)
	var list []driver.Perceived
	add := func(entity uint32, ally bool) {
		at, _, placed := s.cfg.Host.Place(entity)
		if expr.NoEntity(entity) || !placed {
			return
		}
		listed, maySee := pass.takes(entity, at)
		if !listed {
			return
		}
		list = append(list, Perceived(entity, at, ally, maySee && s.seesTarget(p, entity), kinds))
	}
	for _, f := range foes.Foes(p.ID) {
		add(f, false)
	}
	if allies, ok := s.cfg.Host.(AllyHost); ok && c.ai.PerceivesAllies() {
		for _, a := range allies.Allies(p.ID) {
			add(a, true)
		}
	}
	if allow, listed := (TargetSelection{c.ai.StatesOf(allowLists)}).AllowList(); listed {
		for _, entity := range allow {
			add(entity, false)
		}
	}
	c.ai.Perceive(float64(c.comp.Now)/1000, p.Position, list)
}

// defaultPerceptionRange is a perceiver's range while no OverridePerceptionRange state is on: the 's range test
// starts from 10000 and takes the list's range in its place when the list holds one.
const defaultPerceptionRange = 10000

// perceptionPass is one controller's perception pass over its candidates: where its pawn stands, its perception range, whether
// its perception is suspended, and the entities its table holds a record of.
//
// The range is the 's: its pass writes a candidate's record only when the range test
// says it is not too far, and that test is the squared distance from the perceiver to the candidate against the
// square of the range (strictly greater is too far). The range is the last entry of the perceiver's list at +0x248 (count
// +0x250), whose entries are a key and a range: appends one (a negative range taken as 0) unless its key
// is in the list, removes a key's. So the newest OverridePerceptionRange state on is the range
// (driver.AIEngine.PerceptionRange; STUStatescriptStateOverridePerceptionRange m_perceptionRange, console offset 0xE8). A
// record the pass does not write goes: erases every record whose pass stamp (+0x88) is not the pass's, as the
// server's table drops an entity the host does not list (driver.AIEngine.Perceive).
type perceptionPass struct {
	pawn      expr.Vec3
	radius    float64
	suspended bool
	held      map[uint32]bool
}

// takes reports whether the pass lists a candidate standing at a place, and whether it may see it there: a candidate beyond
// the range is not listed; a suspended controller takes no new record and keeps the one it holds, unseen.
func (p perceptionPass) takes(entity uint32, at expr.Vec3) (listed, maySee bool) {
	dx, dy, dz := at.X-p.pawn.X, at.Y-p.pawn.Y, at.Z-p.pawn.Z
	if dx*dx+dy*dy+dz*dz > p.radius*p.radius {
		return false, false
	}
	if p.suspended {
		return p.held[entity], false
	}
	return true, true
}

// Perceived is one entity as a host lists it to an engine: its kind from the host where it knows one, and its health fraction
// where the host knows healths (PainHost.HealthShare), as the 's record writer takes it: the share
// clamped to [0, 1], 0 for a target with no health component (or no most health).
func Perceived(entity uint32, at expr.Vec3, ally, visible bool, kinds KindHost) driver.Perceived {
	seen := driver.Perceived{Entity: entity, Position: at, Visible: visible, Ally: ally}
	if kinds != nil {
		seen.Character, seen.Participant = kinds.Kind(entity)
	}
	if healths, ok := kinds.(interface {
		HealthShare(entity uint32) (float64, bool)
	}); ok {
		if share, known := healths.HealthShare(entity); known {
			seen.Health = max(0, min(1, share))
		}
	}
	return seen
}

// selected is the candidate the selection that is on rates best (TargetSelection.Pick), 0 for none: the records of the
// controller's table, or its allow list. No reach bounds it: the client's table holds every candidate and
// the engage state's range gates the fire, not the pick (before, a candidate farther than the engage state's reach was none,
// INFERRED, and a Nulltrooper 31 m from the player it saw stood in its ambush, 0xEB6, which ends on AICanSeeTarget).
func (s *Set) selected(c *Entity, selection TargetSelection) uint32 {
	p := s.byID[c.Pawn]
	if p == nil {
		return 0
	}
	records, _ := c.ai.Records()
	allow, listed := selection.AllowList()
	place := func(entity uint32) (expr.Vec3, bool) {
		at, _, ok := s.cfg.Host.Place(entity)
		return at, ok
	}
	candidates := Candidates(records, allow, listed, p.Position, rotationAxis(p.Rotation(), 2), place)
	pain, _ := s.cfg.Host.(PainHost)
	return selection.Pick(p.ID, candidates, pain)
}
