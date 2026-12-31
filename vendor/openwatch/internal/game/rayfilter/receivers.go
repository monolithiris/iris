// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rayfilter

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// A ray-cast receiver (an entity definition's STURayCastReceiverComponent, asset STURayCastReceiver) is the entity's answer
// when a cast's filter entries leave it undecided (Next). The client's rule (the receiver's result,
// barriers.md 6; read as far as the junk code lets: takes the caster absent, or hostile to the candidate by
// , as hostile): the first override whose filter list holds the cast's filter answers its hostile or friendly result,
// else the asset's own pair does; an entity without a receiver answers 13 to a hostile caster and 0 to a friendly one. A
// result of 0 drops the entity from the cast, any other keeps it for the shape test. CODE (the hit callback
// , its trampoline read past the opaque jumps): a met shape of an entity asks the entity decision (the
// same chain: q+0x1E0 test, hostility bytes q+0x198/q+0x199, entries /, this receiver); 0 lets
// the cast go on (returns 2), any other value is stored in q+0x1F8 with the hit and shortens the cast (returns 1). The
// answer is not read as bits: 13 stops a cast as 7 or 15 do. MEASURED (the graph data's
// "rayReceivers", decoder 31): a barrier's 0x...2A answers 0 / 7 by default and 0 / 0 to the line-of-sight filters 0x...2B
// and 0x...2C (not 0x...2D); the characters' 0x...16 answers 13 / 13 (0 / 0 to 0x...10E only).
//
// An entity without a receiver component is given receiver 0x...A3 when its definition has an STUBreakableComponent, else 0x...15 when
// it has an STUHealthComponent: the graph data's definitions name them so
// (graphmap.receiverOf), so a hero body answers by 0x...15.

// noReceiverHostile is what an entity without a receiver answers a hostile caster (0 to a friendly one).
const noReceiverHostile = 13

// result is one result pair of a receiver.
type result struct {
	Friend int `json:"friend"`
	Foe    int `json:"foe"`
}

// override is a receiver's answer to the casts of some filter assets.
type override struct {
	Filters []string `json:"filters"`
	result
	filters map[uint64]bool
}

// receiver is one receiver asset.
type receiver struct {
	result
	Overrides []override `json:"overrides"`
}

// Receivers are the receiver assets and the definitions that carry them. A nil Receivers knows none.
type Receivers struct {
	receivers   map[uint64]*receiver
	definitions map[uint64]uint64
}

// ParseReceivers reads the graph data's "rayReceivers" section; an empty one knows no receiver.
func ParseReceivers(raw []byte) (*Receivers, error) {
	r := &Receivers{receivers: map[uint64]*receiver{}, definitions: map[uint64]uint64{}}
	if len(raw) == 0 || string(raw) == "null" {
		return r, nil
	}
	var file struct {
		Receivers   map[string]*receiver `json:"receivers"`
		Definitions map[string]string    `json:"definitions"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("rayfilter: receivers: %w", err)
	}
	guid := func(text string) (uint64, error) { return strconv.ParseUint(text, 0, 64) }
	for key, rc := range file.Receivers {
		id, err := guid(key)
		if err != nil {
			return nil, fmt.Errorf("rayfilter: receiver %q: %w", key, err)
		}
		for i := range rc.Overrides {
			o := &rc.Overrides[i]
			o.filters = map[uint64]bool{}
			for _, f := range o.Filters {
				asset, err := guid(f)
				if err != nil {
					return nil, fmt.Errorf("rayfilter: receiver %q filter %q: %w", key, f, err)
				}
				o.filters[asset] = true
			}
		}
		r.receivers[id] = rc
	}
	for key, value := range file.Definitions {
		def, err := guid(key)
		if err != nil {
			return nil, fmt.Errorf("rayfilter: definition %q: %w", key, err)
		}
		rc, err := guid(value)
		if err != nil {
			return nil, fmt.Errorf("rayfilter: definition %q receiver %q: %w", key, value, err)
		}
		r.definitions[def] = rc
	}
	return r, nil
}

// Result is the receiver's answer for an entity of the definition to a cast with the filter asset by a caster that is
// hostile to it (or absent) or not.
func (r *Receivers) Result(definition, filter uint64, hostile bool) int {
	pick := func(p result) int {
		if hostile {
			return p.Foe
		}
		return p.Friend
	}
	var rc *receiver
	if r != nil {
		rc = r.receivers[r.definitions[definition]]
	}
	if rc == nil {
		if hostile {
			return noReceiverHostile
		}
		return 0
	}
	for _, o := range rc.Overrides {
		if o.filters[filter] {
			return pick(o.result)
		}
	}
	return pick(rc.result)
}
