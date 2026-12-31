// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

func TestArchivesSkipRingRunsFromAnOwnerChase(t *testing.T) {
	a, p := newStormRisingStory(t)
	a.ackDelay(p, pingTrip, nil)
	view := viewOf(t, a, p)
	a.spawn(p)
	waitArchives(t, a, 20, func() bool { return view.Instance(GameModeEntity, archives.MovieGraph) != 0 }, "opening movie on the client")
	controller := view.Entity(p.entity)
	from := len(controller.Applied)
	press := (a.tick + 1) * 16
	stormCommand(a, p, skipButton, 40)
	inst := view.Instance(p.entity, 0x1194)
	var chases []*decode.Instance
	for _, applied := range controller.Applied[from:] {
		if item := applied.Frame.Instances[inst]; item != nil && item.States[18].Active {
			chases = append(chases, item)
		}
	}
	if len(chases) != 1 {
		t.Fatalf("steady hold sent %d chase snapshots, want one start for the client's clock to advance", len(chases))
	}
	chase := chases[0].States[18].Payload
	if chase["cur"] != float64(0) || chase["last"] != press {
		t.Fatalf("hold began with chase payload %v, want zero at the press time %d ms", chase, press)
	}
	progress := chases[0].Vars[154]
	if progress.Value != float64(0) || len(progress.Bindings) != 1 || progress.Bindings[0].State != 18 ||
		progress.Bindings[0].Instance != inst || !progress.Bindings[0].Dynamic {
		t.Fatalf("the ring's value %+v does not follow its chase state", progress)
	}
	stormCommand(a, p, 0, 1)
	if view.State(p.entity, 0x1194, 18) || view.Var(p.entity, 0x1194, 154) != float64(0) {
		t.Fatal("releasing Space did not clear the chase and reset the ring")
	}
	if !view.State(p.entity, 0x1194, 28) || view.Var(p.entity, 0x1194, 14319) != true {
		t.Fatal("the client-only skip panel lost the fact that the player pressed Space")
	}
}

func TestArchivesSkipFadesBeforeClosingTheIntro(t *testing.T) {
	a, p := newStormRisingStory(t)
	a.ackDelay(p, pingTrip, nil)
	view := viewOf(t, a, p)
	a.spawn(p)
	waitArchives(t, a, 20, func() bool { return view.Instance(GameModeEntity, archives.MovieGraph) != 0 }, "opening movie on the client")
	stormCommand(a, p, skipButton, 73)
	waitArchives(t, a, 0.75, func() bool { return view.Var(GameModeEntity, archives.MovieGraph, 14229) == true }, "solo fade after the camera acknowledgment")
	if view.Instance(p.entity, 0x1194) == 0 || a.m.lineupAcceptsPicks() {
		t.Fatal("the vote closed the panel or opened hero selection during the fade")
	}
	stormCommand(a, p, 0, 75)
	waitArchives(t, a, 3, a.m.lineupAcceptsPicks, "selection after the skip fade")
	if view.Instance(p.entity, 0x1194) != 0 {
		t.Fatal("the skip panel stayed open after the movie")
	}
}

func TestArchivesSkipFadesWhenTheCameraAckIsLost(t *testing.T) {
	a, p := newStormRisingStory(t)
	a.ackDelay(p, pingTrip, nil)
	view := viewOf(t, a, p)
	a.spawn(p)
	waitArchives(t, a, 20, func() bool { return view.Instance(GameModeEntity, archives.MovieGraph) != 0 }, "opening movie on the client")
	a.onTick = nil
	stormCommand(a, p, skipButton, 73)
	if !view.State(p.entity, 0x297B, 0) {
		t.Fatal("the camera was not sent after the vote")
	}
	fading := func() bool { return view.Var(GameModeEntity, archives.MovieGraph, 14229) == true }
	if fading() {
		t.Fatal("the fade started before either a camera acknowledgement or the fallback")
	}
	waitArchives(t, a, 2.5, fading, "fallback fade after the missing acknowledgement")
}

func TestArchivesSkipArmsEachRetributionClientBeforeTheMovie(t *testing.T) {
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Retribution")
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	a.m = New(deps, game, guidname.CardRetributionStoryNormal, nil)
	first, second := a.join(1, "First", 0), a.join(2, "Second", 0)
	a.ackDelay(first, 2, nil)
	a.ackDelay(second, 90, nil)
	firstView, secondView := viewOf(t, a, first), viewOf(t, a, second)
	a.m.MapLoaded(first, a.now)
	a.m.MapLoaded(second, a.now)
	waitArchives(t, a, 20, func() bool { return firstView.Instance(GameModeEntity, archives.MovieGraph) != 0 }, "first player's opening movie")
	for range 70 {
		if secondView.Instance(GameModeEntity, archives.MovieGraph) != 0 &&
			(second.movieSkip.chunk == 0 || second.script.Delivered() < second.movieSkip.chunk) {
			t.Fatalf("second player's movie preceded acknowledgement of its skip listener (delivered %d, listener %d)",
				second.script.Delivered(), second.movieSkip.chunk)
		}
		first.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: skipButton}})
		a.step()
	}
	waitArchives(t, a, 3, func() bool { return secondView.Instance(GameModeEntity, archives.MovieGraph) != 0 }, "second player's opening movie")
	votes, _ := secondView.Var(second.entity, 0x1194, 7566).(expr.Array)
	if secondView.Instance(second.entity, 0x1194) == 0 || !slices.Equal(votes, expr.Array{true, false}) {
		t.Fatalf("second player's skip listener did not receive the first player's vote: %v", votes)
	}
	stormCommand(a, second, skipButton, 148)
	waitArchives(t, a, 10, a.m.lineupAcceptsPicks, "line-up after the second vote")
	if firstView.Instance(first.entity, 0x1194) != 0 || secondView.Instance(second.entity, 0x1194) != 0 {
		t.Fatal("a player kept the skip listener after the movie")
	}
	a.pick(first, guidname.HeroGenji)
	a.pick(second, guidname.HeroMoira)
	waitArchives(t, a, 15, a.m.controlReleased, "play after the two picks")
}

func TestArchivesSkipArmsTheMovieFromTheGraphController(t *testing.T) {
	deps := testDeps(t)
	game, ok := deps.Maps.Find(archives.UprisingMap, archives.UprisingMode, "Uprising", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Uprising")
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	a.m = New(deps, game, 0x0630000000000029, nil)
	p := a.join(1, "Solo", 0)
	a.ackDelay(p, pingTrip, nil)
	view := viewOf(t, a, p)
	a.m.MapLoaded(p, a.now)
	waitArchives(t, a, 10, func() bool { return a.m.mode.Comp.Running(archives.MovieGraph) != nil }, "opening movie")
	waitArchives(t, a, 1, func() bool { return view.Instance(GameModeEntity, archives.MovieGraph) != 0 }, "movie on the client without waiting for a fallback")
	if p.controller == nil {
		t.Fatal("player has no running controller graph")
	}
	inst := view.Instance(p.entity, 0x1194)
	state, ok := p.controller.Stream.Base().States.Get(driver.StateKey{inst, 25})
	if !ok || !state.Active {
		t.Fatal("the graph controller's skip listener was not acknowledged before the movie")
	}
}

func TestArchivesFirstVoteKeepsTheMovieOnBothClients(t *testing.T) {
	a, first := newStormRisingStory(t)
	second := a.join(2, "Second", 0)
	a.ackDelay(first, 2, nil)
	a.ackDelay(second, 14, nil)
	firstView, secondView := viewOf(t, a, first), viewOf(t, a, second)
	a.m.MapLoaded(first, a.now)
	a.m.MapLoaded(second, a.now)
	const movieAsset = 0x0AD00000000001EC
	movie := func() bool {
		return firstView.Var(GameModeEntity, archives.MovieGraph, 13252) == (expr.Asset{GUID: movieAsset}) &&
			secondView.Var(GameModeEntity, archives.MovieGraph, 13252) == (expr.Asset{GUID: movieAsset})
	}
	waitArchives(t, a, 20, movie, "opening movie on both clients")
	firstMovie, secondMovie := firstView.Instance(GameModeEntity, archives.MovieGraph), secondView.Instance(GameModeEntity, archives.MovieGraph)
	stormCommand(a, first, skipButton, 72)
	stormCommand(a, first, 0, 120)
	if !movie() || firstView.Instance(GameModeEntity, archives.MovieGraph) != firstMovie ||
		secondView.Instance(GameModeEntity, archives.MovieGraph) != secondMovie {
		t.Fatal("the first vote removed or replaced a client's movie")
	}
	if firstView.Var(GameModeEntity, archives.MovieGraph, 14229) == true || secondView.Var(GameModeEntity, archives.MovieGraph, 14229) == true {
		t.Fatal("the first vote began a client's movie fade")
	}
	if firstView.Var(first.entity, 0x1194, 9831) != true || secondView.Var(second.entity, 0x1194, 9831) != false {
		t.Fatal("the two clients did not get their own vote state")
	}
	for _, val := range []expr.Value{firstView.Var(first.entity, 0x1194, 7566), secondView.Var(second.entity, 0x1194, 7566)} {
		votes, _ := val.(expr.Array)
		if !slices.Equal(votes, expr.Array{true, false}) {
			t.Fatalf("the team received %v for one of two votes", votes)
		}
	}
}
