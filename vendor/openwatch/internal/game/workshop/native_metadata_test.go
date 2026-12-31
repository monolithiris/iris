// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"testing"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
)

func TestNativeScriptJSONKeepsUnsignedBits(t *testing.T) {
	const identifier = uint64(math.MaxUint64 - 2)
	script := NativeScript{Tree: &Tree{Rules: []TreeRule{{
		Event:   TreeEvent{ID: identifier},
		Actions: []TreeElement{{Nodes: []TreeNode{{Value: identifier, Stream: []uint64{identifier}}}}},
	}}}}
	wire, err := json.Marshal(script)
	if err != nil {
		t.Fatal(err)
	}
	var got NativeScript
	if err := json.Unmarshal(wire, &got); err != nil {
		t.Fatal(err)
	}
	rule := got.Tree.Rules[0]
	node := rule.Actions[0].Nodes[0]
	if rule.Event.ID != identifier || node.Value != identifier || node.Stream[0] != identifier {
		t.Fatalf("round trip changed the identifier: %s", wire)
	}
}

func TestNativeScriptReadsDeclarationsByScopeAndSlot(t *testing.T) {
	name := func(kind uint64, field, value string) jamcodec.Message {
		return jamcodec.Message{"+0x1D0": kind, field: jamcodec.Message{"+0x0": value}}
	}
	rows := []jamcodec.Message{
		name(2, "+0x128", "SharedLabel"),
		name(3, "+0x128", ""),
		name(4, "+0x150", ""),
		name(2, "+0x128", ""),
		name(2, "+0x128", "NextGlobal"),
		name(3, "+0x128", "SharedLabel"),
		name(4, "+0x150", "NextSubroutine"),
	}
	got, err := NativeScriptFromParts(&Tree{}, rows)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.GlobalVars, map[int]string{0: "SharedLabel", 2: "NextGlobal"}) ||
		!reflect.DeepEqual(got.PlayerVars, map[int]string{1: "SharedLabel"}) ||
		!reflect.DeepEqual(got.Subroutines, map[int]string{1: "NextSubroutine"}) {
		t.Fatalf("incorrect declaration slots: %+v", got)
	}
}

func TestNativeScriptRejectsMetadataItCannotApply(t *testing.T) {
	for _, kind := range []uint64{1, 7} {
		row := jamcodec.Message{"+0x1D0": kind}
		if got, err := NativeScriptFromParts(&Tree{}, []jamcodec.Message{row}); got != nil || err == nil {
			t.Errorf("unsupported row kind %d returned %+v, %v", kind, got, err)
		}
	}
}

func TestNativeScriptReadsTypedWorkshopSettings(t *testing.T) {
	rows := []jamcodec.Message{
		nativeSettingRow("Hard Mode", 0, 1, nil),
		nativeSettingRow("Gravity", 2, 1.25, nil),
		nativeSettingRow("Difficulty", 3, 2, nil),
		nativeSettingRow("Hero", 5, 0, []any{uint64(2)}),
	}
	raw, err := os.ReadFile("../../../data/schemas_174.json")
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := jamcodec.Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]NativeWorkshopSetting{
		"Hard Mode":  {Kind: NativeWorkshopToggle, Number: 1},
		"Gravity":    {Kind: NativeWorkshopNumber, Number: 1.25},
		"Difficulty": {Kind: NativeWorkshopCombo, Number: 2},
		"Hero":       {Kind: NativeWorkshopHero, Hero: 2},
	}
	for _, route := range []struct{ group, message uint32 }{
		{jamgroups.CustomLaunch, 40806},
		{jamgroups.CustomPresets, 40905},
		{jamgroups.GameRequest, 24012},
	} {
		decoded := make([]jamcodec.Message, 0, len(rows))
		for _, row := range rows {
			wire, err := schemas.Encode(route.group, route.message, row)
			if err != nil {
				t.Fatal(err)
			}
			part, err := schemas.Decode(route.group, route.message, wire, true)
			if err != nil {
				t.Fatal(err)
			}
			decoded = append(decoded, part)
		}
		got, err := NativeScriptFromParts(&Tree{}, decoded)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Workshop, want) {
			t.Errorf("message %d settings = %+v, want %+v", route.message, got.Workshop, want)
		}
	}
}

func TestNativeScriptRejectsUnsupportedWorkshopSettings(t *testing.T) {
	for _, row := range []jamcodec.Message{
		nativeSettingRow("Unknown kind", 8, 1, nil),
		nativeSettingRow("Invalid combo", 3, 1.5, nil),
		nativeSettingRow("Multiple heroes", 5, 0, []any{uint64(2), uint64(3)}),
	} {
		if got, err := NativeScriptFromParts(&Tree{}, []jamcodec.Message{row}); got != nil || err == nil {
			t.Errorf("unsupported setting %v returned %+v, %v", row, got, err)
		}
	}
}

func nativeSettingRow(name string, kind int64, number float64, heroes []any) jamcodec.Message {
	return jamcodec.Message{"+0x1D0": uint64(5), "+0x178": jamcodec.Message{
		"+0x0": jamcodec.Message{"+0x0": number}, "+0xC": kind, "+0x10": heroes, "+0x28": name,
	}}
}
