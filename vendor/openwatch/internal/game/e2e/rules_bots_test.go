// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"maps"
	"slices"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/world"
)

// allyBit in a body's filter word puts it in a category that no body's filter stops: the bodies of a team walk through each other.
const allyBit = 0x10000000

// allyGrace is the seconds the word may take to follow a change of the bot's team or the player's.
const allyGrace = 1.0

// checkBotAllies judges the words of the map's own bots on each client; nil when the map has none. Catches: a bot whose word stayed
// as its create gave it when its team changed: on the Practice Range the client's mover and the server's then ended 8.9 m from each
// other.
func (rep *report) checkBotAllies() *rule {
	if rep.s.deps.Bots == nil {
		return nil
	}
	made := rep.s.deps.Bots.Make(rep.spec.MapGUID, func(uint64) bots.Speeds { return bots.Speeds{} })
	if len(made) == 0 {
		return nil
	}
	bodies := map[uint64]bool{}
	for _, b := range made {
		bodies[b.Body] = true
	}
	r := &rule{name: "bot_allies", client: "a bot's filter word (component 26) has bit 0x10000000 on a client exactly when the bot is on that player's team: the bit puts the body in a category no body's filter stops, so the client's mover walks through its allies and stops at the others, as the server's does"}
	for _, g := range rep.games {
		rep.judgeBotAllies(r, g, bodies)
	}
	return r
}

// botWord is a bot's word as a client has it.
type botWord struct {
	word    uint64
	team    int
	changed int // the tick its team or the ally bit last changed
	pending bool
}

func (rep *report) judgeBotAllies(r *rule, g *game, bodies map[uint64]bool) {
	grace := ticksOf(allyGrace)
	seen := map[uint32]*botWord{}
	var player uint32
	words := map[uint32]uint64{} // the words of entities that may turn out to be the player's
	team, changed := -1, 0
	judge := func(tick int, last bool) {
		for _, entity := range slices.Sorted(maps.Keys(seen)) {
			b := seen[entity]
			if !b.pending || team < 0 || !last && tick-max(b.changed, changed) < grace {
				continue
			}
			b.pending = false
			r.checked++
			if ally := b.word&allyBit != 0; ally != (b.team == team) {
				r.fail("%s, tick %d: bot %08X of team %d has the word %016X: its ally bit is %v and the player's team is %d", g.name, tick, entity, b.team, b.word, ally, team)
			}
		}
	}
	for _, f := range g.frames {
		for _, m := range f.frame.Reliable {
			if m.ID == messages.OwnEntityID {
				player = entityOf(m.Value["+0x78"])
			}
		}
		for _, e := range f.frame.Entities {
			components := e.Update
			switch e.Op {
			case world.OpDestroy:
				delete(seen, e.Entity)
				continue
			case world.OpCreate:
				components = e.Create.Components
				delete(seen, e.Entity)
				if !e.Create.Placeable && bodies[e.Create.Definition] && !components.Has(heroComponent) {
					seen[e.Entity] = &botWord{team: -1}
				}
			}
			word, ok := components.Uint(filterComponent, 0)
			b := seen[e.Entity]
			if !ok && (b == nil || e.Op != world.OpCreate) { // a bot made with no word is judged: it names no team
				continue
			}
			if b == nil {
				words[e.Entity] = word
				continue
			}
			of, one := teamOfWord(word)
			if !one {
				r.checked++
				r.fail("%s, tick %d: bot %08X's word %016X names no one team", g.name, f.tick, e.Entity, word)
				continue
			}
			if of != b.team || (word^b.word)&allyBit != 0 {
				b.changed, b.pending = f.tick, true
			}
			b.word, b.team = word, of
		}
		if word, ok := words[player]; ok {
			if of, one := teamOfWord(word); one && of != team {
				team, changed = of, f.tick
				for _, b := range seen {
					b.pending = b.team >= 0
				}
			}
		}
		judge(f.tick, false)
	}
	for _, b := range seen {
		b.pending = b.team >= 0
	}
	judge(rep.tick, true)
	if team < 0 && len(seen) > 0 {
		r.cannot(g.name, "%s was never told its player's team", g.name)
	}
}
