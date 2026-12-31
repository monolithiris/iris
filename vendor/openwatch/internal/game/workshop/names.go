// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"bytes"
	"errors"
	"fmt"
	"sync"

	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
)

// Opener opens an asset of the install by GUID (gamedata.Source).
type Opener interface {
	Open(guid uint64) ([]byte, error)
}

// ReadString is the text of a string asset (.0DE): two header bytes, then NUL-terminated UTF-8 (MEASURED: 0x0DE00000000077DE
// is 00 00 "Set Global Variable" 00, the display name of action 0).
func ReadString(raw []byte) string {
	if len(raw) < 2 {
		return ""
	}
	s := raw[2:]
	if i := bytes.IndexByte(s, 0); i >= 0 {
		s = s[:i]
	}
	return string(s)
}

// Names are the catalogue's display names (the English text of the 0x0DE string assets the entries name), which the Workshop
// text export writes: action, event and value names, and enum member names (several enums share a member name, e.g. "All").
type Names struct {
	Actions map[string]int // name -> index in Catalogue.Actions
	Events  map[string]int
	Values  map[string]int
	Members map[string][]Member
	// Extensions are the Workshop Extensions' identifiers by name.
	Extensions map[string]uint32
	Text       map[uint64]string // string GUID -> text
	// loadouts are the loadouts' logical buttons read so far (LoadoutButton), from the install the names came from.
	loadouts *loadoutButtons
	locales  *localeNames
}

type loadoutButtons struct {
	open Opener
	mu   sync.Mutex
	read map[uint64]int
}

// openOnly is an Opener as the graph mapper's source: the mapper only opens assets by GUID here.
type openOnly struct{ Opener }

func (openOnly) OfType(uint64) []uint64 { return nil }

// LoadoutButton is the logical button of a loadout record (graphmap.Mapper.LoadoutButton: what the client's
// STUConfigVarGetLoadoutLogicalButton answers), read once per loadout; -1 for none, an unreadable record, or names made
// without an install.
func (n *Names) LoadoutButton(loadout uint64) int {
	l := n.loadouts
	if l == nil || loadout == 0 {
		return -1
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if b, ok := l.read[loadout]; ok {
		return b
	}
	b := -1
	if reg, err := schema.Builtin(); err == nil {
		if got, err := graphmap.NewMapper(reg).LoadoutButton(openOnly{l.open}, loadout); err == nil {
			b = got
		}
	}
	l.read[loadout] = b
	return b
}

// String reads a string of the install.
func (n *Names) String(guid uint64) (string, error) {
	if n.loadouts == nil {
		return "", errors.New("workshop: names made without an install")
	}
	raw, err := n.loadouts.open.Open(guid)
	if err != nil {
		return "", fmt.Errorf("workshop: string %016X: %w", guid, err)
	}
	return ReadString(raw), nil
}

// LoadNames reads every display name the catalogue names.
func (c *Catalogue) LoadNames(o Opener) (*Names, error) {
	n := &Names{Actions: map[string]int{}, Events: map[string]int{}, Values: map[string]int{}, Members: map[string][]Member{}, Extensions: map[string]uint32{}, Text: map[uint64]string{},
		loadouts: &loadoutButtons{open: o, read: map[uint64]int{}},
		locales:  &localeNames{source: o, loaded: map[string]*localeLoad{}}}
	text := func(g uint64) (string, error) {
		if s, ok := n.Text[g]; ok {
			return s, nil
		}
		raw, err := o.Open(g)
		if err != nil {
			return "", fmt.Errorf("workshop: string %016X: %w", g, err)
		}
		s := ReadString(raw)
		n.Text[g] = s
		return s, nil
	}
	for _, set := range []struct {
		entries []Action
		into    map[string]int
	}{{c.Actions, n.Actions}, {c.Events, n.Events}, {c.Values, n.Values}} {
		for _, a := range set.entries {
			s, err := text(a.Name)
			if err != nil {
				return nil, err
			}
			if _, dup := set.into[s]; !dup {
				set.into[s] = a.Index
			}
		}
	}
	for _, m := range c.Members {
		s, err := text(m.Name)
		if err != nil {
			return nil, err
		}
		n.Members[s] = append(n.Members[s], m)
	}
	for _, e := range c.Extensions {
		s, err := text(e.Name)
		if err != nil {
			return nil, err
		}
		n.Extensions[s] = e.ID
	}
	return n, nil
}
