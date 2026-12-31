// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package stockcheck validates wire create, update, and control messages against expected protocol invariants
// (error codes 0x4012D..0x40137), catching invalid entity definitions, missing movement components, invalid
// placeable indices, and disallowed component updates in tests.
package stockcheck

import (
	"fmt"
	"openwatch/internal/game/clientcomp"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// Checker checks records against the stock create reader's refusals with the game data the client has.
type Checker struct {
	// Definitions are every 003 GUID the install holds, by the low 32 bits.
	Definitions map[uint32]bool
	// Entities are the 003 definitions the graph store keeps (with their component classes), by the low 32 bits.
	Entities map[uint32]graph.Entity
	// Placeables are the maps' entity records the placeable path takes (nil: placeables are not checked).
	Placeables *Placeables
}

// New is a checker of the store's definitions and the install's 003 GUIDs (gamedata.Source.OfType(0x400)).
func New(store *graph.Store, definitions []uint64) *Checker {
	c := &Checker{Definitions: map[uint32]bool{}, Entities: map[uint32]graph.Entity{}}
	for _, guid := range definitions {
		c.Definitions[uint32(guid)] = true
	}
	for guid, e := range store.Entities() {
		c.Entities[uint32(guid)] = e
	}
	return c
}

// Create is a create record's head as the stock reader takes it.
type Create struct {
	Placeable bool
	Index     uint32 // the placeable index or the definition's low 32 bits
	Flags     int
}

// ReadCreate reads a create record's head (world.Create, world.CreatePlaceable).
func ReadCreate(record []byte) (Create, error) {
	r := bits.NewReader(record)
	var c Create
	if r.Bit() {
		c.Placeable = true
		c.Index = uint32(r.Bits(32))
		return c, r.Err()
	}
	switch {
	case r.Bit():
		c.Index = uint32(r.Bits(12))
	case r.Bit():
		c.Index = uint32(r.Bits(20))
	default:
		c.Index = uint32(r.Bits(32))
	}
	c.Flags = int(r.Bits(8))
	return c, r.Err()
}

// HasMovementComponent reports whether the client builds a definition with component 28. A definition without a component
// list (a hero body's, which the store keeps by its graphs only) is taken to have one.
func HasMovementComponent(e graph.Entity) bool {
	return clientcomp.HasMovement(e.Components)
}

// CheckCreate returns the stock reader's refusal of a create record, nil when it takes it.
func (c *Checker) CheckCreate(record []byte) error { return c.CheckCreateOn(0, record) }

// CheckCreateOn is CheckCreate on a map (0: unknown), which a placeable create's index is checked against.
func (c *Checker) CheckCreateOn(mapGUID uint64, record []byte) error {
	h, err := ReadCreate(record)
	if err != nil {
		return fmt.Errorf("unreadable create head: %w", err)
	}
	return c.CheckHead(mapGUID, h)
}

// CheckHead is CheckCreateOn on a create head already read (a client view's create: servertest.Create).
func (c *Checker) CheckHead(mapGUID uint64, h Create) error {
	if h.Placeable {
		if c.Placeables == nil {
			return nil
		}
		return c.Placeables.Check(mapGUID, h.Index)
	}
	if !c.Definitions[h.Index] {
		return fmt.Errorf("0x40131 Missing entity definition: 003 %08X", h.Index)
	}
	// A definition the store does not keep is a body's (heroes, the player and mode entities): it has component 28.
	if e, ok := c.Entities[h.Index]; ok && h.Flags&world.WithMovement != 0 && !HasMovementComponent(e) {
		return fmt.Errorf("0x40135 Missing movement component: 003 %08X carries a movement block, components %v", h.Index, e.Components)
	}
	return nil
}

// Component update validation: updates referencing a component index that was not built for the entity's
// definition fail with error 0x40134.

// Components tracks, per entity, the components present on it: those declared at create, implied by flags
// (WithParticipant adds component 74), or built by its definition. An update outside that set is refused.
type Components struct {
	// Builds says whether the client builds the definition with the component and whether that is known.
	Builds func(definition uint64, component int) (has, known bool)
	sets   map[uint32]map[int]bool
	defs   map[uint32]uint64
}

// Create records an entity's create: its definition, flags and the components its body carries.
func (c *Components) Create(entity uint32, definition uint64, flags int, components []int) {
	if c.sets == nil {
		c.sets, c.defs = map[uint32]map[int]bool{}, map[uint32]uint64{}
	}
	s := map[int]bool{}
	for _, k := range components {
		s[k] = true
	}
	if flags&world.WithParticipant != 0 {
		s[74] = true
	}
	c.sets[entity], c.defs[entity] = s, definition
}

// Destroy forgets an entity.
func (c *Components) Destroy(entity uint32) { delete(c.sets, entity); delete(c.defs, entity) }

// Update returns the stock reader's refusal of an update's components, nil when it takes them or when the
// entity's component set is not known (an entity the checker saw no create of, or a definition Builds does not know).
func (c *Components) Update(entity uint32, components []int) error {
	s, ok := c.sets[entity]
	if !ok {
		return nil
	}
	for _, k := range components {
		if s[k] {
			continue
		}
		if c.Builds == nil {
			continue
		}
		has, known := c.Builds(c.defs[entity], k)
		if known && !has {
			return fmt.Errorf("0x40134 Failed to deserialize component update: entity %08X of definition %016X has no component %d", entity, c.defs[entity], k)
		}
	}
	return nil
}

// ComponentClasses maps wire component indices to their required STU component class on entity definitions.
var ComponentClasses = map[int]string{29: stuname.STUPlayerControllerComponent, 51: "STUHealthComponent", 72: "STUPetComponent", 114: stuname.STUGameModeComponent, 123: stuname.STUCharacterBodyComponent}

// Builds says whether the client builds a definition (its low 32 bits) with a component: known only for a definition the
// graph store keeps and a component index ComponentClasses judges. It fits Components.Builds.
func (c *Checker) Builds(definition uint64, component int) (has, known bool) {
	e, ok := c.Entities[uint32(definition)]
	class, judged := ComponentClasses[component]
	if !ok || !judged {
		return false, false
	}
	return e.Has(class), true
}

// CreateComponents records an entity's create in cs and returns an error if any declared component is unsupported by the definition.
func (cs *Components) CreateComponents(entity uint32, definition uint64, flags int, declared []int) error {
	cs.Create(entity, definition, flags, nil)
	err := cs.Update(entity, declared)
	cs.Create(entity, definition, flags, declared)
	return err
}
