// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"
	"slices"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
)

// filterUpdates counts the updates of the player entity's component 26 (its filter bits) that the box was sent.
func filterUpdates(box *testBox, entity uint32) int {
	n := 0
	for _, u := range box.entities {
		if u.Entity == entity && u.Op == world.OpUpdate {
			n++
		}
	}
	return n
}

// ChangeTeam, the call of the lobby's .team1 and .team2, puts a spawned player on the other team of the match: its entity's
// filter bits go to its client, and a player's own team stays when the call names it.
func TestChangeTeamMovesASpawnedPlayerAndTellsItsClient(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{2, 2}), nil)
	p := a.join(1, "P0", 0)
	a.spawn(p)
	box := a.boxes[p]
	if err := a.m.ChangeTeam(p, 0); err != nil || p.team != 0 {
		t.Fatalf("got %v and team %d for the player's own team, want no error and team 0", err, p.team)
	}
	before := filterUpdates(box, p.entity)
	if err := a.m.ChangeTeam(p, 1); err != nil {
		t.Fatalf("got %v, want the change", err)
	}
	if p.team != 1 {
		t.Fatalf("got team %d, want 1", p.team)
	}
	if got := filterUpdates(box, p.entity); got <= before {
		t.Fatalf("got %d filter updates to the player's client after the change (%d before), want one more", got, before)
	}
	a.run(1)
}

// Catches: a team change or a join renumbering a player's slot (component 74, Player At Slot, Slot Of) when only dummy bots
// were meant to take team slots (F-2629): outside Elimination a player keeps the match's slot it joined with, on its first
// team and after a change, as before the dummy bot work. Outside the Workshop: a Practice 2v2 with no hero picked.
func TestChangeTeamKeepsThePlayersMatchSlot(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{2, 2}), nil)
	p0, p1 := a.join(1, "P0", 0), a.join(2, "P1", 0)
	if s0, s1 := a.m.participantSlot(p0), a.m.participantSlot(p1); s0 != 0 || s1 != 1 {
		t.Fatalf("team 0 slots %d and %d, want the match slots 0 and 1", s0, s1)
	}
	if err := a.m.ChangeTeam(p0, 1); err != nil {
		t.Fatalf("got %v, want the change", err)
	}
	if got := a.m.participantSlot(p0); got != 0 {
		t.Errorf("after the change to team 1 the player is in slot %d, want its match slot 0", got)
	}
	p2 := a.join(3, "P2", 0)
	if got := a.m.participantSlot(p2); got != 2 {
		t.Errorf("a player who joins team 0 after the change is in slot %d, want its match slot 2", got)
	}
	f := modeFacts{a.m}
	for _, c := range []struct {
		team, slot int
		want       *Player
	}{{0, 2, p2}, {0, 1, p1}, {1, 0, p0}} {
		if got, _ := f.ParticipantAt(c.team, c.slot); got != c.want.entity {
			t.Errorf("Player At Slot(%d, %d) is %#x, want %#x", c.slot, c.team, got, c.want.entity)
		}
	}
	if got, _ := f.ParticipantAt(0, 0); got != 0 {
		t.Errorf("Player At Slot(0, 0) is %#x after its player left the team, want none", got)
	}
}

// A team the match does not have, a free-for-all and a full team are refused, and the player stays where it is.
func TestChangeTeamRefusesWhatTheMatchCannotDo(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		sizes      [2]int
		team       int
		freeForAll bool
		want       error
	}{
		{"a third team", [2]int{2, 2}, 2, false, gamehost.ErrNoTeam},
		{"a negative team", [2]int{2, 2}, -1, false, gamehost.ErrNoTeam},
		{"a team of a free-for-all", [2]int{2, 2}, 1, true, gamehost.ErrNoTeam},
		{"a full team", [2]int{2, 1}, 1, false, gamehost.ErrTeamFull},
		{"the AI's team of a Play vs AI card", [2]int{2, 2}, 1, false, gamehost.ErrTeamFull},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := newBenchWith(t, practice(tc.sizes), nil)
			p := a.join(1, "P0", 0)
			q := a.join(2, "P1", 1)
			a.spawn(p)
			a.spawn(q)
			a.m.maps.FreeForAll = tc.freeForAll
			if tc.name == "the AI's team of a Play vs AI card" {
				a.m.maps.AI = []catalog.AITeam{{Team: 1, Level: 1}}
			}
			if err := a.m.ChangeTeam(p, tc.team); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if p.team != 0 {
				t.Fatalf("got team %d, want 0", p.team)
			}
		})
	}
}

// Every team the match sets is told (ReportTeams, which the game server passes on to the lobby as gamehost.TeamChanged):
// the player's team at its seat and each change after; a change to the team it is on and a refused one tell nothing.
func TestEveryTeamTheMatchSetsIsReported(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{2, 1}), nil)
	var told []int
	a.m.ReportTeams(func(sp server.Player) { told = append(told, sp.Team()) })
	p := a.join(1, "P0", 1)
	q := a.join(2, "P1", 0)
	a.spawn(p)
	a.spawn(q)
	if err := a.m.ChangeTeam(p, 1); err != nil { // its own team
		t.Fatal(err)
	}
	if err := a.m.ChangeTeam(q, 1); !errors.Is(err, gamehost.ErrTeamFull) {
		t.Fatalf("got %v, want a full team", err)
	}
	if err := a.m.ChangeTeam(p, 0); err != nil {
		t.Fatal(err)
	}
	if want := []int{1, 0, 0}; !slices.Equal(told, want) {
		t.Fatalf("told %v, want %v (two seats, one change)", told, want)
	}
}

// Catches: a custom game player who leaves a team with its two damage heroes for one with none still cannot pick damage. The role
// limit (setting 0x2598 at 2 of each, 0C90 n105 -> #8917) is n6's category denylist #8916, which n45 fills from the held 0x70B of
// the senders its filter admits, its own team's only; a team change changed no source, so the filter was not asked again
// (Component.RetestHeld).
func TestARoleLimitFollowsTheTeamAPlayerChangesTo(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{3, 3})
	if !ok {
		t.Skip("no Watchpoint: Gibraltar escort")
	}
	c := Custom{On: true, ModeRules: []gamehost.HeroSetting{{ID: 0x2598, Kind: gamehost.SettingEnum, Bits: 0x2550}}}
	a := newCustomBench(t, game, c)
	y, z, x := a.join(1, "Y", 0), a.join(2, "Z", 0), a.join(3, "X", 0)
	for _, p := range []*Player{y, z, x} {
		a.spawn(p)
	}
	for _, pick := range []struct {
		p    *Player
		hero uint64
	}{{y, guidname.HeroSoldier76}, {z, guidname.HeroTracer}, {x, guidname.HeroMercy}} {
		a.pick(pick.p, pick.hero)
		a.run(1)
	}
	f := controllerFacts{a.m}
	if f.CanUse(x.entity, guidname.HeroReaper) {
		t.Fatal("a third damage hero is allowed on a team with two: no role limit to test")
	}
	if err := a.m.ChangeTeam(x, 1); err != nil {
		t.Fatal(err)
	}
	a.run(1)
	if !f.CanUse(x.entity, guidname.HeroReaper) {
		t.Error("after the move to a team with no damage hero, damage is still refused")
	}
}
