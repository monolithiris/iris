// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package pools is a hero body's health pools, as the common body graph 0033 makes them; a made entity whose definition
// runs 0033 has its pools the same way (Of).
//
// 0033's first Entry begins a HealthPool for each pool the body has: st1 (type 2, shields) with #221 when it is
// set, st3 (type 1, armour) with #1736 when it is set, and st0 (type 0, health) with #199. The values are 0033's
// schema defaults (#199 1000, #1736 0, #221 0) or the body's overrides of them (the initial graph 0033 of its
// STUStatescriptComponent): a rifle hero 200, a shield tank 300 and 200 armour, a barrier tank 200 and 200 shields, a ball tank 500
// and 100 armour, an orb support 50 and 150 shields. A second form's pools come from its own graphs
// (0109), whose HealthPool states combat.BeginPool adds for as long as they are on.
package pools

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

// Variables of graph 0033.
const (
	BodyGraph = 0x0033
	healthVar = 199
	armourVar = 1736
	shieldVar = 221
)

// Pools are the health, armour and shields of a body.
type Pools struct{ Health, Armour, Shields float64 }

// Fallback is the pools of a hero without body data: a flat 200 health.
func Fallback() Pools { return Pools{Health: 200} }

// Logger is where the table warns about a hero without data.
type Logger interface {
	Warnf(format string, args ...any)
}

// Table finds the pools of heroes in the graph data.
type Table struct {
	store *graph.Store
	log   Logger

	mu    sync.Mutex        // guards cache
	cache map[uint64]*Pools // nil: no data
}

// New returns a Table over the graph data; log may be nil.
func New(store *graph.Store, log Logger) *Table {
	return &Table{store: store, log: log, cache: map[uint64]*Pools{}}
}

// numbers are schema entries (STUStatescriptSchemaEntry) as variable -> number.
func numbers(entries []any) map[int]float64 {
	values := map[int]float64{}
	for _, item := range entries {
		entry := data.Obj(item)
		text, _ := entry[stuname.M_decl].(string)
		n, err := strconv.ParseUint(strings.TrimPrefix(text, "0x"), 16, 64)
		if err != nil {
			continue
		}
		var value any
		if inner := data.Obj(entry["m_value"]); inner != nil {
			value = inner["m_value"]
		}
		if num, ok := value.(json.Number); ok {
			values[int(n&0xFFFF)] = data.Float(num)
		}
	}
	return values
}

// Hero is (health, armour, shields) of a hero's body, or false when its data has no 0033.
func (t *Table) Hero(hero uint64) (Pools, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if p, ok := t.cache[hero]; ok {
		if p == nil {
			return Pools{}, false
		}
		return *p, true
	}
	p := t.find(hero)
	t.cache[hero] = p
	if p == nil {
		return Pools{}, false
	}
	return *p, true
}

func (t *Table) find(hero uint64) *Pools {
	var graphs []graph.BodyGraph
	for _, guid := range t.store.BodyGUIDs() {
		if b := t.store.Bodies()[guid]; b.Hero == hero {
			graphs = b.Graphs
			break
		}
	}
	p, ok := Of(t.store, graphs)
	if !ok {
		if t.log != nil {
			t.log.Warnf("[game] no 0033 in the body data of the hero %016X: no health pools", hero)
		}
		return nil
	}
	return &p
}

// Of is the pools of an entity definition's statescript (a body's or a made entity's initial graphs): 0033's schema
// defaults or the definition's overrides of them; false when its graphs have no 0033 or the data lacks it.
func Of(store *graph.Store, graphs []graph.BodyGraph) (Pools, bool) {
	body := store.Graph(BodyGraph)
	var item *graph.BodyGraph
	for i := range graphs {
		if graphs[i].Graph == BodyGraph {
			item = &graphs[i]
			break
		}
	}
	if item == nil || body == nil {
		return Pools{}, false
	}
	values := numbers(data.Lst(data.Obj(body.Fields["m_publicSchema"])["m_entries"]))
	for k, v := range numbers(item.Overrides) {
		values[k] = v
	}
	return Pools{values[healthVar], values[armourVar], values[shieldVar]}, true
}

// Body is Hero, or Fallback for a hero without data.
func (t *Table) Body(hero uint64) Pools {
	if p, ok := t.Hero(hero); ok {
		return p
	}
	return Fallback()
}
