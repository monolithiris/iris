// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package data reads the generic JSON form of the graph data, which is made from the player's install (with the config vars
// inside it) as plain values: a field is nil, a bool, a number (json.Number, so integers stay
// exact), a string, a list or an object.
package data

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// Object is a JSON object of the graph data.
type Object = map[string]any

// List is a JSON array of the graph data.
type List = []any

// Decode reads JSON with numbers kept as json.Number.
func Decode(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return dec.Decode(v)
}

// IsInt reports whether the value is a JSON number written without a fraction or exponent.
func IsInt(v any) bool {
	n, ok := v.(json.Number)
	return ok && !strings.ContainsAny(string(n), ".eE")
}

// Int is Python's int(v or 0) of a field: numbers truncate, bools count 0/1, anything else is 0.
func Int(v any) int {
	switch x := v.(type) {
	case json.Number:
		if i, ok := plainDecimal(string(x)); ok {
			return i
		}
		if i, err := strconv.ParseInt(string(x), 10, 64); err == nil {
			return int(i)
		}
		f, _ := strconv.ParseFloat(string(x), 64)
		return int(f)
	case bool:
		if x {
			return 1
		}
	case int:
		return x
	case float64:
		return int(x)
	}
	return 0
}

// plainDecimal is the value of a number that is only digits, with a minus sign or not, and too short to overflow: nearly every number
// of the graphs (an expression's opcodes are read at each of its runs). false for anything else, which strconv decides.
func plainDecimal(s string) (int, bool) {
	digits := s
	if digits != "" && digits[0] == '-' {
		digits = digits[1:]
	}
	if digits == "" || len(digits) > 18 {
		return 0, false
	}
	n := 0
	for i := 0; i < len(digits); i++ {
		c := digits[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	if len(digits) != len(s) {
		n = -n
	}
	return n, true
}

// Float is Python's float(v or 0.0) of a field.
func Float(v any) float64 {
	switch x := v.(type) {
	case json.Number:
		if i, ok := plainDecimal(string(x)); ok && (i != 0 || x[0] != '-') { // "-0" parses to -0.0
			return float64(i) // rounded to nearest even, as ParseFloat rounds
		}
		f, _ := strconv.ParseFloat(string(x), 64)
		return f
	case bool:
		if x {
			return 1
		}
	case int:
		return float64(x)
	case float64:
		return x
	}
	return 0
}

// Truthy is Python's bool(v) of a field.
func Truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case json.Number:
		if i, ok := plainDecimal(string(x)); ok {
			return i != 0
		}
		f, _ := strconv.ParseFloat(string(x), 64)
		return f != 0 && !math.IsNaN(f)
	case string:
		return x != ""
	case List:
		return len(x) > 0
	case Object:
		return len(x) > 0
	case int:
		return x != 0
	case float64:
		return x != 0
	}
	return true
}

// GUID is an asset GUID of the data ("0x" and 16 hex digits, or fewer in config vars) as a number, 0 for none.
func GUID(v any) uint64 {
	s, ok := v.(string)
	if !ok || !strings.HasPrefix(s, "0x") {
		return 0
	}
	n, err := strconv.ParseUint(s[2:], 16, 64)
	if err != nil {
		return 0
	}
	return n
}

// IsGUIDText reports whether the value is "0x" and exactly 16 upper-case hex digits.
func IsGUIDText(v any) bool {
	s, ok := v.(string)
	if !ok || len(s) != 18 || s[:2] != "0x" {
		return false
	}
	for _, c := range s[2:] {
		if !(c >= '0' && c <= '9' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// Obj is the value as an object, nil when it is not one.
func Obj(v any) Object {
	o, _ := v.(Object)
	return o
}

// Lst is the value as a list, nil when it is not one.
func Lst(v any) List {
	l, _ := v.(List)
	return l
}

// Str is the value as a string, "" when it is not one.
func Str(v any) string {
	s, _ := v.(string)
	return s
}

// GUID64 is a GUID that the data writes as a plain JSON integer, 0 for anything else.
func GUID64(v any) uint64 {
	if n, ok := v.(json.Number); ok {
		if u, err := strconv.ParseUint(string(n), 10, 64); err == nil {
			return u
		}
	}
	return 0
}
