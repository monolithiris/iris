// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The Set Invisible state is what
// the hidden-from relation STUConfigVarIsEntityInvisible reads. Its update copies its config
// vars into the state: m_detectionRadius (+0x108) +0x1e8 radius, m_isRevealed (+0x110) +0x1ec off,
// m_firstPersonInvisible (+0xe8) +0x1ed and m_thirdPersonInvisible (+0xf0) +0x1ee (the two flags / ANDed into 's
// outputs, which drops), m_detectingEntities (+0x128) the list +0x1f0 (count +0x1f8) that looks the viewer up in.
const (
	setInvisibleClass = stuname.STUStatescriptStateInvisible
	invisibleRadius   = stuname.M_detectionRadius
	invisibleOff      = stuname.M_isRevealed
	invisibleExempt   = stuname.M_detectingEntities
)

// noViewerDistance is the distance compares with a state's radius when there is no viewer (block loads a
// constant). PROVEN (hy1):.
const noViewerDistance = 1e9

// invisibleTo is the walk of over the Set Invisible states of a body's script that are on: one
// applies to the viewer when the viewer is not nearer than its radius (
// the distance), it is not off, and the viewer is not in its list. The client-only states (the owner's own view: Reinhardt's
// barrier, the pilot's mech fade) are the client's and never the server's. PROVEN (hy1): the list holds entity ids;
// is a linear search of the dword array +0x1f0 (count +0x1f8) for the viewer's dword +0xb0.
func invisibleTo(script *driver.BodyScript, viewer uint32, distance float64) bool {
	if script == nil || script.Comp == nil {
		return false
	}
	for _, s := range script.Comp.StatesOf(setInvisibleClass) {
		if !s.Active || s.Node.ClientOnly {
			continue
		}
		if radius := s.Field(invisibleRadius); radius != nil && distance < expr.ToFloat(s.Evaluate(radius, false), 0) {
			continue
		}
		if off := s.Field(invisibleOff); off != nil && expr.Truthy(s.Evaluate(off, false)) {
			continue
		}
		if list := s.Field(invisibleExempt); list != nil && viewer != 0 && slices.Contains(expr.Entities(s.Evaluate(list, false)), viewer) {
			continue
		}
		return true
	}
	return false
}

// hiddenBody answers STUConfigVarIsEntityInvisible for a player's body: the body's filter word decides first.
// With neither bit 8 nor bit 9 (concealBits) nobody is hidden from; with bit 8 the body is hidden from a viewer that is no ally
// , with bit 9 from every viewer, when one of its Set Invisible states applies to that viewer.
func (m *Match) hiddenBody(p *Player, viewer uint32) bool {
	bits := p.concealBits()
	if bits == 0 {
		return false
	}
	distance := float64(noViewerDistance)
	if viewer != 0 {
		if f, ok := (searchWorld{m}).Facts(viewer); ok {
			if f.Team == p.team && bits&concealAllBit == 0 {
				return false
			}
			d := [3]float64{f.Position[0] - p.mover.Position[0], f.Position[1] - p.mover.Position[1], f.Position[2] - p.mover.Position[2]}
			distance = math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
		}
	}
	return invisibleTo(p.bodyScript, viewer, distance)
}

// invisibleNotSolid is the Set Invisible state's "not solid" switch: ORs it over the entity's active states (+0x100)
// and hands it to the entity and its children (byte +0x24e bit 0), as the map objects take it
// (mapobjs.Runner.SwitchedOff).
const invisibleNotSolid = stuname.M_hideModel

// notSolid reports whether a server Set Invisible state of the body's script with m_hideModel is on (Moira's Fade 0F7C st18): the
// body is then no obstacle to the other bodies. The client-only states are the owner's view and never the server's.
func notSolid(script *driver.BodyScript) bool {
	if script == nil {
		return false
	}
	return compNotSolid(script.Comp)
}

// compNotSolid is notSolid for a script's component: a made entity's too (madeSolid).
func compNotSolid(comp *runtime.Component) bool {
	if comp == nil {
		return false
	}
	if comp.Hidden { // a Show or hide (STUStatescriptActionSetGameHideState) left it hidden: the same bit +0x24e bit 0
		return true
	}
	for _, s := range comp.StatesOf(setInvisibleClass) {
		if !s.Active || s.Node.ClientOnly {
			continue
		}
		if f := s.Field(invisibleNotSolid); f != nil && expr.Truthy(s.Evaluate(f, false)) {
			return true
		}
	}
	return false
}

// hiddenFromAll reports whether the player's body is hidden from every viewer: its word has bit 9 (concealAllBit, allies and its
// own client too) and one of its Invisible states applies with no viewer (hiddenBody). Such a body is no candidate of the
// searches and the entity-stage casts (searchWorld.Candidates). s116: D.Va's pilot rides hidden so (0x26A n137 + n1) inside the
// mech her controls drive; she stood at the mech's feet as a candidate of her own, and the searches' tie (the same axis, the same
// angle: Chain Hook's 0x1C8 n17 orders by angle) went to the pilot by her lower id: the hook took her, its line of sight to her
// (n100 -> #2413) met the mech, and the pull never began, while Echo's Duplicate copied the pilot. Echo's own parked body is hidden
// the same way while she drives a copy. HYPOTHESIS: the client's scan leaves such a body out (its candidates are the
// entity trees'; that a body hidden from all is out of them is not read); what would refute it: a stock search or cast that
// finds D.Va's pilot while she rides, or Echo's body during a Duplicate.
func (m *Match) hiddenFromAll(p *Player) bool {
	return p.concealBits()&concealAllBit != 0 && m.hiddenBody(p, 0)
}
