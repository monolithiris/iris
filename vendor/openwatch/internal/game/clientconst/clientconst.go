// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package clientconst is the version table of gameplay and simulation constants: timings, lags, margins, windows,
// thresholds, and flag words that are not carried directly in game asset files.
//
// They live in one data file, data/client_constants_174.json, read once here, and callers request a value by its
// symbolic name (t.Seconds("entities.dead")) rather than hardcoding literals. Each entry declares its value, unit,
// and an optional short behavioral note.
package clientconst

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"

	shipped "openwatch/data"
)

// File is the data file of the table; a new game version names its own.
const File = "client_constants_174.json"

// The units of an entry.
const (
	UnitSeconds      = "s"
	UnitMilliseconds = "ms"
	UnitTicks        = "ticks" // command frames (world.TickSeconds each)
	UnitMetres       = "m"
	UnitSpeed        = "m/s"
	UnitAcceleration = "m/s2"
	UnitRate         = "1/s" // a rate per second
	UnitRadians      = "rad"
	UnitDegrees      = "deg"
	UnitRatio        = "ratio" // a scale, a share, a cosine or another number without dimension
	UnitCount        = "count"
	UnitWord         = "word" // a bit word: flags, categories, kind bits
	UnitFlag         = "flag" // 0 or 1
)

var units = map[string]bool{
	UnitSeconds: true, UnitMilliseconds: true, UnitTicks: true, UnitMetres: true, UnitSpeed: true,
	UnitAcceleration: true, UnitRate: true, UnitRadians: true, UnitDegrees: true, UnitRatio: true,
	UnitCount: true, UnitWord: true, UnitFlag: true,
}

// integral are the units whose values are whole numbers.
var integral = map[string]bool{UnitMilliseconds: true, UnitCount: true, UnitWord: true, UnitFlag: true}

// Entry is one number of the table.
type Entry struct {
	// Value is the number in Go's syntax ("0.016", "-1", "0x80000C").
	Value string `json:"value"`
	Unit  string `json:"unit"`
	// Note is an optional short behavioral description of the constant.
	Note string `json:"note,omitempty"`

	number float64
	word   uint64
}

// Number is the entry's value as a float.
func (e Entry) Number() float64 { return e.number }

// Table is the parsed file.
type Table struct {
	Note      string           `json:"note,omitempty"`
	Constants map[string]Entry `json:"constants"`
}

// Parse reads a table's JSON and validates its entries: known units, numeric values
// (whole numbers for integral units, 0 or 1 for flags).
func Parse(raw []byte) (*Table, error) {
	var t Table
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("clientconst: %w", err)
	}
	if len(t.Constants) == 0 {
		return nil, fmt.Errorf("clientconst: no constants")
	}
	for name, e := range t.Constants {
		if !units[e.Unit] {
			return nil, fmt.Errorf("clientconst: %s has the unit %q", name, e.Unit)
		}
		if w, err := strconv.ParseUint(e.Value, 0, 64); err == nil {
			e.word, e.number = w, float64(w)
		} else if f, err := strconv.ParseFloat(e.Value, 64); err == nil && e.Unit != UnitWord {
			e.number = f
		} else {
			return nil, fmt.Errorf("clientconst: %s: the value %q is no %s", name, e.Value, e.Unit)
		}
		if integral[e.Unit] && e.number != math.Trunc(e.number) {
			return nil, fmt.Errorf("clientconst: %s: %s is no whole number of %s", name, e.Value, e.Unit)
		}
		if e.Unit == UnitFlag && e.number != 0 && e.number != 1 {
			return nil, fmt.Errorf("clientconst: %s: a flag is 0 or 1, not %s", name, e.Value)
		}
		t.Constants[name] = e
	}
	return &t, nil
}

// Load reads the table from a data folder.
func Load(dataDir string) (*Table, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, File))
	if err != nil {
		return nil, err
	}
	return Parse(raw)
}

var (
	once    sync.Once
	builtin *Table
)

// Default is the table the build ships (data/client_constants_174.json), read once. A table that does not parse is a broken
// build and stops the program.
func Default() *Table {
	once.Do(func() {
		t, err := Parse(shipped.ClientConstants)
		if err != nil {
			panic(err)
		}
		builtin = t
	})
	return builtin
}

// Entry is the entry of a name; false when the table has none.
func (t *Table) Entry(name string) (Entry, bool) {
	e, ok := t.Constants[name]
	return e, ok
}

// of is the entry of a name in one of the units; a name the table does not have, or one in another unit, is a broken build and
// panics.
func (t *Table) of(name string, unit ...string) Entry {
	e, ok := t.Constants[name]
	if !ok {
		panic("clientconst: no constant " + name)
	}
	for _, u := range unit {
		if e.Unit == u {
			return e
		}
	}
	panic(fmt.Sprintf("clientconst: %s is in %s, not in %v", name, e.Unit, unit))
}

// Seconds is a time in seconds.
func (t *Table) Seconds(name string) float64 { return t.of(name, UnitSeconds).number }

// Milliseconds is a time in whole milliseconds.
func (t *Table) Milliseconds(name string) int { return int(t.of(name, UnitMilliseconds).number) }

// Ticks is a whole number of ticks (command frames); a fraction of a tick panics (Number reads one).
func (t *Table) Ticks(name string) int {
	e := t.of(name, UnitTicks)
	if e.number != math.Trunc(e.number) {
		panic("clientconst: " + name + " is no whole number of ticks")
	}
	return int(e.number)
}

// Metres is a length in metres.
func (t *Table) Metres(name string) float64 { return t.of(name, UnitMetres).number }

// Count is a whole number of things (rays, rounds, slices, records).
func (t *Table) Count(name string) int { return int(t.of(name, UnitCount).number) }

// Number is the value of a quantity in any unit but a word or a flag, as a float: a speed, an acceleration, an angle, a ratio,
// a fraction of a tick.
func (t *Table) Number(name string) float64 {
	return t.of(name, UnitSeconds, UnitMilliseconds, UnitTicks, UnitMetres, UnitSpeed, UnitAcceleration, UnitRate, UnitRadians,
		UnitDegrees, UnitRatio, UnitCount).number
}

// Word is a bit word.
func (t *Table) Word(name string) uint64 { return t.of(name, UnitWord).word }

// Flag is a flag.
func (t *Table) Flag(name string) bool { return t.of(name, UnitFlag).number != 0 }

// Names are the entry names in order.
func (t *Table) Names() []string {
	out := make([]string, 0, len(t.Constants))
	for name := range t.Constants {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// With is a copy of the table with one entry's value changed, checked as Parse checks it: what a test reads to see a
// consumer follow the table (a changed number changes the behaviour).
func (t *Table) With(name, value string) (*Table, error) {
	if _, ok := t.Constants[name]; !ok {
		return nil, fmt.Errorf("clientconst: no constant %s", name)
	}
	out := &Table{Note: t.Note, Constants: make(map[string]Entry, len(t.Constants))}
	for k, e := range t.Constants {
		out.Constants[k] = e
	}
	e := out.Constants[name]
	e.Value = value
	out.Constants[name] = e
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	return Parse(raw)
}
