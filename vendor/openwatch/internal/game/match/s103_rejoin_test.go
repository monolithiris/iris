// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/gamehost"
)

// A player whose game dropped comes back into the running match (Rejoin Match: matchmaker.Rejoin joins the same account on
// its old team): its new entry is on its old team, holds the board stats it played for before (the gone entry keeps none, so
// a board over every entry counts them once), and every other client has it once: the old player entity destroyed, the new
// one shown, no second entry for the account. Catches: a rejoiner starting from zero stats, or listed twice.
func TestS103ARejoinerKeepsItsTeamAndStatsAndIsShownOnce(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{2, 2}, nil, sceneHero{"A", guidname.HeroSoldier76, 0}, sceneHero{"B", guidname.HeroSoldier76, 0}, sceneHero{"C", guidname.HeroSoldier76, 1})
	a := s.a
	a.run(2)
	old := s.order[0]
	old.stats.Add(guidname.StatHeroDamage, 123)
	a.m.Leave(old, "left")
	a.run(1)
	back := a.joinWithSpec(gamehost.PlayerSpec{Account: old.account, Name: old.name, Team: old.team})
	a.spawn(back)
	a.run(2)
	if back.team != old.team {
		t.Errorf("the rejoiner is on team %d, was on %d", back.team, old.team)
	}
	if got := back.stats.Value(guidname.StatHeroDamage); got != 123 {
		t.Errorf("the rejoiner's hero damage is %g, want the 123 it had", got)
	}
	if got := old.stats.Value(guidname.StatHeroDamage); got != 0 {
		t.Errorf("the gone entry still holds %g hero damage", got)
	}
	in := 0
	for _, p := range a.m.Players() {
		if p.Account() == old.account && !p.Gone() {
			in++
		}
	}
	if in != 1 {
		t.Errorf("the account is in the match %d times", in)
	}
	for _, viewer := range s.order[1:] {
		if viewer.shown[old.entity] != nil {
			t.Errorf("%s's client still has the gone entry %08X", viewer.name, old.entity)
		}
		shown := viewer.shown[back.entity]
		if shown == nil {
			t.Errorf("%s's client does not have the rejoiner %08X", viewer.name, back.entity)
			continue
		}
		if viewer.team == back.team && shown.script.Last() == 0 {
			t.Errorf("%s's client has no team list entry of the rejoiner", viewer.name)
		}
	}
}

// A player the room moved from a team to the spectators while the match runs leaves it and joins it again as a spectator
// (the lobby's watchAgain): the new entry watches with a camera and takes no hero, the account is in the match once, and
// no other client keeps the gone entry or gets a team list entry (288D) of the spectator. Catches: the gone entry's team
// carried over, a body made for the spectator, or a spectator in a team's hero select.
func TestS103APlayerWhoComesBackAsASpectatorWatches(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{2, 2}, nil, sceneHero{"A", guidname.HeroSoldier76, 0}, sceneHero{"B", guidname.HeroSoldier76, 0}, sceneHero{"C", guidname.HeroSoldier76, 1})
	a := s.a
	a.run(2)
	old := s.order[0]
	a.m.Leave(old, "moved to the spectators")
	a.run(1)
	back := a.joinWithSpec(gamehost.PlayerSpec{Account: old.account, Name: old.name, Team: gamehost.SpectatorTeam})
	a.spawn(back)
	a.run(2)
	if !back.spectator() || back.camera == 0 || back.hasBody {
		t.Fatalf("got spectator %v, camera %X, body %v; want a spectator with a camera and no body", back.spectator(), back.camera, back.hasBody)
	}
	in := 0
	for _, p := range a.m.Players() {
		if p.Account() == old.account && !p.Gone() {
			in++
		}
	}
	if in != 1 {
		t.Errorf("the account is in the match %d times", in)
	}
	for _, viewer := range s.order[1:] {
		if viewer.shown[old.entity] != nil {
			t.Errorf("%s's client still has the gone entry %08X", viewer.name, old.entity)
		}
		if shown := viewer.shown[back.entity]; shown != nil && shown.script.Last() != 0 {
			t.Errorf("%s's client has a team list entry of the spectator", viewer.name)
		}
	}
}

// A player who left lets go of what only his gone entry still held, which nothing reads again: his controller's hero filter
// states (their keys hold the retired controller's component, about 0.3 MB a leave), his Workshop component and his highlight's
// reel (never sent to a gone player). The entry stays for a rejoin's stats. Catches: a gone entry that keeps them for the rest
// of the match.
func TestALeaverLetsGoOfHisControllerStatesWorkshopAndHighlight(t *testing.T) {
	t.Parallel()
	a, ps := deathmatchBench(t, 2, nil)
	old := ps[1]
	if old.heroFilters.Len() == 0 {
		t.Fatal("the player has no hero filter state: the test sees nothing")
	}
	play := &highlightPlay{player: old, reel: []byte{1}, heroes: []reel.HeroData{{}}}
	a.m.top.plays = append(a.m.top.plays, play)
	a.m.workshop = &workshopRun{comps: map[*Player]*runtime.Component{old: {}, ps[0]: {}}}
	a.m.Leave(old, "left")
	if n := old.heroFilters.Len(); n != 0 {
		t.Errorf("the gone entry keeps %d hero filter states of its retired controller", n)
	}
	if play.reel != nil || play.heroes != nil {
		t.Error("the gone player's highlight reel is kept")
	}
	if _, kept := a.m.workshop.comps[old]; kept {
		t.Error("the gone player's Workshop component is kept")
	}
	if _, kept := a.m.workshop.comps[ps[0]]; !kept {
		t.Error("the other player's Workshop component went")
	}
}
