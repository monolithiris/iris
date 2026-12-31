// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package graphmap turns decoded STU assets into the records the statescript runtime reads: a graph's nodes with the
// plugs and links between them, the entity definitions that name graphs, the status and mode records. The form is the
// one internal/game/script/graph reads (graph.Parse documents it). Before the runtime took its data from the install, the result was
// compared with the data file shipped at that time: every graph and entity in both was equal, but for fields that file did not have
// (an entity's model, the rulesets, the modes), the sign of zeros, and the name of one body.
//
// The result is kept by internal/game/gamedata in a cache file named by the install's build, gamedata.DecoderVersion and its inputs.
// A change to what Collect writes, made here or in stu, stu/schema or casc, raises gamedata.DecoderVersion in the same commit: without
// that the old cache is read on and nothing fails.
//
// Roster gives the playable heroes. Collect follows the references from the game's records: the graphs of the bodies, the status
// records and the modes; the entities the maps place for the server, the tagged ones with place, tags and spawn teams, and with the
// boxes of the area they name, if they do (areas.go); and everything those name in turn. HeroControls adds the settings the hero
// graphs read, Comms the communication data (comms.go, voices.go), and Result.JSON writes it all. A definition's record has the
// clips its aliases play and the poses of the bones its collision hangs on (clips.go), for the hulls of doors.
//
// What the install does not store is left out, with all that is reached through it alone; docs/KNOWN-GAPS.md lists the gaps of
// build 104319 under gap-graph-install.
package graphmap

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"

	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/schema"
)

// Object is a generic record: "$" names its class, the other keys are its fields.
type Object = map[string]any

// Mapper converts instances of one registry.
type Mapper struct {
	reg *schema.Registry
	// Maps writes a hash map field's entries ({"$": "map", "entries": [{"key", "value"}]}): 's record; the data files keep
	// the bare {"$": "map"}. An AI difficulty profile (0AE, STUAITuning m_valMap) holds all its values in one.
	Maps bool
}

// NewMapper is a mapper over a registry.
func NewMapper(reg *schema.Registry) *Mapper { return &Mapper{reg: reg} }

// guidText is the text of a GUID as the data files write it: "0x" and 16 upper-case hex digits.
func guidText(g uint64) string { return fmt.Sprintf("0x%016X", g) }

// Float32 is the decimal a 32-bit float is written with: the shortest that reads back as the same float, as a double.
func float32Value(f float32) any {
	if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
		return nil
	}
	v, err := strconv.ParseFloat(strconv.FormatFloat(float64(f), 'g', -1, 32), 64)
	if err != nil {
		return nil
	}
	return v
}

func float64Value(f float64) any {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return f
}

// structObject is a value type in the generic form.
func structObject(s stu.Struct) any {
	f := func(i int) any { return float32Value(math.Float32frombits(binary.LittleEndian.Uint32(s.Raw[4*i:]))) }
	need := func(n int) bool { return len(s.Raw) >= n }
	obj := Object{"$": s.Type}
	switch s.Type {
	case "teVec2":
		if need(8) {
			obj["X"], obj["Y"] = f(0), f(1)
		}
	case "teVec3":
		if need(12) {
			obj["X"], obj["Y"], obj["Z"] = f(0), f(1), f(2)
		}
	case "teVec3A":
		if need(16) {
			obj["X"], obj["Y"], obj["Z"], obj["A"] = f(0), f(1), f(2), f(3)
		}
	case "teVec4", "teQuat":
		if need(16) {
			obj["X"], obj["Y"], obj["Z"], obj["W"] = f(0), f(1), f(2), f(3)
		}
	case "teColorRGB":
		if need(12) {
			obj["R"], obj["G"], obj["B"] = f(0), f(1), f(2)
		}
	case "teColorRGBA":
		if need(16) {
			obj["R"], obj["G"], obj["B"], obj["A"] = f(0), f(1), f(2), f(3)
		}
	case "teUUID":
		obj["Value"] = hex.EncodeToString(s.Raw)
	case "teEntityID":
		if need(4) {
			obj["Value"] = uint64(binary.LittleEndian.Uint32(s.Raw))
		}
	case "teStructuredDataDateAndTime":
		if need(8) {
			obj["Value"] = binary.LittleEndian.Uint64(s.Raw)
		}
	case "DBID":
		obj["Value"] = hex.EncodeToString(s.Raw)
	case "teMtx43A":
		if need(64) {
			for i := range 16 {
				obj[fmt.Sprintf("M%02d", i+1)] = f(i)
			}
		}
	default:
		obj["Raw"] = hex.EncodeToString(s.Raw)
	}
	return obj
}

// zeroStruct is a value type field the asset does not hold: its zero value.
func zeroStruct(t string) any {
	n := map[string]int{"teVec2": 8, "teVec3": 12, "teColorRGB": 12, "teVec3A": 16, "teVec4": 16, "teColorRGBA": 16,
		"teQuat": 16, "teUUID": 16, "DBID": 16, "teEntityID": 4, "teStructuredDataDateAndTime": 8, "teMtx43A": 64}[t]
	if n == 0 {
		return nil
	}
	return structObject(stu.Struct{Type: t, Raw: make([]byte, n)})
}

// scalar is a primitive in the generic form.
func scalar(v any) any {
	switch x := v.(type) {
	case float32:
		return float32Value(x)
	case float64:
		return float64Value(x)
	}
	return v
}

// StoredType is the GUID type, as stored in bits 48 to 59, of a file type (0x01B, 0x0A5, ...): the twelve bits of
// the file type minus one in reverse order.
func StoredType(fileType uint16) uint64 {
	n := uint64(fileType - 1)
	var r uint64
	for range 12 {
		r = r<<1 | n&1
		n >>= 1
	}
	return r
}

func toFloat(v any, def float64) float64 {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case uint64:
		return float64(x)
	case int:
		return float64(x)
	case float64:
		return x
	}
	return def
}

// number is a numeric field, def when it is none.
func (v *view) number(inst *stu.Instance, name string, def float64) float64 {
	return toFloat(v.fieldValue(inst, name), def)
}

// ref is the GUID an asset reference field names, 0 for none.
func (v *view) ref(inst *stu.Instance, name string) uint64 {
	if r, ok := v.field(inst, name).(stu.AssetRef); ok {
		return r.GUID
	}
	return 0
}
