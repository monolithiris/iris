// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package breakables is the breakable props of a map as the 1.74 client replicates them. The client makes the props with the
// map; its model keeps a health for each damage zone, and the map keeps a field of bits, one per zone (1 intact). The server owns the
// field and sends it in the fifth section of the frames; every bit that goes from 1 to 0 breaks its zone on the client, and nothing
// restores a bit. The server breaks the zones of the props that the client does not simulate alone and that are not marked
// indestructible: shots and explosions take their damage off the zone's health, and at 0 the bit clears
// (docs/MAP-OBJECTS.md, "Breakable props").
//
// Nothing here is a table of its own: the props, their bits and the healths of their zones are read from the install, the first two
// from the "breakables" section of the graph data (stu/graphmap), the healths from the damage zones in the definitions' models.
package breakables

import (
	"strings"
	"sync"

	"openwatch/internal/game/script/graph"
)

// Slot is a placeable with bits in the map's field.
type Slot struct {
	Chunk          int // its place in the map's ENTITY chunk
	Placeable      int // that place plus the map's first entity: the index the client names it by
	Bit            int // its first bit in the field
	Bits           int // how many bits it has
	Definition     uint64
	Client         bool // the client makes it: it has a client id
	ClientOnly     bool // the client breaks it alone (the definition's flag K)
	Indestructible bool // its zone never breaks (the definition's flag X)
	Position       [3]float64
	Rotation       [4]float64
	Scale          [3]float64
}

// Simulated reports whether the server breaks the slot: the client does not do it alone, and the zone can break.
func (s Slot) Simulated(zones []int) bool {
	return !s.ClientOnly && !s.Indestructible && len(zones) > 0
}

// Map is one map's breakables.
type Map struct {
	NBits  int              // how many bits the field has
	Zones  map[uint64][]int // by definition: the health of each zone
	Levels map[uint64][]int // by definition: the damage level of each zone (none: every zone's is 0)
	Slots  []Slot
}

// Table answers with a map's breakables by the map's GUID. FromStore makes one; it builds a map's the first time they are
// asked for and keeps them.
type Table struct {
	store *graph.Store

	mu   sync.Mutex
	maps map[uint64]*Map
}

// FromStore is the table of an install's graph data. A nil store is a table without breakables.
func FromStore(store *graph.Store) *Table {
	return &Table{store: store, maps: map[uint64]*Map{}}
}

// Put gives a map these breakables in place of the install's: a test stands a prop on a map that has none this way.
func (t *Table) Put(guid uint64, m *Map) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.maps[guid] = m
}

// Map is a map's breakables; nil when it has none.
func (t *Table) Map(guid uint64) *Map {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if m, known := t.maps[guid]; known {
		return m // nil too: a map found to have none is not looked up again
	}
	m := t.build(guid)
	t.maps[guid] = m
	return m
}

// build reads a map's breakables from the store; nil for a map without any, or one the store does not know.
func (t *Table) build(guid uint64) *Map {
	if t.store == nil {
		return nil
	}
	b := t.store.Breakables(guid)
	first, known := t.store.FirstEntity(guid)
	if b == nil || !known {
		return nil
	}
	m := &Map{NBits: b.NBits, Zones: map[uint64][]int{}, Levels: map[uint64][]int{}}
	for _, s := range b.Slots {
		flags := t.store.Flags(s.Definition)
		m.Slots = append(m.Slots, Slot{
			Chunk: s.Chunk, Placeable: s.Chunk + first, Bit: s.Bit, Bits: s.Bits, Definition: s.Definition, Client: s.Client,
			ClientOnly: strings.Contains(flags, "K"), Indestructible: strings.Contains(flags, "X"),
			Position: s.Position, Rotation: s.Rotation, Scale: s.Scale,
		})
		if model, found := t.store.ModelOf(s.Definition); found && len(model.Zones) > 0 {
			m.Zones[s.Definition] = model.Zones
			m.Levels[s.Definition] = model.ZoneLevels
		}
	}
	return m
}

// ZonesOf are the healths of the zones of a slot's definition.
func (m *Map) ZonesOf(s Slot) []int { return m.Zones[s.Definition] }

// MadeZones are the health and the damage level of each zone of a definition a graph makes, when the server breaks it (as
// Slot.Simulated: the client does not break it alone and the zones can break); none for any other definition.
func (t *Table) MadeZones(definition uint64) (health, levels []int) {
	if t == nil || t.store == nil {
		return nil, nil
	}
	flags := t.store.Flags(definition)
	model, _ := t.store.ModelOf(definition)
	if !(Slot{ClientOnly: strings.Contains(flags, "K"), Indestructible: strings.Contains(flags, "X")}).Simulated(model.Zones) {
		return nil, nil
	}
	return model.Zones, model.ZoneLevels
}

// Simulated are the slots the server breaks.
func (m *Map) Simulated() []Slot {
	if m == nil {
		return nil
	}
	var out []Slot
	for _, s := range m.Slots {
		if s.Simulated(m.ZonesOf(s)) {
			out = append(out, s)
		}
	}
	return out
}

// Skip are the places in the map's ENTITY chunk of the props the server breaks: the collision of the map leaves them out and the
// match stands them up itself, so that a broken prop can leave the world.
func (t *Table) Skip(guid uint64) map[int]bool {
	m := t.Map(guid)
	if m == nil {
		return nil
	}
	out := map[int]bool{}
	for _, s := range m.Simulated() {
		if s.Client {
			out[s.Chunk] = true
		}
	}
	return out
}

// Field is the map's field of bits, 1 intact.
type Field struct {
	bytes []byte
	nbits int
}

// NewField is a field of nbits bits, all intact.
func NewField(nbits int) *Field {
	f := &Field{bytes: make([]byte, (nbits+7)/8), nbits: nbits}
	for i := range f.bytes {
		f.bytes[i] = 0xFF
	}
	return f
}

// Intact reports whether a bit is still 1.
func (f *Field) Intact(bit int) bool {
	return bit < 0 || bit >= f.nbits || f.bytes[bit/8]&(1<<(bit%8)) != 0
}

// Break clears a bit; true when it was set.
func (f *Field) Break(bit int) bool {
	if !f.Intact(bit) || bit < 0 || bit >= f.nbits {
		return false
	}
	f.bytes[bit/8] &^= 1 << (bit % 8)
	return true
}

// Bytes are the field as the clients are told it.
func (f *Field) Bytes() []byte {
	if f == nil {
		return nil
	}
	return f.bytes
}

// Zone is the state of one damage zone the server breaks.
type Zone struct {
	Slot   Slot
	Health float64
	Full   float64 // its health at the start
	// Level is the zone's damage level: a blast or shot of a lower level leaves it whole.
	Level  int
	Broken bool
}

// AnyLevel is the level of a hit that takes every zone.
const AnyLevel = 0x7FFF

// State is the breakable zones of a match: their health, and the field the clients are told.
type State struct {
	Field *Field
	// Zones are the zones the server breaks by their placeable (from main). A placeable the server makes (no client id) has its own:
	// the map's data gives all of them the field's bit 0 (151 of the 152 such slots of the maps), the bit of a prop the client makes
	// itself (the tutorial's 27 target blocks and its prop 57), so they used to break as one, and broke that prop on the clients.
	Zones map[int]*Zone
}

// NewState is the state of a map's breakables at the start of a match; nil for a map without any. HYPOTHESIS (main's too): a prop
// with several damage zones breaks by its first (which bodies belong to which zone is not in the data).
func NewState(m *Map) *State {
	if m == nil || m.NBits == 0 {
		return nil
	}
	s := &State{Field: NewField(m.NBits), Zones: map[int]*Zone{}}
	for _, slot := range m.Simulated() {
		s.Add(slot, m.ZonesOf(slot), m.Levels[slot.Definition])
	}
	return s
}

// Add gives the slot its zone: the first of health and levels (a level the data leaves out is 0).
func (s *State) Add(slot Slot, health, levels []int) {
	z := &Zone{Slot: slot, Health: float64(health[0]), Full: float64(health[0])}
	if len(levels) > 0 {
		z.Level = levels[0]
	}
	s.Zones[slot.Placeable] = z
}

// Damage takes amount off the placeable's zone when the hit's level reaches the zone's; true when it broke now. A hit is a 16-bit
// integer, as the client takes it. A prop the client makes clears its bit of the field (and so every prop of that bit, on the
// clients); one the server makes only breaks (from main). CODE: the explosion form takes a zone only when the zone
// record's level (+0x2C) is at most the blast's (its record's +0x58, m_damageClass), and the direct form when the shot's
// level is at least the zone's.
func (s *State) Damage(placeable int, amount float64, level int) bool {
	z := s.Zones[placeable]
	if z == nil || z.Broken || z.Slot.Client && !s.Field.Intact(z.Slot.Bit) || level < z.Level {
		return false
	}
	z.Health -= float64(int(min(amount, 0x7FFF)))
	if z.Health > 0 {
		return false
	}
	z.Broken = true
	if z.Slot.Client {
		s.Field.Break(z.Slot.Bit)
	}
	return true
}

// AtFullHealth reports whether the placeable's zone took no damage; known is false for a placeable with no zone here.
func (s *State) AtFullHealth(placeable int) (full, known bool) {
	if s == nil || s.Zones[placeable] == nil {
		return false, false
	}
	z := s.Zones[placeable]
	return !z.Broken && z.Health >= z.Full, true
}

// Broken reports whether the placeable's zone broke.
func (s *State) Broken(placeable int) bool {
	if s == nil {
		return false
	}
	z := s.Zones[placeable]
	return z != nil && z.Broken
}
