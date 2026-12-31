// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/packs"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
)

// What a filler's AI graphs ask of the world that the client has no record for (driver.AIHooks).

// botDifficulties are the difficulties the AI graphs know (0x0D89 n52 throws Mei's icicle on Hard and Legendary), by the bot's level.
// INFERRED: which level is which; no asset ties a Versus AI level to one.
var botDifficulties = [3]uint64{guidname.IdentifierDifficultyNormal, guidname.IdentifierDifficultyHard, guidname.IdentifierDifficultyLegendary}

func botDifficulty(level int) uint64 {
	if level < 1 || level > len(botDifficulties) {
		return botDifficulties[1] // as skill
	}
	return botDifficulties[level-1]
}

type seenCount struct{ n, until int }

const seenKept = 8 // ticks a count of who sees a body is good for: each costs a ray a player, and the graphs ask every tick

// seenByKept is seenBy for the controller's graphs, its answers kept for seenKept.
func (m *Match) seenByKept(br *botBrain) func(driver.SeenByQuery) (int, bool) {
	return func(q driver.SeenByQuery) (int, bool) {
		if c, ok := br.seenBy[q]; ok && m.tick < c.until {
			return c.n, true
		}
		n, ok := m.seenBy(q)
		if ok {
			if br.seenBy == nil {
				br.seenBy = map[driver.SeenByQuery]seenCount{}
			}
			br.seenBy[q] = seenCount{n, m.tick + seenKept}
		}
		return n, ok
	}
}

// seenBy counts the players that see a body, of its own side and of the other. It reads as a clear line, whatever way they face (INFERRED).
func (m *Match) seenBy(q driver.SeenByQuery) (int, bool) {
	seen := m.bodyOwner(q.Entity)
	if seen == nil || seen.mover == nil {
		return 0, false
	}
	n := 0
	for _, o := range m.players {
		if o == seen || o.mover == nil || o.body == 0 || q.ExcludeDead && m.combat.IsDead(o) {
			continue
		}
		if ally := o.team == seen.team; ally && !q.Allies || !ally && !q.Enemies {
			continue
		}
		if unitDist(o.mover.Position, seen.mover.Position) <= q.Within && m.sees(o, seen) {
			n++
		}
	}
	return n, true
}

// onMainIsland reports whether a point is on the walkable ground the map's main parts share (STUConfigVarIsPositionOnMainPathIsland):
// 0x0D30 n19 throws Sombra's translocator, and 0x0C40 rolls Cassidy, only where that holds. Without navigation it is safeGround.
func (m *Match) onMainIsland(point [3]float64) bool {
	grid := m.navigation()
	if grid == nil {
		return m.safeGround(point)
	}
	island, on := grid.ColumnIsland([3]float32{float32(point[0]), float32(point[1]), float32(point[2])})
	return on && island.Main && m.safeGround(point)
}

const (
	volumeKept   = 62   // ticks an answer of heldVolume stands: it looks through the whole map's volumes
	volumeWithin = 40.0 // metres to the volume at most: what 0x0D43 n2 takes
)

func (m *Match) heldVolumeKept(p *Player, br *botBrain, q driver.VolumeQuery) int {
	if m.tick >= br.volumeDue {
		br.volume, br.volumeDue = m.heldVolume(p, q), m.tick+volumeKept
	}
	return br.volume
}

// heldVolume is the tactical volume nearest a place that the bot's side holds, -1 for none. INFERRED, as the influence map is the stock server's:
// a side's influence in a volume is its living bodies within allyNear of the centre, the bot itself left out, so there is a team mate to go back to.
func (m *Match) heldVolume(p *Player, q driver.VolumeQuery) int {
	grid := m.navigation()
	if grid == nil {
		return -1
	}
	at, best, near := [3]float64{q.At.X, q.At.Y, q.At.Z}, -1, math.Inf(1)
	for id := 0; ; id++ {
		v, ok := grid.TacticalVolume(id)
		if !ok {
			return best
		}
		centre := [3]float64{float64(v.Centroid[0]), float64(v.Centroid[1]), float64(v.Centroid[2])}
		far := unitDist(at, centre)
		if far > volumeWithin || far*far-q.PackBonus >= near || q.MainIsland && !grid.MainIsland(v.Island) {
			continue
		}
		if q.NoSpawns && (m.inServedRoom(p.team, centre) || m.inHostileRoom(p.team, centre)) {
			continue
		}
		allies, enemies := 0.0, 0.0
		for _, o := range m.players {
			if o == p || !o.hasBody || o.mover == nil || m.combat.IsDead(o) || flat(o.mover.Position, centre) > allyNear || !sameFloor(o.mover.Position, centre) {
				continue
			}
			if p.hostileTo(o) {
				enemies++
			} else {
				allies++
			}
		}
		if enemies > q.MostEnemies || allies-enemies < q.Advantage {
			continue
		}
		score := far * far
		if q.PackBonus > 0 && m.packIn(id) {
			score -= q.PackBonus
		}
		if score < near {
			best, near = id, score
		}
	}
}

// packIn reports whether a health pack lies in a tactical volume.
func (m *Match) packIn(id int) bool {
	if m.objects == nil {
		return false
	}
	return slices.ContainsFunc(m.objects.Runners, func(r *mapobjs.Runner) bool {
		if r.Gone || !packs.IsPad(r.Object) {
			return false
		}
		v, ok := m.navigation().TacticalVolumeAt([3]float32{float32(r.Position[0]), float32(r.Position[1]), float32(r.Position[2])})
		return ok && v.ID == id
	})
}

// recentDamage is what the hero bodies' 0x08B6 keeps in #6298 for the AI graphs (Sombra's return, Cassidy's roll): the damage a body took, held
// a third of a second to a second by the last hit's size (n13), then drained by 60 a second (n4). A filler's body does not run 0x08B6: it
// stops itself (n10, n11) before the filler has the controller that makes it a bot, and its clients know it so.
// shortcut: read from the pools once a tick, so a heal of the same tick hides as much of a hit; take the damage message when that matters.
type recentDamage struct {
	body         uint32
	last, recent float64
	hold         float64 // seconds before it drains
}

const (
	recentDamageVar   = 6298
	recentDamageDrain = 60.0
	recentDamageHold  = 0.33 // seconds at least, and one at most
)

func (h *recentDamage) take(body uint32, pools float64) {
	if h.body != body {
		*h = recentDamage{body: body, last: pools}
		return
	}
	if lost := h.last - pools; lost > 0 {
		h.recent += lost
		h.hold = max(h.hold, min(max(lost/recentDamageDrain, recentDamageHold), 1))
	} else if h.hold > 0 {
		h.hold -= world.TickSeconds
	} else {
		h.recent = max(0, h.recent-recentDamageDrain*world.TickSeconds)
	}
	h.last = pools
}

// graphVarStands answers a variable of the bot's body that its AI graphs ask and no graph of the body writes any more: true while the one that
// took its place has a value (bot_heroes.json, "graphVars"). Sombra's: 0x0D43 and 0x0D30 take #215, the time her translocator has left, for one
// that is out, and 0x0C19 keeps no time since it lasts for good, only its place (n64, #8925): unanswered, she threw it again, which took her
// back to it at full health, and never went back hurt.
func (m *Match) graphVarStands(p *Player, br *botBrain, next func(uint32, int) expr.Value) func(uint32, int) expr.Value {
	stands := heroGraphVars[p.hero.Name]
	return func(entity uint32, id int) expr.Value {
		if id == recentDamageVar && entity == p.body {
			return br.hurt.recent
		}
		if by, ok := stands[id]; ok && entity == p.body && p.bodyScript != nil {
			if v := p.bodyScript.Comp.EntityVar(by, false); v != nil && v.Value() != nil {
				return 1
			}
			return 0
		}
		if next == nil {
			return nil
		}
		return next(entity, id)
	}
}
