// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package heroptions is the heroes' options (Options > Controls > a hero) with their defaults, from the game's generic
// hero settings (0126.054, tools/extract_game_heroptions.py), and the value an option takes on a hero's body.
//
// A hero's graphs read an option as the entity variable of its identifier's index (Lúcio's "allow backwards wall ride",
// 01C.2501, is #9473). The client sends the options that differ from their defaults (21604), so an option it does not
// send has its default: that is what the options screen shows for it. Two options every hero has are sent too, with hero 0
// (Common): Allied Health Bars (#8336, read by graph 0x1CF on every hero body) and Show Friendly Outlines (#27568, read by
// the client's graph 0x2206 on the local player's view). Each picks one of a list: its value is the chosen identifier.
package heroptions

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"

	"openwatch/internal/game/script/expr"
)

// TableFile is the data file of the heroes' options.
const TableFile = "game_heroptions_174.json"

// Common is the hero 21604 sends the options every hero has with.
const Common = 0

// Option is one option of a hero: a bool or a float and its default, or one that picks an identifier of Choices, with its
// default identifier (DefaultID; 0: none, the graphs then read no value).
type Option struct {
	Float     bool
	Default   float64
	Choices   map[uint64]bool
	DefaultID uint64
}

// Table is every hero's options: hero -> the option's variable -> the option.
type Table struct {
	Heroes map[uint64]map[int]Option
}

// Load reads the table from the data folder.
func Load(dir string) (*Table, error) {
	raw, err := os.ReadFile(filepath.Join(dir, TableFile))
	if err != nil {
		return nil, err
	}
	var file struct {
		Version int `json:"version"`
		Heroes  map[string]map[string]struct {
			Kind    string   `json:"kind"`
			Default any      `json:"default"`
			Choices []string `json:"choices"`
		} `json:"heroes"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("heroptions: %w", err)
	}
	if file.Version != 2 {
		return nil, fmt.Errorf("heroptions: version %d of %s", file.Version, TableFile)
	}
	t := &Table{Heroes: map[uint64]map[int]Option{}}
	for key, options := range file.Heroes {
		hero, err := strconv.ParseUint(key, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("heroptions: hero %q", key)
		}
		t.Heroes[hero] = map[int]Option{}
		for id, o := range options {
			n, err := strconv.Atoi(id)
			if err != nil {
				return nil, fmt.Errorf("heroptions: option %q of %s", id, key)
			}
			option, err := optionOf(o.Kind, o.Default, o.Choices)
			if err != nil {
				return nil, fmt.Errorf("heroptions: option %d of %s: %w", n, key, err)
			}
			t.Heroes[hero][n] = option
		}
	}
	return t, nil
}

// optionOf is a table entry as an Option: a bool's or a float's default is a number, an identifier's a GUID text or null.
func optionOf(kind string, def any, choices []string) (Option, error) {
	switch kind {
	case "bool", "float":
		n, ok := def.(float64)
		if !ok {
			return Option{}, fmt.Errorf("a %s with the default %v", kind, def)
		}
		return Option{Float: kind == "float", Default: n}, nil
	case "identifier":
		o := Option{Choices: map[uint64]bool{}}
		for _, c := range choices {
			g, err := strconv.ParseUint(c, 0, 64)
			if err != nil {
				return Option{}, fmt.Errorf("choice %q", c)
			}
			o.Choices[g] = true
		}
		if def != nil {
			text, _ := def.(string)
			g, err := strconv.ParseUint(text, 0, 64)
			if err != nil || !o.Choices[g] {
				return Option{}, fmt.Errorf("default %v is none of its choices", def)
			}
			o.DefaultID = g
		}
		return o, nil
	}
	return Option{}, fmt.Errorf("a %q", kind)
}

// Values are the hero's options as its body's variables hold them: what the client sent (variable -> its 21604 value),
// else the default. What the client sent of a variable that is no option of the hero's in the table is dropped: the
// client would otherwise set any variable of its own body (its health, an ability's unlock). No table: none.
func (t *Table) Values(hero uint64, sent map[int]uint64) map[int]any {
	out := map[int]any{}
	if t == nil {
		return out
	}
	for id, o := range t.Heroes[hero] {
		if v, ok := sent[id]; ok {
			out[id] = o.value(v)
		} else {
			out[id] = o.defaultValue()
		}
	}
	return out
}

func (o Option) defaultValue() any {
	if o.Choices != nil {
		if o.DefaultID == 0 {
			return nil
		}
		return expr.Asset{GUID: o.DefaultID}
	}
	if o.Float {
		return float64(float32(o.Default))
	}
	return o.Default != 0
}

// value is a 21604 value: a bool option's 0 or 1, a float option's float64 bits, an identifier option's identifier (another
// number is its default). A bool option's other number is kept as the number.
//
// A float goes as a double of the float32 setting: MEASURED in the recorded inputs (2026-12-03), 346 float options from
// 11 players in 48 recordings, each a double whose low 29 bits are 0 (Widowmaker's zoomed aim #7648 0x3FD83FE5C0000000 =
// 0.379, Ashe's #16954 0x3FD3333320000000 = 0.3 and 0x3FE0000000000000 = 0.5). Read as float32 bits they gave 0, -0, -2
// or 1e-19, which the scopes' AimSpeed took as the zoomed sensitivity.
func (o Option) value(v uint64) any {
	if o.Choices != nil {
		if o.Choices[v] {
			return expr.Asset{GUID: v}
		}
		return o.defaultValue()
	}
	if o.Float {
		f := math.Float64frombits(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return o.defaultValue()
		}
		return float64(float32(f))
	}
	switch v {
	case 0:
		return false
	case 1:
		return true
	}
	return int(v)
}
