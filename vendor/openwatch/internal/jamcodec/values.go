// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package jamcodec

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
)

// DefaultHigh is the high half of a 16-byte id (an account id, for one) as the lobby sends it.
const DefaultHigh uint64 = 0x0100000000000000

// ID16 is a 16-byte id field as the codec stores it: low and high u64, with the usual high half.
func ID16(lo uint64) Message { return Message{"+0x0": lo, "+0x8": DefaultHigh} }

// ID16Hi is ID16 with a high half of your own.
func ID16Hi(lo, hi uint64) Message { return Message{"+0x0": lo, "+0x8": hi} }

// Clone returns a deep copy of a value: Messages, slices and byte slices are copied, scalars are shared.
func Clone(v any) any {
	switch x := v.(type) {
	case Message:
		out := make(Message, len(x))
		for k, item := range x {
			out[k] = Clone(item)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = Clone(item)
		}
		return out
	case []byte:
		return append([]byte{}, x...)
	}
	return v
}

// ToJSONable returns a copy that encoding/json can write. Bytes become {"blob": hex}; integers above 0xFFFFFF
// (GUIDs, ids) become hex strings, for readable logs.
func ToJSONable(v any) any {
	switch x := v.(type) {
	case Message:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = ToJSONable(item)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = ToJSONable(item)
		}
		return out
	case []byte:
		return map[string]any{"blob": hex.EncodeToString(x)}
	}
	if n, ok := Uint(v); ok && n > 0xFFFFFF {
		return fmt.Sprintf("0x%016X", n)
	}
	return v
}

// Int reads an integer value of any Go integer type or a json.Number; floats and bools are not integers.
func Int(v any) (int64, bool) {
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int8:
		return int64(x), true
	case int16:
		return int64(x), true
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case uint:
		return int64(x), x <= 1<<63-1
	case uint8:
		return int64(x), true
	case uint16:
		return int64(x), true
	case uint32:
		return int64(x), true
	case uint64:
		return int64(x), x <= 1<<63-1
	case json.Number:
		n, err := strconv.ParseInt(x.String(), 10, 64)
		return n, err == nil
	}
	return 0, false
}

// Uint reads a non-negative integer value; see Int.
func Uint(v any) (uint64, bool) {
	switch x := v.(type) {
	case uint64:
		return x, true
	case uint:
		return uint64(x), true
	case json.Number:
		if n, err := strconv.ParseUint(x.String(), 10, 64); err == nil {
			return n, true
		}
		return 0, false
	}
	if n, ok := Int(v); ok && n >= 0 {
		return uint64(n), true
	}
	return 0, false
}

// The readers below read a field of a message; a missing or mistyped field reads as zero, "", false or empty, never as
// an error.

// UintAt reads a number field (0 when missing).
func UintAt(m Message, key string) uint64 {
	n, _ := Uint(m[key])
	return n
}

// IntAt reads a signed number field (0 when missing).
func IntAt(m Message, key string) int64 {
	n, _ := Int(m[key])
	return n
}

// StringAt reads a text field ("" when missing).
func StringAt(m Message, key string) string {
	s, _ := m[key].(string)
	return s
}

// BoolAt reads a bool field (false when missing).
func BoolAt(m Message, key string) bool {
	b, _ := m[key].(bool)
	return b
}

// Float reads a float or integer value (float32, float64, json.Number, integer).
func Float(v any) (float64, bool) {
	switch x := v.(type) {
	case float32:
		return float64(x), true
	case float64:
		return x, true
	case json.Number:
		f, err := strconv.ParseFloat(x.String(), 64)
		return f, err == nil
	}
	if n, ok := Int(v); ok {
		return float64(n), true
	}
	return 0, false
}

// FloatAt reads a numeric field as float64 (0 when missing).
func FloatAt(m Message, key string) float64 {
	f, _ := Float(m[key])
	return f
}

// MessageAt reads a nested message (nil when missing). Writing to the result is safe only if it is not nil.
func MessageAt(m Message, key string) Message {
	v, _ := m[key].(Message)
	return v
}

// ListAt reads an array field (nil when missing).
func ListAt(m Message, key string) []any {
	l, _ := m[key].([]any)
	return l
}

// BytesAt reads a byte-list field. A decoded blob is []byte; a list of numbers (a fixed byte array) is turned
// into bytes too.
func BytesAt(m Message, key string) []byte {
	switch v := m[key].(type) {
	case []byte:
		return v
	case []any:
		out := make([]byte, len(v))
		for i, item := range v {
			n, _ := Uint(item)
			out[i] = byte(n)
		}
		return out
	}
	return nil
}
