// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/query"
	"openwatch/internal/game/rayfilter"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// A ray a player's own body runs in his command tests a moving enemy where his client drew it, and outside a command where it stands.
// Catches: an ability that hit on the shooter's screen missing on the server, by the distance the target walked over the view delay.
func TestARayInACommandMeetsAMovingBodyWhereItsClientDrewIt(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, b, m := s.order[0], s.order[1], s.a.m
	walk := []actor{{a, steady(input{})}, {b, steady(input{forward: 127})}}
	s.drive(0.5, walk...)
	then, thenTick := b.mover.Position, m.tick
	s.drive(0.5, walk...)
	away := [2]float64{b.mover.Position[0] - then[0], b.mover.Position[2] - then[2]}
	walked := math.Hypot(away[0], away[1])
	if walked < 1.5 {
		t.Fatalf("the target walked %.2f m, too little to tell its places apart", walked)
	}
	side := [3]float64{-away[1] / walked, 0, away[0] / walked}
	origin := [3]float64{then[0] + side[0]*5, then[1] + 1, then[2] + side[2]*5}
	direction := [3]float64{-side[0], 0, -side[2]}
	end := [3]float64{origin[0] + direction[0]*10, origin[1], origin[2] + direction[2]*10}
	const asset = guidname.FilterHitscan // meets an enemy's body (TestTheCastsEntityStageMeetsWhatTheFilterCounts)
	cast := driverCollision{m.baseWorld(), m}
	state := &runtime.State{Inst: &runtime.Instance{Comp: &runtime.Component{Entity: a.body}}}
	ray := nodes.RayQuery{Caster: a.body, Origin: expr.Vec3{X: origin[0], Y: origin[1], Z: origin[2]}, End: expr.Vec3{X: end[0], Y: end[1], Z: end[2]}}
	check := func(want bool) {
		t.Helper()
		hit, ok := cast.RayHitEntities(origin, direction, 10, 0, m.deps.castCategory(asset), asset, a.body, nil, true)
		if got := ok && hit.Object == b.body; got != want {
			t.Errorf("the cast met the target: %v (%v, %v), want %v", got, ok, hit.Object, want)
		}
		if found, _, ok := m.rayEntities(state, ray, 10); (ok && found == b.body) != want {
			t.Errorf("the filtered ray met %08X (%v), want the target %v", found, ok, want)
		}
	}
	command := commands.Command{Frame: uint32(thenTick), Subframe: commands.NoSubframe}
	a.lastCommand, a.inCommand = &command, true
	check(true)
	a.inCommand = false
	check(false)
}

// A filtered ray the client runs too meets a hero by its posed hit volumes and gives the contact (the sphere's radius past the
// centre), as the client's Biotic Grasp ray 0xF76 n69 did (rayprobe 2026-11-18); a server-only one keeps the standing capsule.
// Catches: a client-run ray whose bake stands 0.3 m off the client's on the target's capsule.
func TestAClientRunRayMeetsAHeroByItsHitVolumes(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, b, m := s.order[0], s.order[1], s.a.m
	s.drive(0.3, actor{a, steady(input{})}, actor{b, steady(input{})})
	at := b.mover.Position
	origin := [3]float64{at[0], at[1] + 1.2, at[2] - 6}
	ray := nodes.RayQuery{Caster: a.body, Radius: 0.1, Origin: expr.Vec3{X: origin[0], Y: origin[1], Z: origin[2]},
		End: expr.Vec3{X: at[0], Y: at[1] + 1.2, Z: at[2] + 6}}
	stateOf := func(serverOnly bool) *runtime.State {
		return &runtime.State{Inst: &runtime.Instance{Comp: &runtime.Component{Entity: a.body}}, Node: &graph.Node{ServerOnly: serverOnly}}
	}
	body, kept := m.combat.BodyAt(nil, b.body, math.Inf(1))
	if !kept || len(body.Volumes) == 0 {
		t.Fatalf("no posed volumes kept for the target")
	}
	f, _ := searchWorld{m}.Facts(b.body)
	body.Feet = f.Position
	volume, _, met := body.TraceGrown(origin, [3]float64{0, 0, 1}, 12, 0.1)
	if !met {
		t.Fatalf("the ray misses the target's volumes")
	}
	if found, d, ok := m.rayEntities(stateOf(false), ray, 12); !ok || found != b.body || math.Abs(d-(volume+0.1)) > 1e-9 {
		t.Errorf("client-run ray met %08X at %.4f (%v), want the target at its volumes' contact %.4f", found, d, ok, volume+0.1)
	}
	low := [3]float64{f.Position[0], f.Position[1] + f.Radius, f.Position[2]}
	high := [3]float64{f.Position[0], f.Position[1] + math.Max(f.Height-f.Radius, f.Radius), f.Position[2]}
	capsule, _ := combat.RayCapsule(origin, [3]float64{0, 0, 1}, low, high, f.Radius+0.1)
	if found, d, ok := m.rayEntities(stateOf(true), ray, 12); !ok || found != b.body || math.Abs(d-capsule) > 1e-9 {
		t.Errorf("server-only ray met %08X at %.4f (%v), want the capsule's %.4f", found, d, ok, capsule)
	}
}

// A TrackTargets sight ray meets the hero bodies between the asker and the target by its filter, as the client's sight test
// casts it: the comms wheel's 0x.79 and the volumes'
// 0x...01 stop at an enemy body in between, the default 0x...2D passes it (the receiver's override), and one beside the line
// stops nothing. Catches: a lock-on (Harmony, Discord, a beam) or a look-at target through an enemy that the client refuses.
func TestASightRayStopsAtAnEnemyBodyItsFilterCounts(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 2}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", tankHero, 1}, sceneHero{"Charlie", tankHero, 1})
	a, b, c, m := s.order[0], s.order[1], s.order[2], s.a.m
	s.drive(0.3, actor{a, steady(input{})}, actor{b, steady(input{})}, actor{c, steady(input{})})
	at := a.mover.Position
	c.mover.Position = [3]float64{at[0], at[1], at[2] + 8}
	w := searchWorld{m}
	from, to := [3]float64{at[0], at[1] + 1.2, at[2]}, [3]float64{at[0], at[1] + 1.2, at[2] + 8}
	clear := func(filter uint64) bool {
		return w.Clear(query.SightRay{From: from, To: to, Filter: filter, Caster: a.body, Target: c.body})
	}
	for _, between := range []bool{true, false} {
		b.mover.Position = [3]float64{at[0], at[1], at[2] + 4}
		if !between {
			b.mover.Position[0] += 3
		}
		for _, f := range []struct {
			asset uint64
			stops bool
		}{{0x0690000000000079, true}, {0x0690000000000001, true}, {0x069000000000002D, false}} {
			if got, want := !clear(f.asset), f.stops && between; got != want {
				t.Errorf("filter %#x, enemy in between %v: the sight stopped %v, want %v", f.asset, between, got, want)
			}
		}
	}
}

// A cast whose filter tests hit volumes meets a body where its volumes are, whatever its capsule says.
// Catches: an ability that hits a small hero through the air beside it, or passes through a tank's arm, while its client says the opposite.
func TestACastWithHitVolumesFollowsTheVolumesNotTheCapsule(t *testing.T) {
	t.Parallel()
	const asset = guidname.FilterHitscan // tests the volumes alone (TestTheCastsEntityStageMeetsWhatTheFilterCounts)
	capsuleOnly, volumesOnly := 0, 0
	for _, name := range []string{"Tracer", "Reinhardt"} {
		sizes := [2]int{1, 1}
		s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
			sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", heroGUID(t, testDeps(t), name), 1})
		a, b, m := s.order[0], s.order[1], s.a.m
		s.drive(0.3, actor{a, steady(input{})}, actor{b, steady(input{})})
		f, ok := searchWorld{m}.Facts(b.body)
		body, kept := m.combat.BodyAt(nil, b.body, math.Inf(1))
		if !ok || !kept || len(body.Volumes) == 0 {
			t.Fatalf("%s: no facts or volumes (%v, %v, %d)", name, ok, kept, len(body.Volumes))
		}
		low := [3]float64{f.Position[0], f.Position[1] + f.Radius, f.Position[2]}
		high := [3]float64{f.Position[0], f.Position[1] + math.Max(f.Height-f.Radius, f.Radius), f.Position[2]}
		cast := driverCollision{m.baseWorld(), m}
		direction := [3]float64{0, 0, 1}
		// the Practice Range's training partner (a dummy bot player, 0x265F n43; "Tracer", entity 0xA0006500) stands at Bravo's spawn in
		// this scene since the merge with integration: the cast is asked about Bravo's body alone
		var others []uint32
		for _, o := range (searchWorld{m}).Candidates() {
			if o.Hero && o.Entity != b.body {
				others = append(others, o.Entity)
			}
		}
		for across := -2.0; across <= 2.0; across += 0.1 {
			for up := 0.1; up <= 3.0; up += 0.1 {
				origin := [3]float64{f.Position[0] + across, f.Position[1] + up, f.Position[2] - 5}
				_, capsule := combat.RayCapsule(origin, direction, low, high, f.Radius)
				_, _, volumes := body.Trace(origin, direction, 10)
				hit, cut := cast.RayHitEntities(origin, direction, 10, 0, m.deps.castCategory(asset), asset, a.body, others, true)
				if got := cut && hit.Object == b.body; got != volumes {
					t.Errorf("%s across %.1f up %.1f: the cast met the body %v (%v), its volumes %v", name, across, up, got, hit.Object, volumes)
				}
				switch {
				case capsule && !volumes:
					capsuleOnly++
				case volumes && !capsule:
					volumesOnly++
				}
			}
		}
	}
	if capsuleOnly == 0 || volumesOnly == 0 {
		t.Errorf("rays only the capsule meets %d, only the volumes %d: the two do not differ here", capsuleOnly, volumesOnly)
	}
}

// The casts' entity stage decides by the install's filter assets: the grapple's 0x...18 counts the intact breakable props and
// passes through an enemy's body (its category meets none of the body's proxies), the line-of-sight 0x...2B counts the props
// (bit 48 of theirs) and passes the body (its entries leave it undecided, word 0, and the body's receiver 0x...15 answers 0
// to it), and 0x...01, which tests the hit volumes, meets the enemy's body and counts the props.
func TestTheCastsEntityStageMeetsWhatTheFilterCounts(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	filters, err := rayfilter.Parse(store.RayFilters())
	if err != nil {
		t.Fatal(err)
	}
	receivers, err := rayfilter.ParseReceivers(store.RayReceivers())
	if err != nil {
		t.Fatal(err)
	}
	m := &Match{deps: &Deps{RayFilters: filters, RayReceivers: receivers, Casts: ReadCastNumbers(clientconst.Default())}}
	m.bots = []*bots.Bot{{Entity: 2, Body: 0x0400000000000022}} // a training bot of Reaper's body
	from, enemy := query.Facts{Entity: 1, Team: 0, Hero: true}, query.Facts{Entity: 2, Team: 1, Hero: true}
	for _, c := range []struct {
		asset       uint64
		props, body bool
	}{{guidname.FilterGrapple, true, false}, {guidname.FilterLineOfSight, true, false}, {guidname.FilterHitscan, true, true}} {
		category := m.deps.castCategory(c.asset)
		if got := m.castCountsProps(c.asset); got != c.props {
			t.Errorf("filter %#x counts the props: %v, want %v", c.asset, got, c.props)
		}
		if got := m.castMeetsBody(c.asset, category, from, enemy); got != c.body {
			t.Errorf("filter %#x meets an enemy's body: %v, want %v", c.asset, got, c.body)
		}
	}
	if !m.castCountsProps(0x0690000000000FFF) {
		t.Error("an asset the table does not hold left the props out")
	}
	if got := m.deps.castCategory(guidname.FilterHitscan); got != collision.Shots {
		t.Errorf("filter 0x...01 casts in %#x, want the shots' category", got)
	}
}

// A made entity is counted by its receiver where the filter's entries leave it undecided: an enemy's barrier (the dome's
// receiver 0x...2A) stops the default sight filter 0x...2D and a friend's does not, and the sight filter 0x...2B passes both.
func TestAnEnemysBarrierStopsTheSightFilter(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	filters, err := rayfilter.Parse(store.RayFilters())
	if err != nil {
		t.Fatal(err)
	}
	receivers, err := rayfilter.ParseReceivers(store.RayReceivers())
	if err != nil {
		t.Fatal(err)
	}
	m := &Match{deps: &Deps{RayFilters: filters, RayReceivers: receivers, Casts: ReadCastNumbers(clientconst.Default())}}
	const dome = guidname.EntityBarrierProjector
	from, enemy, friend := query.Facts{Team: 0}, query.Facts{Team: 1}, query.Facts{Team: 0}
	if !m.castCountsMade(guidname.FilterDefaultSight, dome, from, enemy) || m.castCountsMade(guidname.FilterDefaultSight, dome, from, friend) {
		t.Error("the default sight filter does not tell an enemy's barrier from a friend's")
	}
	if m.castCountsMade(guidname.FilterLineOfSight, dome, from, enemy) {
		t.Error("the sight filter 0x...2B counts an enemy's barrier")
	}
}

// The entity stage tests a prop, a body and a made entity by the scene flags the client gives them: bit 48 on each
// , 56 in place of the scene node's 57 on a prop
// and a body, 57 on a made entity; so the placement filter 0x.112, of bits 56 and
// 57 and not 48, does not ignore a body or a made entity by its flags, and the sight filter 0x...2B counts a prop.
func TestTheEntityStagesSceneFlagsAreTheClients(t *testing.T) {
	t.Parallel()
	n := ReadCastNumbers(clientconst.Default())
	const b48, b56, b57 = 1 << 48, 1 << 56, 1 << 57
	for _, c := range []struct {
		name  string
		flags uint64
		want  uint64
	}{{"prop", n.PropSceneFlags, b48 | b56}, {"body", n.BodySceneFlags, b48 | b56}, {"made", n.MadeSceneFlags, b48 | b57}} {
		if c.flags&(b48|b56|b57) != c.want {
			t.Errorf("a %s's scene flags %#x, want bits %#x of 48, 56 and 57", c.name, c.flags, c.want)
		}
	}
	filters, err := rayfilter.Parse(gamedatatest.Graphs(t).RayFilters())
	if err != nil {
		t.Fatal(err)
	}
	if filters.Decide(guidname.FilterTranslocator112, n.BodySceneFlags, n.BodyReceiverWord) == rayfilter.Ignores ||
		filters.Decide(guidname.FilterTranslocator112, n.MadeSceneFlags, n.MadeReceiverWord) == rayfilter.Ignores {
		t.Error("the placement filter 0x...112 ignores a body or a made entity by its scene flags")
	}
	if filters.Decide(guidname.FilterLineOfSight, n.PropSceneFlags, 0) == rayfilter.Ignores {
		t.Error("the sight filter 0x...2B ignores a prop")
	}
}

// A hero body's component 0x8D word is 0: the filter entries' test B reads 0 for an entity without
// STURayCastGameplayFilterComponent (component 141), and no hero body's definition has one (34 of the 3509 type-003
// definitions do, props and breakables of bits 1, 5, 7 and 32). So the entries of M10 = 16 leave a body undecided and its
// receiver 0x...15 answers: an enemy body meets the wheel's sight filter 0x...79 (no override, foe 7) and passes the
// line-of-sight 0x...2D (override 0 / 0).
func TestAHeroBodysReceiverWordIsZero(t *testing.T) {
	t.Parallel()
	n := ReadCastNumbers(clientconst.Default())
	if n.BodyReceiverWord != 0 {
		t.Fatalf("match.body.receiver_word %#x, want 0", n.BodyReceiverWord)
	}
	filters, err := rayfilter.Parse(gamedatatest.Graphs(t).RayFilters())
	if err != nil {
		t.Fatal(err)
	}
	for _, asset := range []uint64{0x0690000000000079, 0x069000000000002D} {
		if got := filters.Decide(asset, n.BodySceneFlags, n.BodyReceiverWord); got != rayfilter.Next {
			t.Errorf("filter %#x decides %d on a hero body, want Next (the receiver answers)", asset, got)
		}
	}
}

// A weapon's shot meets a made entity by the volley's cast filter, the client's default 0x...02 for a volley that names none
// (expr.Names.ShotFilter): its entry ignores only a word of bit 3, so a barrier's receiver 0x...2A answers, 7 to a foe and 0 to a
// friend: an enemy's barrier stops a shot and a friend's does not.
func TestTheDefaultShotFilterMeetsAnEnemysBarrier(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	filters, err := rayfilter.Parse(store.RayFilters())
	if err != nil {
		t.Fatal(err)
	}
	receivers, err := rayfilter.ParseReceivers(store.RayReceivers())
	if err != nil {
		t.Fatal(err)
	}
	m := &Match{deps: &Deps{RayFilters: filters, RayReceivers: receivers, Casts: ReadCastNumbers(clientconst.Default())}}
	shot := scripttest.Names().ShotFilter()
	const dome = guidname.EntityBarrierProjector
	from, enemy, friend := query.Facts{Team: 0}, query.Facts{Team: 1}, query.Facts{Team: 0}
	if shot != guidname.FilterDefaultShot || !m.castCountsMade(shot, dome, from, enemy) || m.castCountsMade(shot, dome, from, friend) {
		t.Errorf("the default shot filter %#x does not stop at an enemy's barrier alone", shot)
	}
}

// PassedThrough asks the pass filter about a made entity before it reads the entity's facts, with the shooter's team alone: for
// every made definition of the data, the answer for a friend with all its facts is the answer with its team alone.
// Catches: castResultMade reading a fact besides the team, which makes that early answer wrong.
func TestThePassFiltersAnswerForAFriendIsItsDefinitionsAlone(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	filters, err := rayfilter.Parse(store.RayFilters())
	if err != nil {
		t.Fatal(err)
	}
	receivers, err := rayfilter.ParseReceivers(store.RayReceivers())
	if err != nil {
		t.Fatal(err)
	}
	m := &Match{deps: &Deps{RayFilters: filters, RayReceivers: receivers, Casts: ReadCastNumbers(clientconst.Default())}}
	from := query.Facts{Entity: 7, Team: 1}
	whole := query.Facts{Entity: 9, Position: [3]float64{1, 2, 3}, Height: 2, Radius: 0.5, Team: 1, Hero: true, Word: 0x1000000,
		WordKnown: true, Tags: []uint64{guidname.TagHero}, Phased: true}
	counted := 0
	for definition := range store.Entities() {
		alone, all := m.castResultMade(guidname.FilterPass, definition, from, query.Facts{Team: from.Team}),
			m.castResultMade(guidname.FilterPass, definition, from, whole)
		if alone != all {
			t.Errorf("the pass filter answers %d for a friend of %#x by its team alone, %d by all its facts", alone, definition, all)
		}
		if all != 0 {
			counted++
		}
	}
	if counted == 0 {
		t.Error("the pass filter counts no friend of any made definition: the test meets none")
	}
}
