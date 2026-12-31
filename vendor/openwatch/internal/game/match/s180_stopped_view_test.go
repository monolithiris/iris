// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
)

// s180extras lists the instances a view holds on these players' bodies that the server no longer has (or holds under another
// graph), and the states it has on that the server has off. A body whose create came but no chunk yet is left out: the client
// holds the initial graphs it built itself until the body's first frame says which the server keeps.
func s180extras(v *clientview.Client, players []*Player) []string {
	var out []string
	for _, p := range players {
		e := v.Entity(p.body)
		if e == nil || e.Body == nil || len(e.Applied) == 0 {
			continue
		}
		live := map[int]int{}
		on := map[[2]int]bool{}
		for _, inst := range p.bodyScript.Comp.Instances() {
			if inst.Stopped || inst.Graph == nil {
				continue
			}
			live[inst.ID] = inst.Graph.Index
			for i := range inst.Graph.States {
				if st := inst.MadeState(i); st != nil && st.Active {
					on[[2]int{inst.ID, i}] = true
				}
			}
		}
		for id, g := range e.Body.Instances {
			if sg, ok := live[id]; !ok || sg != g {
				out = append(out, fmt.Sprintf("body %X: inst %d graph %X (server: %X, live %v)", p.body, id, g, sg, ok))
			}
		}
		for key := range e.Body.On() {
			if _, ok := live[key[0]]; ok && !on[key] {
				out = append(out, fmt.Sprintf("body %X: inst %d graph %X state %d on, off on the server", p.body, key[0], live[key[0]], key[1]))
			}
		}
	}
	return out
}

// s180: a Play vs AI match watched by its one player, whose client acknowledges what it gets: every filler's body as that
// client holds it, through 40 s of fighting. The client builds a filler's initial graphs itself at its create, 0x8B6 among
// them, which the server's filler does not keep; the body's first remote full frame drops it (a full frame destroys the
// instances it does not list). Catches: an instance the server stopped on a bot that stays in a viewer's model after that.
func TestS180BotInstancesTheServerStopsLeaveTheViewersModel(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{6, 6})
	if !ok {
		t.Skip("no Gibraltar")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 3}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	a := newBenchWith(t, game, nil)
	p := a.join(1, "blue", 0)
	v := viewOf(t, a, p)
	a.run(2)
	a.spawn(p)
	a.pick(p, strikeHero)
	untilControl(t, a, p)
	acked := 0
	seen, framed := map[string]bool{}, 0
	// an extra is stale when the next look (31 ticks on) still finds it: a stopped instance leaves the view with its body's next
	// frame, which a far filler gets some ticks later (2026-11-14: one server stop at tick 2955 left the view at 2963)
	before := map[string]bool{}
	for i := 0; i < 62*40; i++ {
		a.step()
		for box := a.boxes[p]; acked < len(box.entities); acked++ { // everything sent reached the client
			if u := box.entities[acked]; u.Stream != nil {
				if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
					s.Arrived(u.ChunkLast)
				}
			}
		}
		if i%31 != 0 {
			continue
		}
		bots := botsOf(a.m, 1)
		for _, b := range bots {
			if e := v.Entity(b.body); e != nil && len(e.Applied) > 0 {
				framed++
			}
		}
		now := map[string]bool{}
		for _, e := range s180extras(v, bots) {
			now[e] = true
			if before[e] && !seen[e] {
				seen[e] = true
				t.Errorf("tick %d: %s (and 31 ticks before)", a.tick, e)
			}
		}
		before = now
	}
	if framed == 0 {
		t.Fatal("the client got no frame of any filler")
	}
}

// s180: the teammate under Immortality Field leaves 1762 n13's reach for one frame, then is back for in frames, over and over,
// while the clients acknowledge 6 ticks (~100 ms) late. Each time the play 0x1763 is destroyed and made again, so a play made
// in one chunk, with its states on in the next, is gone before any chunk with it was acknowledged. The stock client destroys a
// gone instance before it reads the chunk's states, so a Gone sent while it has the states on never ends them
// or their effects (clientview Entity.LeftOn): the user's enemy Bastion kept the field's effect. Catches: such a Gone, on the
// teammate's own client (owner deltas) or the others (observers), and a chunk a client cannot read (states of an instance it
// already destroyed).
func TestS180PlayGoneBeforeItsChunkIsAcknowledgedEndsItsStates(t *testing.T) {
	t.Parallel()
	for _, in := range []int{1, 2, 3, 4} {
		t.Run(fmt.Sprint("in=", in), func(t *testing.T) { t.Parallel(); s180Flicker(t, in) })
	}
}

func s180Flicker(t *testing.T, in int) {
	const trip = 6
	x := s73New(t, "Baptiste", false)
	x.play(0.05, input{buttons: btnAbility2, pitch: 4000})
	x.idle(1.2)
	late := func() {
		for _, p := range x.order {
			box := x.a.boxes[p]
			for ; x.acks[p] < len(box.entities) && box.ticks[x.acks[p]] <= x.a.tick-trip; x.acks[p]++ {
				u := box.entities[x.acks[p]]
				if s, ok := u.Stream.(interface{ Arrived(int) }); ok && u.Stream != nil {
					s.Arrived(u.ChunkLast)
				}
			}
		}
	}
	frame := func() {
		x.drive(0.016, actor{x.me, steady(input{})}, actor{x.ally, steady(input{})}, actor{x.foe, steady(input{yaw: 32768})})
		late()
	}
	at := x.ally.mover.Position
	plays := map[int]bool{}
	for i := 0; i < 15*(in+1); i++ {
		for _, inst := range x.ally.bodyScript.Comp.Instances() {
			if !inst.Stopped && inst.Graph != nil && inst.Graph.Index == 0x1763 {
				plays[inst.ID] = true
			}
		}
		if i%(in+1) == 0 {
			x.placeFrom(x.ally, x.me, [3]float64{0, 0, 40})
		} else {
			x.ally.mover.Relocate(at)
		}
		frame()
	}
	x.ally.mover.Relocate(at)
	for i := 0; i < 90; i++ {
		frame()
	}
	if len(plays) < 5 {
		t.Fatalf("the teammate's 0x1763 played %d times", len(plays))
	}
	for vi, v := range x.views {
		e := v.Entity(x.ally.body)
		if e == nil {
			t.Fatalf("client %d has no teammate", vi)
		}
		for _, l := range e.LeftOn {
			t.Errorf("client %d: tick %d inst %d (graph %X) gone with state %d on", vi, l.Tick, l.Instance, l.Graph, l.State)
		}
		for _, extra := range s180extras(v, x.order) {
			t.Errorf("client %d: %s", vi, extra)
		}
	}
}
