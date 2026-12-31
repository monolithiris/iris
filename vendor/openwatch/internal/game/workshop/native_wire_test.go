// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/workshop"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
)

func TestDecodeNativeRulesReadsTheJAMRule(t *testing.T) {
	sch := nativeWireSchemas(t, "schemas_174.json")
	want := workshop.TreeRule{
		Name:     "Regla — 動作",
		Disabled: true,
		Event:    workshop.TreeEvent{ID: math.MaxUint64, Event: 1, Team: 0, Player: -1},
		Actions: []workshop.TreeElement{{Index: 81, Disabled: true, Comment: "Acción", Nodes: []workshop.TreeNode{{
			Value: math.MaxUint64 - 2, Stream: []uint64{11, 0, 6, 0x43160000, math.MaxUint64 - 1},
			A: -1, ValueIndex: 0x5C14, F28: true, F29: false, Strings: []string{"¡Hola {0}!", "世界"},
		}}}},
	}
	for _, route := range []struct {
		crc, id uint32
	}{{jamgroups.CustomLaunch, 40806}, {jamgroups.CustomPresets, 40905}} {
		part := nativeWireRule(0, want.Name)
		part["+0x1D1"] = true
		rule := part["+0x78"].(jamcodec.Message)
		rule["+0x48"] = true
		rule["+0x30"].(jamcodec.Message)["+0x0"] = uint64(math.MaxUint64)
		rule["+0x0"] = []any{jamcodec.Message{"+0x0": []any{}, "+0x18": int64(0), "+0x1C": false, "+0x1D": true, "+0x20": "Condición"}}
		rule["+0x18"] = []any{jamcodec.Message{
			"+0x18": int64(81), "+0x1C": true, "+0x20": "Acción",
			"+0x0": []any{jamcodec.Message{
				"+0x0": uint64(math.MaxUint64 - 2), "+0x8": []any{uint64(11), uint64(0), uint64(6), uint64(0x43160000), uint64(math.MaxUint64 - 1)},
				"+0x20": int64(-1), "+0x24": int64(0x5C14), "+0x28": true, "+0x29": false, "+0x30": []any{"¡Hola {0}!", "世界"},
			}},
		}}
		body, err := sch.Encode(route.crc, route.id, part)
		if err != nil {
			t.Fatal(err)
		}
		part, err = sch.Decode(route.crc, route.id, body, true)
		if err != nil {
			t.Fatal(err)
		}
		tree, err := workshop.DecodeNativeRules([]jamcodec.Message{part})
		if err != nil {
			t.Fatalf("message %d: %v", route.id, err)
		}
		if tree.Version != 4 || len(tree.Rules) != 1 {
			t.Fatalf("message %d: tree = %#v, want v4 with one rule", route.id, tree)
		}
		got := tree.Rules[0]
		if len(got.Conditions) != 1 || got.Conditions[0].Index != 0 || !got.Conditions[0].Disabled || got.Conditions[0].Comment != "Condición" {
			t.Errorf("message %d: conditions = %#v, want a disabled condition with its original index and comment", route.id, got.Conditions)
		}
		got.Conditions = nil
		if !reflect.DeepEqual(got, want) {
			t.Errorf("message %d: rule = %#v, want %#v", route.id, got, want)
		}
	}
}

func TestDecodeNativeRulesKeepsArrivalOrderAcrossAuxiliaryParts(t *testing.T) {
	parts := []jamcodec.Message{
		nativeWireRule(9, "First"),
		{"+0x1D0": uint64(6), "+0x1C8": uint64(2), "+0x1D1": true},
		nativeWireRule(9, "Second"),
		nativeWireRule(0, "Third"),
	}
	parts[3]["+0x1D1"] = false
	tree, err := workshop.DecodeNativeRules(parts)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(tree.Rules))
	for i, rule := range tree.Rules {
		names[i] = rule.Name
	}
	if !reflect.DeepEqual(names, []string{"First", "Second", "Third"}) {
		t.Fatalf("rule order = %q", names)
	}
}

func TestDecodeNativeRulesAcceptsMetadataWithoutRules(t *testing.T) {
	tree, err := workshop.DecodeNativeRules([]jamcodec.Message{{"+0x1D0": uint64(6), "+0x1C8": uint64(0), "+0x1D1": false}})
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Rules) != 0 {
		t.Errorf("metadata-only batch produced rules: %#v", tree.Rules)
	}
}

func TestDecodeNativeRulesRejectsAnInvalidBatch(t *testing.T) {
	terminated := nativeWireRule(0, "Early terminator")
	terminated["+0x1D1"] = false
	for name, parts := range map[string][]jamcodec.Message{
		"empty": nil,

		"parts after the end": {terminated, nativeWireRule(0, "Trailing")},
		"too many parts":      slices.Repeat([]jamcodec.Message{nativeWireRule(0, "Rule")}, 2049),
	} {
		t.Run(name, func(t *testing.T) {
			if tree, err := workshop.DecodeNativeRules(parts); err == nil || tree != nil {
				t.Fatalf("invalid batch produced a tree: %#v, %v", tree, err)
			}
		})
	}
}

func TestDecodeNativeRulesRejectsMalformedFields(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(jamcodec.Message)
	}{
		{"missing rule", func(part jamcodec.Message) { delete(part, "+0x78") }},
		{"missing kind", func(part jamcodec.Message) { delete(part, "+0x1D0") }},
		{"unknown kind", func(part jamcodec.Message) { part["+0x1D0"] = uint64(7) }},
		{"non-bool continuation", func(part jamcodec.Message) { part["+0x1D1"] = uint64(1) }},
		{"non-list conditions", func(part jamcodec.Message) { part["+0x78"].(jamcodec.Message)["+0x0"] = "invalid" }},
		{"overlong name", func(part jamcodec.Message) {
			part["+0x78"].(jamcodec.Message)["+0x50"] = strings.Repeat("x", (1<<20)+1)
		}},
		{"event outside i32", func(part jamcodec.Message) {
			part["+0x78"].(jamcodec.Message)["+0x30"].(jamcodec.Message)["+0x10"] = int64(math.MinInt32) - 1
		}},
		{"lossy event ID", func(part jamcodec.Message) {
			part["+0x78"].(jamcodec.Message)["+0x30"].(jamcodec.Message)["+0x0"] = float64(1)
		}},
		{"negative stream word", func(part jamcodec.Message) {
			part["+0x78"].(jamcodec.Message)["+0x18"] = []any{jamcodec.Message{
				"+0x18": int64(81), "+0x1C": false, "+0x20": "",
				"+0x0": []any{jamcodec.Message{
					"+0x0": uint64(0), "+0x8": []any{int64(-1)}, "+0x20": int64(0), "+0x24": int64(0),
					"+0x28": false, "+0x29": false, "+0x30": []any{},
				}},
			}}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			part := nativeWireRule(0, "Name")
			test.mutate(part)
			if tree, err := workshop.DecodeNativeRules([]jamcodec.Message{part}); err == nil || tree != nil {
				t.Fatalf("malformed fields produced a tree: %#v, %v", tree, err)
			}
		})
	}
}

func TestNativeConditionFlagsTravelIn20300(t *testing.T) {
	part := nativeWireRule(0, "Test")
	part["+0x78"].(jamcodec.Message)["+0x0"] = []any{
		jamcodec.Message{"+0x0": []any{}, "+0x18": int64(0), "+0x1C": false, "+0x1D": true, "+0x20": ""},
		jamcodec.Message{"+0x0": []any{}, "+0x18": int64(0), "+0x1C": true, "+0x1D": false, "+0x20": ""},
	}
	tree, err := workshop.DecodeNativeRules([]jamcodec.Message{part})
	if err != nil {
		t.Fatal(err)
	}
	sch := nativeWireSchemas(t, "game_schemas_174.json")
	const crc, id = 0xC77F6403, 20300
	wire, err := sch.Encode(crc, id, jamcodec.Message{
		"+0x80": jamcodec.Message{"+0x0": jamcodec.Message{"+0x0": tree.Setup()}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := sch.Decode(crc, id, wire, true)
	if err != nil {
		t.Fatal(err)
	}
	setup := jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(got, "+0x80"), "+0x0"), "+0x0")
	rules := jamcodec.ListAt(jamcodec.MessageAt(setup, "+0x0"), "+0x0")
	conditions := jamcodec.ListAt(rules[0].(jamcodec.Message), "+0x0")
	for i, want := range [][2]bool{{false, true}, {true, false}} {
		c := conditions[i].(jamcodec.Message)
		flags := [2]bool{jamcodec.BoolAt(c, "+0x1C"), jamcodec.BoolAt(c, "+0x1D")}
		if flags != want {
			t.Errorf("condition %d flags = %v, want %v", i, flags, want)
		}
	}
	compact, err := workshop.SetupTree(setup)
	if err != nil {
		t.Fatal(err)
	}
	if conditions := compact.Rules[0].Conditions; !conditions[0].Disabled || conditions[1].Disabled {
		t.Errorf("compact condition flags = %#v, want disabled and enabled", conditions)
	}
}

func nativeWireSchemas(t *testing.T, name string) *jamcodec.Schemas {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "data", name))
	if err != nil {
		t.Fatal(err)
	}
	sch, err := jamcodec.Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	return sch
}

func nativeWireRule(auxiliary uint64, name string) jamcodec.Message {
	return jamcodec.Message{
		"+0x78": jamcodec.Message{
			"+0x0": []any{}, "+0x18": []any{}, "+0x48": false, "+0x50": name,
			"+0x30": jamcodec.Message{"+0x0": uint64(0), "+0x8": int64(1), "+0xC": int64(0), "+0x10": int64(-1)},
		},
		"+0x1C8": auxiliary, "+0x1D0": uint64(0), "+0x1D1": true,
	}
}
