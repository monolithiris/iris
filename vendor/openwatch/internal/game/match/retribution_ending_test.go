// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// clientCopy follows what one client is sent of one entity, its statescript as the client keeps it, and acknowledges it.
type clientCopy struct {
	t      *testing.T
	a      *bench
	viewer *Player
	entity uint32
	body   *decode.ClientBody
	read   int
}

func (a *bench) copyOn(t *testing.T, viewer *Player, entity uint32) *clientCopy {
	dec := &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs}
	return &clientCopy{t: t, a: a, viewer: viewer, entity: entity, body: dec.NewClientBody(nil)}
}

func (c *clientCopy) step() {
	box := c.a.boxes[c.viewer]
	for ; c.read < len(box.entities); c.read++ {
		u := box.entities[c.read]
		if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
			s.Arrived(u.ChunkLast)
		}
		if u.Entity != c.entity || u.Chunk == nil {
			continue
		}
		raw, _ := u.Chunk.Bytes()
		if _, err := c.body.Apply(raw, u.Chunk.Len()); err != nil {
			c.t.Fatalf("%s cannot read the chunk of %08X: %v", c.viewer.name, c.entity, err)
		}
	}
}

// has reports whether the client's copy holds an instance of the graph.
func (c *clientCopy) has(g int) bool {
	for _, index := range c.body.Instances {
		if index == g {
			return true
		}
	}
	return false
}

// shipFloor gives the bench's dropship a floor of its own, 10 m across, 1 m above its origin: the bench has no install's shapes.
func shipFloor(a *bench, ship *mapobjs.Runner) {
	soup := collision.SoupMesh([]collision.Triangle9{{-5, 1, -5, 5, 1, 5, 5, 1, -5}, {-5, 1, -5, -5, 1, 5, 5, 1, 5}},
		[]uint16{collision.Kept, collision.Kept}, []uint16{0, 0})
	floor := props.Shape{Kind: props.Mesh}
	for _, v := range soup.Vertices {
		floor.Vertices = append(floor.Vertices, props.Vec(v))
	}
	for _, r := range soup.Records() {
		floor.Records = append(floor.Records, props.Record{A: r.A, B: r.B, C: r.C, W0: r.W0, W1: r.W1, W2: r.W2, Mask: r.Mask, Surface: r.Surface})
	}
	s := solid{object: a.m.byID[ship.Entity()], shapes: []props.Shape{floor}, runner: ship, carries: true}
	s.build(s.object.Position, yawOf(s.object.Rotation), len(a.m.solids))
	a.m.solids = append(a.m.solids, s)
}

// Catches, live: (1) standing in the landed ship did not count: 0x1457's zone is marker 1712's area, which ends 5 m short of the
// ship; (2) the ending comic plays after the match is over, when the skip vote was no more counted; (3) the end board empty:
// main sent a mission the PvP summary 25800-25802, which the old server (rows live) never did. It plays the end as each client gets it.
func TestARetributionBoardingInTheShipWinsAndTheEndingCanBeSkipped(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.runToPlay()
	a.live(2, p, q)
	var ship *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if r.Placeable == 1802 {
			ship = r
		}
	}
	shipFloor(a, ship)
	sends := map[uint64]bool{}
	a.m.mode.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		if inst.Graph.Index == archives.ObjectiveGraph {
			sends[node.MessageID()] = true
		}
	}
	mode, control := a.copyOn(t, p, GameModeEntity), a.copyOn(t, p, p.entity)
	a.onTick = func() { mode.step(); control.step() }
	a.jumpToPhase(archives.PhaseDropship)
	for end := a.now + 60; a.now < end && !(ship.Flown && a.m.mode.Comp.Running(boardingGraph) != nil); {
		a.live(0.5, p, q)
	}
	if a.m.mode.Comp.Running(boardingGraph) == nil || !ship.Flown {
		t.Fatalf("Get in the Dropship's count did not begin (ship flown %v)", ship.Flown)
	}
	for end := a.now + 20; a.now < end && unitDist(ship.Position, archives.DropshipOrigin) > 0.1; {
		a.live(0.5, p, q)
	}
	cabin := archives.DropshipOrigin // in the map's box of the point tagged 0x53C, the zone 0x1457 counts
	p.mover.Position, q.mover.Position = cabin, archives.Rendezvous
	a.live(4, p, q)
	if a.m.over() || sends[guidname.MessageDropshipLiftOff] {
		t.Fatalf("one of two aboard: over %v, lift-off %v", a.m.over(), sends[guidname.MessageDropshipLiftOff])
	}
	q.mover.Position = cabin
	for end := a.now + 20; a.now < end && !a.m.over(); {
		a.live(0.25, p, q)
	}
	if !a.m.over() || !sends[guidname.MessageDropshipLiftOff] {
		t.Fatalf("both aboard: over %v, lift-off %v", a.m.over(), sends[guidname.MessageDropshipLiftOff])
	}
	for _, viewer := range []*Player{p, q} {
		for _, s := range a.boxes[viewer].sent {
			if s.id >= 25800 && s.id <= 25802 {
				t.Errorf("%s was sent the PvP summary %d", viewer.name, s.id)
			}
		}
	}
	for end := a.now + 40; a.now < end && a.m.mode.Comp.Running(archives.MovieGraph) == nil; {
		a.live(0.25, p, q)
	}
	movie := a.m.mode.Comp.Running(archives.MovieGraph)
	if movie == nil {
		t.Fatal("the ending comic did not begin after the win")
	}
	if d := unitDist(ship.Position, archives.DropshipOrigin); d < 5 { // live (2EBB): it stood on its marker till the comic
		t.Fatalf("at the comic the ship is %.1f m from its marker: it did not lift off after the win", d)
	}
	a.live(1, p, q)
	if !control.has(0x1194) {
		t.Fatalf("A's client has no skip panel 0x1194 in the ending: its controller's graphs %v", control.body.Instances)
	}
	hold := func(seconds float64, buttons ...*Player) {
		for end := a.now + seconds; a.now < end; {
			for _, o := range []*Player{p, q} {
				command := commands.Command{Frame: commandsOf(o) + 1, Subframe: commands.NoSubframe}
				for _, b := range buttons {
					if b == o {
						command.Buttons = skipButton
					}
				}
				at := o.mover.Position
				o.TakeCommands([]commands.Command{command})
				o.mover.Position, o.mover.Velocity = at, [3]float64{}
			}
			a.run(0.016)
		}
	}
	hold(2, p)
	if a.m.mode.Comp.Running(archives.MovieGraph) != movie {
		t.Fatal("one of two holding ended the comic")
	}
	if !a.m.waves.skip.voted[p] {
		t.Fatal("A's hold did not count as a vote")
	}
	hold(3, p, q)
	if a.m.mode.Comp.Running(archives.MovieGraph) == movie {
		t.Fatal("both held and the comic plays on")
	}
	for end := a.now + 60; a.now < end && !a.m.played; {
		a.live(0.25, p, q)
	}
	if !a.m.played || !a.m.Finished() {
		t.Fatal("the original Retribution ending never allowed a return to the lobby")
	}
}

// Catches (live: the team cards' portraits empty; the port dropped round 29's call): once a player's possession reached a client in
// a mission, his card goes again for the portrait, on every client, his own too.
func TestARetributionEveryCardIsRedrawnWithItsHero(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	for a.m.mode.Comp.Running(archives.MovieGraph) != nil {
		a.run(1)
	}
	a.pick(p, heroNamed(t, "Reaper"))
	a.pick(q, heroNamed(t, "Moira"))
	a.runToPlay()
	before := map[*Player]int{p: len(a.boxes[p].sent), q: len(a.boxes[q].sent)}
	a.live(4, p, q)
	for _, viewer := range []*Player{p, q} {
		seen := 0
		for _, s := range a.boxes[viewer].sent[before[viewer]:] {
			if s.id == 20308 {
				seen++
			}
		}
		if seen < 2 {
			t.Errorf("%s got %d cards after play began, want his own and his teammate's", viewer.name, seen)
		}
	}
}
