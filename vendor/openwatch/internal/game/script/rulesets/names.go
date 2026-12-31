// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rulesets

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
)

// namesJSON holds the editor's names of the game ruleset settings, as the Workshop text export writes them ("Score To
// Win: 6"): each name's settings, with the heroes or game modes (GUID text) whose schemas list it under that name (none:
// the general schemas), and the names of the enum choices. The custom game import (Import Code of a text export) reads it.
//
//go:embed names.json
var namesJSON []byte

// Named is a setting the text export names.
type Named struct {
	Key    int
	Owners []uint64 // heroes or game modes whose schemas name it so; none: any
}

var names = sync.OnceValues(func() (map[string][]Named, map[int]string) {
	var file struct {
		Settings map[string][]struct {
			Key    string   `json:"key"`
			Owners []string `json:"owners"`
		} `json:"settings"`
		Choices map[string]string `json:"choices"` // choice identifier -> name
	}
	if err := json.Unmarshal(namesJSON, &file); err != nil {
		panic("rulesets: names.json: " + err.Error())
	}
	settings := map[string][]Named{}
	for name, list := range file.Settings {
		for _, e := range list {
			k, err := strconv.ParseUint(e.Key, 0, 16)
			if err != nil {
				panic("rulesets: names.json: " + err.Error())
			}
			n := Named{Key: int(k)}
			for _, o := range e.Owners {
				g, err := strconv.ParseUint(o, 0, 64)
				if err != nil {
					panic("rulesets: names.json: " + err.Error())
				}
				n.Owners = append(n.Owners, g)
			}
			settings[strings.ToLower(name)] = append(settings[strings.ToLower(name)], n)
		}
	}
	choices := map[int]string{}
	for id, name := range file.Choices {
		c, err := strconv.ParseUint(id, 0, 16)
		if err != nil {
			panic("rulesets: names.json: " + err.Error())
		}
		choices[int(c)] = strings.ToLower(name)
	}
	return settings, choices
})

// KeyNamed is the setting the export names so for owner (a hero or a game mode GUID; 0 for the general settings): the
// one owner's schemas name so, else one no owner limits, else the only one of the name.
func KeyNamed(name string, owner uint64) (int, bool) {
	settings, _ := names()
	list := settings[strings.ToLower(strings.TrimSpace(name))]
	general := -1
	for _, n := range list {
		for _, o := range n.Owners {
			if o == owner && owner != 0 {
				return n.Key, true
			}
		}
		if len(n.Owners) == 0 && general < 0 {
			general = n.Key
		}
	}
	if general >= 0 {
		return general, true
	}
	if len(list) == 1 {
		return list[0].Key, true
	}
	return 0, false
}

// ChoiceNamed is the choice of the enum setting key that the export names so.
func ChoiceNamed(key int, name string) (int, bool) {
	limit, ok := LimitOf(key)
	if !ok {
		return 0, false
	}
	_, choices := names()
	for _, c := range limit.Choices {
		if choices[c] == strings.ToLower(strings.TrimSpace(name)) {
			return c, true
		}
	}
	return 0, false
}
