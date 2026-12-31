// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"maps"
	"slices"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// remoteView is what a client makes of the frames another player's body is sent to it with: the chunks applied as the client
// applies them (decode.ClientBody), each acknowledged ackAfter ticks after it is sent (so the deltas between carry again what
// the unacknowledged chunks carried), and the RM items it runs (a frame group's only while its
// frame is above the last chunk applied before, CODE at; a loose one always), by graph, node
// position and the tick of the chunk.
type remoteView struct {
	t      *testing.T
	box    *testBox
	body   uint32
	client *decode.ClientBody
	graphs *graph.Store
	seen   int
	acks   []func(tick int) bool // the acknowledgements still to come: each acknowledges at its tick and reports it did
	chunks []int                 // the ticks a chunk of the body came in
	ran    map[[2]int][]int      // (graph, node position) -> the ticks it ran
	frame  func(tick int, f *decode.Frame)
}

// ackAfter is how many ticks after its chunk went a client's acknowledgement of it comes.
const ackAfter = 4

func newRemoteView(t *testing.T, a *bench, viewer *Player, body uint32, hero uint64) *remoteView {
	t.Helper()
	d := &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs}
	client, err := d.BodyForHero(hero)
	if err != nil {
		t.Fatal(err)
	}
	return &remoteView{t: t, box: a.boxes[viewer], body: body, client: client, graphs: a.m.deps.Graphs, ran: map[[2]int][]int{}}
}

// take applies what was sent since the last call, as having arrived at tick.
func (v *remoteView) take(tick int) {
	v.acks = slices.DeleteFunc(v.acks, func(ack func(int) bool) bool { return ack(tick) })
	for ; v.seen < len(v.box.entities); v.seen++ {
		u := v.box.entities[v.seen]
		if u.Entity != v.body {
			continue
		}
		if ack, ok := u.Stream.(interface{ Arrived(int) }); ok {
			sent, last := tick, u.ChunkLast
			v.acks = append(v.acks, func(now int) bool {
				if now < sent+ackAfter {
					return false
				}
				ack.Arrived(last)
				return true
			})
		}
		if u.Chunk == nil {
			continue
		}
		raw, err := u.Chunk.Bytes()
		if err != nil {
			v.t.Fatal(err)
		}
		before := v.client.Applied
		frame, err := v.client.Apply(raw, u.Chunk.Len())
		if err != nil {
			v.t.Fatalf("tick %d: the chunk of %08X does not read: %v", tick, v.body, err)
		}
		v.chunks = append(v.chunks, tick)
		if v.frame != nil {
			v.frame(tick, frame)
		}
		for _, run := range frame.Runs {
			if run.Frame != 0 && run.Frame <= before {
				continue
			}
			index := v.client.Instances[run.Instance]
			if n := v.graphs.Graph(index).ByRID(run.Node); n != nil {
				v.ran[[2]int{index, n.Pos}] = append(v.ran[[2]int{index, n.Pos}], tick)
			}
		}
	}
}

// The rewind's Play-effect actions on the remote-sync list (graph 0x1A n85 at the ability's begin, n8 at the rewinder's begin,
// n9 at its end) reach another client: it runs no node of a remote instance itself and plays one only when an RM item names
// it, so the enemy's client is told to play each it shows once, in the first chunk after the server ran
// it, though the chunks after carry it again until one is acknowledged (the frame group of the chunk it first went in). n85's
// effect (0xB9, a first-person sound: its one component's viewer byte is props.ViewOwn) plays only for the body's own client,
// so no other client is told of it (observers.Observers.OthersSee). After commits 01b2eea7 and
// 76712d0a (remoteplays_test.go TestTheOtherClientIsToldToPlayTheRecallsEffects).
func TestTheOtherClientIsToldToPlayTheRewindsEffects(t *testing.T) {
	t.Parallel()
	const (
		rewindHero  uint64 = guidname.HeroTracer // the body whose graph 0x1A holds the rewind
		rewindGraph        = 0x1A
		btnRewind   int    = 0x10
	)
	effects := []int{85, 8, 9}
	const firstPerson = 85
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", rewindHero, 0}, sceneHero{"Bravo", tankHero, 1})
	p, other := s.order[0], s.order[1]
	s.placeFrom(p, p, [3]float64{0, 0, 30})
	s.placeFrom(other, p, [3]float64{0, 0, 4})
	g := s.a.m.deps.Graphs.Graph(rewindGraph)
	for _, pos := range effects {
		if n := g.Node(pos); n == nil || n.Class != "STUStatescriptActionEffect" || !slices.Contains(g.RemoteNodes, n) {
			t.Fatalf("graph %04X n%d is not a remote-synced Play effect", rewindGraph, pos)
		}
	}
	view := newRemoteView(t, s.a, other, p.body, rewindHero)
	s.a.onTick = func() { view.take(s.a.tick) }
	s.drive(1, actor{p, steady(input{})}, actor{other, steady(input{})})
	if !s.a.m.combat.Observers().Has(other, p.body) {
		t.Fatal("the enemy's client does not have the rewinding body")
	}
	served := map[int][]int{}
	next := p.bodyScript.Comp.Ran
	p.bodyScript.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		if next != nil {
			next(inst, node)
		}
		if inst.Graph.Index == rewindGraph && slices.Contains(effects, node.Pos) {
			served[node.Pos] = append(served[node.Pos], s.a.tick)
		}
	}
	s.drive(1.5, actor{p, steady(input{buttons: btnRewind})}, actor{other, steady(input{})})
	s.drive(0.5, actor{p, steady(input{})}, actor{other, steady(input{})})
	for _, pos := range effects {
		if len(served[pos]) != 1 {
			t.Fatalf("the server ran n%d at ticks %v, want once", pos, served[pos])
		}
		at := slices.IndexFunc(view.chunks, func(tick int) bool { return tick > served[pos][0] })
		if at < 0 {
			t.Fatalf("no chunk of the body went after the server ran n%d at %d", pos, served[pos][0])
		}
		if pos == firstPerson {
			if got := view.ran[[2]int{rewindGraph, pos}]; len(got) != 0 {
				t.Errorf("the enemy's client was told to run n%d at ticks %v, whose effect plays only in first person", pos, got)
			}
		} else if got := view.ran[[2]int{rewindGraph, pos}]; len(got) != 1 || got[0] != view.chunks[at] {
			t.Errorf("the enemy's client ran n%d at ticks %v; the server ran it at %v, the next chunk went at %d", pos, got, served[pos], view.chunks[at])
		}
	}
}

// blastOf is a blast's damage: amount within reach metres of its centre, none beyond.
func blastOf(reach, amount float64) func(float64) float64 {
	return func(distance float64) float64 {
		if distance > reach {
			return 0
		}
		return amount
	}
}

// An enemy's client is never told to play the attacker's hit or kill sounds (graph 0x1C7, which every hero runs: the engine's
// damage-dealt and eliminated messages play its hit sounds and kill sounds, n127 and n128 among them, whose effects play only
// for the client whose own body ran them: their one component's viewer byte is props.ViewOwn | props.ViewOwnWorld): another
// client's view of a body is ViewOthers (observers.Observers.OthersSee), so an RM item of those nodes would play nothing there.
// After commit 76712d0a (remoteplays_test.go TestAnEnemysClientIsNotToldToPlayTheAttackersHitAndKillSounds).
func TestAnEnemysClientIsNotToldToPlayTheAttackersHitAndKillSounds(t *testing.T) {
	t.Parallel()
	const hitFeedbackGraph = 0x1C7
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", strikeHero, 0}, sceneHero{"Bravo", tankHero, 1})
	p, other := s.order[0], s.order[1]
	s.placeFrom(p, p, [3]float64{0, 0, 30})
	s.placeFrom(other, p, [3]float64{0, 0, 4})
	view := newRemoteView(t, s.a, other, p.body, strikeHero)
	s.a.onTick = func() { view.take(s.a.tick) }
	s.drive(1, actor{p, steady(input{})}, actor{other, steady(input{})})
	if !s.a.m.combat.Observers().Has(other, p.body) {
		t.Fatal("the enemy's client does not have the attacker's body")
	}
	served := map[int]*graph.Node{} // the Play-effect actions of 0x1C7 the server ran on the attacker's body
	next := p.bodyScript.Comp.Ran
	p.bodyScript.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		if next != nil {
			next(inst, node)
		}
		if inst.Graph.Index == hitFeedbackGraph && node.Class == "STUStatescriptActionEffect" {
			served[node.Pos] = node
		}
	}
	at := other.mover.Position
	s.a.m.combat.Explode(p, combat.Vec{at[0], at[1] + 1, at[2]}, blastOf(3, 20), 3) // a hit that leaves it standing
	s.drive(0.5, actor{p, steady(input{})}, actor{other, steady(input{})})
	at = other.mover.Position
	s.a.m.combat.Explode(p, combat.Vec{at[0], at[1] + 1, at[2]}, blastOf(3, 1e6), 3) // the kill
	s.drive(0.5, actor{p, steady(input{})}, actor{other, steady(input{})})
	if served[127] == nil && served[128] == nil {
		t.Fatalf("the kill played no kill sound on the attacker's body (ran %v)", slices.Sorted(maps.Keys(served)))
	}
	var kept [2]int // the hit and kill sounds that played for the attacker's own client alone
	for pos, node := range served {
		viewers, ok := s.a.m.deps.Graphs.EffectViewers(data.GUID(node.Field("m_effect.m_effect")))
		if !ok || viewers&props.ViewOthers != 0 {
			continue
		}
		if pos == 127 || pos == 128 {
			kept[1]++
		} else {
			kept[0]++
		}
		if got := view.ran[[2]int{hitFeedbackGraph, pos}]; len(got) != 0 {
			t.Errorf("the enemy's client was told to run n%d (effect viewers %d) at ticks %v", pos, viewers, got)
		}
	}
	if kept[0] == 0 || kept[1] == 0 {
		t.Fatalf("of the effects 0x1C7 ran (%v), %d hit and %d kill sounds play for the owner alone, want both",
			slices.Sorted(maps.Keys(served)), kept[0], kept[1])
	}
}
