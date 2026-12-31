// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package decode

import (
	"math"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/expr"
)

// half is a float16 as a float64.
func half(b uint16) float64 {
	sign := 1.0
	if b>>15 != 0 {
		sign = -1
	}
	exp := int(b>>10) & 0x1F
	frac := float64(b & 0x3FF)
	switch exp {
	case 0:
		return sign * frac * math.Pow(2, -24)
	case 31:
		if frac == 0 {
			return sign * math.Inf(1)
		}
		return math.NaN()
	}
	return sign * (1 + frac/1024) * math.Pow(2, float64(exp-15))
}

// ReadValue reads a tagged value.
func ReadValue(r *bits.Reader) (expr.Value, error) {
	tag := int(r.Bits(tagBits))
	switch tag {
	case tagBool:
		return r.Bit(), nil
	case tagUint4:
		return int(r.Bits(4)), nil
	case tagInt8:
		return int(r.Signed(8)), nil
	case tagInt16:
		return int(r.Signed(16)), nil
	case tagInt32:
		return int(r.Signed(32)), nil
	case tagFloatU4:
		return float64(r.Bits(4)), nil
	case tagFloatI8:
		return float64(r.Signed(8)), nil
	case tagHalf:
		return half(uint16(r.Bits(16))), nil
	case tagFloat32:
		return float64(r.F32()), nil
	case tagAsset:
		return readAsset(r)
	case tagVec3:
		return readVec3(r), nil
	case tagEntity:
		if r.Bit() {
			return expr.Entity{ID: uint32(r.Bits(32))}, nil
		}
		return expr.Entity{}, nil
	case tagHandle:
		kind := int(r.Bits(kindBits))
		instance := codecs.WVar(r)
		state := codecs.WU16(r)
		extra := codecs.WU16(r)
		return expr.Handle{Kind: kind, Instance: instance, State: state, Extra: extra}, nil
	case tagComposite:
		return readComposite(r)
	}
	return nil, errf("value tag %d", tag)
}

func readAsset(r *bits.Reader) (expr.Value, error) {
	if !r.Bit() { // the full form: a byte mask, then the bytes present
		mask := r.Bits(8)
		var id uint64
		for i := 0; i < 8; i++ {
			if mask>>i&1 != 0 {
				id |= r.Bits(8) << (8 * i)
			}
		}
		return expr.Asset{GUID: id}, nil
	}
	high := r.Bits(16)
	if high == 0 {
		return expr.Asset{}, nil
	}
	return expr.Asset{GUID: high<<48 | uint64(codecs.WVar(r))}, nil
}

func readVec3(r *bits.Reader) expr.Vec3 {
	var present [3]bool
	for i := range present {
		present[i] = r.Bit()
	}
	var v [3]float64
	for i, flag := range present {
		if flag {
			v[i] = float64(r.F32())
		}
	}
	return expr.Vec3{X: v[0], Y: v[1], Z: v[2]}
}

// readComposite reads a null, a colour, a string or an array.
func readComposite(r *bits.Reader) (expr.Value, error) {
	switch sub := int(r.Bits(subTagBits)); sub {
	case subColor:
		return expr.Color(r.Bits(32)), nil
	case subNull:
		return nil, nil
	case subString:
		var data []byte
		for {
			b := byte(r.Bits(8))
			if b == 0 || r.Err() != nil {
				break
			}
			data = append(data, b)
		}
		return string(data), nil
	case subArray:
		return readArray(r)
	}
	return nil, errf("value tag %d", tagComposite)
}

func readArray(r *bits.Reader) (expr.Value, error) {
	size := codecs.WU16(r)
	if r.Bit() {
		return readMap(r, size)
	}
	if size != 0 && r.Bit() {
		return nil, errf("untagged array")
	}
	items := make(expr.Array, 0, size)
	for i := 0; i < size; i++ {
		item, err := ReadValue(r)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		if r.Err() != nil {
			return nil, r.Err()
		}
	}
	return items, nil
}

// readMap reads a map's entries as the client's array reader does after the keyed bit: the "one type" bit, the first
// entry's 16-bit key and tagged value, then for each entry after it a present bit (an absent one is left out), a
// key and a value.
func readMap(r *bits.Reader, size int) (expr.Value, error) {
	m := expr.Map{Items: make([]expr.MapItem, 0, size)}
	if size == 0 {
		return m, nil
	}
	if r.Bit() {
		return nil, errf("untagged map")
	}
	for i := 0; i < size; i++ {
		if i > 0 && !r.Bit() {
			continue
		}
		key := int(r.Bits(16))
		value, err := ReadValue(r)
		if err != nil {
			return nil, err
		}
		m.Items = append(m.Items, expr.MapItem{Key: key, Value: value})
		if r.Err() != nil {
			return nil, r.Err()
		}
	}
	return m, nil
}
