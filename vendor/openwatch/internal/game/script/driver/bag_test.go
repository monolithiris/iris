// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"encoding/binary"
	"errors"
	"math"
	"testing"
)

// bagOf is a bag of one parameter (key 0x0001): three zero words, a flag byte, the count 1, the key, the value, the sender and
// the instigator.
func bagOf(value ...byte) []byte {
	b := []byte{0, 0, 0, 0, 1, 0x01, 0x01}
	b = append(b, value...)
	return append(b, make([]byte, 8)...)
}

func floatBag(v float32) []byte {
	return bagOf(append([]byte{bagFloat}, binary.LittleEndian.AppendUint32(nil, math.Float32bits(v))...)...)
}

// A parameter that is NaN or infinite is refused, a finite one read.
// Catches: a client putting a non-finite number into a graph's arithmetic.
func TestABagWithANonFiniteFloatIsRefused(t *testing.T) {
	for _, v := range []float32{float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1))} {
		if _, err := ReadBag(floatBag(v)); !errors.Is(err, ErrBag) {
			t.Errorf("%v: err %v, want ErrBag", v, err)
		}
		vec := bagOf(bagVec3)
		vec = append(vec[:len(vec)-8], binary.LittleEndian.AppendUint32(nil, math.Float32bits(1))...)
		vec = binary.LittleEndian.AppendUint32(vec, math.Float32bits(v))
		vec = binary.LittleEndian.AppendUint32(vec, math.Float32bits(2))
		vec = append(vec, make([]byte, 8)...)
		if _, err := ReadBag(vec); !errors.Is(err, ErrBag) {
			t.Errorf("vec3 with %v: err %v, want ErrBag", v, err)
		}
	}
	p, err := ReadBag(floatBag(1.5))
	if err != nil || p.ByID[1] != 1.5 {
		t.Fatalf("finite float: %v %v", p, err)
	}
}

// Containers nested past the bound are refused, not recursed into.
func TestABagNestedTooDeepIsRefused(t *testing.T) {
	value := []byte{bagArray, 1, bagKeyZero}
	var nest []byte
	for i := 0; i < 50; i++ {
		nest = append(nest, value...)
	}
	nest = append(nest, bagBool, 1)
	if _, err := ReadBag(bagOf(nest...)); !errors.Is(err, ErrBag) {
		t.Fatalf("err %v, want ErrBag", err)
	}
}

// FuzzReadBag reads any bytes: no panic, no non-finite float in the result.
func FuzzReadBag(f *testing.F) {
	f.Add(floatBag(1))
	f.Add(bagOf(bagArray, 1, bagKeyZero, bagBool, 1))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		p, err := ReadBag(data)
		if err != nil {
			return
		}
		for k, v := range p.ByID {
			if x, ok := v.(float64); ok && (math.IsNaN(x) || math.IsInf(x, 0)) {
				t.Fatalf("key %d is %v", k, x)
			}
		}
	})
}
