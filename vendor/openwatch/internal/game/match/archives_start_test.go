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
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

func TestArchivesWaitsForTheWholeAssignedTeamBeforeStarting(t *testing.T) {
	for _, mission := range []struct {
		name                string
		mapGUID, mode, card uint64
	}{
		{"Storm Rising", archives.StormRisingMap, archives.StormRisingMode, guidname.CardStormRisingStoryNormal},
		{"Uprising", archives.UprisingMap, archives.UprisingMode, 0x0630000000000029},
	} {
		t.Run(mission.name, func(t *testing.T) {
			deps := *testDeps(t)
			game, ok := deps.Maps.Find(mission.mapGUID, mission.mode, mission.name, false, []int{4})
			if !ok {
				t.Fatalf("missing Story map: %s", deps.Maps.WhyNotHosted(mission.mode, mission.name, false, []int{4}))
			}
			a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
			a.m = New(&deps, game, mission.card, nil)
			first, second := a.join(1, "First", 0), a.join(2, "Second", 0)
			a.spawn(first)
			a.run(105)
			if a.m.worldSent || a.m.mode.Comp.Running(archives.MovieGraph) != nil || first.hasBody ||
				a.m.waves.lineupAt.IsSet() || first.picked.IsSet() || second.picked.IsSet() {
				t.Fatalf("mission progressed during load: stage %d, world event %v, pick timer %v, body %v",
					a.m.stage(), a.m.worldSent, a.m.waves.lineupAt.IsSet(), first.hasBody)
			}
			a.spawn(second)
			a.run(0.5)
			if !a.m.worldSent || first.hasBody || second.hasBody {
				t.Fatal("ready team did not enter the graph startup before assigning bodies")
			}
		})
	}
}

func TestInstalledStormRisingFourPlayersSeeIntroAndLineup(t *testing.T) {
	a, first := newStormRisingStory(t)
	team := []*Player{first}
	for i := 1; i < 4; i++ {
		team = append(team, a.add(gamehost.PlayerSpec{Account: uint64(i + 1), Name: []string{"", "Second", "Third", "Fourth"}[i], Team: 0}))
	}
	views := make([]*clientview.Client, len(team))
	for i, p := range team {
		if i != 0 {
			box := &testBox{clock: &a.tick, stock: stockChecker(t, a.m.deps.Graphs), mapGUID: a.m.maps.MapGUID, t: t}
			p.Attach(box)
			a.boxes[p] = box
		}
		a.boxes[p].holdModeCreate = true
		a.ackDelay(p, []int{4, 14, 15, 20}[i], nil)
		views[i] = viewOf(t, a, p)
		a.m.MapLoaded(p, a.now)
		if i < len(team)-1 {
			a.run(4)
			if a.m.worldSent {
				t.Fatalf("mission started after only %d of %d assigned players loaded", i+1, len(team))
			}
		}
	}
	waitArchives(t, a, 20, func() bool { return a.m.stage() == a.m.playStage()-1 }, "authored setup")
	a.run(1)
	if a.m.mode.Comp.Running(archives.MovieGraph) != nil {
		t.Fatal("the pre-movie wait is already over")
	}
	for i, v := range views {
		if expr.Truthy(v.Var(team[i].entity, 0, heroselect.SelectShown)) {
			t.Errorf("%s saw the lineup during the authored wait before the movie", team[i].name)
		}
	}
	a.pick(first, guidname.HeroGenji)
	if first.picked.IsSet() {
		t.Error("the pre-movie pick was accepted")
	}

	const intro = 0x0AD00000000001EC
	waitArchives(t, a, 12, func() bool {
		for i, v := range views {
			if v.Var(GameModeEntity, archives.MovieGraph, 0x33C4) == (expr.Asset{GUID: intro}) &&
				(team[i].movieSkip.chunk == 0 || team[i].script.Delivered() < team[i].movieSkip.chunk) {
				t.Fatalf("sent the movie to %s before its skip listener frame was acknowledged", team[i].name)
			}
			if v.Var(GameModeEntity, archives.MovieGraph, 0x33C4) != (expr.Asset{GUID: intro}) || v.Instance(team[i].entity, 0x1194) == 0 {
				return false
			}
		}
		return true
	}, "the movie and skip panel on all four clients")
	hold := func(frames, mask int) {
		for range frames {
			for i, p := range team {
				buttons := 0
				if mask&(1<<i) != 0 {
					buttons = skipButton
				}
				p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: buttons}})
			}
			a.step()
		}
	}
	hold(30, 15)
	hold(5, 7)
	hold(135, 7)
	for i, v := range views {
		if v.Instance(team[i].entity, 0x1194) == 0 {
			t.Fatalf("%s lost the skip panel before the fourth vote", team[i].name)
		}
	}
	hold(135, 8)
	waitArchives(t, a, 10, func() bool {
		for i, v := range views {
			if !expr.Truthy(v.Var(team[i].entity, 0, heroselect.SelectShown)) || v.Instance(team[i].entity, 0x1194) != 0 {
				return false
			}
		}
		return true
	}, "hero selection on every client after all four voted")

	picks := []uint64{guidname.HeroGenji, guidname.HeroTracer, guidname.HeroWinston, guidname.HeroMercy}
	for i, p := range team[:3] {
		a.pick(p, picks[i])
		a.run(0.5)
		for j, v := range views {
			if got := v.Var(p.entity, 0, heroselect.PickedHero); got != (expr.Asset{GUID: picks[i]}) {
				t.Errorf("%s sees %s's pending hero as %v, want %X", team[j].name, p.name, got, picks[i])
			}
		}
	}
	if a.m.controlReleased() {
		t.Fatal("the mission started while one player was still choosing")
	}
	a.pick(team[3], picks[3])
	waitArchives(t, a, 20, a.m.controlReleased, "play after the fourth pick")
	a.run(1)
	checkArchivesRoster(t, a, team, views, picks)
	// A reliable card can overtake a delayed game packet carrying the
	// teammate's hero frame. Model that delay after the roster is present.
	shown := first.shown[team[1].entity]
	frame, err := heroselect.TeamEntryFrame(picks[1], 0)
	if err != nil {
		t.Fatal(err)
	}
	pending := shown.script.FullFrame(frame)
	shown.cardAgain.Set(a.m.tick)
	cards := 0
	a.m.showPlayer(first, team[1], &cards)
	if !shown.cardAgain.IsSet() || cards != 0 {
		t.Fatal("refreshed the card before the teammate's hero frame was acknowledged")
	}
	shown.script.Arrived(pending.ChunkLast)
	a.m.showPlayer(first, team[1], &cards)
	if shown.cardAgain.IsSet() || cards != 1 {
		t.Fatal("did not refresh the card after the teammate's hero frame was acknowledged")
	}
}

func TestInstalledStormRisingMovieDoesNotConsumePickTime(t *testing.T) {
	a, p := newStormRisingStory(t)
	a.spawn(p)
	waitArchives(t, a, 20, func() bool {
		return a.m.mode.Comp.Running(archives.MovieGraph) != nil
	}, "opening movie")
	a.run(pickSeconds + 1)
	if a.m.mode.Comp.Running(archives.MovieGraph) == nil {
		t.Fatal("the authored 157-second movie ended early")
	}
	if a.m.waves.lineupAt.IsSet() || p.picked.IsSet() || p.hasBody {
		t.Fatal("the opening movie consumed hero selection time")
	}
	// 13A6 includes the configured 30-second allowance in its server timer.
	waitArchives(t, a, 110, a.m.lineupAcceptsPicks, "selection after the full movie")
	a.run(1)
	if p.picked.IsSet() || p.hasBody || !p.selectOpen {
		t.Fatal("the movie ended with an automatic hero instead of a choice")
	}
	a.pick(p, guidname.HeroWinston)
	waitArchives(t, a, 20, a.m.controlReleased, "the selected hero entering play")
	if p.hero.GUID != guidname.HeroWinston {
		t.Fatal("the mission replaced the player's choice")
	}
}

func TestInstalledStormRisingSkipUpdatesWhenAnUnvotedPlayerLeaves(t *testing.T) {
	a, first := newStormRisingStory(t)
	team := []*Player{first, a.join(2, "Second", 0), a.join(3, "Third", 0), a.join(4, "Fourth", 0)}
	for _, p := range team {
		a.spawn(p)
	}
	waitArchives(t, a, 20, func() bool { return a.m.mode.Comp.Running(archives.MovieGraph) != nil }, "opening movie")
	for range 150 {
		for _, p := range team[:3] {
			p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: skipButton}})
		}
		a.step()
	}
	if a.m.mode.Comp.Running(archives.MovieGraph) == nil {
		t.Fatal("the three votes already skipped the four-player movie")
	}
	a.m.Leave(team[3], "left during intro")
	waitArchives(t, a, 10, a.m.lineupAcceptsPicks, "lineup after the three remaining votes")
}

func waitArchives(t *testing.T, a *bench, timeout float64, done func() bool, description string) {
	t.Helper()
	for until := a.now + timeout; a.now < until; {
		if done() {
			return
		}
		a.run(0.125)
	}
	t.Fatalf("did not reach %s, mode stage %d", description, a.m.stage())
}

func checkArchivesRoster(t *testing.T, a *bench, team []*Player, views []*clientview.Client, picks []uint64) {
	t.Helper()
	for i, viewer := range team {
		box := a.boxes[viewer]
		v := views[i]
		for j, peer := range team {
			got := v.Var(peer.entity, 0, heroselect.CurrentHero)
			if got != (expr.Asset{GUID: picks[j]}) || !v.Exists(peer.body) {
				t.Errorf("%s's client lacks %s's body or hero: %v, %v", viewer.name, peer.name, v.Exists(peer.body), got)
			}
			var player, body *servertest.Create
			var pawn, hero uint64
			for _, update := range box.entities {
				wire := box.records[update]
				if len(wire) == 0 {
					continue
				}
				if update.Op == world.OpCreate && (update.Entity == peer.entity || update.Entity == peer.body) {
					create, err := servertest.ReadCreate(wire)
					if err != nil {
						t.Fatalf("%s cannot decode %s's create: %v", viewer.name, peer.name, err)
					}
					if update.Entity == peer.entity {
						player = create
					} else {
						body = create
					}
				}
				if update.Op == world.OpUpdate && update.Entity == peer.entity {
					fields, err := servertest.ReadUpdate(wire)
					if err != nil {
						t.Fatalf("%s cannot decode %s's update: %v", viewer.name, peer.name, err)
					}
					if got, present := fields.Uint(44, 2); present {
						pawn = got
					}
					if got, present := fields.Uint(75, 0); present {
						hero = got
					}
				}
			}
			if player == nil || player.Components[29][1] != peer.name || player.Components[29][0] != peer.playerID() {
				t.Errorf("%s's client lacks %s's identity", viewer.name, peer.name)
			}
			skin := a.m.waves.host.Skins[picks[j]]
			if body == nil || body.SkinTheme != uint32(skin) {
				t.Errorf("%s's client lacks %s's story skin %X", viewer.name, peer.name, skin)
			}
			if hero != picks[j] {
				t.Errorf("%s's client sees %s possess hero %X, want %X", viewer.name, peer.name, hero, picks[j])
			}
			if pawn != uint64(peer.body) {
				t.Errorf("%s's client sees %s possess pawn %X, want %X", viewer.name, peer.name, pawn, peer.body)
			}
			cardSeen := false
			for _, sent := range box.sent {
				if sent.id == messages.PlayerCardID && jamcodec.MessageAt(sent.value, "+0x80")["+0x40"] == peer.name {
					cardSeen = true
				}
			}
			if !cardSeen {
				t.Errorf("%s's client did not receive %s's player card", viewer.name, peer.name)
			}
		}
	}
}
