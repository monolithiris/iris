// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/server"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// The client's AND gate (execute 0x1b6eed0, tally 0x1b73bc0) counts the distinct sources, node and plug (written by
// 0x1b74220), that have arrived, and follows m_outPlug at the arrival that makes m_inputCount. A server that follows it at an
// earlier one begins the states behind it too soon.
const (
	andGateClass       = stuname.STUStatescriptAndGate
	buttonStateClass   = "STUStatescriptStateLogicalButton"
	buttonDownPlugName = "m_onGoingDownPlug"
)

// commandBit is the command bit of a logical button.
var commandBit = map[int]int{20: fire, 29: secondary, 35: shift, 36: ability2, 37: ultimate, 11: jump}

// buttonPress is buttons the script held for a while.
type buttonPress struct {
	game    *game
	buttons int
	tick    int
	ticks   int
}

// heroPick is a hero change of a game.
type heroPick struct {
	game *game
	hero string
	tick int
}

// joinWay is one way into a join: a networked state's transition, or a button state's going down.
type joinWay struct {
	state  int // its m_states index
	button int // of a button state's going down
	plug   string
}

// joinSeen is a join that frames can show.
type joinSeen struct {
	pos    int
	count  int
	ways   []joinWay
	begins []int // the networked states the way out begins
}

// seenJoins are the joins of a graph that frames can show, and how many others it has.
func seenJoins(g *graph.Graph) (out []joinSeen, unseen int) {
	all := append(slices.Clone(g.Nodes), g.States...)
	for _, gate := range g.Nodes {
		if gate == nil || gate.Class != andGateClass {
			continue
		}
		join := joinSeen{pos: gate.Pos}
		if v := gate.Field("m_inputCount"); v != nil {
			join.count = data.Int(v)
		}
		if join.count < 2 {
			unseen++
			continue
		}
		hidden := false
		visited := map[int]bool{}
		for _, from := range all {
			if from == nil || visited[from.Pos] {
				continue
			}
			visited[from.Pos] = true
			for path := range from.Plugs() {
				if !slices.ContainsFunc(from.Links(path), func(l graph.Link) bool { return l.Pos == gate.Pos }) {
					continue
				}
				way := joinWay{state: from.State, button: -1, plug: path}
				networked := from.IsState() && from.IsNetworked()
				switch {
				case networked && strings.HasPrefix(path, "m_transitionPlug["):
				case networked && from.Class == buttonStateClass && path == buttonDownPlugName:
					if v := from.Field("m_logicalButton.m_logicalButton"); v != nil {
						way.button = data.Int(v)
					}
					hidden = hidden || commandBit[way.button] == 0
				default:
					hidden = true
				}
				join.ways = append(join.ways, way)
			}
		}
		for _, l := range gate.Links("m_outPlug") {
			if next := g.Node(l.Pos); next != nil && next.IsState() && next.IsNetworked() && l.Input == "m_beginPlug" {
				join.begins = append(join.begins, next.State)
			}
		}
		if hidden || len(join.ways) < join.count || len(join.begins) == 0 {
			unseen++
			continue
		}
		slices.SortFunc(join.ways, func(a, b joinWay) int { return cmp.Or(a.state-b.state, strings.Compare(a.plug, b.plug)) })
		out = append(out, join)
	}
	return out, unseen
}

// checkJoins follows, for every hero change, the joins of the body's graphs: a state a join begins comes on only after all its
// ways have. Catches: a join that fires at its first arrival (before 2026-10-18 Deadeye ended at once).
func (rep *report) checkJoins() *rule {
	r := &rule{name: "join_waits", client: "a join (STUStatescriptAndGate) follows its way out only when m_inputCount distinct sources have arrived (execute 0x1b6eed0, tally 0x1b73bc0, sources 0x1b74220)"}
	cache := map[int][]joinSeen{}
	joinsOf := func(index int) []joinSeen {
		joins, ok := cache[index]
		if !ok {
			if g := rep.s.deps.Graphs.Graph(index); g != nil {
				var unseen int
				if joins, unseen = seenJoins(g); unseen > 0 {
					r.cannot(fmt.Sprintf("%04X", index), "graph %04X has %d joins that frames cannot show", index, unseen)
				}
			}
			cache[index] = joins
		}
		return joins
	}
	deadeye := false    // a body of the hero whose ultimate the script cancels was made and lived through the Deadeye's presses
	var absent []string // that hero's bodies that were not there for the presses, and why
	for _, p := range rep.picks {
		end := math.MaxInt
		for _, o := range rep.picks {
			if o.game == p.game && o.tick > p.tick {
				end = min(end, o.tick)
			}
		}
		made, played := rep.judgeJoins(r, p, end, joinsOf)
		if made && p.hero == deadeyeHero {
			if played == "" {
				deadeye = true
			} else {
				absent = append(absent, fmt.Sprintf("%s's %s %s", p.game.name, p.hero, played))
			}
		}
	}
	if r.checked == 0 {
		switch {
		case deadeye:
			r.fail("no join was judged, and a %s lived through the script's presses: secondary fire and the channel's end are the two ways into 0x22F pos 8", deadeyeHero)
		case len(absent) > 0:
			r.cannot("deadeye not played", "no state a judged join begins came on; the script's Deadeye found no living body: %s", strings.Join(absent, "; "))
		default:
			r.cannot("no join", "no state a judged join begins came on")
		}
	}
	return r
}

// deadeyeHero is the hero whose ultimate the script cancels.
const deadeyeHero = "Cassidy"

// judgeJoins judges the joins of the body a pick made, up to the tick end. made says whether there
// was one (a pick outside a spawn room makes none), and, when the body was not there for every press the script gave it, why
// (played empty when it was). A pick while dead makes the body only at the respawn (the mode graph's message.respawn_time, which
// the body script 0x0C8E waits out: match/respawn.go), and a dead body takes no input, so its presses reach no state: the
// script's Deadeye in Deathmatch, whose D.Va self-destruct kills the Junkrat player before the Cassidy pick.
func (rep *report) judgeJoins(r *rule, p heroPick, end int, joinsOf func(int) []joinSeen) (made bool, played string) {
	g := p.game
	player := g.ownEntity()
	var body uint32
	madeAt, diedAt := -1, -1
	only := *g
	only.frames = nil
	for _, f := range g.frames {
		if f.tick >= p.tick && f.tick < end {
			only.frames = append(only.frames, f)
		}
	}
	for _, f := range only.frames {
		for _, e := range f.frame.Entities {
			if body == 0 && e.Op == world.OpCreate && isBodyOf(e.Entity, player) { // the first: a respawn's is another life
				body, madeAt = e.Entity, f.tick
			}
		}
		for _, m := range f.frame.Reliable {
			if body != 0 && diedAt < 0 && m.ID == messages.DeathNoticeID {
				diedAt = f.tick
			}
		}
	}
	if body == 0 {
		return false, ""
	}
	for _, b := range rep.presses {
		if b.game != g || b.tick < p.tick || b.tick >= end {
			continue
		}
		switch {
		case b.tick < madeAt:
			played = fmt.Sprintf("was made at tick %d, after a press at tick %d", madeAt, b.tick)
		case diedAt >= 0 && diedAt <= b.tick+b.ticks:
			played = fmt.Sprintf("died at tick %d, before a press at tick %d ended", diedAt, b.tick)
		}
		if played != "" {
			break
		}
	}
	// held says the button was down at some time from the tick its state came on: the frame that shows it can come after a short press
	held := func(button, from, to int) bool {
		return slices.ContainsFunc(rep.presses, func(b buttonPress) bool {
			return b.game == g && b.buttons&commandBit[button] != 0 && b.tick < to && b.tick+b.ticks >= from
		})
	}
	type watch struct {
		came  []bool
		since []int // the tick a way's state came on, -1 while it is off
		begun []bool
	}
	watches := map[[2]int]*watch{} // by instance and join
	err := rep.bodyChunks(&only, body, forHero(rep.hero(p.hero)), func(tick int, b *decode.ClientBody) {
		for _, inst := range slices.Sorted(maps.Keys(b.Instances)) { // in order: the first unknown is the same every run
			index := b.Instances[inst]
			on := func(state int) bool { return b.States[[2]int{inst, state}] }
			for _, join := range joinsOf(index) {
				w := watches[[2]int{inst, join.pos}]
				if w == nil {
					w = &watch{came: make([]bool, len(join.ways)), since: slices.Repeat([]int{-1}, len(join.ways)), begun: make([]bool, len(join.begins))}
					watches[[2]int{inst, join.pos}] = w
				}
				for i, way := range join.ways {
					if !on(way.state) {
						w.since[i] = -1
						continue
					}
					if w.since[i] < 0 {
						w.since[i] = tick
					}
					if way.button < 0 || held(way.button, w.since[i], tick) {
						w.came[i] = true
					}
				}
				began := false
				for i, state := range join.begins {
					now := on(state)
					if now && !w.begun[i] {
						began = true
						rep.joinLines = append(rep.joinLines, fmt.Sprintf("%7.2f s  %s: %s's join n%d of graph %04X begins state %d, ways come %v",
							float64(tick)*server.TickSeconds, g.name, p.hero, join.pos, index, state, w.came))
					}
					w.begun[i] = now
				}
				if !began {
					continue
				}
				r.checked++
				if slices.Contains(w.came, false) {
					r.fail("tick %d: %s's join n%d of graph %04X began its way out with only %v of its ways come", tick, g.name, join.pos, index, w.came)
				}
				clear(w.came)
			}
		}
	})
	if err != nil {
		r.cannot("unreadable", "%s's body %08X cannot be followed to its end: %v", g.name, body, err)
	}
	return true, played
}
