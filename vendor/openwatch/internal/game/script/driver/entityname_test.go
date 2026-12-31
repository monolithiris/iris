// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: STUConfigVarGetEntityName answered only for an entity whose own facts held a component 29 name, so a hero body (its
// player's name, through 43, step 4) and an AI's controller went
// unanswered: the hero graph 0x01CF n7 (GetEntityName(#1900, upper)) asked 28,617 times with no answer in an Uprising run.
// Each source of the client's builder, in its order, from what the match sends.
func TestAnEntitysNameFollowsTheClientsBuilder(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	const (
		asker, player, playerBody, unit, unitBody, controller, made, newcomer uint32 = 0xA0000101, 0xA0000200, 0xA0000201, 0xA0000300, 0xA0000301, 0x40000010, 0x40000011, 0xA0000400
		trooper, nobody                                                       uint64 = 0x02E00000000001AC, 0x02E0000000000999
	)
	tag, unitName, picked := "Triple#1234", "Trooper", uint64(0x02E0000000000003)
	facts := map[uint32]driver.EntityFacts{
		playerBody: {Possessable: true, Controller: player},                            // a hero's body: its player's name
		player:     {Player: true, Controller: player, Name: &tag},                     // a player's entity: its own 29, up to '#'
		unitBody:   {Controller: controller},                                           // a unit's body: no 43, so not its controller's
		controller: {Player: true, Controller: controller, Bot: true, AIHero: trooper}, // an AI's controller: its 92 hero
		made:       {Player: true, Controller: made, Bot: true, AIHero: nobody},        // 92 with a hero no record has: nothing written
		unit:       {Player: true, Controller: unit, Name: &unitName},                  // a name-only controller: its 29
		newcomer:   {Player: true, Controller: newcomer, Hero: &picked},                // 75 with no 29 and no 92: the hero's name
		asker:      {Possessable: true, Controller: asker},
	}
	w := driver.NewBodyWorld(0, 0, asker, nil)
	w.FilterFacts = func(entity uint32) (driver.EntityFacts, bool) {
		f, ok := facts[entity]
		return f, ok
	}
	w.HeroNames = func(hero uint64) (string, bool) {
		names := map[uint64]string{trooper: "Trooper", picked: "Mercy"}
		name, ok := names[hero]
		return name, ok
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: asker, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	name := func(entity uint32, upper bool) expr.Value {
		cfg := expr.Config{"$": expr.EntityNameClass, "m_entity": expr.Config{"$": "STUConfigVarEntity", "m_entity": expr.Entity{ID: entity}}}
		if upper {
			cfg["m_upperCase"] = expr.Config{"$": "STUConfigVarBool", "m_value": 1}
		}
		if v, known := inst.Context(nil).Fact(expr.EntityNameClass, entity, cfg); known {
			return v
		}
		return "unanswered"
	}
	for _, tc := range []struct {
		what   string
		entity uint32
		upper  bool
		want   expr.Value
	}{
		{"a hero's body", playerBody, false, "Triple"},
		{"a hero's body, upper case", playerBody, true, "TRIPLE"},
		{"a player's entity", player, false, "Triple"},
		{"a unit's body", unitBody, false, ""},
		{"an AI's controller", controller, false, "Trooper"},
		{"an AI's controller, upper case", controller, true, "TROOPER"},
		{"a 92 whose hero no record names", made, false, ""},
		{"a name-only controller", unit, false, "Trooper"},
		{"a player named by its 75 hero", newcomer, false, "Mercy"},
	} {
		if got := name(tc.entity, tc.upper); got != tc.want {
			t.Errorf("%s (%08X): %v, want %q", tc.what, tc.entity, got, tc.want)
		}
	}
}

// Catches: STUConfigVarHasHighlightStat of a body with no On Fire of its own (the earlier path's made OR14, a hero body whose
// 43 names its AI controller) left unanswered: 11,052 asks of the hero graph 0x01CF n31 in an Uprising run. The client
// answers with no value written when the entity's record has no component 64, as an AI's controller has none.
func TestHighlightStatOfAnEntityWithoutOnFireIsAnsweredWithNoValue(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	const body, controller, stranger uint32 = 0x40000020, 0x40000021, 0x40000030
	facts := map[uint32]driver.EntityFacts{
		body:       {Possessable: true, Controller: controller},
		controller: {Player: true, Pawn: body, Controller: controller, Bot: true, AIHero: 0x02E000000000013E},
	}
	w := driver.NewBodyWorld(0, 0, body, nil)
	w.FilterFacts = func(entity uint32) (driver.EntityFacts, bool) {
		f, ok := facts[entity]
		return f, ok
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: body, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	cfg := expr.Config{"$": "STUConfigVarHasHighlightStat"}
	for _, entity := range []uint32{body, controller} {
		if v, known := inst.Context(nil).Fact("STUConfigVarHasHighlightStat", entity, cfg); !known || v != nil {
			t.Errorf("HasHighlightStat of %08X: %v (answered %t), want answered with no value", entity, v, known)
		}
	}
	if _, known := inst.Context(nil).Fact("STUConfigVarHasHighlightStat", stranger, cfg); known {
		t.Errorf("HasHighlightStat of an entity the match does not know was answered")
	}
}
