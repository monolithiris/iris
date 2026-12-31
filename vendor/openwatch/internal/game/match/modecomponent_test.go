// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bytes"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/server"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/stockcheck"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// Catches: the game mode entity's component 114 naming the queue card the lobby gave the match (field 2), which the stock client
// resolves with no NULL check and crashed on in every PvP match (0xC0000005,
// 2026-10-28: Competitive King's Row and Anubis on card 0x06300000000001B4, Quick Play role queue Junkertown on 0x06300000000000ED).
// Over three modes and the live cards the create carries the match's own mode, no card but the game setup's ruleset (the card's
// premade one; stockcheck.CheckGameMode passes), and differs only with the mode and that ruleset; the match keeps its card for
// the lobby.
func TestTheGameModeEntitysComponentCarriesTheModeAndNoQueueCard(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	seen := map[[2]uint64][]byte{}
	for _, c := range []struct {
		name string
		mode uint64
		card uint64
	}{{"Control, competitive open queue", guidname.ModeControl, guidname.CardCompetitiveSeason32OpenQueue}, {"Control, quick play role queue", guidname.ModeControl, guidname.CardQuickPlay},
		{"an Escort map", guidname.ModeEscort, guidname.CardCompetitiveSeason32OpenQueue}, {"Hybrid, no card", guidname.ModeHybrid, 0}} {
		game := practice([2]int{1, 1})
		game.ModeGUID = c.mode
		x := New(deps, game, c.card, func(server.Player) {})
		if x.Card() != c.card {
			t.Fatalf("%s: the match keeps card %#x, want %#x", c.name, x.Card(), c.card)
		}
		component := modeComponent(x.maps.ModeGUID, x.setupRuleset())
		if component.Index != 114 || len(component.Values) < 3 || component.Values[1] != c.mode {
			t.Fatalf("%s: component %d holds %v, want the mode %#x", c.name, component.Index, component.Values, c.mode)
		}
		if err := stockcheck.CheckGameMode(component, x.setupRuleset()); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		record, err := x.gameModeCreate(0)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		raw, err := record.Bytes()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		key := [2]uint64{c.mode, x.setupRuleset()}
		if prev, ok := seen[key]; ok && string(prev) != string(raw) {
			t.Errorf("%s: the create differs from another card's on the same mode and ruleset (the card leaked into the wire)", c.name)
		}
		seen[key] = raw
	}
	if err := stockcheck.CheckGameMode(world.Component{Index: 114, Values: []any{nil, uint64(guidname.ModeHybrid), uint64(guidname.CardCompetitiveSeason32OpenQueue)}}, 0); err == nil {
		t.Errorf("the check passes a non-zero queue card, which the stock client crashes on")
	}
}

// Catches: a mode entity whose component 114 field 2 differs from the game setup's ruleset (+0xA8). The client's game struct
// getter compares the two and on a difference calls, which stores field 2 into +0xA8 (
// a 0 clears the ruleset first): a mission's ruleset, and with it its forced skins, is wiped by a 0. Over a story
// mission of each restoration (Uprising and Storm Rising as the earlier restoration plays them,
// Retribution) and an ordinary match, the create's field 2 is the setup the player is sent, non-zero for every mission.
func TestTheModeEntityCarriesTheGameSetupsRuleset(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name       string
		mapGUID    uint64
		mode       uint64
		card       uint64
		ordinary   bool
		searchName string
	}{
		{name: "Uprising, the earlier restoration", mapGUID: guidname.MapKingsRowArchives, mode: guidname.ModeUprising, card: guidname.CardUprisingStoryNormal, searchName: "Uprising"},
		{name: "Storm Rising, the earlier restoration", mapGUID: guidname.MapHavanaStormRising, mode: guidname.ModeStormRising, card: guidname.CardStormRisingStoryNormal, searchName: "Storm Rising"},
		{name: "Retribution", mapGUID: guidname.MapRialtoArchives, mode: guidname.ModeRetribution, card: guidname.CardRetributionStoryNormal, searchName: "Retribution"},
		{name: "an ordinary match", ordinary: true, mode: guidname.ModeHybrid},
		{name: "an ordinary match on a competitive card", ordinary: true, mode: guidname.ModeControl, card: guidname.CardCompetitiveSeason32OpenQueue},
	} {
		t.Run(c.name, func(t *testing.T) {
			deps := *testDeps(t)
			game := practice([2]int{1, 1})
			game.ModeGUID = c.mode
			if !c.ordinary {
				var ok bool
				if game, ok = deps.Maps.Find(c.mapGUID, c.mode, c.searchName, false, []int{4}); !ok {
					t.Fatalf("the data cannot host %s", c.searchName)
				}
			}
			a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
			a.m = New(&deps, game, c.card, func(server.Player) {})
			p := a.join(1, "A", 0)
			setup := jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(a.m.InstanceMessage(p), "+0x80"), "+0x0"), "+0x0")
			loaded := jamcodec.UintAt(setup, "+0xA8")
			if !c.ordinary && loaded == 0 {
				t.Fatal("the game setup names no ruleset")
			}
			record, err := a.m.gameModeCreate(0)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := record.Bytes()
			if err != nil {
				t.Fatal(err)
			}
			create, err := servertest.ReadCreate(raw)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := create.Components[114][2].(uint64)
			if got != loaded {
				t.Errorf("component 114 field 2 is %#x, the game setup's ruleset %#x: the client's ruleset sync would replace it", got, loaded)
			}
		})
	}
}

// The stock reader replaces the loaded ruleset when component 114 names a
// different value. The Story preview reads the loaded ruleset's forced skins.
func TestUprisingModeCreateKeepsTheLoadedStoryRuleset(t *testing.T) {
	a := newUprisingBench(t)
	p := a.join(1, "A", 0)
	setup := jamcodec.MessageAt(a.m.InstanceMessage(p), "+0x80")
	setup = jamcodec.MessageAt(jamcodec.MessageAt(setup, "+0x0"), "+0x0")
	loaded := jamcodec.UintAt(setup, "+0xA8")
	if loaded != archives.UprisingRuleset {
		t.Fatalf("load setup ruleset %X, want %X", loaded, archives.UprisingRuleset)
	}
	create, err := a.m.gameModeCreate(0)
	if err != nil {
		t.Fatal(err)
	}
	component := modeComponent(archives.UprisingMode, archives.UprisingRuleset)
	if err := stockcheck.CheckGameMode(component, loaded); err != nil {
		t.Fatal(err)
	}
	want, err := world.Create(0, a.m.modeDefinition(), world.Components{component}, world.DefaultCreate())
	if err != nil {
		t.Fatal(err)
	}
	gotBytes, _ := create.Bytes()
	wantBytes, _ := want.Bytes()
	if !bytes.Equal(gotBytes, wantBytes) {
		t.Fatal("mode create replaces the loaded Story ruleset")
	}
}

// Catches: a mission's hero select missing a server-sent source of the forced story skin. GetOverriddenSkinThemeForHero
// asks for the local player's team and the select's hero: the
// ruleset is 's (component 114 field 2, else the setup's +0xA8; the getter replaces +0xA8 by field 2 on a difference,
// ), its m_teams entry that is not TeamSpecific or is that team gives its m_forcedSkins, and the
// skin returned is the one finds in the hero's m_skinThemes (+0x190). Over the three missions, each as a server plays
// it, once the player has loaded and before any pick: every game struct's +0xA8 and the mode entity's field 2 are the card's
// ruleset, the card's premade ruleset is that one, and its team 0 forces on each story hero the skin the mission plays (the
// forced skins are in their heroes' m_skinThemes: DATA, every STUHero record read by static analysis).
func TestEveryMissionsHeroSelectNamesTheRulesetThatForcesItsSkins(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		mapGUID uint64
		mode    uint64
		card    uint64
	}{
		{"Uprising", guidname.MapKingsRowArchives, guidname.ModeUprising, guidname.CardUprisingStoryNormal},
		{"Storm Rising", guidname.MapHavanaStormRising, guidname.ModeStormRising, guidname.CardStormRisingStoryNormal},
		{"Retribution", guidname.MapRialtoArchives, guidname.ModeRetribution, guidname.CardRetributionStoryNormal},
	} {
		t.Run(c.name, func(t *testing.T) {
			deps := *testDeps(t)
			game, ok := deps.Maps.Find(c.mapGUID, c.mode, c.name, false, []int{4})
			if !ok {
				t.Fatalf("the data cannot host %s", c.name)
			}
			a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
			a.m = New(&deps, game, c.card, func(server.Player) {})
			p := a.join(1, "A", 0)
			a.m.MapLoaded(p, a.now)
			a.run(1)
			if p.hasBody || p.picked.IsSet() {
				t.Fatalf("past the hero select: body %v, picked %v", p.hasBody, p.picked.IsSet())
			}
			ruleset := a.m.setupRuleset()
			premade, ok := deps.Graphs.Premade().Of(c.card, c.mode)
			if !ok || premade.GUID != ruleset || len(premade.TeamRules) == 0 {
				t.Fatalf("the card's premade ruleset is %#x (found %v), the setup's %#x", premade.GUID, ok, ruleset)
			}
			for _, hero := range a.m.waves.host.Heroes {
				if got, want := premade.TeamRules[0].Skins[hero], a.m.waves.host.Skins[hero]; got == 0 || got != want {
					t.Errorf("hero %#x: the ruleset's team 0 forces %#x, the mission plays %#x", hero, got, want)
				}
			}
			box := a.boxes[p]
			structs := 0
			for _, s := range box.sent {
				if s.id != messages.GameStructID {
					continue
				}
				structs++
				setup := jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(s.value, "+0x78"), "+0x0"), "+0x0")
				if got := jamcodec.UintAt(setup, "+0xA8"); got != ruleset {
					t.Errorf("a game struct's +0xA8 is %#x, want %#x", got, ruleset)
				}
			}
			created := false
			for _, u := range box.entities {
				if u.Entity != GameModeEntity || u.Op != world.OpCreate || u.Build == nil {
					continue
				}
				record, err := u.Build(0)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := record.Bytes()
				if err != nil {
					t.Fatal(err)
				}
				create, err := servertest.ReadCreate(raw)
				if err != nil {
					t.Fatal(err)
				}
				created = true
				if got, _ := create.Components[114][2].(uint64); got != ruleset {
					t.Errorf("the mode entity's component 114 field 2 is %#x, want the setup's %#x", got, ruleset)
				}
			}
			if structs == 0 || !created {
				t.Errorf("game structs sent %d, the mode entity created %v", structs, created)
			}
		})
	}
}
