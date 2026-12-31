// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import "openwatch/internal/jamcodec"

// The GameSetup is the 312-byte struct the custom game lobby (24009/24010) and the match's 20300 carry: 20300 +0x80 is the
// 1064-byte game struct, its +0x000 the 632-byte block and that block's +0x000 the GameSetup (schema C77F6403, MEASURED from
// data/game_schemas_174.json). The GameSetup's +0x00 is the 168-byte rule tree (rules array of 0x78-byte rules, each with
// conditions +0x00, actions +0x18, event +0x30, disabled +0x48, name +0x50, the layout fills) and +0x110 the compact
// text the client parses into that tree (called from when the text's length differs from its
// cached copy). So the setup sits inside the game struct: no field of InstanceMessage (+0x78 kind, +0x80 game struct) moves.

// Setup is the tree as the GameSetup's Workshop fields: the rule tree at +0x00 and its compact text at +0x110.
func (t *Tree) Setup() jamcodec.Message {
	rules := make([]any, len(t.Rules))
	for i, r := range t.Rules {
		rules[i] = jamcodec.Message{
			"+0x0":  elements(r.Conditions, true),
			"+0x18": elements(r.Actions, false),
			"+0x30": jamcodec.Message{"+0x0": r.Event.ID, "+0x8": r.Event.Event, "+0xC": r.Event.Team, "+0x10": r.Event.Player},
			"+0x48": r.Disabled,
			"+0x50": r.Name,
		}
	}
	tree := jamcodec.Message{"+0x0": rules}
	if len(t.Extensions) > 0 {
		ids := make([]any, len(t.Extensions))
		for i, id := range t.Extensions {
			ids[i] = uint64(id)
		}
		tree["+0x48"] = ids
	}
	return jamcodec.Message{"+0x0": tree, "+0x110": t.Compact()}
}

func elements(es []TreeElement, conditions bool) []any {
	out := make([]any, len(es))
	for i, e := range es {
		nodes := make([]any, len(e.Nodes))
		for j, n := range e.Nodes {
			stream := make([]any, len(n.Stream))
			for k, v := range n.Stream {
				stream[k] = v
			}
			strs := make([]any, len(n.Strings))
			for k, s := range n.Strings {
				strs[k] = s
			}
			nodes[j] = jamcodec.Message{"+0x0": n.Value, "+0x8": stream, "+0x20": n.A, "+0x24": n.ValueIndex,
				"+0x28": n.F28, "+0x29": n.F29, "+0x30": strs}
		}
		m := jamcodec.Message{"+0x0": nodes, "+0x18": e.Index, "+0x1C": e.Disabled, "+0x20": e.Comment}
		if conditions && e.LegacyConditionFlag != nil {
			m["+0x1C"], m["+0x1D"] = *e.LegacyConditionFlag, e.Disabled
		}
		out[i] = m
	}
	return out
}

// SetupTree reads the rule tree back from a GameSetup message: the client's view of it (the tree parsed from +0x110),
// with the fields the text does not carry (the rules' disabled and name, the extensions) taken from the
// +0x00 tree.
func SetupTree(gs jamcodec.Message) (*Tree, error) {
	t, err := ParseCompact(jamcodec.StringAt(gs, "+0x110"))
	if err != nil {
		return nil, err
	}
	rules := jamcodec.ListAt(jamcodec.MessageAt(gs, "+0x0"), "+0x0")
	for i := range t.Rules {
		if i < len(rules) {
			if r, ok := rules[i].(jamcodec.Message); ok {
				t.Rules[i].Disabled = jamcodec.BoolAt(r, "+0x48")
				t.Rules[i].Name = jamcodec.StringAt(r, "+0x50")
			}
		}
	}
	for _, raw := range jamcodec.ListAt(jamcodec.MessageAt(gs, "+0x0"), "+0x48") {
		if id, ok := jamcodec.Uint(raw); ok {
			t.Extensions = append(t.Extensions, uint32(id))
		}
	}
	return t, nil
}
