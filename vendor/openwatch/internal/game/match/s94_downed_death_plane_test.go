// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
)

// s94 (PvE report: "Resurrections in death planes cause players to be resurrected onto the death plane and dying instantly
// again"): a mission player downed where the ground is not safe (STUConfigVarIsPositionOnMainPathIsland false: a kill volume holds the point or lies within
// safeDepth under it) is moved by 0x125E itself to the last safe ground it kept while alive (#10384e: n116 -> n120 on the ground,
// n97 -> n89 -> n85 in the air), after the drone's 0.8 s and the fade's 1.8 s (n324 -> n367/n415 -> n420 TeleportTo), and a
// teammate revives him there, where he stays alive.

// s94Quay is walkable safe ground on Rialto's players' field; s94Canal the canal bed beside it (unsafe, over volume 966), and
// s94Plane a point inside the kill volume under it.
var (
	s94Quay  = [3]float64{88.9, -0.3, -15.4}
	s94Canal = [3]float64{84.9, -2.78, -11.4}
	s94Plane = [3]float64{84.9, -4.5, -11.4}
)

// s94Live runs the match with every player sending a command each tick; the held players keep the place the test gave them, the
// others (the downed body) lie where the match puts them.
func (a *bench) s94Live(seconds float64, players []*Player, held ...*Player) {
	for end := a.now + seconds; a.now < end; {
		for _, p := range players {
			keep := false
			for _, h := range held {
				keep = keep || h == p
			}
			at := p.mover.Position
			p.TakeCommands([]commands.Command{{Frame: commandsOf(p) + 1, Subframe: commands.NoSubframe}})
			if keep {
				p.mover.Position, p.mover.Velocity = at, [3]float64{}
			}
		}
		a.run(0.016)
	}
}

// s94Bench is Retribution on the map's collision with two players of the mission's team, both in before the play stage (a
// teammate who joins later is not a reviver: 0x125B on him finds nobody).
func s94Bench(t *testing.T) (*bench, *Player, *Player) {
	t.Helper()
	lib := gameModels(t)
	game, _ := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Collision = lib
	a.m = New(&deps, game, guidname.CardRetributionStoryNormal, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	p, q := a.join(1, "A", 0), a.join(2, "B", 0)
	a.spawn(p)
	a.spawn(q)
	a.runToPlay()
	if a.m.baseWorld() == nil {
		t.Skip("the map's collision did not load")
	}
	return a, p, q
}

func s94Down(t *testing.T, into [3]float64, byWorld bool) {
	a, p, q := s94Bench(t)
	both := []*Player{p, q}
	p.mover.Relocate(s94Quay)
	q.mover.Relocate([3]float64{s94Quay[0] + 25, s94Quay[1], s94Quay[2]})
	a.s94Live(4, both, p, q)
	if p.bodyScript.Comp.Running(downedGraph) == nil {
		t.Fatal("0x125E does not run on the player's body")
	}
	kept, _ := p.bodyScript.Comp.EntityVar(10384, false).Value().(expr.Vec3)
	if !a.m.safeGround([3]float64{kept.X, kept.Y, kept.Z}) || across([3]float64{kept.X, kept.Y, kept.Z}, s94Quay) > 1 {
		t.Fatalf("#10384e is %v, not the quay he stood on", kept)
	}
	p.mover.Relocate(into)
	if byWorld {
		a.s94Live(0.1, both, q)
	} else {
		a.m.combat.Kill(p, nil)
	}
	if !a.m.combat.IsDead(p) {
		t.Fatal("not downed")
	}
	if byWorld && p.kindBits()&WorldKillKind == 0 {
		t.Fatal("the kill volume's down does not carry WorldKillKind")
	}
	a.s94Live(3.5, both, q)
	at := p.mover.Position
	if !a.m.bodySafeGround(at) || across(at, s94Quay) > 1.5 {
		t.Fatalf("the downed body lies at %.2f, not back on safe ground (#10384e %v)", at, kept)
	}
	if p.kindBits()&WorldKillKind != 0 {
		t.Fatal("the body moved back still carries WorldKillKind: the resurrect searches (none-of 0x20000) skip it")
	}
	// Relocate, not a plain write of the mover's place: the body script's own place (BodyWorld.Origin, 0x125B's search centre) follows
	// the mover's moves, and the bench's commands carry no place
	q.mover.Relocate([3]float64{at[0] + 1, at[1], at[2]})
	for i := 0; i < 20 && a.m.combat.IsDead(p); i++ {
		a.s94Live(0.5, both, q)
	}
	if a.m.combat.IsDead(p) {
		t.Fatalf("not revived: revive %v of %v", p.bodyScript.Comp.EntityVar(reviveProgress, false), p.bodyScript.Comp.EntityVar(reviveNeeded, false))
	}
	a.s94Live(3, both, q)
	if a.m.combat.IsDead(p) || !a.m.bodySafeGround(p.mover.Position) {
		t.Fatalf("revived, then dead %v at %.2f", a.m.combat.IsDead(p), p.mover.Position)
	}
}

// Catches: a player downed in the canal (no kill volume holds him, one lies within safeDepth under) left there for the revive.
func TestS94DownedInTheCanalIsMovedToHisLastSafeGround(t *testing.T) { s94Down(t, s94Canal, false) }

// Catches: a player the canal's kill volume downs revived inside it and downed again at once.
func TestS94DownedByTheDeathPlaneIsRevivedOnSafeGround(t *testing.T) { s94Down(t, s94Plane, true) }

// Catches: STUConfigVarIsPositionOnMainPathIsland (bodySafeGround) calling safe a place where the world kills a body other than in a damage area: Volskaya's
// pit, whose not-walkable clip floor over the out-of-world solid kills (s89, clipOverMarker) while its damage area lies lower than
// safeGround's safeDepth; a body downed there would stay and be revived into the pit. The floor by the pit's edge stays safe.
func TestS94SafeGroundIsNoneOfTheWorldsKills(t *testing.T) {
	t.Parallel()
	s := volskayaScene(t, sceneHero{"Alpha", strikeHero, 0}, sceneHero{"Bravo", tankHero, 1})
	m := s.a.m
	pit, edge := [3]float64{-102, -26.3, 80}, [3]float64{-110, 2.0, 76.5}
	if m.bodySafeGround(pit) {
		t.Errorf("the pit's clip floor (%v) reads safe (safeGround %v)", pit, m.safeGround(pit))
	}
	if !m.bodySafeGround(edge) {
		t.Errorf("the floor by the pit's edge (%v) reads unsafe", edge)
	}
	if over := [3]float64{-102, -10, 80}; m.bodySafeGround(over) {
		t.Errorf("a down in the air over the pit (%v) reads safe: it lands on the clip floor", over)
	}
}
