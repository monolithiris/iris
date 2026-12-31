// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"fmt"
	"slices"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/server"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// A hero in stealth, as an enemy's client draws it. The client's copy of an Invisible state hides nothing by itself: the body's
// filter word (component 26) decides, and the server sets the word from a state of its own.

const (
	filterComponent = 26
	concealedBit    = 0x100
)

// flag is something that is on or off, as the ticks at which it changed. It begins off.
type flag []struct {
	tick int
	on   bool
}

func (f *flag) set(tick int, on bool) {
	if on != f.now() {
		*f = append(*f, struct {
			tick int
			on   bool
		}{tick, on})
	}
}

func (f *flag) now() bool { return len(*f) > 0 && (*f)[len(*f)-1].on }

// at is the flag once the tick is done.
func (f flag) at(tick int) bool {
	on := false
	for _, change := range f {
		if change.tick > tick {
			break
		}
		on = change.on
	}
	return on
}

// madeBody is a body the server made for the game's own player.
type madeBody struct {
	entity uint32
	tick   int
	hero   uint64
}

// isBodyOf reports whether the entity is a body of the player entity: its number is the player's with a low byte.
func isBodyOf(entity, player uint32) bool {
	return player != 0 && entity != player && entity&^0xFF == player&^0xFF
}

// ownBodies are the bodies the game's own player was given, in order.
func (g *game) ownBodies() []madeBody {
	var player uint32
	var out []madeBody
	for _, f := range g.frames {
		for _, m := range f.frame.Reliable {
			if m.ID == messages.OwnEntityID {
				player = entityOf(m.Value["+0x78"])
			}
		}
		for _, e := range f.frame.Entities {
			if e.Op == world.OpCreate && isBodyOf(e.Entity, player) {
				hero, _ := e.Create.Components.Uint(heroComponent, 0)
				out = append(out, madeBody{e.Entity, f.tick, hero})
			}
		}
	}
	return out
}

// bodyAt is the newest of the game's own bodies at the tick; false before the first.
func (g *game) bodyAt(tick int) (madeBody, bool) {
	var newest madeBody
	for _, b := range g.ownBodies() {
		if b.tick <= tick {
			newest = b
		}
	}
	return newest, newest.entity != 0
}

// filterWords visits every filter word the game was sent, by a create or an update.
func (g *game) filterWords(visit func(tick int, entity uint32, word uint64)) {
	for _, f := range g.frames {
		for _, e := range f.frame.Entities {
			components := e.Update
			if e.Op == world.OpCreate {
				components = e.Create.Components
			}
			if word, ok := components.Uint(filterComponent, 0); ok {
				visit(f.tick, e.Entity, word)
			}
		}
	}
}

// concealStates are the states of a graph that hide its owner: the server's own and the clients'. A graph without the first has
// none of either here.
type concealStates struct {
	concealing, invisible []int
}

func concealStatesOf(g *graph.Graph) concealStates {
	var out concealStates
	for _, n := range g.States {
		switch {
		case n == nil:
		case n.Class == stuname.STUStatescriptStateAIUntargetable && n.Field(stuname.M_allowTargetableByTeam) != nil:
			out.concealing = append(out.concealing, n.State)
		case n.Class == stuname.STUStatescriptStateInvisible:
			out.invisible = append(out.invisible, n.State)
		}
	}
	if out.concealing == nil {
		return concealStates{}
	}
	return out
}

// checkConcealed judges the stealthy game's body in the other game's copy of the world. Catches: a stealth that runs its states and
// effects while the word stays as it was; the enemy's client went on drawing the body (live 2026-10-17).
func (rep *report) checkConcealed() *rule {
	r := &rule{name: "body_concealed", client: "an enemy's client hides a body for its Invisible states only while the body's filter word (component 26) has bit 8 or 9 (0xc1db30, called by 0x7ee5b0; for an ally bit 8 is not enough). The server sets bit 8 while its own state " + stuname.STUStatescriptStateAIUntargetable + " with a team that may still target the body is on, which the client builds as an empty base state: so the bit is on exactly while that state is on in the owner's copy, and always while the other copy runs " + stuname.STUStatescriptStateInvisible}
	if len(rep.games) != 2 || rep.stealthy != rep.games[1] {
		r.fail("the stealthy game is not the second of two: no other game's copy can be judged")
		return r
	}
	owner, other := rep.stealthy, rep.games[0]
	sombra := rep.hero("Sombra")
	judged := map[uint32]bool{}
	for _, body := range owner.ownBodies() {
		if body.hero == sombra && !judged[body.entity] {
			judged[body.entity] = true
			rep.judgeConcealed(r, owner, other, body)
		}
	}
	if len(judged) == 0 {
		r.fail("%s was given no body of Sombra's", owner.name)
	}
	return r
}

func (rep *report) judgeConcealed(r *rule, owner, other *game, body madeBody) {
	known := map[int]concealStates{}
	anyOn := func(b *decode.ClientBody, which func(concealStates) []int) bool {
		for instance, index := range b.Instances {
			states, ok := known[index]
			if !ok {
				if g := rep.s.deps.Graphs.Graph(index); g != nil {
					states = concealStatesOf(g)
				}
				known[index] = states
			}
			for _, state := range which(states) {
				if b.States[[2]int{instance, state}] {
					return true
				}
			}
		}
		return false
	}
	var concealing, invisible, bit flag
	watch := func(g *game, f *flag, which func(concealStates) []int) {
		err := rep.bodyChunks(g, body.entity, forHero(body.hero), func(tick int, b *decode.ClientBody) { f.set(tick, anyOn(b, which)) })
		if err != nil {
			r.fail("%s's copy of body %08X cannot be followed to its end: %v", g.name, body.entity, err)
		}
	}
	watch(owner, &concealing, func(s concealStates) []int { return s.concealing })
	watch(other, &invisible, func(s concealStates) []int { return s.invisible })
	other.filterWords(func(tick int, entity uint32, word uint64) {
		if entity == body.entity {
			bit.set(tick, word&concealedBit != 0)
		}
	})
	if len(concealing) == 0 {
		r.cannot("no stealth", "%s's stealth never came on: body %08X's concealing state stayed off", owner.name, body.entity)
	}
	var ticks []int
	for _, f := range []flag{concealing, invisible, bit} {
		for _, change := range f {
			ticks = append(ticks, change.tick)
		}
	}
	slices.Sort(ticks)
	for _, tick := range slices.Compact(ticks) {
		r.checked++
		on, drawn, sent := concealing.at(tick), invisible.at(tick), bit.at(tick)
		rep.concealLines = append(rep.concealLines, fmt.Sprintf("%7.2f s  body %08X: concealing state %v in %s's copy, Invisible %v in %s's, bit 0x%X there %v",
			float64(tick)*server.TickSeconds, body.entity, on, owner.name, drawn, other.name, concealedBit, sent))
		switch {
		case sent != on:
			r.fail("tick %d: body %08X's concealing state is %v in %s's copy, and bit 0x%X of the word %s has is %v", tick, body.entity, on, owner.name, concealedBit, other.name, sent)
		case drawn && !sent:
			r.fail("tick %d: %s runs body %08X's Invisible state without bit 0x%X in its word: it draws the body", tick, other.name, body.entity, concealedBit)
		}
	}
}
