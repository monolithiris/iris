// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"encoding/json"
	"fmt"
	"sync"

	"openwatch/internal/game/script/data"
)

// rawMaps is a section with a part for each map: the parts' JSON text by map GUID, each a slice of the input and no copy.
type rawMaps map[uint64][]byte

// UnmarshalJSON splits the section by map without decoding the parts. Input that is not an object leaves it empty.
func (r *rawMaps) UnmarshalJSON(b []byte) error {
	*r = rawMaps{}
	at := skipSpace(b, 0)
	if at >= len(b) || b[at] != '{' {
		return nil
	}
	for at = skipSpace(b, at+1); at < len(b) && b[at] == '"'; {
		end := stringEnd(b, at)
		var key string
		if err := json.Unmarshal(b[at:end], &key); err != nil {
			return err
		}
		at = skipSpace(b, skipSpace(b, end)+1) // past the colon
		end = valueEnd(b, at)
		(*r)[data.GUID(key)] = b[at:end]
		at = skipSpace(b, end+1)
	}
	return nil
}

// skipSpace, stringEnd and valueEnd walk JSON that json.Unmarshal has already checked, so strings and the depth of the brackets are
// all that they must follow.
func skipSpace(b []byte, at int) int {
	for at < len(b) && (b[at] == ' ' || b[at] == '\t' || b[at] == '\r' || b[at] == '\n') {
		at++
	}
	return at
}

// stringEnd is the place after the string that starts at at.
func stringEnd(b []byte, at int) int {
	for at++; at < len(b) && b[at] != '"'; at++ {
		if b[at] == '\\' {
			at++
		}
	}
	return min(at+1, len(b))
}

// valueEnd is the place of the comma or closing bracket that ends the value that starts at at.
func valueEnd(b []byte, at int) int {
	for depth := 0; at < len(b); at++ {
		switch b[at] {
		case '"':
			at = stringEnd(b, at) - 1
		case '{', '[':
			depth++
		case '}', ']', ',':
			if depth == 0 {
				return at
			}
			if b[at] != ',' {
				depth--
			}
		}
	}
	return at
}

// perMap is a section with a part for each map, a part decoded when its map is first asked for: a process plays a map or two, and the
// others' parts stay as they are.
type perMap[T any] struct {
	name   string // the section, for messages
	raw    rawMaps
	decode func([]byte) (T, error)

	mu   sync.Mutex
	made map[uint64]T
}

func newPerMap[T any](name string, raw rawMaps, decode func([]byte) (T, error)) *perMap[T] {
	if err := packRecords(raw); err != nil { // compressed copies, so the input is not kept alive for these slices
		panic(fmt.Sprintf("graph: the %s do not compress: %v", name, err))
	}
	return &perMap[T]{name: name, raw: raw, decode: decode, made: map[uint64]T{}}
}

// jsonOf decodes a part whose form is T's own.
func jsonOf[T any](b []byte) (T, error) {
	var v T
	err := json.Unmarshal(b, &v)
	return v, err
}

// get is a map's part, the zero T for a map the section does not have.
func (p *perMap[T]) get(mapGUID uint64) T {
	p.mu.Lock()
	defer p.mu.Unlock()
	if v, ok := p.made[mapGUID]; ok {
		return v
	}
	raw, ok := p.raw[mapGUID]
	if !ok {
		var none T
		return none
	}
	text, err := unpackRecord(raw)
	var v T
	if err == nil {
		v, err = p.decode(text)
	}
	if err != nil { // Parse has read the text, so this is a fault of the program
		panic(fmt.Sprintf("graph: the %s of map %016X do not decode: %v", p.name, mapGUID, err))
	}
	p.made[mapGUID] = v
	delete(p.raw, mapGUID)
	return v
}

// maps are the maps the section has, in no order.
func (p *perMap[T]) maps() []uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]uint64, 0, len(p.raw)+len(p.made))
	for guid := range p.raw {
		out = append(out, guid)
	}
	for guid := range p.made {
		out = append(out, guid)
	}
	return out
}
