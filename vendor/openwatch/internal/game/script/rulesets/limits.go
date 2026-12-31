// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rulesets

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"sync"
)

// limitsJSON holds what each game ruleset setting of 1.74 may hold (tools/extract_ruleset_limits.py, from the .0C6
// schemas): its kind, an int's or a float's bounds, an enum's choices. Keys are hex strings.
//
//go:embed limits.json
var limitsJSON []byte

// The kinds of a setting.
const (
	Bool  = "bool"
	Int   = "int"
	Float = "float"
	Enum  = "enum"
)

// Limit is what a setting may hold.
type Limit struct {
	Kind     string
	Min, Max float64 // an int's or a float's bounds, both held
	Choices  []int   // an enum's choices: identifiers (.01C indexes)
}

// Within reports whether v is within the bounds; NaN is not.
func (l Limit) Within(v float64) bool { return v >= l.Min && v <= l.Max }

// limits loads the embedded table once. A table that does not parse is a build error in the embedded file, hence the
// panic.
var limits = sync.OnceValue(func() map[int]Limit {
	var file map[string]struct {
		Kind    string   `json:"kind"`
		Min     float64  `json:"min"`
		Max     float64  `json:"max"`
		Choices []string `json:"choices"`
	}
	if err := json.Unmarshal(limitsJSON, &file); err != nil {
		panic("rulesets: limits.json: " + err.Error())
	}
	out := make(map[int]Limit, len(file))
	for key, entry := range file {
		k, err := strconv.ParseUint(key, 0, 16)
		if err != nil {
			panic("rulesets: limits.json: " + err.Error())
		}
		limit := Limit{Kind: entry.Kind, Min: entry.Min, Max: entry.Max}
		for _, choice := range entry.Choices {
			c, err := strconv.ParseUint(choice, 0, 16)
			if err != nil {
				panic("rulesets: limits.json: " + err.Error())
			}
			limit.Choices = append(limit.Choices, int(c))
		}
		out[int(k)] = limit
	}
	return out
})

// LimitOf is what the setting may hold; false for a key no schema has.
func LimitOf(key int) (Limit, bool) {
	limit, ok := limits()[key]
	return limit, ok
}
