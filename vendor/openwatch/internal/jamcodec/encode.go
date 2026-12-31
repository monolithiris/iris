// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package jamcodec

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
)

// ErrEncode is wrapped by every error a value that does not fit its field causes.
var ErrEncode = errors.New("jamcodec: cannot encode")

func encodeErr(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrEncode, fmt.Sprintf(format, args...))
}

// Encode encodes value as the fields of a message. A missing field is written as its default (0, "", an
// empty array or struct). Integers may be any Go integer type or a json.Number.
func (s *Schemas) Encode(crc, msgID uint32, value Message) ([]byte, error) {
	fields, err := s.Fields(crc, msgID)
	if err != nil {
		return nil, err
	}
	var out []byte
	run := bitRun{bit: 8}
	if err := writeFields(fields, value, &out, &run); err != nil {
		return nil, err
	}
	return out, nil
}

// Empty returns a value with every field at its default, useful as a template.
func (s *Schemas) Empty(crc, msgID uint32) (Message, error) {
	body, err := s.Encode(crc, msgID, nil)
	if err != nil {
		return nil, err
	}
	return s.Decode(crc, msgID, body, true)
}

func writeFields(fields []Field, value Message, out *[]byte, run *bitRun) error {
	for _, field := range fields {
		item := value[field.key()]
		switch {
		case field.hasCountPrefix():
			elements, err := asSlice(item)
			if err != nil {
				return err
			}
			run.close()
			*out = binary.LittleEndian.AppendUint32(*out, uint32(len(elements)))
			for _, element := range elements {
				if err := writeValue(field, element, out, run); err != nil {
					return err
				}
			}
		case field.Count > 1:
			if err := writeFixedArray(field, item, out, run); err != nil {
				return err
			}
		default:
			if item == nil {
				item = defaultValue(field)
			}
			if err := writeValue(field, item, out, run); err != nil {
				return err
			}
		}
	}
	return nil
}

// writeFixedArray writes exactly field.Count elements, padding with defaults or cutting extra ones.
func writeFixedArray(field Field, item any, out *[]byte, run *bitRun) error {
	elements, err := asSlice(item)
	if err != nil {
		return err
	}
	for i := 0; i < field.Count; i++ {
		element := defaultValue(field)
		if i < len(elements) {
			element = elements[i]
		}
		if err := writeValue(field, element, out, run); err != nil {
			return err
		}
	}
	return nil
}

func writeValue(field Field, value any, out *[]byte, run *bitRun) error {
	switch field.Type {
	case typeBool:
		if run.bit >= 8 {
			*out = append(*out, 0)
			run.byteAt, run.bit = len(*out)-1, 0
		}
		on, err := truthy(value)
		if err != nil {
			return err
		}
		if on {
			(*out)[run.byteAt] |= 1 << run.bit
		}
		run.bit++
		return nil
	case typeStruct:
		var inner Message
		switch v := value.(type) {
		case nil:
		case Message:
			inner = v
		default:
			return encodeErr("a struct field needs a Message, got %T", value)
		}
		return writeFields(field.Fields, inner, out, run)
	}
	run.close()
	switch field.Type {
	case typeString, typeStrAlt:
		text, err := asString(value)
		if err != nil {
			return err
		}
		*out = append(append(*out, strings.ReplaceAll(text, "\x00", "")...), 0)
		return nil
	case typeBlob:
		blob, ok := value.([]byte)
		if !ok {
			return encodeErr("a blob field needs []byte, got %T", value)
		}
		*out = append(binary.LittleEndian.AppendUint32(*out, uint32(len(blob))), blob...)
		return nil
	}
	return writeScalar(field.Type, value, out)
}

func writeScalar(kind int, value any, out *[]byte) error {
	if kind == typeF32 || kind == typeF64 {
		f, err := asFloat(value)
		if err != nil {
			return err
		}
		if kind == typeF32 {
			*out = binary.LittleEndian.AppendUint32(*out, math.Float32bits(float32(f)))
		} else {
			*out = binary.LittleEndian.AppendUint64(*out, math.Float64bits(f))
		}
		return nil
	}
	size, ok := scalarSize(kind)
	if !ok {
		return encodeErr("unknown field type %d", kind)
	}
	negative, magnitude, err := asInteger(value)
	if err != nil {
		return err
	}
	signed := kind == typeI8 || kind == typeI16 || kind == typeI32 || kind == typeI64
	bits := uint(8 * size)
	switch {
	case signed && negative && magnitude > 1<<(bits-1):
		return encodeErr("-%d does not fit in %d bits", magnitude, bits)
	case signed && !negative && magnitude >= 1<<(bits-1):
		return encodeErr("%d does not fit in %d signed bits", magnitude, bits)
	case !signed && negative && magnitude != 0:
		return encodeErr("-%d does not fit an unsigned field", magnitude)
	case !signed && bits < 64 && magnitude >= 1<<bits:
		return encodeErr("%d does not fit in %d unsigned bits", magnitude, bits)
	}
	raw := magnitude
	if negative {
		raw = -magnitude
	}
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], raw)
	*out = append(*out, buf[:size]...)
	return nil
}

func defaultValue(field Field) any {
	switch field.Type {
	case typeStruct:
		return nil
	case typeString, typeStrAlt:
		return ""
	case typeBlob:
		return []byte{}
	}
	return uint64(0)
}

func asSlice(v any) ([]any, error) {
	switch s := v.(type) {
	case nil:
		return nil, nil
	case []any:
		return s, nil
	}
	return nil, encodeErr("an array field needs []any, got %T", v)
}

func asString(v any) (string, error) {
	switch s := v.(type) {
	case string:
		return s, nil
	case nil:
		return "", nil
	}
	return "", encodeErr("a string field needs a string, got %T", v)
}

func truthy(v any) (bool, error) {
	switch b := v.(type) {
	case bool:
		return b, nil
	case nil:
		return false, nil
	}
	_, magnitude, err := asInteger(v)
	if err != nil {
		return false, encodeErr("a bool field needs a bool or an integer, got %T", v)
	}
	return magnitude != 0, nil
}

// asInteger splits any Go integer, bool or json.Number into a sign and a magnitude.
func asInteger(v any) (negative bool, magnitude uint64, err error) {
	if n, ok := v.(json.Number); ok {
		if i, err := strconv.ParseInt(n.String(), 10, 64); err == nil {
			v = i
		} else if u, err := strconv.ParseUint(n.String(), 10, 64); err == nil {
			v = u
		} else {
			return false, 0, encodeErr("%q is not an integer", n.String())
		}
	}
	if b, ok := v.(bool); ok {
		if b {
			return false, 1, nil
		}
		return false, 0, nil
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		i := rv.Int()
		if i < 0 {
			return true, uint64(-i), nil // -MinInt64 wraps to the right magnitude
		}
		return false, uint64(i), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return false, rv.Uint(), nil
	}
	return false, 0, encodeErr("an integer field needs an integer, got %T", v)
}

func asFloat(v any) (float64, error) {
	switch f := v.(type) {
	case float64:
		return f, nil
	case float32:
		return float64(f), nil
	case json.Number:
		return f.Float64()
	case nil:
		return 0, nil
	}
	negative, magnitude, err := asInteger(v)
	if err != nil {
		return 0, encodeErr("a float field needs a number, got %T", v)
	}
	if negative {
		return -float64(magnitude), nil
	}
	return float64(magnitude), nil
}
