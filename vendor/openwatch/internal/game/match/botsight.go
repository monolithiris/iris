// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "openwatch/internal/game/query"

// The fillers' shared sight (Play vs AI): a match-wide cache of the sight rays a filler asks, so that the ray from a bot's eye to a foe's
// middle runs once in sightFresh ticks while neither end has moved sightSlack, not once a tick for each place that asks it (skilledTarget
// for the held target every tick and the others on its scans, allyBelow for a heal, a trace). A look goes from the bot's eye to the
// target's middle with the AI perception filter. Barrier receivers let that ray pass. A bot can keep sight of a
// target that stepped behind a wall for sightFresh ticks (100 ms), under the fastest level's reaction (0.16 s).
//
// Rays are not shared across a pair the other way round: from the other's eye to this one's middle is another ray (the eyes stand
// higher than the middles), and a bot over a ledge may see a head that cannot see it.
//
// sightBudget caps the new rays of a tick over the whole match: a look past it reuses one no older than sightStale ticks when the ends
// are where they were, and only a scan's look does (the held target's look always runs when it is due), so a brawl of 11 bots that all
// scan on one tick spreads its rays over the next few rather than taking the tick.

const (
	sightFresh  = 6    // ticks a look holds while neither end moved sightSlack
	sightSlack  = 0.75 // metres either end may move
	sightBudget = 16   // new rays a tick, match-wide, beyond which a scan reuses an older look
	sightStale  = 24   // ticks the oldest look a scan reuses over the budget is
	sightSweep  = 248  // ticks between sweeps of the looks no one asked again
)

// botSightCache is the cache's switch: the simulator turns it off to compare (OW_SIM_OFF=sight).
var botSightCache = true

type sightKey struct{ viewer, target uint32 }

type sightLook struct {
	tick     int
	from, to [3]float64
	clear    bool
}

// sightCache is the match's looks, and the counts the simulator reports.
type sightCache struct {
	looks              map[sightKey]sightLook
	tick, cast         int // the tick the budget counts, and the rays cast on it
	swept              int
	Asked, Rays, Spent int // looks asked, rays cast, looks over the budget that took an older one
}

// near is whether two points are within sightSlack of each other.
func sightNear(a, b [3]float64) bool {
	dx, dy, dz := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return dx*dx+dy*dy+dz*dz <= sightSlack*sightSlack
}

// botSight reports whether the bot's ray from its eye (from) to the target's middle (to) is clear, from a look that still holds or a new
// ray. held says it is the look at the target the bot holds, which the budget never puts off. A target hidden from the bot (the
// hidden-from rule STUConfigVarIsEntityInvisible, hiddenFrom: the body word's bits 8/9 and its Set Invisible states' radius, off and exempt list, as
// Sombra's Stealth) is not seen, before any look or ray: every bot target path (visibleFoe, seesFoe, skilledTarget, an ally's heal
// look) asks here, so a concealed body is neither picked, held nor aimed at while it is hidden from the bot (s197, user 2026-11-09:
// bots shot at Sombra in Stealth). Splash that reaches it anyway is the weapons'.
func (m *Match) botSight(p *Player, target uint32, from, to [3]float64, held bool) bool {
	if hidden, _ := m.hiddenFrom(target, p.body); hidden {
		return false
	}
	c := &m.sight
	if c.looks == nil {
		c.looks = map[sightKey]sightLook{}
	}
	if m.tick != c.tick {
		c.tick, c.cast = m.tick, 0
		if m.tick-c.swept >= sightSweep {
			c.swept = m.tick
			for k, l := range c.looks {
				if m.tick-l.tick > sightSweep {
					delete(c.looks, k)
				}
			}
		}
	}
	c.Asked++
	ray := query.SightRay{From: from, To: to, Filter: perceptionSightFilter, Caster: p.body, Target: target}
	if !botSightCache {
		c.Rays++
		return searchWorld{m}.Clear(ray)
	}
	key := sightKey{p.body, target}
	look, had := c.looks[key]
	same := had && sightNear(look.from, from) && sightNear(look.to, to) && m.tick >= look.tick
	if same && m.tick-look.tick < sightFresh {
		return look.clear
	}
	if same && !held && c.cast >= sightBudget && m.tick-look.tick < sightStale {
		c.Spent++
		return look.clear
	}
	c.cast++
	c.Rays++
	clear := searchWorld{m}.Clear(ray)
	c.looks[key] = sightLook{tick: m.tick, from: from, to: to, clear: clear}
	return clear
}
