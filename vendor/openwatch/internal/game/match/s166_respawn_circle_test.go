// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/server"
)

// Catches: the enemy respawn circle on the Tab scoreboard stepping (s166, user live 7cc6ed57: "enemy respawn loading circle on tab
// is laggy"). A dead body's respawn time #384 is counted down by 0x0C8E s1, a remote-synced timed chase (toward 0 at the
// default rate). Its values went in values-only deltas at most every LazyTicks (8 ticks, 128 ms): the circle moved at 8 Hz. They then
// went every tick, which kept the body's chunk in every frame while it counted (#487). The chase is now told once, its begin as its
// last time (chaseVar.RemotePayload, remoteFields' has_last), and the other client's copy counts down from there on its own
// on each tick: its value is the server's at every tick after, with #384 not sent again.
func TestS166AnEnemysRespawnTimeMovesOnTheOtherClientEveryTick(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}, acked: map[*Player]int{}}
	d := *deps
	d.Log = parentRuleLog{t}
	a.m = New(&d, game, guidname.CardMysteryHeroes, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	players := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	for _, p := range players {
		a.spawn(p)
	}
	viewer, foe := players[0], players[1]
	for i := 0; i < 60*62 && !(viewer.hasBody && foe.hasBody && foe.hero.GUID != 0); i++ {
		a.step()
	}
	if !viewer.hasBody || !foe.hasBody {
		t.Fatal("no bodies after a minute")
	}
	const graphIndex, chaseState, respawnTime = 0xC8E, 1, 384
	node := a.m.deps.Graphs.Graph(graphIndex).State(chaseState)
	if node == nil || node.Class != "STUStatescriptStateChaseVar" {
		t.Fatalf("%04X s%d is no chase", graphIndex, chaseState)
	}
	view := newRemoteView(t, a, viewer, foe.body, foe.hero.GUID)
	var told *timedCopy
	sentAfter := 0
	view.frame = func(tick int, f *decode.Frame) {
		for number, inst := range f.Instances {
			if view.client.Instances[number] != graphIndex {
				continue
			}
			if st, ok := inst.States[node.State]; ok && st.Active {
				told = newTimedCopy(t, node, st.Payload, 16*(foe.bodyScript.Frame+1))
			} else if _, ok := inst.Vars[respawnTime]; ok && told != nil {
				sentAfter++
			}
		}
	}
	a.onTick = func() { view.take(a.tick) }
	if !a.m.combat.Kill(foe, viewer) {
		t.Fatal("the kill was refused")
	}
	checked := 0
	for i := 0; i < 60; i++ {
		a.step()
		if told == nil {
			continue
		}
		server := expr.Float(foeVar(t, foe, graphIndex, respawnTime))
		if got := told.at(foe.bodyScript.Comp.Now); math.Abs(got-server) > 1e-3 {
			t.Fatalf("tick %d: the other client's copy of s%d has #%d at %v, the server %v", a.tick, chaseState, respawnTime, got, server)
		}
		checked++
	}
	if checked < 40 {
		t.Fatalf("the respawn chase s%d was told to the other client %d ticks before the end of 60: want it told once it begins", chaseState, checked)
	}
	if sentAfter > 0 {
		t.Errorf("#%d went %d times after its chase was told: want the copy to count it down", respawnTime, sentAfter)
	}
}

// timedCopy is another client's copy of a timed chase as an H = 0 payload left it (with has_last: start cur,
// last = the frame end it was applied at - t) and as its value read answers it at a time (toward the constant destination
// at the constant rate, by the ms since last).
type timedCopy struct {
	start, dest, rate float64
	last              int
}

func newTimedCopy(t *testing.T, node *graph.Node, p decode.Payload, frameEnd int) *timedCopy {
	t.Helper()
	last, ok := p["last"].(int)
	if !ok {
		t.Fatalf("the payload of state %d has no last time (%v): the other client's copy stands at its start", node.State, p)
	}
	rate := 1.0
	if o, ok := node.Fields["m_rate"].(data.Object); ok {
		rate = data.Float(o["m_value"])
	}
	dest := 0.0
	if o, ok := node.Fields["m_destination"].(data.Object); ok {
		dest = data.Float(o["m_value"])
	}
	// an H = 0 frame has no frame time: the decoder gives last = 16 - t
	return &timedCopy{start: expr.Float(p["cur"]), dest: dest, rate: rate, last: frameEnd - (16 - last)}
}

func (c *timedCopy) at(now int) float64 {
	step := c.rate * float64(now-c.last) / 1000
	if c.dest < c.start {
		return max(c.dest, c.start-step)
	}
	return min(c.dest, c.start+step)
}

// foeVar is the value of a variable of the body's instance of a graph, on the server.
func foeVar(t *testing.T, p *Player, graphIndex, id int) expr.Value {
	t.Helper()
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index == graphIndex {
			if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
				return v.Value()
			}
		}
	}
	t.Fatalf("the body has no #%d of %04X", id, graphIndex)
	return nil
}
