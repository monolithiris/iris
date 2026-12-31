// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package data

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"hash/maphash"
	"reflect"
	"slices"
	"sync"

	"openwatch/internal/settle"
)

// The graph data repeats the same keys, numbers and strings millions of times: a decoded graph shares one copy of each
// (the key string, and the boxed value a field holds) instead of allocating its own.
var (
	internMu   sync.Mutex
	internKeys = map[string]string{}
	internVals = map[string]any{}
)

const internMax = 48 // longer text is rarely repeated

func internKey(b []byte) string {
	internMu.Lock()
	defer internMu.Unlock()
	if s, ok := internKeys[string(b)]; ok {
		return s
	}
	s := string(b)
	if len(s) <= internMax {
		s = settle.Data(s)
		internKeys[s] = s
	}
	return s
}

// internValue is the boxed value for a number (text, kind '0') or a string (kind '"').
func internValue(kind byte, text string) any {
	if len(text) > internMax {
		if kind == '0' {
			return json.Number(text)
		}
		return text
	}
	key := string(kind) + text
	internMu.Lock()
	defer internMu.Unlock()
	if v, ok := internVals[key]; ok {
		return v
	}
	var v any = text
	if kind == '0' {
		v = json.Number(text)
	}
	v = settle.Data(v)
	internVals[key] = v
	return v
}

// OnShared, when set, is told of each object DecodeShared made, its members before it; it may add to the object. Set it before any
// decoding (package init).
var OnShared func(Object)

// DecodeShared is Decode into an any (an Object, List, ...) whose keys, numbers and strings are shared between
// everything decoded this way: the same values as Decode gives, in a fraction of the memory.
func DecodeShared(raw []byte) (any, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(raw), jsontext.AllowDuplicateNames(true)) // as Decode: the last of a repeated field wins
	v, err := readShared(dec)
	if err != nil {
		return nil, err
	}
	return v, nil
}

func readShared(dec *jsontext.Decoder) (any, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return nil, err
	}
	switch tok.Kind() {
	case 'n':
		return nil, nil
	case 't':
		return true, nil
	case 'f':
		return false, nil
	case '"':
		return internValue('"', tok.String()), nil
	case '0':
		return internValue('0', tok.String()), nil
	case '{':
		o := Object{}
		for dec.PeekKind() != '}' {
			k, err := dec.ReadToken()
			if err != nil {
				return nil, err
			}
			key := internKey([]byte(k.String()))
			v, err := readShared(dec)
			if err != nil {
				return nil, err
			}
			o[key] = v
		}
		if _, err := dec.ReadToken(); err != nil {
			return nil, err
		}
		if !ShareIdentical {
			if OnShared != nil {
				OnShared(o)
			}
			return o, nil
		}
		hash := hashObject(o)
		if same := sharedAs(hash, o); same != nil {
			return same, nil // OnShared ran on it already
		}
		members := len(o)
		if OnShared != nil {
			OnShared(o)
		}
		o = settle.Data(o)
		sharedMu.Lock()
		sharedObjects[hash] = append(sharedObjects[hash], sharedObject{o, members})
		sharedMu.Unlock()
		return o, nil
	case '[':
		l := List{}
		for dec.PeekKind() != ']' {
			v, err := readShared(dec)
			if err != nil {
				return nil, err
			}
			l = append(l, v)
		}
		if _, err := dec.ReadToken(); err != nil {
			return nil, err
		}
		if ShareIdentical {
			return shareList(l), nil
		}
		return l, nil
	}
	return nil, fmt.Errorf("data: unexpected JSON token %q", tok.Kind())
}

// ShareIdentical has DecodeShared give an object or a list that holds the same members as one it gave before (the same keys and
// values, and the same objects and lists, which are shared already) as that one, not a copy of it. Most of the graph data's objects
// are such a copy: 2026-12-02, about 420k of 662k, the most of them config vars of 3 to 5 keys, each a map of 8 slots. Nothing writes
// to the graph data once it is decoded but OnShared, which adds the same to the same members. Off for the read audit
// (runtime/readaudit.go, GuardReads), which tells a node's fields apart by their maps.
var ShareIdentical = true

// sharedObject is an object DecodeShared gave, with how many members it had before OnShared added its own.
type sharedObject struct {
	o       Object
	members int
}

var (
	sharedMu      sync.Mutex
	sharedObjects = map[uint64][]sharedObject{}
	sharedLists   = map[uint64][]List{}
	sharedSeed    = maphash.MakeSeed()
)

// ForgetShared lets go of what DecodeShared keeps to find copies, the keys and values too: decoding after it shares with what is
// decoded after it only.
func ForgetShared() {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	sharedObjects, sharedLists = map[uint64][]sharedObject{}, map[uint64][]List{}
	internMu.Lock()
	defer internMu.Unlock()
	internKeys, internVals = map[string]string{}, map[string]any{}
}

func hashObject(o Object) (hash uint64) {
	for k, v := range o { // in any order
		var h maphash.Hash
		h.SetSeed(sharedSeed)
		h.WriteString(k)
		h.WriteByte(0)
		hashValue(&h, v)
		hash += h.Sum64()
	}
	return hash
}

// sharedAs is the object given before with the members of o, whose hashObject is hash; nil when there is none.
func sharedAs(hash uint64, o Object) Object {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	for _, s := range sharedObjects[hash] {
		if s.members == len(o) && sameMembers(o, s.o) {
			return s.o
		}
	}
	return nil
}

// sameMembers says that each member of o is in kept with the same value; kept may have more, OnShared's own.
func sameMembers(o, kept Object) bool {
	for k, v := range o {
		w, ok := kept[k]
		if !ok || !sameValue(v, w) {
			return false
		}
	}
	return true
}

// shareList is the list given before with the members of l, or l with no room to grow: an append to a shared list copies it.
func shareList(l List) List {
	var h maphash.Hash
	h.SetSeed(sharedSeed)
	for _, v := range l {
		hashValue(&h, v)
	}
	hash := h.Sum64()
	sharedMu.Lock()
	defer sharedMu.Unlock()
	for _, kept := range sharedLists[hash] {
		if len(kept) == len(l) && slices.EqualFunc(l, kept, sameValue) {
			return kept
		}
	}
	l = settle.Data(slices.Clip(l))
	sharedLists[hash] = append(sharedLists[hash], l)
	return l
}

// hashValue writes what sameValue compares: an object or a list by which one it is.
func hashValue(h *maphash.Hash, v any) {
	switch x := v.(type) {
	case nil:
		h.WriteByte('n')
	case bool:
		if x {
			h.WriteByte('t')
		} else {
			h.WriteByte('f')
		}
	case string:
		h.WriteByte('"')
		h.WriteString(x)
	case json.Number:
		h.WriteByte('0')
		h.WriteString(string(x))
	case Object:
		h.WriteByte('{')
		maphash.WriteComparable(h, reflect.ValueOf(x).UnsafePointer())
	case List:
		h.WriteByte('[')
		maphash.WriteComparable(h, len(x))
		if len(x) > 0 {
			maphash.WriteComparable(h, &x[0])
		}
	default:
		h.WriteByte('?')
		maphash.WriteComparable(h, fmt.Sprintf("%T", v))
	}
}

// sameValue is a == b, an object or a list being the same one.
func sameValue(a, b any) bool {
	switch x := a.(type) {
	case Object:
		y, ok := b.(Object)
		return ok && reflect.ValueOf(x).UnsafePointer() == reflect.ValueOf(y).UnsafePointer()
	case List:
		y, ok := b.(List)
		return ok && len(x) == len(y) && (len(x) == 0 || &x[0] == &y[0])
	case nil, bool, string, json.Number:
		return a == b
	}
	return false
}
