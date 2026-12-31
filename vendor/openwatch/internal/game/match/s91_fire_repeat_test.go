// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientview"
)

// s91 (community list: "gun/firing animation being repeated from third person perspectives (Reaper, Cassidy, Hanzo)"):
// another player's client must play a shooter's fire states as often as the server began them. A client starts a state when
// the frames turn it on, and again for an activation counter it has not played (the Anim's update: +0x44 & 7 against
// its played +0x340; an StEC record, as the one-shot volleys of Reaper, Cassidy and Hanzo only ever go, carries its counter off
// too); s91Plays counts those on each client from the chunks it applied, and the server's begins are its states' Counter steps.

// s91Fire is one shooter's script: a press (buttons, ticks held), then ticks of rest, repeated.
type s91Fire struct {
	hero  string
	press []knockStep
}

var s91Fires = []s91Fire{
	{"Reaper", []knockStep{{btnPrimary, 1}, {0, 60}, {btnPrimary, 1}, {0, 60}, {btnPrimary, 1}, {0, 60}}},
	{"Cassidy", []knockStep{{btnPrimary, 1}, {0, 50}, {btnPrimary, 1}, {0, 50}, {btnPrimary, 1}, {0, 50}}},
	{"Hanzo", []knockStep{{btnPrimary, 50}, {0, 90}}},
	{"Soldier: 76", []knockStep{{btnPrimary, 1}, {0, 30}, {btnPrimary, 1}, {0, 30}, {btnPrimary, 1}, {0, 60}}},
}

// s91Plays counts, per (graph, state) of an entity, the times the client's applied chunks start the state: a payload counter
// other than the one it holds (0 at first), on or off, or for a state without one off -> on.
func s91Plays(v *clientview.Client, entity uint32) map[[2]int]int {
	out := map[[2]int]int{}
	e := v.Entity(entity)
	if e == nil {
		return out
	}
	type seen struct {
		on      bool
		counter any
	}
	last := map[[2]int]seen{}
	graphs := map[int]int{}
	for _, a := range e.Applied {
		if a.Frame.Full() {
			for k, s := range last {
				last[k] = seen{false, s.counter}
			}
		}
		for id, item := range a.Frame.Instances {
			if item.Descriptor || graphs[id] == 0 {
				graphs[id] = item.Graph
			}
			if item.Gone {
				for k := range last {
					if k[0] == id {
						delete(last, k)
					}
				}
				continue
			}
			for index, st := range item.States {
				k := [2]int{id, index}
				prev := last[k]
				c, hasCounter := st.Payload["counter"]
				// a counter the client does not hold starts the state again, on or off (an StEC record: observers.Replica.Activity)
				var held any = 0
				if prev.counter != nil {
					held = prev.counter
				}
				if hasCounter && c != held || !hasCounter && st.Active && !prev.on {
					out[[2]int{graphs[id], index}]++
				}
				next := seen{st.Active, prev.counter}
				if hasCounter {
					next.counter = c
				}
				last[k] = next
			}
		}
	}
	return out
}

// s91Counters are the server's begins of each (graph, state) of the shooter's body since base (its states' Counter).
func s91Counters(p *Player) map[[2]int]int {
	out := map[[2]int]int{}
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, s := range inst.States() {
			out[[2]int{inst.Graph.Index, s.Index}] += s.Counter
		}
	}
	return out
}

func s91Hero(t *testing.T, names ...string) uint64 {
	t.Helper()
	for _, h := range testDeps(t).Heroes.All() {
		if slices.Contains(names, h.Name) {
			return h.GUID
		}
	}
	t.Fatalf("no hero %v", names)
	return 0
}

type s91Count struct{ server, shooter, ally, foe, late int }

// s91Net is how the clients' acknowledgements come back: delay ticks late, and every lose-th chunk's never (0: none lost).
type s91Net struct{ delay, lose int }

// s91Run fires one script and returns the counts of every state of the shooter's body that the server began or a client played.
func s91Run(t *testing.T, f s91Fire, net s91Net) (map[[2]int]s91Count, string) {
	t.Helper()
	game := practice([2]int{2, 2})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	shooter := s.a.join(1, "Shooter", 0)
	ally := s.a.join(2, "Ally", 0)
	foe := s.a.join(3, "Foe", 1)
	s.order = []*Player{shooter, ally, foe}
	views := []*clientview.Client{viewOf(t, s.a, shooter), viewOf(t, s.a, ally), viewOf(t, s.a, foe)}
	for _, p := range s.order {
		s.a.spawn(p)
	}
	names := []string{f.hero}
	if f.hero == "Cassidy" {
		names = append(names, "McCree")
	}
	s.a.pick(shooter, s91Hero(t, names...))
	s.a.pick(ally, tankHero)
	s.a.pick(foe, tankHero)
	acked := map[*Player]int{}
	ack := func() {
		for _, p := range s.order {
			box := s.a.boxes[p]
			for ; acked[p] < len(box.entities) && box.ticks[acked[p]] <= s.a.tick-net.delay; acked[p]++ {
				u := box.entities[acked[p]]
				// a lost datagram's record marked Resend (a body's full frame, stream.go Full) goes again and arrives: the loss model
				// drops only what the transport does not send again (s177f: the Range controller's frames moved the shooter's full
				// frame onto a lost slot, and his own stream waited for its ack for good)
				if net.lose != 0 && acked[p]%net.lose == net.lose-1 && !u.Resend {
					continue
				}
				if u.Stream != nil {
					if a, ok := u.Stream.(interface{ Arrived(int) }); ok {
						a.Arrived(u.ChunkLast)
					}
				}
			}
		}
	}
	idle := func(ticks int, buttons int) {
		for range ticks {
			s.drive(0.016, actor{shooter, steady(input{buttons: buttons, held: true})}, actor{ally, steady(input{})}, actor{foe, steady(input{})})
			ack()
		}
	}
	idle(90, 0)
	s.placeFrom(shooter, shooter, [3]float64{0, 0, 0})
	s.placeFrom(ally, shooter, [3]float64{4, 0, 2})
	s.placeFrom(foe, shooter, [3]float64{-4, 0, 6})
	idle(30, 0)
	base := s91Counters(shooter)
	plays := make([]map[[2]int]int, len(views))
	for i, v := range views {
		plays[i] = s91Plays(v, shooter.body)
	}
	runFrom := []int{s.a.tick, s.a.tick, s.a.tick}
	ch2From := []int{len(s.a.boxes[shooter].entities), len(s.a.boxes[ally].entities), len(s.a.boxes[foe].entities)}
	for _, step := range f.press {
		idle(step.ticks, step.buttons)
	}
	idle(30, 0)
	// a player who joins after the shots: its client is sent the body in full, with every state as it stands now
	late := s.a.join(4, "Late", 1)
	lateView := viewOf(t, s.a, late)
	s.a.spawn(late)
	s.a.pick(late, tankHero)
	s.order = append(s.order, late)
	lateBase := s91Counters(shooter)
	idle(30, 0)
	off := map[[2]int]bool{} // the shooter's states that are off now
	for _, inst := range shooter.bodyScript.Comp.Instances() {
		for _, st := range inst.States() {
			if !st.Active && st.Counter == lateBase[[2]int{inst.Graph.Index, st.Index}] {
				off[[2]int{inst.Graph.Index, st.Index}] = true
			}
		}
	}
	s.order = s.order[:3]
	out := map[[2]int]s91Count{}
	for k, n := range s91Counters(shooter) {
		if d := n - base[k]; d > 0 {
			c := out[k]
			c.server = d
			out[k] = c
		}
	}
	for k, n := range s91Plays(lateView, shooter.body) {
		if off[k] {
			c := out[k]
			c.late = n
			out[k] = c
		}
	}
	for i, v := range views {
		for k, n := range s91Plays(v, shooter.body) {
			if d := n - plays[i][k]; d > 0 {
				c := out[k]
				switch i {
				case 0:
					c.shooter = d
				case 1:
					c.ally = d
				default:
					c.foe = d
				}
				out[k] = c
			}
		}
	}
	keys := make([][2]int, 0, len(out))
	for k := range out {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return keys[i][0] < keys[j][0] || keys[i][0] == keys[j][0] && keys[i][1] < keys[j][1]
	})
	var b strings.Builder
	for _, k := range keys {
		c := out[k]
		class, pos := "", -1
		if g := s.a.m.deps.Graphs.Graph(k[0]); g != nil {
			if n := g.State(k[1]); n != nil {
				class, pos = n.Class, n.Pos
			}
		}
		fmt.Fprintf(&b, "  %04X s%-3d n%-4d %-40s server %d shooter %d ally %d foe %d late %d\n", k[0], k[1], pos, class, c.server, c.shooter, c.ally, c.foe, c.late)
	}
	for i, v := range views {
		runs := map[string]int{}
		for _, r := range v.Runs() {
			if r.Entity == shooter.body && r.Tick >= runFrom[i] && r.Node != nil {
				runs[fmt.Sprintf("%04X n%d %s", r.Graph, r.Node.Pos, r.Node.Class)]++
			}
		}
		keys := slices.Sorted(maps.Keys(runs))
		for _, k := range keys {
			fmt.Fprintf(&b, "  RM %s to %s: %d\n", k, s.order[i].name, runs[k])
		}
	}
	for i, p := range s.order {
		n := 0
		for j, u := range s.a.boxes[p].entities {
			if j >= ch2From[i] && u.Ch2 != nil && u.Entity == shooter.body {
				n++
			}
		}
		if n > 0 {
			fmt.Fprintf(&b, "  ch2 updates on the shooter's body to %s: %d\n", p.name, n)
		}
	}
	return out, b.String()
}

// TestS91ObserversPlayFireStatesAsOftenAsTheServer: no state of a shooter's body plays on another client more often than the
// server began it (Reaper, Cassidy, Hanzo from the list, Soldier: 76 for a control).
func TestS91ObserversPlayFireStatesAsOftenAsTheServer(t *testing.T) {
	t.Parallel()
	for _, f := range s91Fires {
		t.Run(f.hero, func(t *testing.T) {
			t.Parallel()
			out, table := s91Run(t, f, s91Net{})
			t.Logf("%s:\n%s", f.hero, table)
			for k, c := range out {
				if c.late > 0 {
					t.Errorf("%s: %04X s%d, off since before Late joined, plays %d times on Late's client", f.hero, k[0], k[1], c.late)
				}
				if c.ally > c.server || c.foe > c.server {
					t.Errorf("%s: %04X s%d plays %d/%d times on the others' clients (ally/foe), the server began it %d times", f.hero, k[0], k[1], c.ally, c.foe, c.server)
				}
			}
		})
	}
}

// TestS91ObserversPlayFireStatesOnceOverALaggyLink is the same over a link whose acknowledgements come 6 ticks late and one
// in five never: the deltas carry the volley again until one is acknowledged, and none of those may start it again.
func TestS91ObserversPlayFireStatesOnceOverALaggyLink(t *testing.T) {
	t.Parallel()
	for _, f := range s91Fires {
		t.Run(f.hero, func(t *testing.T) {
			t.Parallel()
			out, table := s91Run(t, f, s91Net{delay: 6, lose: 5})
			t.Logf("%s:\n%s", f.hero, table)
			for k, c := range out {
				if c.late > 0 {
					t.Errorf("%s: %04X s%d, off since before Late joined, plays %d times on Late's client", f.hero, k[0], k[1], c.late)
				}
				if c.ally > c.server || c.foe > c.server {
					t.Errorf("%s: %04X s%d plays %d/%d times on the others' clients (ally/foe), the server began it %d times", f.hero, k[0], k[1], c.ally, c.foe, c.server)
				}
			}
		})
	}
}
