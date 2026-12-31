// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// The rigs of the mode world's tests: a mode record of its own (madeMode) whose graph is the nodes given, as the graph data's
// JSON writes them. After commit 7d35ad25's successors (modescript/world_test.go madeGraphs), with a
// "modes" section since a runner here finds its graph through the mode's record.

const (
	madeMode   uint64 = 0x0230000000000F00
	madeGraph         = 0x7F00
	modeEntity uint32 = 0x00000400
	object     uint32 = 0x80000400
)

// madeGraphs is graph data with one mode record, madeMode, whose graph madeGraph has an entry at position 0 leading to the begin
// plug of position 1, then the nodes given; states are the positions of the nodes that are states.
func madeGraphs(t *testing.T, states []int, nodes ...string) *graph.Store {
	t.Helper()
	list := make([]string, len(states))
	for i, s := range states {
		list[i] = fmt.Sprint(s)
	}
	entry := `{"pos": 0, "class": "STUStatescriptEntry", "uid": 0, "rid": 0, "remote": -1, "state": null, "client_only": 0, "server_only": 0,
		"fields": {"m_outPlug": {"$": "STUStatescriptOutputPlug", "links": [[1, "m_beginPlug"]]}}}`
	text := fmt.Sprintf(`{"graphs": [{"index": %d, "fields": {}, "states": [%s], "entries": [0], "nodes": [%s]}], "bodies": {},
		"modes": {"0x%016X": {"graph": %d, "type": 0, "teams": [], "values": {}, "values2": {}}}}`,
		madeGraph, strings.Join(list, ", "), strings.Join(append([]string{entry}, nodes...), ",\n"), madeMode, madeGraph)
	store, err := graph.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// madeNode is a node of madeGraphs: an action (state -1) or a state (its m_states index), with its fields.
func madeNode(pos, state int, class, fields string) string {
	st, kind := "null", `"m_isAction": 1`
	if state >= 0 {
		st, kind = fmt.Sprint(state), `"m_isState": 1`
	}
	return fmt.Sprintf(`{"pos": %d, "class": %q, "uid": %d, "rid": %d, "remote": -1, "state": %s, "client_only": 0, "server_only": 0,
		"fields": {%s%s}}`, pos, class, pos, pos, st, kind, fields)
}

func dynamic(id int) string {
	return fmt.Sprintf(`{"$": "STUConfigVarDynamic", "m_identifier": %d, "m_global": 0}`, id)
}

// toAction is an output plug to the in plug of an action.
func toAction(pos int) string {
	return fmt.Sprintf(`{"$": "STUStatescriptOutputPlug", "links": [[%d, "m_inPlug"]]}`, pos)
}

// setVar is a SetVar of the instance variable id to the config var value.
func setVar(pos, id int, value string) string {
	return madeNode(pos, -1, "STUStatescriptActionSetVar", `, "m_out_Var": `+dynamic(id)+`, "m_value": `+value)
}

// memberOf is an expression that reads the variable id of the entity the instance variable holder holds (OpVar, OpIdentifier,
// OpMember): another entity's variable, as a mode graph reads a point's.
func memberOf(holder, id int) string {
	return fmt.Sprintf(`{"$": "STUConfigVarExpression", "m_expression": {"m_opcodes": [%d, 0, %d, 1, %d, %d],
		"m_dynamicVars": [%s, {"$": "STUConfigVarDynamic", "m_identifier": %d}], "m_floatLiterals": []}}`,
		expr.OpVar, expr.OpIdentifier, expr.OpMember, expr.OpEnd, dynamic(holder), id)
}

// runFor steps a runner for a number of command frames from frame.
func runFor(r *Runner, frame, frames int) int {
	for i := 0; i < frames; i++ {
		r.Step(frame)
		frame++
	}
	return frame
}

// varOf is an instance variable of the mode graph.
func varOf(r *Runner, id int) expr.Value {
	if v := r.Inst.FindVar(expr.InstanceScope, id, false); v != nil {
		return v.Value()
	}
	return nil
}

// A state of the mode graph that reads another entity's variable reads it again every update: nothing tells the mode's
// component that a map object's variable changed, and the point's attackers-on-it flag reached the overtime logic only so.
// After commit 7d35ad25.
func TestAModeStateReadsAnotherEntitysVariableEveryUpdate(t *testing.T) {
	t.Parallel()
	const holder, contested, reached = 7, 0x51, 8
	store := madeGraphs(t, []int{1},
		madeNode(1, 0, "STUStatescriptStateBooleanSwitch", `, "m_condition": `+memberOf(holder, contested)+`, "m_onTruePlug": `+toAction(2)),
		setVar(2, reached, `{"$": "STUConfigVarInt", "m_value": 1}`))
	r, err := Start(Config{Graphs: store, Names: scripttest.Names(), Mode: madeMode, Entity: modeEntity,
		Objects: []Object{{Entity: object}}})
	if err != nil {
		t.Fatal(err)
	}
	r.Inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: holder}, true, expr.Entity{ID: object})
	frame := runFor(r, 0, 3)
	if v := varOf(r, reached); v != nil {
		t.Fatalf("the switch took its true side before the object's variable was set: %v", v)
	}
	r.Object(object).Set(contested, true)
	runFor(r, frame, 3)
	if v, ok := varOf(r, reached).(int); !ok || v != 1 {
		t.Errorf("the switch did not see the object's variable change: %v, want 1", varOf(r, reached))
	}
}

// facts is a match as the mode world asks it: its players' entities and bodies, by team.
type facts struct {
	players []player
	modes   []uint64
}

type player struct {
	entity, body uint32
	team         int
}

func (f *facts) PlayerBodies(bool) []uint32 {
	var out []uint32
	for _, p := range f.players {
		out = append(out, p.body)
	}
	return out
}
func (f *facts) Position(uint32) (expr.Vec3, bool) { return expr.Vec3{}, false }
func (f *facts) TeamSlots(team int) (int, bool)    { return 3, team == 0 || team == 1 }
func (f *facts) TeamPlayers(team int) int {
	n := 0
	for _, p := range f.players {
		if p.team == team {
			n++
		}
	}
	return n
}
func (f *facts) WithFlags(uint32) []uint32 { return nil }
func (f *facts) FlagsOf(uint32) uint32     { return 0 }
func (f *facts) ControllerOf(entity uint32) (uint32, bool) {
	for _, p := range f.players {
		if entity != 0 && (p.entity == entity || p.body == entity) {
			return p.entity, true
		}
	}
	return 0, false
}

func (f *facts) MapListsMode(mode uint64) bool { return slices.Contains(f.modes, mode) }
func (f *facts) Players() []uint32 {
	var out []uint32
	for _, p := range f.players {
		out = append(out, p.entity)
	}
	return out
}

// twoTeams is a match of three players, two on team 0 and one on team 1.
func twoTeams() *facts {
	return &facts{players: []player{{0x101, 0xA101, 0}, {0x102, 0xA102, 1}, {0x103, 0xA103, 0}}}
}

// valueOf runs a mode graph that writes the config var value to variable 5 and gives what it wrote; the mode graph's instance
// variables vars are written before it runs.
func valueOf(t *testing.T, f Facts, value string, vars map[int]expr.Value) expr.Value {
	t.Helper()
	r, err := Start(Config{Graphs: madeGraphs(t, nil, setVar(1, 5, value)), Names: scripttest.Names(), Mode: madeMode,
		Entity: modeEntity, Facts: f})
	if err != nil {
		t.Fatal(err)
	}
	for id, v := range vars {
		r.Inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: id}, true, v)
	}
	runFor(r, 0, 2)
	return varOf(r, 5)
}

// The entity that controls an entity (STUConfigVarGetPrimaryPossessorEntity) is the player's entity for a player's body or entity, the null entity for
// one that is no player's. After commit 7d35ad25.
func TestTheModeWorldAnswersTheControllerOfAnEntity(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		entity uint32
		want   uint32
	}{{0xA102, 0x102}, {0x103, 0x103}, {0xBEEF, 0}} {
		got := valueOf(t, twoTeams(), `{"$": "STUConfigVarGetPrimaryPossessorEntity", "m_entity": `+dynamic(9)+`}`, map[int]expr.Value{9: expr.Entity{ID: c.entity}})
		if e, ok := got.(expr.Entity); !ok || e.ID != c.want {
			t.Errorf("the controller of %X is %v, want entity %X", c.entity, got, c.want)
		}
	}
}

// Whether the map lists a game mode as its own (STUConfigVarIsGameModeSupportedByCurrentMap) is the map's list: Skirmish lays out the rooms the map was made for
// by it. After commit 7d35ad25.
func TestTheModeWorldSaysWhetherTheMapListsAMode(t *testing.T) {
	t.Parallel()
	const control, assault = guidname.ModeControl, guidname.ModeAssault
	f := twoTeams()
	f.modes = []uint64{assault}
	for mode, want := range map[uint64]bool{assault: true, control: false} {
		got := valueOf(t, f, `{"$": "STUConfigVarIsGameModeSupportedByCurrentMap", "m_gameMode": `+dynamic(9)+`}`, map[int]expr.Value{9: expr.Asset{GUID: mode}})
		if got != want {
			t.Errorf("the map lists mode %X: %v, want %v", mode, got, want)
		}
	}
}

// Catches: the client's one exception left out, and a mode that is no asset left unanswered. The evaluator takes the
// mode 0x0230000000000045 as supported by any map whose header resolves, and answers false, not nothing, when
// the mode evaluates to no asset.
func TestTheModeWorldTakesTheModeEveryMapSupports(t *testing.T) {
	t.Parallel()
	f := twoTeams()
	f.modes = []uint64{guidname.ModeAssault}
	cfg := `{"$": "STUConfigVarIsGameModeSupportedByCurrentMap", "m_gameMode": ` + dynamic(9) + `}`
	if got := valueOf(t, f, cfg, map[int]expr.Value{9: expr.Asset{GUID: 0x0230000000000045}}); got != true {
		t.Errorf("mode 0x0230000000000045 on a map that does not list it: %v, want true", got)
	}
	if got := valueOf(t, f, cfg, nil); got != false {
		t.Errorf("no mode: %v, want false", got)
	}
}

// A team's players in the match (STUConfigVarGetNumPlayersOnTeam, its team in m_teamIdx) are the match's count: Elimination's round ends when a team
// that has players has no living body left (0xD0B pos 28 and 29). After commit 3e2fe804.
func TestTheModeWorldCountsATeamsPlayers(t *testing.T) {
	t.Parallel()
	for team, want := range map[int]int{0: 2, 1: 1, 2: 0} {
		got := valueOf(t, twoTeams(), fmt.Sprintf(`{"$": "STUConfigVarGetNumPlayersOnTeam", "m_teamIdx": {"$": "STUConfigVarInt", "m_value": %d}}`, team), nil)
		if n, ok := got.(int); !ok || n != want {
			t.Errorf("team %d has %v players, want %d", team, got, want)
		}
	}
	if got := valueOf(t, nil, `{"$": "STUConfigVarGetNumPlayersOnTeam", "m_teamIdx": {"$": "STUConfigVarInt", "m_value": 0}}`, nil); got != nil {
		t.Errorf("a run that knows no match counts %v players, want no answer", got)
	}
}

// Every player of the match (STUConfigVarGameParticipantsList) is the players' entities in the order they joined: Deathmatch's player list starts
// as it. After commit 76d6b88c.
func TestTheModeWorldListsEveryPlayer(t *testing.T) {
	t.Parallel()
	if got := expr.Entities(valueOf(t, twoTeams(), `{"$": "STUConfigVarGameParticipantsList"}`, nil)); !slices.Equal(got, []uint32{0x101, 0x102, 0x103}) {
		t.Errorf("every player is %X, want the three players' entities", got)
	}
	if got, ok := valueOf(t, &facts{}, `{"$": "STUConfigVarGameParticipantsList"}`, nil).(expr.Array); !ok || len(got) != 0 {
		t.Errorf("a match with no player lists %v, want an empty list", got)
	}
}

// carries answers as tagsOf reads, for a point's tags, graphs' tags, both, a tag taken back and a destroyed entity, and tagsOf
// leaves the point's own list as it was.
func TestCarriesAnswersAsTagsOf(t *testing.T) {
	points := []Point{{Entity: 1, Tags: []uint64{10, 11}}, {Entity: 2}, {Entity: 3, Tags: []uint64{10}}}
	for _, index := range []map[uint32]int{nil, {1: 0, 2: 1, 3: 2}} {
		d := &directory{points: points, pointOf: index, tags: map[uint32]map[uint64]int{
			1: {12: 1}, 2: {13: 0}, 4: {14: 2}, 5: {15: 0}, 3: {16: 1},
		}, gone: map[uint32]bool{3: true}}
		for entity := uint32(1); entity <= 6; entity++ {
			tags, known := d.tagsOf(entity)
			for tag := uint64(10); tag <= 16; tag++ {
				has, knownToo := d.carries(entity, tag)
				if knownToo != known || has != (known && slices.Contains(tags, tag)) {
					t.Errorf("entity %d tag %d: carries %v %v, tagsOf %v %v", entity, tag, has, knownToo, tags, known)
				}
			}
		}
		if !slices.Equal(points[0].Tags, []uint64{10, 11}) || cap(points[0].Tags) != 2 {
			t.Errorf("the point's list became %v", points[0].Tags)
		}
	}
}

// Catches: a tag search that misses a holder of the tag (a point, a graph's tag, a host's entity), finds a destroyed point or one the map
// did not tag, lists one twice or out of order, or goes on answering what a later tag, untag or destroy changed.
func TestTaggedFindsWhatCarriesTheTagNow(t *testing.T) {
	const tag, other = uint64(0x10), uint64(0x20)
	host := []uint32{3, 5, 9, 20, 20, 21}
	facts := map[uint32][]uint64{20: {tag}, 21: {other}, 3: {tag}, 5: {tag}, 9: {tag}}
	d := &directory{
		points: []Point{
			{Entity: 9, Tags: []uint64{tag, tag}}, // tagged, its tag written twice
			{Entity: 9, Tags: []uint64{other}},    // a later point of the entity: its first one counts
			{Entity: 3, Tags: []uint64{other}},    // not tagged, though its host's facts say so
			{Entity: 5, Tags: []uint64{tag}},      // tagged, and destroyed below
			{Entity: 7, Tags: []uint64{other}},    // given the tag by a graph
		},
		gone:     map[uint32]bool{},
		tags:     map[uint32]map[uint64]int{7: {tag: 1}, 8: {tag: 1}, 6: {tag: 0}},
		entities: func() []uint32 { return host },
		entityFacts: func(entity uint32) (driver.EntityFacts, bool) {
			return driver.EntityFacts{Tags: facts[entity]}, true
		},
	}
	w := &World{dir: d}
	check := func(when string, want ...uint32) {
		t.Helper()
		for range 2 { // the second reads what the first kept
			got := w.Tagged(tag)
			if !slices.Equal(got, want) {
				t.Fatalf("%s: Tagged %v, want %v", when, got, want)
			}
			got[0] = 0xFFFF // a caller's own copy
		}
	}
	check("at first", 5, 7, 8, 9, 20)
	d.addTags(3, []uint64{tag})
	check("a graph tagged a point", 3, 5, 7, 8, 9, 20)
	d.removeTags(7, []uint64{tag})
	check("a graph untagged", 3, 5, 8, 9, 20)
	d.addTags(21, []uint64{tag})
	check("a graph tagged a host's entity", 3, 5, 8, 9, 20, 21)
	facts[20] = nil
	check("a host's entity lost its tag, which is read live", 3, 5, 8, 9, 21)
	w.settings = 1
	w.DestroyEntity(0, 5)
	check("a point destroyed", 3, 8, 9, 21)
}

// Catches: the world's tag spec reading (TaggedBy, which nodes.TaggedBy asks) answering otherwise than runtime.TaggedBy on its
// TagsOf: an entity missed or kept that the other keeps or misses, an order of its own, or an empty list for none.
func TestTaggedByAnswersAsTheRuntimesReading(t *testing.T) {
	const a, b, c = uint64(0x10), uint64(0x20), uint64(0x30)
	facts := map[uint32][]uint64{20: {a, b}, 21: {b}, 22: {a, c}}
	d := &directory{
		points: []Point{{Entity: 9, Tags: []uint64{a, b}}, {Entity: 3, Tags: []uint64{a}}, {Entity: 5, Tags: []uint64{c}}},
		gone:   map[uint32]bool{},
		tags:   map[uint32]map[uint64]int{7: {a: 1, c: 1}, 3: {b: 1}, 8: {b: 0}},
		// host entities out of order, one of them a point too
		entities: func() []uint32 { return []uint32{22, 20, 21, 9} },
		entityFacts: func(entity uint32) (driver.EntityFacts, bool) {
			tags, ok := facts[entity]
			return driver.EntityFacts{Tags: tags}, ok
		},
	}
	w := &World{dir: d}
	lists := [][]uint64{nil, {a}, {b}, {c}, {a, b}, {b, a}, {a, c}}
	for _, anyOf := range lists {
		for _, allOf := range lists {
			for _, noneOf := range lists {
				got, want := w.TaggedBy(anyOf, allOf, noneOf), runtime.TaggedBy(w, anyOf, allOf, noneOf)
				if !slices.Equal(got, want) || (got == nil) != (want == nil) {
					t.Errorf("any %X all %X none %X: %v, want %v", anyOf, allOf, noneOf, got, want)
				}
			}
		}
	}
}
