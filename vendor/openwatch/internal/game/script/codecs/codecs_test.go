// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package codecs_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/scripttest"
)

type rawTable struct {
	Classes map[string]struct {
		Name        string          `json:"name"`
		STEC        bool            `json:"stec"`
		Placeholder bool            `json:"placeholder"`
		Codec       string          `json:"codec"`
		Layout      json.RawMessage `json:"layout"`
	} `json:"classes"`
}

func loadRaw(t *testing.T) rawTable {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(scripttest.FindData(t), codecs.File))
	if err != nil {
		t.Fatal(err)
	}
	var table rawTable
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	return table
}

func layoutOf(t *testing.T, raw rawTable, hash string) any {
	t.Helper()
	var generic any
	if err := json.Unmarshal(raw.Classes[hash].Layout, &generic); err != nil {
		t.Fatal(err)
	}
	return generic
}

// Catches: a state payload laid out differently from its expected wire schema or placeholder classification.
func TestClassesAndLayoutsParseCleanly(t *testing.T) {
	t.Parallel()
	raw := loadRaw(t)

	frames := raw.Classes["D74D4F47"]
	if frames.Placeholder {
		t.Errorf("D74D4F47 should not be a placeholder")
	}
	var wantFrames any
	_ = json.Unmarshal([]byte(`[{"op": "bits", "n": 32, "f": "target", "block": "3D70B9F1"}]`), &wantFrames)
	if !reflect.DeepEqual(layoutOf(t, raw, "D74D4F47"), wantFrames) {
		t.Errorf("frames layout %v", layoutOf(t, raw, "D74D4F47"))
	}

	effect := raw.Classes["691BFA55"]
	if !effect.STEC || effect.Placeholder {
		t.Errorf("effect %+v", effect)
	}
	var wantEffect any
	_ = json.Unmarshal([]byte(`[{"op": "bits", "n": 2, "f": "counter"}]`), &wantEffect)
	if !reflect.DeepEqual(layoutOf(t, raw, "691BFA55"), wantEffect) {
		t.Errorf("effect layout %v", layoutOf(t, raw, "691BFA55"))
	}

	pulser := layoutOf(t, raw, "B9898052").([]any) // ClientOnlyPulser
	if len(pulser) != 2 || pulser[0].(map[string]any)["n"] != float64(1) || pulser[1].(map[string]any)["n"] != float64(8) {
		t.Errorf("pulser layout %v", pulser)
	}

	var wantFlags any
	_ = json.Unmarshal([]byte(`{"op": "bits", "n": 8, "f": "flags", "block": "7EEFB57A"}`), &wantFlags)
	if !reflect.DeepEqual(layoutOf(t, raw, "C38B92B4").([]any)[0], wantFlags) {
		t.Errorf("flags layout %v", layoutOf(t, raw, "C38B92B4"))
	}

	if raw.Classes["594C2D80"].Codec != "stack" {
		t.Error("594C2D80 is not a stack")
	}
	if got := layoutOf(t, raw, "9D7BF987"); !reflect.DeepEqual(got, []any{}) { // ClientOnlySharedVars: empty payload
		t.Errorf("ClientOnlySharedVars layout %v", got)
	}

	tab, err := codecs.Load(scripttest.FindData(t))
	if err != nil {
		t.Fatal(err)
	}
	if !tab.Placeholder("STUStatescriptStatePet") {
		t.Error("STUStatescriptStatePet should be marked placeholder")
	}
	if tab.Placeholder(frames.Name) {
		t.Errorf("%s should not be marked placeholder", frames.Name)
	}
	if !tab.IsSTEC(effect.Name) {
		t.Errorf("%s should be marked STEC", effect.Name)
	}
}
