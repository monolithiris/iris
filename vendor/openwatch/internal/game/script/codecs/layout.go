// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package codecs

import (
	"encoding/json"
	"fmt"
	"strings"

	"openwatch/internal/bits"
)

// Fields are the fields of one payload by name: ints are int (a field of 63 bits or more is a uint64), f32 is float64, a repeat is []Fields; a tagged value or
// a linked state is what its reader returns.
type Fields = map[string]any

// LayoutError is a layout the readers and writers cannot follow.
type LayoutError struct{ Msg string }

func (e *LayoutError) Error() string { return e.Msg }

func layoutErrorf(format string, args ...any) error {
	return &LayoutError{fmt.Sprintf(format, args...)}
}

// WU16 is 0+4, 10+8, 11+16.
func WU16(r *bits.Reader) int { return int(r.WU16()) }

// WVar is 0+8, 10+16, 11+32; var_b has the same widths.
func WVar(r *bits.Reader) int { return int(r.VarB()) }

// SignedVar is sign, then 0+8, 10+16, 11+32.
func SignedVar(r *bits.Reader) int {
	negative := r.Bit()
	value := WVar(r)
	if negative {
		return -value
	}
	return value
}

// LinkReader reads the linked-state field; ValueReader a tagged value. Both need the frame's context.
type (
	LinkReader  func(r *bits.Reader) (any, error)
	ValueReader func(r *bits.Reader) (any, error)
	LinkWriter  func(w *bits.Writer, v any) error
	ValueWriter func(w *bits.Writer, v any) error
)

func conditionHolds(cond string, fields Fields, owner, full bool) (bool, error) {
	switch {
	case cond == "H":
		return owner, nil
	case cond == "!H":
		return !owner, nil
	case cond == "full":
		return full, nil
	case cond == "H&full":
		return owner && full, nil
	case strings.HasPrefix(cond, "valid:"):
		entity := toInt(fields[cond[6:]])
		return entity != 0 && entity&0x1FFFFFFF != 0x1FFFFFFF, nil
	case strings.HasPrefix(cond, "!"):
		return !truthy(fields[cond[1:]]), nil
	}
	if v, ok := fields[cond]; ok {
		return truthy(v), nil
	}
	return false, layoutErrorf("condition %q names no field read before it", cond)
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case int:
		return x != 0
	case uint64:
		return x != 0
	case float64:
		return x != 0
	case string:
		return x != ""
	case []Fields:
		return len(x) > 0
	}
	return true
}

func toInt(v any) int {
	switch x := v.(type) {
	case bool:
		if x {
			return 1
		}
	case int:
		return x
	case uint32:
		return int(x)
	case uint64:
		return int(x)
	case int64:
		return int(x)
	case float64:
		return int(x)
	}
	return 0
}

func toFloat(v any) float64 {
	switch x := v.(type) {
	case int:
		return float64(x)
	case float64:
		return x
	case bool:
		if x {
			return 1
		}
	}
	return 0
}

// Read is the fields of one payload. link reads the linked-state field and value a tagged value; both need the
// frame's context (decode gives them).
func Read(r *bits.Reader, layout []Op, owner, full bool, link LinkReader, value ValueReader) (Fields, error) {
	fields := Fields{}
	lr := &layoutReader{r: r, owner: owner, full: full, link: link, value: value}
	if err := lr.ops(layout, fields); err != nil {
		return nil, err
	}
	return fields, nil
}

// layoutReader reads layouts from one stream, for one kind of frame.
type layoutReader struct {
	r           *bits.Reader
	owner, full bool
	link        LinkReader
	value       ValueReader
}

func (lr *layoutReader) ops(layout []Op, fields Fields) error {
	for _, op := range layout {
		if err := lr.op(op, fields); err != nil {
			return err
		}
		if lr.r.Err() != nil {
			return lr.r.Err()
		}
	}
	return nil
}

func (lr *layoutReader) op(op Op, fields Fields) error {
	if lr.scalar(op, fields) {
		return nil
	}
	switch op.Op {
	case "value":
		if lr.value == nil {
			return layoutErrorf("a tagged value needs a value reader")
		}
		v, err := lr.value(lr.r)
		if err != nil {
			return err
		}
		fields[op.F] = v
	case "link":
		if lr.link == nil {
			return layoutErrorf("a linked-state field needs a link reader")
		}
		v, err := lr.link(lr.r)
		if err != nil {
			return err
		}
		fields[op.F] = v
	case "if":
		return lr.branch(op, fields)
	case "repeat":
		return lr.repeat(op, fields)
	default:
		return layoutErrorf("unknown layout op %q", op.Op)
	}
	return nil
}

// scalar reads the fixed-width ops; it reports whether op is one of them.
func (lr *layoutReader) scalar(op Op, fields Fields) bool {
	r := lr.r
	switch op.Op {
	case "bits":
		if n := r.Bits(op.N); n > 1<<62 { // a 64-bit field does not fit an int
			fields[op.F] = n
		} else {
			fields[op.F] = int(n)
		}
	case "f32":
		fields[op.F] = float64(r.F32())
	case "w_u16":
		fields[op.F] = WU16(r)
	case "var_b":
		fields[op.F] = WVar(r)
	case "signed_var":
		fields[op.F] = SignedVar(r)
	case "entity_id":
		fields[op.F] = int(r.EntityID())
	default:
		return false
	}
	return true
}

func (lr *layoutReader) branch(op Op, fields Fields) error {
	ok, err := conditionHolds(op.C, fields, lr.owner, lr.full)
	if err != nil {
		return err
	}
	branch := op.Else
	if ok {
		branch = op.Then
	}
	return lr.ops(branch, fields)
}

func (lr *layoutReader) repeat(op Op, fields Fields) error {
	count, err := repeatCount(op, fields)
	if err != nil {
		return err
	}
	items := make([]Fields, 0, count)
	for i := 0; i < count; i++ {
		item := Fields{}
		if err := lr.ops(op.Body, item); err != nil {
			return err
		}
		items = append(items, item)
	}
	fields[op.F] = items
	return nil
}

// repeatCount is a repeat's count: a number, or a field read before.
func repeatCount(op Op, fields Fields) (int, error) {
	var number int
	if err := json.Unmarshal(op.Count, &number); err == nil {
		return number, nil
	}
	var name string
	if err := json.Unmarshal(op.Count, &name); err != nil {
		return 0, layoutErrorf("repeat %s: bad count %s", op.F, op.Count)
	}
	v, ok := fields[name]
	if !ok {
		return 0, layoutErrorf("repeat %s: count names no field %q read before it", op.F, name)
	}
	return toInt(v), nil
}

// Write writes one payload's fields by a layout, as Read reads them. A missing field writes 0; link writes the
// linked-state field (nil: none) and value a tagged value.
func Write(w *bits.Writer, layout []Op, fields Fields, owner, full bool, link LinkWriter, value ValueWriter) error {
	lw := &layoutWriter{w: w, owner: owner, full: full, link: link, value: value}
	return lw.ops(layout, fields)
}

// layoutWriter writes layouts to one stream, for one kind of frame.
type layoutWriter struct {
	w           *bits.Writer
	owner, full bool
	link        LinkWriter
	value       ValueWriter
}

func (lw *layoutWriter) ops(layout []Op, fields Fields) error {
	for _, op := range layout {
		if err := lw.op(op, fields); err != nil {
			return err
		}
	}
	return lw.w.Err()
}

func (lw *layoutWriter) op(op Op, fields Fields) error {
	if lw.scalar(op, fields) {
		return nil
	}
	switch op.Op {
	case "value":
		if lw.value == nil {
			return layoutErrorf("a tagged value needs a value writer")
		}
		return lw.value(lw.w, fields[op.F])
	case "link":
		if lw.link == nil {
			lw.w.Bit(false) // no linked state
			return nil
		}
		return lw.link(lw.w, fields[op.F])
	case "if":
		return lw.branch(op, fields)
	case "repeat":
		return lw.repeat(op, fields)
	}
	return layoutErrorf("unknown layout op %q", op.Op)
}

// scalar writes the fixed-width ops; it reports whether op is one of them.
func (lw *layoutWriter) scalar(op Op, fields Fields) bool {
	w := lw.w
	switch op.Op {
	case "bits":
		w.Bits(uint64(toInt(fields[op.F]))&(1<<uint(op.N)-1), op.N)
	case "f32":
		w.F32(float32(toFloat(fields[op.F])))
	case "w_u16":
		w.WU16(uint64(toInt(fields[op.F])))
	case "var_b":
		w.VarB(uint64(toInt(fields[op.F])))
	case "signed_var":
		n := toInt(fields[op.F])
		w.Bit(n < 0)
		if n < 0 {
			n = -n
		}
		w.VarB(uint64(n))
	case "entity_id":
		w.EntityID(uint32(toInt(fields[op.F])))
	default:
		return false
	}
	return true
}

func (lw *layoutWriter) branch(op Op, fields Fields) error {
	ok, err := written(op.C, fields, lw.owner, lw.full)
	if err != nil {
		return err
	}
	branch := op.Else
	if ok {
		branch = op.Then
	}
	return lw.ops(branch, fields)
}

func (lw *layoutWriter) repeat(op Op, fields Fields) error {
	items, _ := fields[op.F].([]Fields)
	count := writeCount(op, fields)
	if len(items) < count {
		return layoutErrorf("%s: %d items to write, %d given", op.F, count, len(items))
	}
	for _, item := range items[:count] {
		if err := lw.ops(op.Body, item); err != nil {
			return err
		}
	}
	return nil
}

// writeCount is a repeat's count for the writer: a number, or a field (0 when it was not given).
func writeCount(op Op, fields Fields) int {
	var number int
	if err := json.Unmarshal(op.Count, &number); err == nil {
		return number
	}
	var name string
	_ = json.Unmarshal(op.Count, &name) // a count that is neither names no field: the field "" counts as 0
	return toInt(fields[name])
}

// written is a layout condition for the writer: a field it was not given counts as 0.
func written(cond string, fields Fields, owner, full bool) (bool, error) {
	if cond == "H" || cond == "!H" || cond == "full" || cond == "H&full" || strings.HasPrefix(cond, "valid:") {
		return conditionHolds(cond, fields, owner, full)
	}
	if strings.HasPrefix(cond, "!") {
		return !truthy(fields[cond[1:]]), nil
	}
	return truthy(fields[cond]), nil
}
