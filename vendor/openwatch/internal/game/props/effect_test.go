// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"encoding/binary"
	"testing"
)

// effectFile is a chunked effect file of an effect header with a component header chunk for each viewer byte, each component
// with a child chunk after it (the component's own data: a sound, a particle system), as the install's 003 files are laid out.
func effectFile(viewers ...byte) []byte {
	chunk := func(ident uint32, payload []byte) []byte {
		head := make([]byte, 16)
		binary.LittleEndian.PutUint32(head, ident)
		binary.LittleEndian.PutUint32(head[4:], uint32(len(payload)))
		binary.LittleEndian.PutUint32(head[8:], uint32(len(payload)))
		binary.LittleEndian.PutUint16(head[12:], chunkTag)
		return append(head, payload...)
	}
	var body []byte
	body = append(body, chunk(0x45464354, make([]byte, 0x80))...) // 'EFCT'
	for _, v := range viewers {
		component := make([]byte, 0x70)
		component[componentViewers] = v
		body = append(body, chunk(effectComponent, component)...)
		body = append(body, chunk(0x4543534F, make([]byte, 0x20))...) // 'ECSO', the component's sound
	}
	head := make([]byte, 16)
	binary.LittleEndian.PutUint32(head, chunkMagic)
	binary.LittleEndian.PutUint32(head[4:], 0x45464354)
	binary.LittleEndian.PutUint32(head[8:], uint32(16+len(body)))
	return append(head, body...)
}

// After commit 76712d0a (props/effect_test.go): an effect plays for the OR of its components' viewer
// bytes, and a file with no component, or one that is not chunked, gives none.
func TestAnEffectPlaysForTheViewersAnyOfItsComponentsNames(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		viewers []byte
		want    uint8
		ok      bool
	}{
		{[]byte{ViewOwn | ViewOwnWorld}, ViewOwn | ViewOwnWorld, true}, // graph 0x1C7's hit and kill sounds
		{[]byte{ViewOwn}, ViewOwn, true},                               // a first-person sound (0x1A n85's 0xB9)
		{[]byte{ViewOwn, ViewOwnWorld | ViewOthers}, ViewOwn | ViewOwnWorld | ViewOthers, true},
		{nil, 0, false}, // no component
	} {
		if got, ok := EffectViewers(effectFile(c.viewers...)); got != c.want || ok != c.ok {
			t.Errorf("components %v: viewers %d %v, want %d %v", c.viewers, got, ok, c.want, c.ok)
		}
	}
	if _, ok := EffectViewers([]byte("not a chunked file at all")); ok {
		t.Error("a file that is not chunked has viewers")
	}
}
