// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"slices"

	"openwatch/internal/guid"
)

// PairSetting is one choice of the operator for a card, as matchmaking.json holds it: the card shall or shall not play a map, in one
// mode or, without a mode, in every mode the card has.
type PairSetting struct {
	Map  string `json:"map"`
	Mode string `json:"mode,omitempty"`
	On   bool   `json:"on"`
}

// pairKey is what a choice is for: a map in a mode, or in every mode (0).
type pairKey struct{ mapGUID, mode uint64 }

// key reads the choice's texts, which a person may have written in the file; false when one is no GUID, and the choice says nothing.
func (c PairSetting) key() (pairKey, bool) {
	g, err := guid.Parse(c.Map)
	if err != nil || c.Mode == "" {
		return pairKey{g, 0}, err == nil
	}
	mode, err := guid.Parse(c.Mode)
	return pairKey{g, mode}, err == nil
}

// modeText is a mode as choices and listings hold it: empty for every mode.
func modeText(mode uint64) string {
	if mode == 0 {
		return ""
	}
	return guid.Format(mode)
}

// fits says whether one of the maps has what k is for.
func fits(maps []MapRules, k pairKey) bool {
	return slices.ContainsFunc(maps, func(item MapRules) bool {
		return item.Map == k.mapGUID && (k.mode == 0 || slices.Contains(item.Modes, k.mode))
	})
}

// unplayable are the choices that are on but fit none of the maps the card can be given, in their order.
func unplayable(playable []MapRules, choices []PairSetting) []pairKey {
	var out []pairKey
	for _, c := range choices {
		if k, ok := c.key(); ok && c.On && !fits(playable, k) {
			out = append(out, k)
		}
	}
	return out
}

// switches gives the test of whether the card plays a map in a mode: as the last choice for exactly that mode says, else the last one
// for every mode, else the card's data.
func (r QueueRules) switches(choices []PairSetting) func(mapGUID, mode uint64) bool {
	chosen := map[pairKey]bool{}
	for _, c := range choices {
		if k, ok := c.key(); ok {
			chosen[k] = c.On
		}
	}
	return func(mapGUID, mode uint64) bool {
		if on, ok := chosen[pairKey{mapGUID, mode}]; ok {
			return on
		}
		if on, ok := chosen[pairKey{mapGUID, 0}]; ok {
			return on
		}
		return slices.ContainsFunc(r.Maps, func(item MapRules) bool { return item.Map == mapGUID && item.allows(mode) })
	}
}

// switchedOn are those of the maps, with their modes, that the test has on.
func switchedOn(playable []MapRules, on func(mapGUID, mode uint64) bool) []MapRules {
	var out []MapRules
	for _, item := range playable {
		var modes []uint64
		for _, mode := range item.Modes {
			if on(item.Map, mode) {
				modes = append(modes, mode)
			}
		}
		if len(modes) > 0 {
			out = append(out, MapRules{item.Map, modes})
		}
	}
	return out
}

// chosenRules are the card's rules with the operator's choices for its maps. The caller holds the state lock or m.mu: m.modes is
// written with both.
func (m *Matchmaker) chosenRules(card uint64, rules QueueRules) QueueRules {
	if choices := m.modes[queuePool(card)].Pairs; len(choices) > 0 {
		rules.Maps = switchedOn(m.playable(card), rules.switches(choices))
	}
	return rules
}

// inUse says whether the settings hold anything: a card without any has no entry in m.modes and the file.
func (s ModeSettings) inUse() bool {
	return s.PlayersToStart != 0 || s.FillRunning || s.FillBots || len(s.Pairs) > 0
}

// changeChoices replaces a card's choices by what edit makes of them, writes the file and has the card's waiting parties placed again;
// edit returns false to leave everything as it is. It must return a new list: the old one is read elsewhere without a lock. The error
// is the file's, and the change is in force all the same. The caller holds the state lock.
func (m *Matchmaker) changeChoices(card uint64, edit func(old []PairSetting) ([]PairSetting, bool)) error {
	m.mu.Lock()
	pool := queuePool(card)
	own := m.modes[pool]
	choices, ok := edit(own.Pairs)
	if !ok {
		m.mu.Unlock()
		return nil
	}
	own.Pairs = choices
	if own.inUse() {
		m.modes[pool] = own
	} else {
		delete(m.modes, pool)
	}
	delete(m.hostable, pool)
	var err error
	if m.settings.ModesPath != "" {
		err = saveModes(m.settings.ModesPath, m.modes) // with the lock, so that the files are written in the order of the changes
	}
	m.mu.Unlock()
	m.Retry(card)
	return err
}

// SetPairs switches maps on or off in a card, in one mode or in every mode of the card (0), as one change. Nil maps are all: every map
// the card can be given, and to switch off also those of the choices it cannot play. When one of the maps is refused none is switched,
// and the list is nil. Else it returns the maps switched, with an error when the choices could not be written.
func (m *Matchmaker) SetPairs(card uint64, maps []uint64, mode uint64, on bool) ([]uint64, error) {
	rules, ok := m.rules[card]
	if !ok {
		return nil, noCard(guid.Format(card))
	}
	playable := m.playable(card) // before m.mu is taken: the first time it reads the spawn points of the card's maps
	switched := []uint64{}
	var refused *uint64
	err := m.changeChoices(card, func(old []PairSetting) ([]PairSetting, bool) {
		if maps == nil {
			for _, item := range playable {
				if mode == 0 || slices.Contains(item.Modes, mode) {
					maps = append(maps, item.Map)
				}
			}
			for _, k := range unplayable(playable, old) {
				if !on && (mode == 0 || k.mode == mode) {
					maps = append(maps, k.mapGUID)
				}
			}
		}
		// replaced says whether the choice is one that a new one for one of the maps takes the place of.
		replaced := func(c PairSetting, by ...uint64) bool {
			k, ok := c.key()
			return ok && slices.Contains(by, k.mapGUID) && (mode == 0 || k.mode == mode)
		}
		for _, g := range maps {
			stored := func(c PairSetting) bool { return replaced(c, g) }
			if !fits(playable, pairKey{g, mode}) && (on || !slices.ContainsFunc(old, stored)) {
				refused = &g
				return nil, false
			}
			if !slices.Contains(switched, g) {
				switched = append(switched, g)
			}
		}
		choices := slices.DeleteFunc(slices.Clone(old), func(c PairSetting) bool { return replaced(c, switched...) })
		for _, g := range switched {
			choices = append(choices, PairSetting{Map: guid.Format(g), Mode: modeText(mode), On: on})
		}
		return choices, len(switched) > 0
	})
	if refused != nil {
		return nil, m.cannotPlay(rules, *refused, mode)
	}
	return switched, err
}

// SetPair switches one map as SetPairs does.
func (m *Matchmaker) SetPair(card, mapGUID, mode uint64, on bool) error {
	_, err := m.SetPairs(card, []uint64{mapGUID}, mode, on)
	return err
}

// OnlyPair leaves a card one map, in one mode or in every mode it can have there (0): all else is switched off, and the choices made
// before are gone. The error is a refusal, with nothing changed, or that the choices could not be written.
func (m *Matchmaker) OnlyPair(card, mapGUID, mode uint64) error {
	rules, ok := m.rules[card]
	if !ok {
		return noCard(guid.Format(card))
	}
	playable := m.playable(card)
	if !fits(playable, pairKey{mapGUID, mode}) {
		return m.cannotPlay(rules, mapGUID, mode)
	}
	var choices []PairSetting
	for _, item := range playable {
		for _, md := range item.Modes {
			choices = append(choices, PairSetting{Map: guid.Format(item.Map), Mode: guid.Format(md), On: item.Map == mapGUID && (mode == 0 || md == mode)})
		}
	}
	return m.changeChoices(card, func([]PairSetting) ([]PairSetting, bool) { return choices, true })
}

// ClearPairs takes the operator's choices away, so that the card plays what its data lists. Its other settings stay.
func (m *Matchmaker) ClearPairs(card uint64) error {
	return m.changeChoices(card, func(old []PairSetting) ([]PairSetting, bool) { return nil, len(old) > 0 })
}
