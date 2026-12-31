// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package heroptions

import (
	"math"
	"path/filepath"
	"runtime"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

func dataDir(t *testing.T) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "data")
}

// Lúcio's three options in the game's table: backwards wall ride and hold for Crossfade off, wall jump on release on.
func TestLucioDefaults(t *testing.T) {
	table, err := Load(dataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]any{9473: false, 7766: false, 32856: true}
	got := table.Values(guidname.HeroLucio, nil)
	if len(got) != len(want) {
		t.Fatalf("Lúcio's options = %v, want %v", got, want)
	}
	for id, v := range want {
		if got[id] != v {
			t.Fatalf("Lúcio's #%d = %v, want %v", id, got[id], v)
		}
	}
}

// What the client sends wins; what it leaves out has its default (the client sends only the options that differ). A
// variable the client sends that is no option of the hero's is not set, nor is anything without a table.
func TestValues(t *testing.T) {
	table := &Table{Heroes: map[uint64]map[int]Option{guidname.HeroLucio: {
		9473: {}, 32856: {Default: 1}, 500: {Float: true, Default: 0.3},
	}}}
	got := table.Values(guidname.HeroLucio, map[int]uint64{9473: 1, 500: 0x3FE0000000000000, 777: 1, 0x253E: 9999})
	if len(got) != 3 || got[9473] != true || got[32856] != true || got[500] != 0.5 {
		t.Fatalf("values = %v", got)
	}
	// a float as the client sends it, a double of the float32 setting (Ashe's zoomed aim #16954 at 30%, recorded)
	if got, _ := table.Values(guidname.HeroLucio, map[int]uint64{500: 0x3FD3333320000000})[500].(float64); math.Abs(got-0.3) > 1e-6 {
		t.Fatalf("a sent float = %v, want 0.3", got)
	}
	if got := table.Values(guidname.HeroLucio, nil)[500]; got != float64(float32(0.3)) {
		t.Fatalf("a float's default = %v", got)
	}
	if got := table.Values(guidname.HeroReaper, map[int]uint64{9473: 1}); len(got) != 0 {
		t.Fatalf("another hero took Lúcio's option: %v", got)
	}
	if got := (*Table)(nil).Values(guidname.HeroLucio, map[int]uint64{9473: 0}); len(got) != 0 {
		t.Fatalf("no table: %v", got)
	}
}

// The two options every hero has that the client sends (hero 0): Allied Health Bars has no default (the graphs read no
// value), Show Friendly Outlines "Default" (0x6BAC). A choice the client sends is the identifier; one that is none of the
// option's choices is not taken.
func TestCommonOptions(t *testing.T) {
	table, err := Load(dataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	const healthBars, outlines = 8336, 27568
	got := table.Values(Common, nil)
	if len(got) != 2 || got[healthBars] != nil || got[outlines] != (expr.Asset{GUID: 0x0D80000000006BAC}) {
		t.Fatalf("defaults = %v", got)
	}
	got = table.Values(Common, map[int]uint64{healthBars: 0x0D80000000002092, outlines: 0x0D80000000006BAF})
	if got[healthBars] != (expr.Asset{GUID: 0x0D80000000002092}) || got[outlines] != (expr.Asset{GUID: 0x0D80000000006BAF}) {
		t.Fatalf("sent Always and Always = %v", got)
	}
	got = table.Values(Common, map[int]uint64{healthBars: 0x0D80000000009999, outlines: 1})
	if got[healthBars] != nil || got[outlines] != (expr.Asset{GUID: 0x0D80000000006BAC}) {
		t.Fatalf("choices that are none of the option's = %v", got)
	}
}

func TestValuesRejectsNonFiniteFloats(t *testing.T) {
	table := &Table{Heroes: map[uint64]map[int]Option{guidname.HeroLucio: {
		500: {Float: true, Default: 0.3},
	}}}
	wantDefault := float64(float32(0.3))
	for name, bits := range map[string]uint64{
		"NaN":  math.Float64bits(math.NaN()),
		"+Inf": math.Float64bits(math.Inf(1)),
		"-Inf": math.Float64bits(math.Inf(-1)),
	} {
		got := table.Values(guidname.HeroLucio, map[int]uint64{500: bits})[500]
		if got != wantDefault {
			t.Fatalf("%s float accepted: got %v, want default %v", name, got, wantDefault)
		}
	}
}
