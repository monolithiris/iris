// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package workshop is the Workshop's rule executor: the custom game rules (event, conditions, actions) a game runs, over the
// catalogue the game data defines (generic settings 054, graphmap.WorkshopCatalogue). Actions and the condition are statescript
// graphs that read their arguments from the dynamic variable 0x4933 (ArgsVar); the executor evaluates the values, writes that
// array and runs the graph on the statescript runtime. See docs/WORKSHOP.md.
package workshop

import (
	"fmt"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

// The catalogue's generic settings (054) and the variables its graphs share.
const (
	ArgsVar = 0x4933 // the call's parameter array: parameter i of the catalogue is 0x4933[i] (every action graph, 0x14A4)
	// OnVar gates 0x14A4's operator Switch (n3: STUConfigVarIsCGLogicConditionTrue over it, scriptedit "Yes or no, while on"). No graph writes it, so
	// the executor does: true for a condition it evaluates (a disabled condition, the GameSetup element flag, is not run).
	OnVar      = 0x5753
	TargetsVar = 0x1D8E // the action's targets, list(0x4933[0]), which the graph's later nodes read as m_targets
)

// Param is one parameter of an action, event or value: its class (STUCGLogicParamValue a value of a type, STUCGLogicParamEnum an enum, ...),
// the type identifier of a typed value (m_defaultIdentifier) and whether the editor hides it (m_hidden).
type Param struct {
	Class  string
	Type   uint64
	Hidden bool
}

// Action is a catalogue entry (STUCGLogicScript): an action, an event or the condition. Name is its display name's string GUID
// (m_displayName), Graph the low word of its .01B graph (m_graph; 0 for the flow-control actions and the events).
// A value (STUCGLogicValue of 0x162) is read into the same shape: identifier m_identifier (.0D8), parameters m_inputDefs, no graph.
type Action struct {
	Index  int
	Name   uint64
	ID     uint64
	Graph  int
	Params []Param
}

// Member is one enum member (STUCGLogicEnumChoice in 0x162 m_enums[].m_choices): its identifier (.0D8, what a value of the enum
// holds), its enum's identifier (m_enumIdentifier) and its display name's string GUID.
type Member struct {
	ID, Enum, Name uint64
}

// Extension is one Workshop Extension of 0x1D5 (STUCGLogicExtension): its identifier's low half, as 24012 +0x1C8 and the rule
// tree's +0x48 hold it, and its display name's string GUID.
type Extension struct {
	ID   uint32
	Name uint64
}

// Catalogue is the Workshop's definitions as the game data holds them.
type Catalogue struct {
	Actions    []Action
	Events     []Action
	Values     []Action
	Condition  Action
	Members    []Member // the enums' choices, then the extensions' effects
	Extensions []Extension
	Canned     []uint64          // the built-in strings' GUIDs, by the index a String value holds
	Enums      map[uint64]uint64 // enum member identifier (.0D8) -> the enum's identifier (m_enumIdentifier)
}

// The events by their index in m_targets (MEASURED order of 0x154, names from the string table; docs/WORKSHOP.md s3).
const (
	EventOngoingGlobal     = 0
	EventOngoingEachPlayer = 1
)

// LoadCatalogue reads the catalogue from the records the graph data holds (graphmap.Collect keeps the 054 assets).
func LoadCatalogue(store *graph.Store) (*Catalogue, error) {
	events, ok := store.Record(guidname.DataEventsAsset)
	if !ok {
		return nil, fmt.Errorf("workshop: no record %016X in the graph data (made before DecoderVersion 51?)", uint64(guidname.DataEventsAsset))
	}
	actions, ok := store.Record(guidname.DataActionsAsset)
	if !ok {
		return nil, fmt.Errorf("workshop: no record %016X in the graph data", uint64(guidname.DataActionsAsset))
	}
	c := &Catalogue{Enums: map[uint64]uint64{}}
	c.Actions = entries(actions.Fields[stuname.M_actions])
	c.Events = entries(events.Fields["m_targets"])
	if cond := entries(events.Fields[stuname.M_conditions]); len(cond) == 1 {
		c.Condition = cond[0]
	} else {
		return nil, fmt.Errorf("workshop: %d conditions in %016X, want 1", len(cond), uint64(guidname.DataEventsAsset))
	}
	if values, ok := store.Record(guidname.DataValuesAsset); ok {
		// MEASURED: an enum STUCGLogicEnum is {m_enumIdentifier its identifier, m_defaultChoiceIdentifier the default member,
		// m_choices the members}. ws1 read m_identifier/m_members, which the record does not have, so Enums was empty.
		for _, e := range list(values.Fields[stuname.M_enums]) {
			enum := data.Obj(e)
			id := data.GUID(enum[stuname.M_enumIdentifier])
			for _, m := range list(enum[stuname.M_choices]) {
				mo := data.Obj(m)
				mid := data.GUID(mo["m_identifier"])
				c.Enums[mid] = id
				c.Members = append(c.Members, Member{ID: mid, Enum: id, Name: data.GUID(mo["m_displayName"])})
			}
		}
		for _, g := range list(values.Fields["m_cannedStrings"]) {
			c.Canned = append(c.Canned, data.GUID(g))
		}
		for i, v := range list(values.Fields["m_values"]) {
			o := data.Obj(v)
			a := Action{Index: i, Name: data.GUID(o["m_displayName"]), ID: data.GUID(o["m_identifier"])}
			for _, p := range list(o[stuname.M_inputDefs]) {
				po := data.Obj(p)
				typ := data.GUID(po[stuname.M_defaultIdentifier])
				if data.Str(po["$"]) == EnumParam { // STUCGLogicParamEnum names its enum in m_enumIdentifier
					typ = data.GUID(po[stuname.M_enumIdentifier])
				}
				a.Params = append(a.Params, Param{Class: data.Str(po["$"]), Type: typ, Hidden: data.Int(po[stuname.M_hidden]) == 1})
			}
			c.Values = append(c.Values, a)
		}
	}
	// An extension adds effects to the enums of the effect actions: the editor's list holds them after the enum's own choices, by
	// the same value kind, with the asset as the value.
	if extensions, ok := store.Record(guidname.DataExtensionsAsset); ok {
		for _, e := range list(extensions.Fields["m_extensions"]) {
			o := data.Obj(e)
			c.Extensions = append(c.Extensions, Extension{ID: uint32(data.GUID(o["m_identifier"])), Name: data.GUID(o["m_displayName"])})
			for _, a := range list(o["m_assets"]) {
				ao := data.Obj(a)
				c.Members = append(c.Members, Member{ID: data.GUID(ao["m_asset"]), Enum: data.GUID(ao[stuname.M_enumIdentifier]), Name: data.GUID(ao["m_displayName"])})
			}
		}
	}
	return c, nil
}

// EnumParam is the parameter class of an enum (STUCGLogicParamEnum, 14 in 0x162).
const EnumParam = stuname.STUCGLogicParamEnum

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

func entries(v any) []Action {
	var out []Action
	for i, e := range list(v) {
		o := data.Obj(e)
		a := Action{Index: i, Name: data.GUID(o["m_displayName"]), ID: data.GUID(o["m_identifier"]), Graph: int(data.GUID(o["m_graph"]) & 0xFFFFFFFF)}
		for _, p := range list(o["m_params"]) {
			po := data.Obj(p)
			typ := data.GUID(po[stuname.M_defaultIdentifier])
			if data.Str(po["$"]) == EnumParam {
				typ = data.GUID(po[stuname.M_enumIdentifier])
			}
			a.Params = append(a.Params, Param{Class: data.Str(po["$"]), Type: typ, Hidden: data.Int(po[stuname.M_hidden]) == 1})
		}
		out = append(out, a)
	}
	return out
}

// ActionByGraph is the action whose graph is index; false for none.
func (c *Catalogue) ActionByGraph(index int) (Action, bool) {
	for _, a := range c.Actions {
		if a.Graph == index {
			return a, true
		}
	}
	return Action{}, false
}
