// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// modeEntityCases are the maps the mode-entity tests run on: a Control and a hybrid map whose +0xF0 names a definition with
// STUPvPGameComponent (the stock mode entity) and a hybrid map that names none (King's Row: the mode entity is guidname.EntityGameMode).
var modeEntityCases = []struct {
	name          string
	mapGUID, mode uint64
	def           uint64 // the map's +0xF0; 0 for none
	graphs        []int  // the definition's graphs
}{
	{"Lijiang Tower (Control)", guidname.MapLijiangTower, guidname.ModeControl, guidname.EntityModeLijiangControl, []int{0x1E1, 0x7EE, 0x8F}},
	{"Nepal (Control)", guidname.MapNepal, guidname.ModeControl, guidname.EntityModeNepalControl, nil},
	{"Numbani (hybrid)", guidname.MapNumbani, guidname.ModeEscort, guidname.EntityModeNumbaniHybrid, []int{0xB5, 0xB8, 0x1E1}},
	{"King's Row (hybrid, no +0xF0)", guidname.MapKingsRow, guidname.ModeEscort, 0, nil},
}

// graphCounts counts the instances of each graph on a component.
func graphCounts(c *runtime.Component) map[int]int {
	out := map[int]int{}
	for _, inst := range c.Instances() {
		if inst.Graph != nil {
			out[inst.Graph.Index]++
		}
	}
	return out
}

// Catches: the map's own definition's graphs run on the mode entity's component (nb1: the client built the mode entity from
// 16B2 while the server ran B5/B8/1E1 on it, and the live HUD showed "Waiting for players" through the match), or the map's
// +0xF0 made as an entity of its own while the mode's graph draws the HUD (its legacy HUD graphs draw over the mode's: live
// 2026-12-06, B5's "WAITING FOR PLAYERS" over the timer on Eichenwalde and Numbani; startMapEntity). The mode entity is
// guidname.EntityGameMode with the mode record's graph on every map (only 16B2 holds component 114, by which the client finds the
// mode entity: modeDefinition), and a graph-run match makes no map entity.
func TestAGraphRunModeMakesNoMapEntity(t *testing.T) {
	t.Parallel()
	for _, c := range modeEntityCases {
		game := practice([2]int{1, 1})
		game.MapGUID, game.ModeGUID = c.mapGUID, c.mode
		game.Placeables = enteredOf(t, c.mapGUID, c.mode) // the map's own entry, not the range's 0x88... (refused: 0x4012D)
		a := newBenchWith(t, game, nil)
		p := a.join(1, "A", 0)
		a.spawn(p)
		a.run(3)
		if !a.m.modeFromGraph() {
			t.Fatalf("%s: the mode's graph does not run", c.name)
		}
		if got := a.m.modeDefinition(); got != guidname.EntityGameMode {
			t.Errorf("%s: the mode entity is made of %#x, want %#x", c.name, got, uint64(guidname.EntityGameMode))
		}
		r := a.m.modePlay.mode
		counts := graphCounts(r.Comp)
		if counts[r.Graph] != 1 {
			t.Errorf("%s: the mode's graph %X runs %d times on the mode entity", c.name, r.Graph, counts[r.Graph])
		}
		for _, g := range c.graphs {
			if counts[g] != 0 {
				t.Errorf("%s: the map definition's graph %X runs %d times on the mode entity, want 0", c.name, g, counts[g])
			}
		}
		if a.m.mapEntity != 0 {
			t.Errorf("%s: a map entity %08X made beside a mode whose graph runs", c.name, a.m.mapEntity)
		}
	}
}

// Catches: a hand-run mode (no mode graph: here a map loaded loose) losing the map's own entity. Its +0xF0 is made as its own
// entity of that definition, each of its graphs once there, as before the mode graph drew the HUD.
func TestAHandRunModeMakesTheMapsOwnEntity(t *testing.T) {
	t.Parallel()
	for _, c := range modeEntityCases {
		if c.def == 0 || c.graphs == nil {
			continue
		}
		game := practice([2]int{1, 1})
		game.MapGUID, game.ModeGUID, game.Loose = c.mapGUID, c.mode, true
		game.Placeables = enteredOf(t, c.mapGUID, c.mode)
		a := newBenchWith(t, game, nil)
		p := a.join(1, "A", 0)
		a.spawn(p)
		a.run(1)
		if a.m.modeFromGraph() {
			t.Fatalf("%s: the mode's graph runs on a loose map", c.name)
		}
		e := a.m.made.Get(a.m.mapEntity)
		if a.m.mapEntity == 0 || e == nil || e.Definition != c.def {
			t.Fatalf("%s: no map entity of %#x (entity %08X)", c.name, c.def, a.m.mapEntity)
		}
		own := graphCounts(e.Component())
		for _, g := range c.graphs {
			if own[g] != 1 {
				t.Errorf("%s: the map definition's graph %X runs %d times on the map entity, want 1", c.name, g, own[g])
			}
		}
		if creates := mapEntityCreates(t, a, p, c.def); creates != 1 {
			t.Errorf("%s: the client got %d creates of the map entity, want 1", c.name, creates)
		}
	}
}

// mapEntityCreates counts the creates the player was sent of an entity made of the definition.
func mapEntityCreates(t *testing.T, a *bench, p *Player, def uint64) int {
	t.Helper()
	n := 0
	for _, u := range a.boxes[p].entities {
		if u.Op != world.OpCreate || u.Entity == GameModeEntity {
			continue
		}
		if record, err := u.Build(0); err == nil && uint64(record.Definition) == def {
			n++
		}
	}
	return n
}

// Catches: what is held on, or sent to, the mode entity missing the map definition's graphs. The senders aim at the mode
// entity (1C7 n171 holds 0x830 on the game mode's settings for C36; F4A n277 and 29A6 n276 hold 0x8E9 on their owner for
// 11A6), and the mode raises 0x8D7 and 0x694 itself: in one component a hold reaches every graph with no bridge, on both
// paths (a body's hold, Match.hold, and a state of the mode's own graph), and its drop leaves it; a one-shot message (toMode)
// is taken by the mode entity.
func TestTheModeEntityHearsWhatIsHeldOnAndSentToIt(t *testing.T) {
	t.Parallel()
	for _, c := range modeEntityCases {
		game := practice([2]int{1, 1})
		game.MapGUID, game.ModeGUID = c.mapGUID, c.mode
		game.Placeables = enteredOf(t, c.mapGUID, c.mode) // the map's own entry, not the range's 0x88... (refused: 0x4012D)
		a := newBenchWith(t, game, nil)
		p := a.join(1, "A", 0)
		a.spawn(p)
		a.run(1)
		r := a.m.modePlay.mode
		if r == nil || !a.m.modeFromGraph() {
			t.Fatalf("%s: the mode's graph does not run", c.name)
		}
		const movementMsg, contestedMsg = guidname.MessageMovementMod, guidname.MessageContested
		a.m.hold(GameModeEntity, runtime.Delivery{Message: movementMsg}, true)
		a.m.inMode("test", func() { r.Signal(GameModeEntity, nodes.SignalUp, runtime.Delivery{Message: contestedMsg}) })
		if !r.Comp.Holds(movementMsg) || !r.Comp.Holds(contestedMsg) {
			t.Errorf("%s: the mode entity holds 830 %v, 8E9 %v; want both", c.name, r.Comp.Holds(movementMsg), r.Comp.Holds(contestedMsg))
		}
		a.m.hold(GameModeEntity, runtime.Delivery{Message: movementMsg}, false)
		a.m.inMode("test", func() { r.Signal(GameModeEntity, nodes.SignalDown, runtime.Delivery{Message: contestedMsg}) })
		if r.Comp.Holds(movementMsg) || r.Comp.Holds(contestedMsg) {
			t.Errorf("%s: after the drops the mode entity still holds 830 %v, 8E9 %v", c.name, r.Comp.Holds(movementMsg), r.Comp.Holds(contestedMsg))
		}
		for _, msg := range []uint64{guidname.MessageMovementMod, guidname.MessageContested, guidname.MessageRoundResult, guidname.MessagePlaying} {
			if !a.m.toMode(GameModeEntity, msg, &runtime.Params{}, 0) {
				t.Errorf("%s: the mode entity did not take the one-shot %X", c.name, msg)
			}
		}
		a.run(0.1)
		var held []string
		for _, msg := range []uint64{0x8D7, 0x694, 0x8E9, 0x830, 0xEDF, 0x680, 0x681, 0xAEB} {
			held = append(held, fmt.Sprintf("%X:%v", msg, r.Comp.Holds(guidname.TypeMessage|msg)))
		}
		t.Logf("%s: the mode entity's waits held: %v", c.name, held)
	}
}

// Catches: a second create of the mode entity, or a create of the map's +0xF0 in a graph-run match (startMapEntity). The client
// gets the mode entity once, with a record that builds, and no entity of the map's own definition.
func TestTheClientGetsOneCreateOfTheModeEntity(t *testing.T) {
	t.Parallel()
	for _, c := range modeEntityCases {
		game := practice([2]int{1, 1})
		game.MapGUID, game.ModeGUID = c.mapGUID, c.mode
		game.Placeables = enteredOf(t, c.mapGUID, c.mode) // the map's own entry, not the range's 0x88... (refused: 0x4012D)
		a := newBenchWith(t, game, nil)
		p := a.join(1, "A", 0)
		a.spawn(p)
		a.run(0.5)
		creates := 0
		for _, u := range a.boxes[p].entities {
			if u.Op != world.OpCreate || u.Entity != GameModeEntity {
				continue
			}
			creates++
			record, err := u.Build(0)
			if err != nil {
				t.Fatalf("%s: the mode entity's create record: %v", c.name, err)
			}
			raw, _ := record.Bytes()
			t.Logf("%s: mode entity create (%#x): %d bytes", c.name, a.m.modeDefinition(), len(raw))
		}
		if creates != 1 {
			t.Errorf("%s: the client got %d creates of the mode entity, want 1", c.name, creates)
		}
		if c.def != 0 {
			if n := mapEntityCreates(t, a, p, c.def); n != 0 {
				t.Errorf("%s: the client got %d creates of the map's own definition %#x, want none", c.name, n, c.def)
			}
		}
	}
}

// Catches: the announcer's lines drawn from a voice set other than the one of the definition the mode entity's create names.
// The client voices a line from the speaker entity's own STUVoiceSetComponent (sounds.md 13.3), so on Lijiang the set is the
// one of the definition the client built the entity from: the create's (modeDefinition). nb1: the +0xF0 definitions hold no
// component 114, so the create names guidname.EntityGameMode on every map and its set voices the announcer (the same 07A:1D set).
func TestTheAnnouncerSpeaksWithTheModeEntitysOwnVoiceSet(t *testing.T) {
	t.Parallel()
	for _, c := range []int{0, 2} {
		c := modeEntityCases[c]
		game := practice([2]int{1, 1})
		game.MapGUID, game.ModeGUID = c.mapGUID, c.mode
		game.Placeables = enteredOf(t, c.mapGUID, c.mode) // the map's own entry, not the range's 0x88... (refused: 0x4012D)
		a := newBenchWith(t, game, nil)
		p := a.join(1, "A", 0)
		a.spawn(p)
		a.run(1)
		want := a.m.modeDefinition()
		ownSet, hasOwn := a.m.deps.Comms.SetOf(want)
		modeSet, _ := a.m.deps.Comms.SetOf(guidname.EntityGameMode)
		t.Logf("%s: %#x voice set %#x (has %v); GameModeDefinition's %#x", c.name, want, ownSet, hasOwn, modeSet)
		if !hasOwn {
			t.Fatalf("%s: the mode entity's definition %#x names no voice set", c.name, want)
		}
		if got := a.m.modeVoiceBody(); got != want {
			t.Errorf("%s: the announcer speaks as %#x, want %#x", c.name, got, want)
		}
	}
}

// Catches: the HUD's "Waiting for players" through a running match (w103 Numbani vs AI). The HUD's waiting text is stage 0 of the
// mode graph's instance variable 0x3B (F4A / EC2 IntSwitch: waiting, assemble, setup, the match, round over, match over;
// game/modes/README.md), on the mode entity the client finds by component 114. The attack / defend text
// is 0x1FEB n23 0x593E = owner 0x2A2B (attacking team, F4A n92, synced) == the local team (game/modes/escort.md
// 7.1). With a player on each team the stage leaves 0 and, on an attack map, 0x2A2B names a team.
func TestTheModeLeavesWaitingForPlayersOnceBothTeamsAreIn(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name          string
		mapGUID, mode uint64
		attack        bool
	}{
		{"Numbani (hybrid)", guidname.MapNumbani, guidname.ModeEscort, true},
		{"Nepal (Control)", guidname.MapNepal, guidname.ModeControl, false},
		{"King's Row (hybrid)", guidname.MapKingsRow, guidname.ModeEscort, true},
	}
	for _, c := range cases {
		game := practice([2]int{1, 1})
		game.MapGUID, game.ModeGUID = c.mapGUID, c.mode
		game.Placeables = enteredOf(t, c.mapGUID, c.mode)
		a := newBenchWith(t, game, nil)
		for _, p := range []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)} {
			a.spawn(p)
		}
		left := 0.0
		for now := 0.0; now < 40 && left == 0; now += 0.5 {
			a.run(0.5)
			if modeStage(a) > 0 {
				left = now + 0.5
			}
		}
		attackers := compVar(a.m.modePlay.mode.Comp, 0x2A2B)
		t.Logf("%s: stage %d after %.1f s, attacking team 0x2A2B = %v", c.name, modeStage(a), left, attackers)
		if left == 0 {
			t.Errorf("%s: the mode stays at stage %d (Waiting for players) 40 s after both teams joined", c.name, modeStage(a))
		}
		if c.attack {
			if team := expr.ToFloat(attackers, -1); team != 0 && team != 1 {
				t.Errorf("%s: the attacking team 0x2A2B is %v, want 0 or 1", c.name, attackers)
			}
		}
	}
}
