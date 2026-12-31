// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/script/expr"
)

func TestArchivesSkippedMovieClosesWhenBothClientsFinish(t *testing.T) {
	a, first := newStormRisingStory(t)
	second := a.join(2, "Second", 0)
	a.ackDelay(first, 2, nil)
	a.ackDelay(second, pingTrip, nil)
	firstView, secondView := viewOf(t, a, first), viewOf(t, a, second)
	a.m.MapLoaded(first, a.now)
	a.m.MapLoaded(second, a.now)
	const movie = 0x0AD00000000001EC
	waitArchives(t, a, 20, func() bool {
		return firstView.Var(GameModeEntity, archives.MovieGraph, 13252) == (expr.Asset{GUID: movie}) &&
			secondView.Var(GameModeEntity, archives.MovieGraph, 13252) == (expr.Asset{GUID: movie})
	}, "opening movie on both clients")
	if firstView.State(first.entity, 0x297B, 0) || secondView.State(second.entity, 0x297B, 0) {
		t.Fatal("the line-up camera began before the team voted")
	}
	complete := a.m.MovieComplete
	complete(second, second.entity, movie+1) // a completion for a different movie must not count
	acks := a.onTick
	a.onTick = nil
	for range 70 {
		for _, p := range []*Player{first, second} {
			p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: skipButton}})
		}
		a.step()
	}
	if !firstView.State(first.entity, 0x297B, 0) || !secondView.State(second.entity, 0x297B, 0) {
		t.Fatal("the unanimous vote did not arm both line-up cameras before releasing the movie")
	}
	for i, view := range []*clientview.Client{firstView, secondView} {
		player := []*Player{first, second}[i]
		entity := view.Entity(player.entity)
		last := entity.Applied[len(entity.Applied)-1].Frame
		camera := last.Instances[view.Instance(player.entity, 0x297B)]
		if side := camera.States[9].Payload["current"]; side != true {
			t.Fatalf("%s: camera sender is active under a switch with side %v, want true", player.name, side)
		}
	}
	if firstView.Var(first.entity, 0, heroselect.OpenSelect) != false || secondView.Var(second.entity, 0, heroselect.OpenSelect) != false {
		t.Fatal("arming the camera opened the hero selection")
	}
	first.script.Arrived(first.script.DataLast())
	a.run(0.16)
	fading := func() bool {
		return firstView.Var(GameModeEntity, archives.MovieGraph, 14229) == true || secondView.Var(GameModeEntity, archives.MovieGraph, 14229) == true
	}
	if fading() {
		t.Fatal("the movie began its fade before the second client acknowledged its camera")
	}
	second.script.Arrived(second.script.DataLast())
	a.onTick = acks
	waitArchives(t, a, 0.5, fading, "fade after both line-up cameras were acknowledged")
	complete(first, first.entity, movie)
	complete(first, second.entity, movie) // one client cannot complete for another
	complete(second, second.entity, movie+1)
	a.run(0.16)
	if a.m.lineupAcceptsPicks() {
		t.Fatal("only one client finished the skipped movie")
	}
	complete(second, second.entity, movie)
	waitArchives(t, a, 0.5, a.m.lineupAcceptsPicks, "line-up immediately after both clients finished")
	if !firstView.State(first.entity, 0x297B, 0) || !secondView.State(second.entity, 0x297B, 0) {
		t.Fatal("both clients did not receive the line-up camera")
	}
	for _, edges := range [][]clientview.Edge{firstView.Edges(first.entity, 0x297B, 0), secondView.Edges(second.entity, 0x297B, 0)} {
		if len(edges) != 1 || !edges[0].On {
			t.Fatalf("the line-up camera restarted at the transition: %v", edges)
		}
	}
}

func TestArchivesNaturalMovieOpensSelectionWhenBothClientsFinish(t *testing.T) {
	a, first := newStormRisingStory(t)
	second := a.join(2, "Second", 0)
	a.ackDelay(first, 2, nil)
	a.ackDelay(second, pingTrip, nil)
	firstView, secondView := viewOf(t, a, first), viewOf(t, a, second)
	a.m.MapLoaded(first, a.now)
	a.m.MapLoaded(second, a.now)
	const movie = 0x0AD00000000001EC
	waitArchives(t, a, 20, func() bool {
		return firstView.Var(GameModeEntity, archives.MovieGraph, 13252) == (expr.Asset{GUID: movie}) &&
			secondView.Var(GameModeEntity, archives.MovieGraph, 13252) == (expr.Asset{GUID: movie})
	}, "opening movie on both clients")
	a.m.MovieComplete(first, first.entity, movie)
	a.run(0.5)
	if a.m.lineupAcceptsPicks() {
		t.Fatal("one completion opened both players' hero selection")
	}
	if !firstView.State(first.entity, 0x297B, 0) {
		t.Fatal("the client that finished had no line-up camera while waiting")
	}
	if secondView.State(second.entity, 0x297B, 0) {
		t.Fatal("the second client received a camera before its movie finished")
	}
	acks := a.onTick
	a.onTick = nil
	a.m.MovieComplete(second, second.entity, movie)
	a.run(0.25)
	if a.m.lineupAcceptsPicks() || !secondView.State(second.entity, 0x297B, 0) {
		t.Fatal("the movie ended before the last client acknowledged its line-up camera")
	}
	second.script.Arrived(second.movieSkip.cameraChunk)
	a.onTick = acks
	waitArchives(t, a, 0.5, a.m.lineupAcceptsPicks, "selection after both clients finished without a skip")
	for _, p := range []*Player{first, second} {
		if p.picked.IsSet() || p.hasBody {
			t.Errorf("%s entered play before selecting a hero", p.name)
		}
	}
}

func TestArchivesNaturalMovieWaitsForLateClientAndBoundsCameraWait(t *testing.T) {
	a, first := newStormRisingStory(t)
	a.ackDelay(first, 2, nil)
	firstView := viewOf(t, a, first)
	a.m.MapLoaded(first, a.now)
	const movie = 0x0AD00000000001EC
	waitArchives(t, a, 20, func() bool {
		return firstView.Var(GameModeEntity, archives.MovieGraph, 13252) == (expr.Asset{GUID: movie})
	}, "opening movie on the first client")
	acks := a.onTick
	a.onTick = nil
	a.m.MovieComplete(first, first.entity, movie)
	a.step()

	a.onTick = acks
	late := a.join(2, "Late", 0)
	a.ackDelay(late, pingTrip, nil)
	lateView := viewOf(t, a, late)
	a.m.MapLoaded(late, a.now)
	waitArchives(t, a, 3, func() bool {
		return lateView.Var(GameModeEntity, archives.MovieGraph, 13252) == (expr.Asset{GUID: movie})
	}, "opening movie on the late client")
	if a.m.lineupAcceptsPicks() || lateView.State(late.entity, 0x297B, 0) {
		t.Fatal("the late client lost the movie while the first client finished")
	}
	a.run(maxMovieReadyWait + 0.25)
	if a.m.lineupAcceptsPicks() || lateView.Var(GameModeEntity, archives.MovieGraph, 14229) == true {
		t.Fatal("the camera timeout skipped a late client's movie")
	}
	a.onTick = nil
	a.m.MovieComplete(late, late.entity, movie)
	a.run(0.25)
	if a.m.lineupAcceptsPicks() || !lateView.State(late.entity, 0x297B, 0) {
		t.Fatal("the late client did not get its camera before the movie ended")
	}
	waitArchives(t, a, maxMovieReadyWait, a.m.lineupAcceptsPicks, "selection after the camera acknowledgement timeout")
}

func TestUprisingAcceptsBothPicksAfterClientsFinishTheMovie(t *testing.T) {
	a := newUprisingBench(t, false)
	first, second := a.join(1, "First", 0), a.join(2, "Second", 0)
	a.ackDelay(first, 2, nil)
	a.ackDelay(second, pingTrip, nil)
	firstView, secondView := viewOf(t, a, first), viewOf(t, a, second)
	a.spawn(second)
	a.run(2)
	a.spawn(first)
	const movieVar = 13252
	var movie expr.Asset
	waitArchives(t, a, 20, func() bool {
		movie, _ = firstView.Var(GameModeEntity, archives.MovieGraph, movieVar).(expr.Asset)
		return movie.GUID != 0 && secondView.Var(GameModeEntity, archives.MovieGraph, movieVar) == movie
	}, "Uprising movie on both clients")
	if first.controller == nil || second.controller == nil {
		t.Fatal("Uprising did not use its authored controller")
	}
	a.m.MovieComplete(first, first.entity, movie.GUID)
	a.run(0.5)
	if a.m.lineupAcceptsPicks() {
		t.Fatal("Uprising opened server selection while the second player was watching")
	}
	a.m.MovieComplete(second, second.entity, movie.GUID)
	waitArchives(t, a, 1, a.m.lineupAcceptsPicks, "Uprising selection after both clients finished")
	pickOnScreen(a, first, guidname.HeroReinhardt)
	want := expr.Asset{GUID: guidname.HeroReinhardt}
	waitArchives(t, a, 2, func() bool {
		return secondView.Var(first.entity, 0, heroselect.PickedHero) == want
	}, "Reinhardt's pick on the other player's lineup")
	pickOnScreen(a, second, guidname.HeroMercy)
	waitArchives(t, a, 15, func() bool {
		return first.hasBody && second.hasBody && a.m.controlReleased() && !first.selectOpen && !second.selectOpen
	}, "both Uprising players spawned after choosing")
	if first.hero.GUID != guidname.HeroReinhardt || second.hero.GUID != guidname.HeroMercy {
		t.Fatalf("Uprising replaced the picks with %s and %s", first.hero.Name, second.hero.Name)
	}
}
