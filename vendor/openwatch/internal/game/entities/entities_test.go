// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

const (
	player uint32 = 0xA0000100 // a player's entity
	body   uint32 = 0xA0000101 // the player's body, whose graph makes the entities

	petDef    uint64 = 0x0400000000000ABC // runs graph 7; health and pet components, no 0033: no pools
	plainDef  uint64 = 0x0400000000000ABD // runs no graph, no components
	pooledDef uint64 = 0x0400000000000ABE // runs 0033 with overrides; health and pet components
	noHealth  uint64 = 0x0400000000000ABF // runs 0033 but has no health component
	selfEnder uint64 = 0x0400000000000AC0 // runs graph 8, which destroys its own entity after 0.1 s
	selfMaker uint64 = 0x0400000000000AC1 // runs graph 10, whose Entry makes another of it
	dealer    uint64 = 0x0400000000000AC2 // runs graph 14, which damages its own entity
)

func node(pos int, state string, class, fields string) string {
	isState := 0
	if state != "null" {
		isState = 1
	}
	return fmt.Sprintf(`{"pos": %d, "class": %q, "uid": %d, "rid": %d, "remote": -1, "state": %s, "client_only": 0,
		"server_only": 0, "fields": {"m_isState": %d%s}}`, pos, class, pos, pos, state, isState, fields)
}

func dynamic(id int) string {
	return fmt.Sprintf(`{"$": "STUConfigVarDynamic", "m_identifier": %d, "m_global": 0}`, id)
}

func definition(guid uint64) string {
	return fmt.Sprintf(`{"$": "STUConfigVarEntityDefinition", "m_resourceKey": null, "m_entityDef": "0x%016X"}`, guid)
}

func vec(x, y, z float64) string {
	return fmt.Sprintf(`{"$": "STUConfigVarVec3", "m_value": {"x": %v, "y": %v, "z": %v}}`, x, y, z)
}

func plug(links ...string) string {
	return `{"$": "STUStatescriptOutputPlug", "links": [` + strings.Join(links, ", ") + `]}`
}

func schemaEntry(variable int, value float64) string {
	return fmt.Sprintf(`{"m_decl": "0x0D8000000000%04X", "m_value": {"$": "STUConfigVarFloat", "m_value": %v}}`, variable, value)
}

// healthPool is a HealthPool state of a pool kind with its maximum and, unless "", its start.
func healthPool(state, kind int, most, start string) string {
	fields := fmt.Sprintf(`, "m_healthType": %d, "m_amount": %s`, kind, most)
	if start != "" {
		fields += `, "m_initialAmount": ` + start
	}
	return node(state, fmt.Sprint(state), "STUStatescriptStateHealthPool", fields)
}

func record(graphs, components string) string {
	return `{"graphs": ` + graphs + `, "manager": null, "weapons": [], "components": ` + components + `, "children": []}`
}

// testStore is graph 1 (the maker's: a Pet state 0 and a CreateEntity state 1 that keep a petDef, an STUStatescriptActionSpawnPet
// action at 2 that makes a plainDef, a DestroyEntity at 3 of what it made), graph 7 (an Entry begins its state 0), graph
// 8 (an Entry begins a wait of 0.1 s that destroys GetOwner when it finishes), the common body graph 0033 (pools 1000,
// 0, 0) and the definitions.
func testStore(t *testing.T) *graph.Store {
	t.Helper()
	maker := `{"index": 1, "states": [0, 1], "entries": [], "nodes": [` + strings.Join([]string{
		node(0, "0", "STUStatescriptStatePet", `, "m_entityDefinition": `+definition(petDef)+`, "m_position": `+vec(1, 2, 3)+
			`, "m_vPlacementForward": `+vec(1, 0, 0)+`, "m_outSpawnedPet": `+dynamic(9)),
		node(1, "1", "STUStatescriptStateCreateEntity", `, "m_entityDef": `+definition(petDef)+`, "m_out_entity": `+dynamic(10)),
		node(2, "null", stuname.STUStatescriptActionSpawnPet, `, "m_entityDefinition": `+definition(plainDef)+`, "m_outSpawnedPet": `+dynamic(11)),
		node(3, "null", stuname.STUStatescriptActionDestroyEntity, `, "m_entity": `+dynamic(11)),
	}, ",\n") + `]}`
	own := `{"index": 7, "states": [0], "entries": [1], "nodes": [` + node(0, "0", "STUStatescriptState", "") + `,` +
		node(1, "null", "STUStatescriptEntry", `, "m_outPlug": `+plug(`[0, "m_beginPlug"]`)) + `]}`
	ender := `{"index": 8, "states": [0], "entries": [1], "nodes": [` +
		node(0, "0", "STUStatescriptStateWait", `, "m_timeout": {"$": "STUConfigVarFloat", "m_value": 0.1}, "m_onFinishedPlug": `+
			plug(`[2, "m_inPlug"]`)) + `,` +
		node(1, "null", "STUStatescriptEntry", `, "m_outPlug": `+plug(`[0, "m_beginPlug"]`)) + `,` +
		node(2, "null", stuname.STUStatescriptActionDestroyEntity, `, "m_entity": {"$": "STUConfigVarGetOwner"}`) + `]}`
	maker2 := `{"index": 10, "states": [], "entries": [0], "nodes": [` +
		node(0, "null", "STUStatescriptEntry", `, "m_outPlug": `+plug(`[1, "m_inPlug"]`)) + `,` +
		node(1, "null", stuname.STUStatescriptActionSpawnPet, `, "m_entityDefinition": `+definition(selfMaker)) + `]}`
	// graph 12 is what a hero plays on its barrier: an Entry begins a health pool of maximum #587 that starts at #586
	played := `{"index": 12, "states": [0], "entries": [1], "nodes": [` + healthPool(0, 0, dynamic(587), dynamic(586)) + `,` +
		node(1, "null", "STUStatescriptEntry", `, "m_outPlug": `+plug(`[0, "m_beginPlug"]`)) + `]}`
	common := `{"index": 51, "fields": {"m_publicSchema": {"m_entries": [` + schemaEntry(199, 1000) + `, ` +
		schemaEntry(1736, 0) + `, ` + schemaEntry(221, 0) + `]}}, "states": [0, 1, 2], "entries": [3], "nodes": [` +
		strings.Join([]string{
			healthPool(0, 0, dynamic(199), ""), healthPool(1, 1, dynamic(1736), ""), healthPool(2, 2, dynamic(221), ""),
			node(3, "null", "STUStatescriptEntry", `, "m_outPlug": `+plug(`[0, "m_beginPlug"]`, `[1, "m_beginPlug"]`, `[2, "m_beginPlug"]`)),
		}, ",\n") + `]}`
	// graph 13 takes the death message (003E.025): its sender, killer and attacker go to #30, #31 and #32
	told := `{"index": 13, "states": [], "entries": [], "nodes": [` + node(0, "null", "STUStatescriptEntryGameMessage",
		`, "m_gameMessage": {"$": "STUConfigVarGameMessage", "m_gameMessage": "0x024000000000003E"}, "m_out_Sender": `+dynamic(30)+
			`, "m_params": [{"m_out_Var": `+dynamic(31)+`, "m_def": "0x0000000000000012"}, {"m_out_Var": `+dynamic(32)+
			`, "m_def": "0x00000000000000BD"}]`) + `]}`
	// graph 14 damages its own entity: an Entry begins a ModifyHealth state on GetOwner
	hurter := `{"index": 14, "states": [0], "entries": [1], "nodes": [` + node(0, "0", "STUStatescriptStateModifyHealth",
		`, "m_healthPoolOwner": {"$": "STUConfigVarGetOwner"}, "m_modifyHealth": {"$": "STUStatescriptModifyHealth", "m_amount": 35}`) + `,` +
		node(1, "null", "STUStatescriptEntry", `, "m_outPlug": `+plug(`[0, "m_beginPlug"]`)) + `]}`
	overridden := `[{"graph": 51, "m_overrides": [` + schemaEntry(199, 250) + `, ` + schemaEntry(1736, 50) + `]}]`
	text := `{"graphs": [` + strings.Join([]string{maker, own, ender, maker2, played, common, told, hurter}, ",\n") + `], "bodies": {}, "entities": {` +
		fmt.Sprintf(`"0x%016X": %s, "0x%016X": %s, "0x%016X": %s, "0x%016X": %s, "0x%016X": %s, "0x%016X": %s`,
			petDef, record(`[{"graph": 7}]`, `["STUHealthComponent", "STUModelComponent", "STUPetComponent", "STUSimpleMovementComponent"]`),
			plainDef, record(`[]`, `[]`),
			pooledDef, record(overridden, `["STUHealthComponent", "STUPetComponent"]`),
			noHealth, record(overridden, `["STUPetComponent"]`),
			selfEnder, record(`[{"graph": 8}]`, `[]`),
			selfMaker, record(`[{"graph": 10}]`, `["STUStatescriptComponent"]`)) +
		fmt.Sprintf(`, "0x%016X": %s`, dealer, record(`[{"graph": 14}]`, `["STUStatescriptComponent"]`)) + `}}`
	store, err := graph.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// host is the world around the entities: one player, who may leave, and the scripts it runs; it keeps the entities'
// pools unless own is set, and gives the player's entities a team bit when team is not 0.
type host struct {
	left      bool
	stopped   map[*runtime.Component]bool
	health    map[uint32][3]float64
	delivered []string
	own       bool
	team      uint64
	swapTo    uint64 // the hero the player plays now when not 0 (a hero swap)
}

func (h *host) SetPools(e uint32, most, gained [3]float64) ([3]float64, bool) {
	if h.own {
		return [3]float64{}, false
	}
	now := h.health[e]
	for kind := range now {
		now[kind] = min(max(0, now[kind]+gained[kind]), most[kind])
	}
	h.health[e] = now
	return now, true
}

func (h *host) Filter(master uint32) (uint64, bool) { return h.team, master == player && h.team != 0 }

func (h *host) Master(maker uint32) (uint32, uint64, bool) {
	if maker == body || maker == player {
		if h.swapTo != 0 {
			return player, h.swapTo, true
		}
		return player, guidname.HeroTracer, true
	}
	return 0, 0, false
}

// Pawn implements entities.PawnHost: the player possesses the body, and the body possesses nothing.
func (h *host) Pawn(entity uint32) (uint32, bool) {
	switch entity {
	case player:
		return body, true
	case body:
		return 0, true
	}
	return 0, false
}

func (h *host) Present(master uint32) bool         { return !(h.left && master == player) }
func (h *host) Runs(comp *runtime.Component) bool  { return !h.stopped[comp] }
func (h *host) Valid(entity uint32) bool           { return entity == body || entity == player }
func (h *host) Health(e uint32) ([3]float64, bool) { p, ok := h.health[e]; return p, ok }
func (h *host) Place(e uint32) (expr.Vec3, float64, bool) {
	if e == body {
		return expr.Vec3{X: 5}, 1.0, true
	}
	return expr.Vec3{}, 0, false
}
func (h *host) Deliver(target uint32, message uint64, params *runtime.Params, sender uint32) bool {
	h.delivered = append(h.delivered, fmt.Sprintf("%08X %X from %08X", target, message, sender))
	return true
}

// bench is the maker's script (graph 1 on the player's body, in a body's world that makes entities) and the entities.
type bench struct {
	t     *testing.T
	store *graph.Store
	set   *entities.Set
	host  *host
	comp  *runtime.Component
	inst  *runtime.Instance
}

func newBench(t *testing.T, cfg entities.Config) *bench {
	t.Helper()
	b := &bench{t: t, store: testStore(t), host: &host{stopped: map[*runtime.Component]bool{}, health: map[uint32][3]float64{}}}
	cfg.Graphs, cfg.Names = b.store, scripttest.Names()
	if cfg.Host == nil {
		cfg.Host = b.host
	}
	b.set = entities.New(cfg, 0)
	w := driver.NewBodyWorld(guidname.HeroTracer, 0, body, nil)
	w.Origin = &expr.Vec3{X: 5}
	w.Made = b.set
	b.comp = runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: body, World: w, Registry: nodes.New(), Graphs: b.store})
	inst, err := b.comp.Create(b.store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	b.inst = inst
	b.comp.RunFrame(0, nil)
	return b
}
