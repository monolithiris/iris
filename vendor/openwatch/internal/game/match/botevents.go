// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/world"
)

// What the fillers hear and see happen (Play vs AI): a fixed ring of the match's recent events, a volley fired and an ultimate spent, by
// anyone (players too), so that a bot can turn to gunfire it does not see and answer an enemy ultimate without each bot reading every
// body's script. watchEvents fills it once a tick; a bot reads the ring (16 records, no allocation) and takes an event only after its
// level's reaction, so it reacts as late as it does to a target it sees.
//
// HYPOTHESIS (the server's design): gunfire is heard within hearReach, an ultimate is known within its hero's ultReach (the voice line
// carries further than the effect), and both are forgotten after eventMemory.

const (
	eventRingSize = 16
	hearReach     = 30.0 // metres within which a volley is heard
	shotGap       = 30   // ticks between one shooter's shot records: a minigun is one sound, not a ring full
	ultLook       = 2    // ticks between looks at the bodies' ultimate charge
	eventMemory   = 2.0  // seconds an event is acted on
	ultMemory     = 3.5  // seconds an ultimate is
	ultReachMost  = 30.0 // metres an ultimate is answered within, unless its hero's is named
)

type eventKind uint8

const (
	eventShot eventKind = iota + 1
	eventUlt
)

// combatEvent is one thing that happened.
type combatEvent struct {
	tick  int
	actor uint32 // its player entity
	word  uint64 // its player's filter word (Player.teamBit): whose foe it is (driver.IsHostile)
	at    [3]float64
	kind  eventKind
	hero  string
}

// eventRing is the match's recent events, newest at n-1 modulo the size, and what it watches to find them.
type eventRing struct {
	ring      [eventRingSize]combatEvent
	n         int
	volleyAt  map[uint32]int  // player entity -> the tick of the last volley it recorded
	shotAt    map[uint32]int  // and of its last shot record
	ultWasUp  map[uint32]bool // the body's ultimate was charged at the last look
	nextLook  int
	Pushed    [3]int // per kind, for the simulator
	Answered  int    // ultimates a bot answered (botsim)
	HeardTurn int    // looks a bot turned to a sound
}

func (r *eventRing) push(e combatEvent) {
	r.ring[r.n%eventRingSize] = e
	r.n++
	r.Pushed[e.kind]++
}

// botEvents is the event ring's switch: the simulator turns it off to compare (OW_SIM_OFF=events).
var botEvents = true

// ultReach (botheroes.go, from data/bot_heroes.json) is how far an enemy ultimate is answered: the reach of its effect, roughly, or
// ultReachMost.

// watchEvents records the tick's events: the volleys fired since the last look and the ultimates spent. Only a match with fillers looks.
func (m *Match) watchEvents() {
	if !botEvents {
		return
	}
	r := &m.events
	if r.volleyAt == nil {
		r.volleyAt, r.shotAt, r.ultWasUp = map[uint32]int{}, map[uint32]int{}, map[uint32]bool{}
	}
	looks := m.tick >= r.nextLook
	if looks {
		r.nextLook = m.tick + ultLook
	}
	for _, p := range m.players {
		if !p.hasBody || p.mover == nil || p.gone {
			continue
		}
		if at, ok := m.combat.LastVolleyTick(p.entity); ok && at != r.volleyAt[p.entity] {
			r.volleyAt[p.entity] = at
			if last, shot := r.shotAt[p.entity]; !shot || m.tick-last >= shotGap {
				r.shotAt[p.entity] = m.tick
				r.push(combatEvent{tick: m.tick, actor: p.entity, word: p.teamBit(), at: p.mover.Position, kind: eventShot, hero: p.hero.Name})
			}
		}
		if !looks {
			continue
		}
		script := p.bodyScript
		if script == nil || script.UltCost() <= 0 {
			continue
		}
		up := ultCharge(script) >= script.UltCost()
		if r.ultWasUp[p.body] && !up && !m.combat.IsDead(p) {
			r.push(combatEvent{tick: m.tick, actor: p.entity, word: p.teamBit(), at: p.mover.Position, kind: eventUlt, hero: p.hero.Name})
		}
		r.ultWasUp[p.body] = up
	}
}

// recent calls each event of the kind by a foe of the team that the bot has had time to react to (its skill's reaction) and still acts on, newest first,
// until it returns false.
func (m *Match) recent(p *Player, s *botSkill, kind eventKind, memory float64, each func(e *combatEvent) bool) {
	if !botEvents || s == nil {
		return
	}
	r := &m.events
	react := int(s.reaction / world.TickSeconds)
	most := int(memory / world.TickSeconds)
	for i := range min(r.n, eventRingSize) {
		e := &r.ring[(r.n-1-i)%eventRingSize]
		age := m.tick - e.tick
		if age > most+react {
			break // older ones are older still
		}
		if e.kind != kind || !driver.IsHostile(driver.WordParty(p.entity, p.teamBit()), driver.WordParty(e.actor, e.word)) || age < react {
			continue
		}
		if !each(e) {
			return
		}
	}
}

// heard is where the nearest gunfire the bot heard and does not see came from; false for none. A bot with a target hears nothing new.
func (m *Match) heard(p *Player) ([3]float64, bool) {
	s := p.bot.skill()
	if s == nil || p.mover == nil || p.bot.brain != nil && p.bot.brain.target != 0 {
		return [3]float64{}, false
	}
	at := p.mover.Position
	best, bestD, found := [3]float64{}, hearReach, false
	m.recent(p, s, eventShot, eventMemory, func(e *combatEvent) bool {
		if d := eventDist(at, e.at); d < bestD {
			best, bestD, found = e.at, d, true
		}
		return true
	})
	return best, found
}

// foeUltNear reports whether an enemy ultimate the bot has reacted to was spent within its reach of the bot.
func (m *Match) foeUltNear(c *botCtx) bool {
	at := c.p.mover.Position
	near := false
	m.recent(c.p, c.skill, eventUlt, ultMemory, func(e *combatEvent) bool {
		reach := ultReachMost
		if r, ok := ultReach[e.hero]; ok {
			reach = r
		}
		if eventDist(at, e.at) <= reach {
			near = true
			return false
		}
		return true
	})
	return near
}

func eventDist(a, b [3]float64) float64 {
	return math.Sqrt((a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2]))
}
