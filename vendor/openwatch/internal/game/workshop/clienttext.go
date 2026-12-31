// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/statescript"
)

// customString is the value whose text each client formats itself.
const customString = "Custom String"

// customStringInputs is Custom String's input count in the catalogue (the text and {0} {1} {2}).
const customStringInputs = 4

// argValue is an action parameter as the call's graph takes it in 0x4933: its value, and a Custom String as a text the
// clients format themselves (customText).
func argValue(v Value, ev Event) expr.Value {
	if o, ok := v.(evalOnce); ok {
		v = o.arg
	}
	if c, ok := v.(call); ok && c.op == customString && ev.X != nil && ev.X.customString != 0 {
		return customText(c, ev)
	}
	return v.Eval(ev)
}

// customText is a Custom String as stock sends it: the value map the client resolves (graph 0x1B4A's Custom String formats
// input 0 with inputs 1..3, each through STUConfigVarGetCGLogicStringFromValue), so every client writes a hero,
// map, mode, button, team, bool or player in its own language. The server evaluates each input once: the text as it is, a
// nested Custom String as its own map, any other input as the value Number over it (Null stays the null entity, which the
// client writes "0"). Text is the server's own text of the same inputs (formatString). A map with an input that
// has no wire form (ValueSendable) goes as the value Number over that text, the form before the map was sent.
func customText(c call, ev Event) *expr.ClientText {
	vals := make([]expr.Value, max(len(c.args), c.minArgs))
	inputs := make(expr.Array, customStringInputs)
	for i, a := range c.args {
		if t := nestedText(a, ev); i > 0 && t != nil {
			vals[i] = t.Text
			if i < len(inputs) {
				inputs[i] = t.Value
			}
			continue
		}
		vals[i] = a.Eval(ev)
		if i >= len(inputs) || vals[i] == nil {
			continue
		}
		if i == 0 {
			inputs[i] = vals[i]
		} else {
			inputs[i] = statescript.NumberMap(clientRecord(a, vals[i], ev))
		}
	}
	text, _ := c.f(ev, vals).(string)
	m := statescript.ValueMap(ev.X.customString, inputs)
	if !statescript.ValueSendable(m) {
		// An input with no wire form would leave the whole text out of the frame: send the server's text instead.
		m = statescript.NumberMap(text)
	}
	return &expr.ClientText{Text: text, Value: m}
}

// nestedText is a Custom String input that is itself a Custom String, its own map: the call, an Evaluate Once over it on the
// action's first run, or that Evaluate Once frozen (freezeIn); nil for any other input.
func nestedText(a Value, ev Event) *expr.ClientText {
	if o, ok := a.(evalOnce); ok {
		a = o.arg
	}
	switch n := a.(type) {
	case call:
		if n.op == customString {
			return customText(n, ev)
		}
	case frozenText:
		return n.t
	}
	return nil
}

// clientRecord is a Custom String input as the client formats it: Current Map and Current Game Mode as the match's map (002)
// and mode (0C5) records, not the server's English names (values.go), and a map header (a native Map literal, Current Map's
// native form) as its map, also under an Evaluate Once. Anything else stays as it is.
func clientRecord(a Value, v expr.Value, ev Event) expr.Value {
	if o, ok := a.(evalOnce); ok {
		a = o.arg
	}
	if c, ok := a.(call); ok && (c.op == "Current Map" || c.op == "Current Game Mode") {
		m, ok := ev.Match.(interface{ MapAndMode() (uint64, uint64) })
		if !ok {
			return v
		}
		mapGUID, modeGUID := m.MapAndMode()
		if c.op == "Current Game Mode" {
			if modeGUID == 0 {
				return v
			}
			return expr.Asset{GUID: modeGUID}
		}
		if mapGUID == 0 {
			return v
		}
		v = expr.Asset{GUID: mapGUID}
	}
	if x, ok := v.(expr.Asset); ok && x.GUID != 0 && x.GUID&0xFFF0000000000000 == guidname.TypeMapHeader {
		// STUConfigVarGetCGLogicStringFromValue writes a map only by its 002 identifier, resolving it to its 09F header
		// to read its name text; a header identifier falls to its default text.
		return expr.Asset{GUID: guidname.TypeMap | x.GUID&0xFFFFFFFF}
	}
	return v
}
