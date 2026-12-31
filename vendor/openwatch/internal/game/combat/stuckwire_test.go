// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/world"
)

// stuckViewer is a connected player in slot 0 that keeps what it is sent.
type stuckViewer struct {
	Combatant
	got []*world.EntityUpdate
}

func (v *stuckViewer) Slot() int                            { return 0 }
func (v *stuckViewer) Connected() bool                      { return true }
func (v *stuckViewer) Queue(updates ...*world.EntityUpdate) { v.got = append(v.got, updates...) }

type stuckArena struct {
	Arena
	viewer *stuckViewer
}

func (a stuckArena) Combatants() []Combatant { return []Combatant{a.viewer} }
func (a stuckArena) Tick() int               { return 50 }

// Catches: a projectile that sticks to a body with no projectile state for the clients that see it: the record's tail
// never sent, so their copies do not stay on the body. Also a tail sent with the
// baseline's stick count 0: the client runs a copy's stick handler only for a count above its own, so the copy was
// held on the body with its flight effect on (Hanzo's arrow went on whistling).
func TestAProjectileStickingToABodySendsItsStickBlock(t *testing.T) {
	t.Parallel()
	viewer := &stuckViewer{}
	c := &Combat{cfg: Config{Arena: stuckArena{viewer: viewer}}, tick: 50}
	c.projectiles = projectiles.New(projectiles.Config{Arena: projectileArena{c}, Names: &expr.Names{}})
	shot := &projectiles.Shot{SeenIDs: [][2]uint32{{0, 0xA0000007}}}
	r := &Rocket{Flight: Flight{Stick: &Stick{Max: 1, Entity: true, Fuse: -1, Hold: 1}}, Shot: shot, Left: 5, Velocity: Vec{0, 0, 10}}
	body := Target{Entity: 0x80000123, Feet: Vec{2, 0, 5}, Height: 1.8, Radius: 0.4}
	c.stick(r, rocketHit{body: true, enemy: body}, Vec{2, 1, 4.6}, "hit")
	if len(viewer.got) != 1 || viewer.got[0].Ch2 == nil {
		t.Fatalf("the viewer got %d updates, want one projectile state", len(viewer.got))
	}
	frame := uint32(50 + (&expr.Names{}).Volley().TurnAhead)
	want := projectiles.Stick(frame, r.Position, projectiles.Stuck{Sticks: 1,
		Until: frame + uint32(math.Round(1/world.TickSeconds)), Carrier: body.Entity, Offset: body.toBody(r.Position),
		Direction: Vec{0, 0, -1}}) // the capsule's normal at the hit, the body unturned
	gotBytes, _ := viewer.got[0].Ch2.Bytes()
	wantBytes, _ := want.Bytes()
	if string(gotBytes) != string(wantBytes) {
		t.Fatalf("the state is %x, want %x (stuck on the body until a second on)", gotBytes, wantBytes)
	}
}

// stuckState is the stick block a stick sends its one viewer.
func stuckState(t *testing.T, hit rocketHit, point, velocity Vec) []byte {
	t.Helper()
	viewer := &stuckViewer{}
	c := &Combat{cfg: Config{Arena: stuckArena{viewer: viewer}}, tick: 50}
	c.projectiles = projectiles.New(projectiles.Config{Arena: projectileArena{c}, Names: &expr.Names{}})
	shot := &projectiles.Shot{SeenIDs: [][2]uint32{{0, 0xA0000007}}}
	r := &Rocket{Flight: Flight{Stick: &Stick{Max: 1, Entity: true, Fuse: -1, Hold: 1}}, Shot: shot, Left: 5, Velocity: velocity}
	c.stick(r, hit, point, "hit")
	if len(viewer.got) != 1 || viewer.got[0].Ch2 == nil {
		t.Fatalf("the viewer got %d updates, want one projectile state", len(viewer.got))
	}
	data, _ := viewer.got[0].Ch2.Bytes()
	return data
}

// Catches: a stuck projectile sent without its stuck direction: the
// client's copy held the baseline's zero direction, a Sticky Bomb drawn as a glow inside the head, a turret not flush on a wall.
// On a wall it is the wall's normal; on a body the capsule's normal turned into the body's frame (its yaw).
func TestAStuckProjectileFacesAlongTheNormalOfWhatItHit(t *testing.T) {
	t.Parallel()
	frame := uint32(50 + (&expr.Names{}).Volley().TurnAhead)
	until := frame + uint32(math.Round(1/world.TickSeconds))
	wall := Vec{-1, 0, 0}
	got := stuckState(t, rocketHit{normal: wall}, Vec{3, 1, 0}, Vec{10, 0, 0})
	want, _ := projectiles.Stick(frame, Vec{3, 1, 0}, projectiles.Stuck{Sticks: 1, Until: until, Offset: Vec{3, 1, 0}, Direction: wall}).Bytes()
	if string(got) != string(want) {
		t.Fatalf("on a wall the state is %x, want %x (facing the wall's normal)", got, want)
	}
	body := Target{Entity: 0x80000123, Feet: Vec{2, 0, 5}, Height: 1.8, Radius: 0.4, Yaw: math.Pi / 2}
	point := Vec{2, 1, 4.6} // in front of the axis along -z: the capsule's normal (0, 0, -1), turned by the body's quarter turn
	got = stuckState(t, rocketHit{body: true, enemy: body}, point, Vec{0, 0, 10})
	position := Vec{2, 1, 4.6 - 0} // EntityOffset 0, no along offset
	want, _ = projectiles.Stick(frame, position, projectiles.Stuck{Sticks: 1, Until: until, Carrier: body.Entity, Offset: body.toBody(position),
		Direction: body.toBodyDirection(Vec{0, 0, -1})}).Bytes()
	if string(got) != string(want) {
		t.Fatalf("on a body the state is %x, want %x (facing the capsule's normal in the body's frame)", got, want)
	}
	if d := body.toBodyDirection(Vec{0, 0, -1}); math.Abs(d[0]-1) > 1e-9 {
		t.Fatalf("the quarter-turned body's frame holds (0, 0, -1) as %v, want (1, 0, 0)", d)
	}
}

// Catches: bombs that hit a body at different places all sent at one offset in its frame (each keeps its own hit point).
func TestStickiesOnABodyKeepTheirOwnPoints(t *testing.T) {
	t.Parallel()
	body := Target{Entity: 0x80000123, Feet: Vec{2, 0, 5}, Height: 1.8, Radius: 0.4}
	seen := map[string]bool{}
	for _, p := range []Vec{{2, 0.5, 4.6}, {2, 1, 4.6}, {2, 1.5, 4.6}, {1.7, 1, 4.7}, {2.3, 1, 4.7}, {2, 0.8, 4.6}} {
		seen[string(stuckState(t, rocketHit{body: true, enemy: body}, p, Vec{0, 0, 10}))] = true
	}
	if len(seen) != 6 {
		t.Fatalf("six bombs at six points on the body were sent as %d distinct stick blocks, want 6", len(seen))
	}
}

// Catches: Sticky Bombs' copies on their owner's client never told of a stick on a body, or told without the body: the
// copy holds its hit (2CBA's visual m_delayCollisionEffectsBasedOnLatency) until a state names the body and drops it otherwise, so the
// hit's look never played. A Pulse Bomb, whose visual does not hold hits, is not told: its look stays its own.
func TestACopyThatHoldsItsHitIsToldOfTheBody(t *testing.T) {
	t.Parallel()
	graphs := scripttest.Graphs(t)
	const copied = 0xA0100001
	body := Target{Entity: 0x80000123, Feet: Vec{2, 0, 5}, Height: 1.8, Radius: 0.4}
	run := func(definition uint64) (*stuckViewer, *Rocket) {
		viewer := &stuckViewer{}
		c := &Combat{cfg: Config{Arena: stuckArena{viewer: viewer}}, tick: 50}
		c.projectiles = projectiles.New(projectiles.Config{Arena: projectileArena{c}, Names: &expr.Names{}, Graphs: graphs})
		shot := &projectiles.Shot{Definition: definition, Player: viewer, Created: []uint32{copied}}
		r := &Rocket{Flight: Flight{Stick: &Stick{Max: 1, Entity: true, Fuse: -1, Hold: 1}}, Shot: shot, Left: 5, Velocity: Vec{0, 0, 10}}
		c.stick(r, rocketHit{body: true, enemy: body}, Vec{2, 1, 4.6}, "hit")
		return viewer, r
	}
	viewer, r := run(guidname.EntityStickyBomb)
	if len(viewer.got) != 1 || viewer.got[0].Entity != copied || viewer.got[0].Ch2 == nil {
		t.Fatalf("the owner got %+v, want one projectile state on its copy", viewer.got)
	}
	frame := uint32(50 + (&expr.Names{}).Volley().TurnAhead)
	until := frame + uint32(math.Round(1/world.TickSeconds))
	want := projectiles.Stick(frame, r.Position, projectiles.Stuck{Sticks: 1, Until: until, Carrier: body.Entity, Offset: body.toBody(r.Position),
		Direction: Vec{0, 0, -1}, Struck: []uint32{body.Entity}})
	gotBytes, _ := viewer.got[0].Ch2.Bytes()
	wantBytes, _ := want.Bytes()
	if string(gotBytes) != string(wantBytes) {
		t.Fatalf("the state is %x, want %x (stuck and naming the body)", gotBytes, wantBytes)
	}
	if viewer, _ = run(pulseBomb(t)); len(viewer.got) != 0 {
		t.Fatalf("a Pulse Bomb's owner got %d states, want none", len(viewer.got))
	}
}

// TestCopiesThatHoldTheirHits lists the volleys whose projectile holds its hits (log) and pins the two the rule splits.
func TestCopiesThatHoldTheirHits(t *testing.T) {
	t.Parallel()
	graphs := scripttest.Graphs(t)
	p := projectiles.New(projectiles.Config{Names: &expr.Names{}, Graphs: graphs})
	if !p.HoldsHits(guidname.EntityStickyBomb) {
		t.Fatal("Sticky Bombs 2CBA does not hold its hits")
	}
	if d := pulseBomb(t); d == 0 || p.HoldsHits(d) {
		t.Fatal("Pulse Bomb holds its hits")
	}
	var held []string
	for i := range 0x4000 {
		g := graphs.Graph(i)
		if g == nil {
			continue
		}
		for n, node := range g.Nodes {
			if node == nil || node.Field("m_projectileEntity") == nil {
				continue
			}
			d := literalProjectile(node.Field("m_projectileEntity"))
			if p.HoldsHits(d) {
				held = append(held, fmt.Sprintf("%04X n%d proj %04X", i, n, d&0xFFFF))
			}
		}
	}
	t.Logf("%d volleys hold their hits:\n%s", len(held), strings.Join(held, "\n"))
	if len(held) == 0 {
		t.Fatal("no volley holds its hits")
	}
}

// pulseBomb is the projectile of Tracer's Pulse Bomb volley 0x0034 n1.
func pulseBomb(t *testing.T) uint64 {
	t.Helper()
	for _, node := range scripttest.Graphs(t).Graph(0x34).Nodes {
		if node != nil && node.Field("m_projectileEntity") != nil {
			return literalProjectile(node.Field("m_projectileEntity"))
		}
	}
	t.Fatal("no volley in 0x0034")
	return 0
}

// literalProjectile is the definition a volley's m_projectileEntity names by a literal (0: by a value).
func literalProjectile(field any) uint64 {
	entity, _ := field.(data.Object)
	if def, ok := entity["m_entityDef"].(data.Object); ok {
		return data.GUID(def["m_entityDef"])
	}
	return data.GUID(entity["m_entityDef"])
}

// stuckEntities records what a volley's server entity is told.
type stuckEntities struct {
	ProjectileEntities
	calls []string
}

func (e *stuckEntities) Move(uint32, Vec) { e.calls = append(e.calls, "move") }
func (e *stuckEntities) Show(uint32)      { e.calls = append(e.calls, "show") }
func (e *stuckEntities) Ended(uint32, Vec, bool) {
	e.calls = append(e.calls, "ended")
}
func (e *stuckEntities) Stuck(uint32, Vec, uint32, Vec) { e.calls = append(e.calls, "stuck") }

// Catches: a Sticky Bomb on a wall that the shooter never sees. What the server must send at the stick: the owner's copy a state (the
// copy holds its world hit, and plays it on a state within 0.4 s and drops it after), and the entity detonated, shown from
// there (its graph 22B8 runs the 1 s fuse with the look and the explosion on the client, at the entity), and nothing at the fuse's end:
// Ended's detonated with EndAfter(0) gave the graph no time. A Pulse Bomb (no held hits) has none of it.
func TestAStickyBombOnAWallTellsItsCopyAndItsEntityAtTheStick(t *testing.T) {
	t.Parallel()
	graphs := scripttest.Graphs(t)
	const copied, entity = 0xA0100001, 0xA0040000
	run := func(definition uint64) (*stuckViewer, *stuckEntities, *Combat, *Rocket) {
		viewer, ents := &stuckViewer{}, &stuckEntities{}
		c := &Combat{cfg: Config{Arena: stuckArena{viewer: viewer}, Projectile: ents}, tick: 50}
		c.projectiles = projectiles.New(projectiles.Config{Arena: projectileArena{c}, Names: &expr.Names{}, Graphs: graphs})
		shot := &projectiles.Shot{Definition: definition, Player: viewer, Created: []uint32{copied}}
		r := &Rocket{Flight: Flight{Stick: &Stick{Max: 1, Fuse: 1, Hold: 3}, Explosion: &Explosion{}}, Shot: shot, Entity: entity,
			Left: 5, Velocity: Vec{0, 0, 10}, Definition: definition}
		c.stick(r, rocketHit{normal: Vec{0, 0, -1}}, Vec{2, 1, 4.6}, "hit")
		return viewer, ents, c, r
	}
	viewer, ents, c, r := run(guidname.EntityStickyBomb)
	if len(viewer.got) != 1 || viewer.got[0].Entity != copied || viewer.got[0].Ch2 == nil {
		t.Fatalf("the owner got %+v, want one projectile state on its copy", viewer.got)
	}
	if want := "stuck show"; strings.Join(ents.calls, " ") != want {
		t.Fatalf("the entity was told %v, want %s", ents.calls, want)
	}
	if c.endEntity(r); strings.Contains(strings.Join(ents.calls, " "), "ended") {
		t.Fatal("the fuse's end told the entity, which runs its own end")
	}
	viewer, ents, _, _ = run(pulseBomb(t))
	if len(viewer.got) != 0 || slices.Contains(ents.calls, "stuck") || slices.Contains(ents.calls, "show") {
		t.Fatalf("a Pulse Bomb got states %d, calls %v: it is unchanged, its detonated comes at its end", len(viewer.got), ents.calls)
	}
}

// TestOnlyTheListedVolleysAreDrawnByTheirEntity reads the real volleys: Moira's orbs, Orisa's Halt!, Hanzo's arrow 0x34F, Sigma's
// Accretion and Echo's Sticky Bomb are bound by a shot record; Ashe's Dynamite (a copy, binding would draw a second model) is not, nor
// are Wrecking Ball's mine and Sombra's Translocator here (each of those is its own entity at launch: eachIsItsEntity).
func TestOnlyTheListedVolleysAreDrawnByTheirEntity(t *testing.T) {
	t.Parallel()
	graphs := scripttest.Graphs(t)
	c := &Combat{cfg: Config{Projectile: &graphedEntities{}}}
	c.projectiles = projectiles.New(projectiles.Config{Names: scripttest.Names(), Graphs: graphs})
	comp := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	for _, v := range []struct {
		name        string
		graph, node int
		want        bool
	}{
		{"Moira's healing orb", 0x10E4, 20, true},
		{"Moira's damage orb", 0x10E4, 21, true},
		{"Sigma's 0x18B7: its own graph scales it on her client, its finish carries the explosion", 0x1BBB, 9, true},
		{"Translocator: eachIsItsEntity takes it first", 0x0C19, 7, false},
		{"Halt", 0x0CCB, 8, true},
		{"Sticky Bomb", 0x1C36, 1, true},
		{"Hanzo's 0x34F", 0x0101, 52, true},
		{"Dynamite", 0x14FD, 18, false},
		{"Ball's mine", 0x1517, 33, false},
	} {
		g := graphs.Graph(v.graph)
		inst, err := comp.Create(g, runtime.NoID, nil, -1, nil, false)
		if err != nil {
			t.Fatalf("%s: %v", v.name, err)
		}
		state := inst.NodeState(g.Node(v.node))
		definition, ok := projectileDefinition(state)
		if !ok {
			t.Fatalf("%s: no definition at %04X n%d", v.name, v.graph, v.node)
		}
		flight := ReadFlight(state)
		if got := c.drawnByItsEntity(state, definition, &flight, 1); got != v.want {
			t.Errorf("%s (%X): drawn by its entity = %v, want %v", v.name, definition&0xFFFFFFFF, got, v.want)
		}
	}
}

// TestOnlySigmasRockIsDrawnByItsEntityWithAnExplosion sweeps every volley of the data: of the predicted, no-owner-copy volleys whose
// entity runs graphs and whose flight explodes (drawnByItsEntity no longer turns those away), Sigma's Accretion 0x18B7 (0x1BBB n9) is
// the only one, so the bound finish (Shot.FinishBound) reaches no other. Catches: a volley of the data newly drawn by its entity
// with no test of its own (review of #419).
func TestOnlySigmasRockIsDrawnByItsEntityWithAnExplosion(t *testing.T) {
	t.Parallel()
	graphs := scripttest.Graphs(t)
	c := &Combat{cfg: Config{Projectile: &graphedEntities{}}}
	c.projectiles = projectiles.New(projectiles.Config{Names: scripttest.Names(), Graphs: graphs})
	comp := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	var found []string
	for index := 0; index < 0x4000; index++ {
		g := graphs.Graph(index)
		if g == nil {
			continue
		}
		inst, err := comp.Create(g, runtime.NoID, nil, -1, nil, false)
		if err != nil {
			continue
		}
		for _, n := range g.Nodes {
			state := inst.NodeState(n)
			if state == nil {
				continue
			}
			definition, ok := projectileDefinition(state)
			if !ok {
				continue
			}
			f := ReadFlight(state)
			e, has := graphs.Definition(definition)
			runs := has && slices.ContainsFunc(e.Graphs, func(b graph.BodyGraph) bool { return b.Graph != graph.NoGraph })
			if runs && f.Explosion != nil && c.drawnByItsEntity(state, definition, &f, 1) && !c.graphRunsFuse(definition, &f, f.Stick) {
				found = append(found, fmt.Sprintf("%04X n%d (%X)", index, n.Pos, definition&0xFFFFFFFF))
			}
		}
	}
	if want := []string{"1BBB n9 (18B7)"}; !slices.Equal(found, want) {
		t.Errorf("volleys drawn by their exploding entity: %v, want %v", found, want)
	}
}

// graphedEntities are projectile entities whose definitions run graphs.
type graphedEntities struct{ stuckEntities }

func (*graphedEntities) RunsGraphs(uint64) bool { return true }
