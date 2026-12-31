// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"slices"

	"openwatch/internal/catalog"
	"openwatch/internal/game/barred"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/mover"
)

// stepKillVolumes kills the players whose feet are inside a kill volume of the map: the damage areas that lie under the cliffs, in the
// water and in the pits, which the install's data gives; and the out-of-world solids (collision.Solid: the closed convex pieces of the
// collision chunk whose mask is 0x0002 alone), which King's Row, Hanamura, Dorado and others have where other maps have damage areas.
// The mover tests the feet against the solids in each tick of its own, and the match collects what it found (Mover.TakeOutOfWorld).
// A body dies in a solid, under one it fell through and 18 m past its top, but not at the floor of the spectator's camera, which a falling
// body goes through (#761). Both kills are the server's alone, the client knows neither. On every map a body that fell out of the world (Mover.FellOut) dies too, when nothing above it
// caught it, and one under the map record's barred height (underBarredHeight). It tests the player's own body and, while their
// controls drive a pet body (D.Va's mech), that body too: the mover the commands step is the one that goes through a volume.
// It is an outright kill (Combat.KillByWorld): every pool goes at once, and a hero with two forms dies in both, so a mech does not eject.
// The own body is tested first, so a driver whose own body rides inside the driven one (D.Va's pilot in her mech) dies with it. The
// driven pet then dies alone, as an undriven made entity does (stepMadeKillVolumes): its pools go to nothing, its own graphs end it
// (the tire's 0233 n98 on the 0x3E message) and give the controls back, and a driver whose own body stands elsewhere (Junkrat,
// parked where he cast the RIP-Tire) lives. A driven pet with no health, which cannot die there, takes its driver instead.
// HYPOTHESIS (the client has no rule; the tire's graphs 0232-0234 hold no out-of-bounds or barred-height node, s-pw 2026-12-06): the
// barred space kills what has health, as the damage areas do, not the body that steers it.
// Refuted by a retail Junkrat who dies when his tire falls off the map.
func (m *Match) stepKillVolumes() {
	floors := m.maps.MapGUID == catalog.PracticeRange.MapGUID
	for _, p := range m.players {
		if p.gone || !p.hasBody {
			continue
		}
		if m.combat.IsDead(p) {
			// a dead body falls (stepDeadBody): one that falls out of bounds is marked as the world's kill, not killed again, so
			// no resurrect brings it back there (WorldKillKind). Tested each tick, marked or not, so the mover's out-of-world note
			// of a marked body's fall is taken then and does not mark it again after a graph moved it to safe ground (s94).
			if p.driven() == nil {
				name := func() string { return p.Name() + "'s dead body" }
				m.killVolumesOn(name, p.mover, floors, false, func() bool { return !p.worldKilledNow() && m.markWorldKilled(p) })
			}
			continue
		}
		m.killVolumesOn(p.Name, p.mover, floors, p.hero.NPC, func() bool { return m.killByWorld(p) })
		d := p.driven()
		if d == nil || d.mover == p.mover || m.combat.IsDead(p) {
			continue
		}
		name := func() string { return fmt.Sprintf("%s's pet %08X (%04X)", p.Name(), d.pet.ID, d.definition&0xFFFF) }
		m.killVolumesOn(name, d.mover, floors, false, func() bool {
			if m.combat.Vitals(d.pet.ID) == nil {
				return m.killByWorld(p)
			}
			return m.killMadeByWorld(d.pet)
		})
	}
	m.stepBotKillVolumes()
	m.stepMadeKillVolumes()
}

// stepBotKillVolumes kills the training bots whose feet are in a kill marker (a damage area, an out-of-world solid) or under the
// map record's barred height, as a body there dies: the kill of the player whose push sent it, with that push's ability
// (combat.KillBotByWorld), else nobody's. After glorp-doom's stepKillVolumes, whose bots died under the map's kill height and
// in the volumes; the clip floors stay the players' alone. HYPOTHESIS, the same as the bodies' (the client has no rule):
// refuted by a retail training bot knocked off the Practice Range that stays alive below.
// shortcut: only the push window ends a bot's push (no landing or jump rule, as stepPushes has for players); add them if a
// bot's fall after a landing is ever credited wrongly.
func (m *Match) stepBotKillVolumes() {
	for _, b := range m.bots {
		if b.Dead {
			continue
		}
		why := m.inKillMarker(b.Position)
		if why == "" && m.barredHeight > barred.Height && b.Position[1] < m.barredHeight {
			why = fmt.Sprintf("under the map's barred height %.2f", m.barredHeight)
		}
		if why == "" {
			continue
		}
		if by, died := m.combat.KillBotByWorld(b); died {
			credit := "nobody's kill"
			if by != nil {
				credit = by.Name() + "'s kill"
			}
			m.logf("%s falls to its death, %s, at (%.1f, %.1f, %.1f): %s", b.Name, why, b.Position[0], b.Position[1], b.Position[2], credit)
		}
	}
}

// killVolumesOn kills (kill, true when it killed) what the body of that mover is when it is out of bounds: the player for their own
// body, the pet for one they drive. name is what dies, for the log, asked only when something dies. A unit, a body of a mission's NPC,
// lives in the solids of solidOnMainPath.
func (m *Match) killVolumesOn(name func() string, mv *mover.Mover, floors, unit bool, kill func() bool) {
	at := [3]float64{mv.Position[0], mv.Position[1], mv.Position[2]}
	dead := false
	die := func(format string, args ...any) {
		if !dead && kill() {
			dead = true
			m.logf(format, args...)
		}
	}
	for _, v := range m.volumes {
		if v.Inside(at) {
			die("kill volume %d: %s dies at (%.1f, %.1f, %.1f)", v.Placeable, name(), at[0], at[1], at[2])
			break
		}
	}
	if feet, solid, in := mv.TakeOutOfWorld(); in && !(unit && m.solidOnMainPath(feet)) {
		die("out of bounds: %s dies, in or under an out-of-world solid (y %.1f..%.1f) at (%.1f, %.1f, %.1f)", name(), solid.Min[1], solid.Max[1],
			feet[0], feet[1], feet[2])
	}
	if !dead && mv.FellOut() {
		die("out of bounds: %s dies, fallen out of the map (feet at y %.1f)", name(), at[1])
	}
	if !dead {
		if why := m.underBarredHeight(mv); why != "" {
			die("out of bounds: %s dies, %s", name(), why)
		}
	}
	if !dead {
		if face, met := mv.Underfoot(); met && m.clipOnlyNotGround(face.Mask, face.Surface) && math.Abs(face.Y-at[1]) < clipFaceNear {
			if why := m.clipOverMarker(at); why != "" {
				die("out of bounds: %s dies, %s", name(), why)
			}
		}
	}
	if floors && !dead {
		face, met := mv.Underfoot()
		if why := m.outOfBoundsFloor(face, met, at); why != "" {
			die("out of bounds: %s dies, %s", name(), why)
		}
	}
}

// killMadeByWorld takes every pool of a made entity with health that still lives (stepMadeKillVolumes); stepMade's death of a made
// entity with no health left then tells its graphs. False when it has no health or is already dying.
func (m *Match) killMadeByWorld(e *entities.Entity) bool {
	v := m.combat.Vitals(e.ID)
	if v == nil || e.Died() || e.Doomed() || v.Total() <= 0 {
		return false
	}
	v.ZeroAll()
	return true
}

// The map record's barred height (s150; replaces the last-resort fall distance fellTooFar, 12/18 m, which no data held). The
// client's barred-way query 0xC1F280 (barred.Query) answers "barred" for a point under the record's height (+0x114, from the
// map's 002 asset +0x204: graph.Store.BarredHeight) exactly as for a point in a counted damage area, and nothing else in the
// client reads that height (the getter 0x1B53D60's 14 callers: only 0xC1F466/0xC1F4C1/0xC1F510/0xC1FD49, all inside the
// query, read +0x114). Meteor Strike's graph treats that answer as a lethal pit (0xC51 n109 -> #11087 -> n115 -> n114: the
// landing falls into it, no impact) while its top-down view holds the body at the height (topDownStep), and the ledge finder and
// the placement aim refuse such points: the height bounds the play space from below as the damage areas do. HYPOTHESIS (the kill
// is the server's, the client has none to read): a body whose middle is under the height is in that barred space and dies as in a
// damage area. The middle is the capsule's (the point the top-down step asks the query from, P + H/2), so a body the view holds
// at the height, or one the slope crossing dips 0.16 m under it (s122), lives. Census (s150, every hosted map): no spawn point and
// no walkable floor joined to the spawns lies under it outside a marker (TestS150CensusFloorsUnderBarredHeight). A map that gives
// no height keeps the record's -10000 and this never kills there. Refuted by a retail body standing alive under its map's height.
func (m *Match) underBarredHeight(mv *mover.Mover) string {
	if m.barredHeight <= barred.Height {
		return ""
	}
	c := mv.Capsule()
	middle := float64(c.A[1]+c.B[1]) / 2
	if middle >= m.barredHeight {
		return ""
	}
	return fmt.Sprintf("under the map's barred height %.2f (body middle at y %.2f) at (%.1f, %.1f, %.1f)", m.barredHeight, middle,
		mv.Position[0], mv.Position[1], mv.Position[2])
}

// The Practice Range has no damage area, yet by menkai's notes a hero who drops past its fences dies in the retail game. The map's static mesh holds invisible
// slabs and slopes that stop characters only and have the surface flag for "no ground". HYPOTHESIS (from the same notes): to touch
// one is death. The rule does not ask that the body stands: a live session on 2026-10-15 showed that such a rule never fires, since a
// body slides down the slope and the mover then calls it airborne. The walkable invisible surfaces (ramps
// of other maps) are floors, so the flag decides. The face is the one the body's own ground probe met (mover.Mover.Underfoot, after
// LeSqueed's vm-casc-parser commit c0369669), which the probe meets in the air too: clip geometry is a face whose category mask has
// no bit but the characters' team proxies (collision.Mover) and the clip bit (the client-constants table's
// match.kill_floor.clip_bit, Deps.ClipBit).
// clipOnly is the category mask of clip geometry: a triangle with no other bit is invisible, met by characters alone.
func (m *Match) clipOnly() int { return collision.Mover | m.deps.ClipBit }

// outOfBoundsFloor says what the hero touches when the face its probe met is a not-walkable clip-only surface, else "".
func (m *Match) outOfBoundsFloor(face collision.Ground, met bool, feet [3]float64) string {
	if !met || face.Mask == 0 || face.Mask&^m.clipOnly() != 0 || face.Surface&collision.NotGround == 0 {
		return ""
	}
	return fmt.Sprintf("on an invisible not-walkable surface (mask 0x%x) at (%.1f, %.1f, %.1f)", face.Mask, feet[0], feet[1], feet[2])
}

// The clip floors over a kill marker (s89, Volskaya's pit north of the defenders' spawn, x -132..-76, z 70..91; community
// report "Volskaya kill volume, defenders spawn right side, missing"). Read from the map's collision: the pit's floor is a box of
// clip-only triangles (mask 0x1a: the clip bit 0x02 of match.kill_floor.clip_bit and the two team proxies; surface bit 1, not
// walkable) from y -28.74 to -26.30, and the out-of-world solid under it (y -31.64..-27.64, mask 0x02 alone) reaches up into it;
// the damage area's box 3 lies below both (y -32.5..-28.9). A body (or Sombra's beacon) that falls in rests on the clip box's top
// with its feet 1.3 m over the solid and 2.6 m over the area, so neither marker took it, nor did the last-resort fall (a body on a
// not-walkable face never stands, so TakeDrop counted no landing), and a Translocator thrown in took Sombra there alive.
// HYPOTHESIS (the kill is the server's, the client has none to read): a clip piece that reaches into a kill marker is the marker's
// own floor, out of bounds, so a body resting on its top dies as in the marker. It asks for a not-walkable clip-only face (so the
// walkable clip ramps and floors of the maps stay safe) and a marker inside the piece itself, between that face and the piece's
// next clip-only face below (so the not-walkable clip slopes that keep heroes off roofs, whose piece is the roof, stay safe).
// Refuted by a retail body standing alive on such a face (a Workshop probe on Volskaya's pit at (-102, -26.3, 80)).
const (
	clipFaceNear  = 1.0  // m: the face the ground probe met is the one the feet rest on when it is this close to them
	clipPieceDeep = 10.0 // m: how far under the face the piece's bottom face is looked for
	clipPieceStep = 0.1  // m: the step at which the piece's column is tested against the markers
	// clipFloorFlat is the least up part of the face's normal: a flat floor, on which a body rests, not a slope it slides down
	// to the floor below (HYPOTHESIS, ours). Census of the 19 Vs AI maps' collision (s89, 2-m columns over every marker): every one of
	// Volskaya's 344 columns is flat; of the other maps' clip-over-marker columns the flat ones are pit bottoms and the voids under
	// the maps (Havana 2863 at y -10.7, Junkertown 9407 at -16.1, Nepal 1260 at -114...), the sloped ones (Gibraltar 208 of 209,
	// Hanamura 51 of 54, Dorado 145 of 160) lie beside walkable floors in places, which this keeps safe.
	clipFloorFlat = 0.98
)

// clipOnlyNotGround reports whether a face of that mask and surface is clip geometry (no category bit but the team proxies' and
// the clip bit) that no body stands on.
func (m *Match) clipOnlyNotGround(mask, surface int) bool {
	return mask != 0 && mask&^m.clipOnly() == 0 && surface&collision.NotGround != 0
}

// inDamageArea reports whether the point is in a lethal damage area of the map and mode.
func (m *Match) inDamageArea(at [3]float64) bool {
	return slices.ContainsFunc(m.volumes, func(v mapobjs.Volume) bool { return v.Inside(at) })
}

// inKillMarker names the kill marker the point is in: a lethal damage area of the map and mode, or an out-of-world solid; "" for
// none.
func (m *Match) inKillMarker(at [3]float64) string {
	for _, v := range m.volumes {
		if v.Inside(at) {
			return fmt.Sprintf("kill volume %d", v.Placeable)
		}
	}
	if s, in := m.baseWorld().OutOfWorld(at); in {
		return fmt.Sprintf("out-of-world solid (y %.1f..%.1f)", s.Min[1], s.Max[1])
	}
	return ""
}

// clipOverMarker says why a body whose feet are at feet, on a not-walkable clip-only face, is out of bounds: the clip piece under
// the face reaches into a kill marker; else "".
func (m *Match) clipOverMarker(feet [3]float64) string {
	w := m.baseWorld()
	if w == nil {
		return ""
	}
	down := [3]float64{0, -1, 0}
	from := [3]float64{feet[0], feet[1] + clipFaceNear, feet[2]}
	d, top, ok := w.RayHit(from, down, 2*clipFaceNear, collision.Mover, nil)
	if !ok || !m.clipOnlyNotGround(top.Mask, top.Surface) || collision.TriangleNormal(top, down)[1] <= clipFloorFlat {
		return ""
	}
	topY := from[1] - d
	under := [3]float64{feet[0], topY - clipPieceStep/2, feet[2]}
	depth, bottom, ok := w.RayHit(under, down, clipPieceDeep, collision.Mover, nil)
	if !ok || bottom.Mask&^m.clipOnly() != 0 {
		return ""
	}
	for y := topY - clipPieceStep; y >= under[1]-depth; y -= clipPieceStep {
		if what := m.inKillMarker([3]float64{feet[0], y, feet[2]}); what != "" {
			return fmt.Sprintf("on a not-walkable clip floor (mask 0x%x, y %.1f) whose piece reaches into the %s at y %.1f, at (%.1f, %.1f, %.1f)",
				top.Mask, topY, what, y, feet[0], feet[1], feet[2])
		}
	}
	return ""
}

// stepMadeKillVolumes destroys the made entities with health (Sombra's Translocator beacon 0x1575, the turrets, the
// teleporters...) that are in a kill marker or rest on a clip floor over one, as a body there dies (stepKillVolumes): their pools
// go to nothing, and stepMade's death of a made entity with no health left tells their graphs (the beacon's 0x0C1A n201 then
// removes it, and the Translocator 0x0C19 n122 reads it destroyed: no translocate). HYPOTHESIS, the same as the bodies' (the
// client has no rule): the damage area of amount 100 hurts what has health, not only heroes; the beacon's own end is a
// ModifyHealth of 100 on itself (0x0C1A n255). Refuted by a retail Translocator thrown into a pit that stays and takes Sombra there.
func (m *Match) stepMadeKillVolumes() {
	if m.made == nil {
		return
	}
	for _, e := range m.made.Entities() {
		v := m.combat.Vitals(e.ID)
		if v == nil || e.Died() || e.Doomed() || v.Total() <= 0 {
			continue
		}
		at := [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
		if e.Body && !m.inDamageArea(at) && m.solidOnMainPath(at) {
			continue
		}
		why := m.inKillMarker(at)
		if why == "" {
			why = m.clipOverMarker(at)
		}
		if why != "" && m.killMadeByWorld(e) {
			m.logf("kill volume: made entity %08X (%04X) is destroyed, %s", e.ID, e.Definition&0xFFFF, why)
		}
	}
}

// solidOnMainPath reports whether the point is in an out-of-world solid and on the map's main path island all the same
// (nav.Grid.OnMainIsland, which the units' own 0xC87 n21 asks too): such a solid is no drop. DATA: Junkenstein's Revenge has four,
// in the doors its units come in by; the ways from the spawn points 0x313, 0x314 and 0x315 (0xCB3) to the castle go through them.
func (m *Match) solidOnMainPath(at [3]float64) bool {
	if _, in := m.baseWorld().OutOfWorld(at); !in {
		return false
	}
	grid := m.navigation()
	return grid != nil && grid.OnMainIsland(f32x3(at))
}
