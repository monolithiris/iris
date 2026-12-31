// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package settle keeps data that is read until the process ends out of the garbage collector's work.
package settle

import (
	"cmp"
	"maps"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unsafe"
)

// The game data is decoded once and read by every match, yet each garbage collection walks all of it: more than
// a million small objects, marked while the matches run. Data moves such data into large blocks that the collector does not look
// into (memory without pointers, to it), so the data costs it nothing more. The blocks are never let go.
//
// A Go map cannot be told where to live, so its parts are copied as internal/runtime/maps lays them out. That holds for one Go version:
// settles checks the version and tries the copy on maps of every shape first, and Data gives back what it was given when either fails.

const settleBlock = 4 << 20

// rtype is the start of internal/abi.Type and mapType internal/abi.MapType.
type rtype struct {
	size, pointers uintptr // pointers: 0 for a type that holds none
	hash           uint32
	tflag          uint8
	_              [3]uint8
	_              [2]uintptr
	_              [2]int32
}

type mapType struct {
	rtype
	key, elem, group                                             unsafe.Pointer
	hasher                                                       func(unsafe.Pointer, uintptr) uintptr
	groupSize, keysOff, keyStride, elemsOff, elemStride, elemOff uintptr
	flags                                                        uint32
}

const (
	directIface   = 1 << 5      // abi.TFlagDirectIface: an interface holds the value itself, which is one pointer
	mapIndirect   = 1<<2 | 1<<3 // abi.MapIndirectKey, abi.MapIndirectElem: the slots hold pointers to large keys or values
	mapGroupSlots = 8
)

// mapHead and mapTable are internal/runtime/maps.Map and its table.
type mapHead struct {
	used, seed uint64
	dir        unsafe.Pointer // of dirLen tables; the one group itself when dirLen is 0
	dirLen     int
	_          [2]uint64
}

type mapTable struct {
	_      [4]uint16
	_      int
	groups unsafe.Pointer
	mask   uint64 // how many groups, less one
}

var settled struct {
	sync.Mutex
	blocks [][]byte // by address
	room   []byte   // what is left of the newest shared block
	// pinned are the objects outside the blocks that settled data points to: the collector does not see those pointers.
	pinned []unsafe.Pointer
}

// Data is v with all that it points to moved into the settled blocks. Nothing may write a pointer into it afterwards (the collector would
// free what it points to), so it is only for data that is done; and other pointers into v go on pointing to the old copy, so it must
// come before v is given out. What is settled already stays where it is. A func, a channel, a map with keys that hold pointers other than strings, and
// anything with a lock or an atomic in it is not moved but kept alive.
func Data[T any](v T) T {
	if !settles() {
		return v
	}
	return settle(v)
}

func settle[T any](v T) T {
	t, out := reflect.TypeFor[T](), v
	settled.Lock()
	defer settled.Unlock()
	if !movable(t) {
		return v
	}
	settleInto(t, unsafe.Pointer(&out))
	runtime.KeepAlive(&v)
	return out
}

// settles tells whether Go's maps are laid out as the copy takes them: the version is the one this was written for, and maps of every
// shape (empty, one group, one table, many tables) come out of it with what went in.
var settles = sync.OnceValue(func() bool {
	if !strings.HasPrefix(runtime.Version(), "go1.27") || unsafe.Sizeof(uintptr(0)) != 8 {
		return false
	}
	for _, n := range []int{0, 1, 8, 9, 100, 1024, 5000} {
		named, numbered := map[string]any{}, map[uint32][3]float32{}
		for i := range n {
			named[strconv.Itoa(i)], numbered[uint32(i)] = strconv.Itoa(-i), [3]float32{float32(i)}
		}
		delete(named, "5")
		if !maps.Equal(settle(named), named) || !maps.Equal(settle(numbered), numbered) {
			return false
		}
	}
	return true
})

func settleInto(t reflect.Type, p unsafe.Pointer) {
	s := settler{moved: map[from]unsafe.Pointer{}}
	s.walk(t, p)
	for _, raw := range s.raw { // last: what they point to may move after them
		at := (*unsafe.Pointer)(raw)
		if to, ok := s.heads[*at]; ok {
			*at = to
		} else {
			pin(*at)
		}
	}
}

// settler is one call of Data: where each object went, by its address, type and length.
type settler struct {
	moved map[from]unsafe.Pointer
	heads map[unsafe.Pointer]unsafe.Pointer // the maps, for an unsafe.Pointer to one
	raw   []unsafe.Pointer                  // the places of the unsafe.Pointers
}

type from struct {
	p unsafe.Pointer
	t reflect.Type
	n int
}

var nothing uint64

// holdsPointers tells whether the collector would look into a value of the type.
func holdsPointers(t reflect.Type) bool { return typeWords(t).pointers != 0 }

var movables = map[reflect.Type]bool{} // under settled's lock

// movable tells whether a value of the type may lie in a settled block: one with a lock or an atomic in it goes on being written.
func movable(t reflect.Type) bool {
	is, known := movables[t]
	if known {
		return is
	}
	is = true
	switch pkg := t.PkgPath(); {
	case pkg == "sync" || pkg == "sync/atomic" || pkg == "internal/sync":
		is = false
	case t.Kind() == reflect.Struct:
		for i := range t.NumField() {
			is = is && movable(t.Field(i).Type)
		}
	case t.Kind() == reflect.Array:
		is = movable(t.Elem())
	}
	movables[t] = is
	return is
}

func pin(p unsafe.Pointer) {
	if p != nil && !isSettled(p) {
		settled.pinned = append(settled.pinned, p)
	}
}

// walk moves what the value of type t at p points to and points it there.
func (s *settler) walk(t reflect.Type, p unsafe.Pointer) {
	if !holdsPointers(t) {
		return
	}
	at := (*unsafe.Pointer)(p)
	switch t.Kind() {
	case reflect.Pointer:
		*at = s.array(t.Elem(), *at, 1)
	case reflect.String:
		*at = s.array(nil, *at, len(*(*string)(p)))
	case reflect.Slice:
		l := (*[3]int)(p)
		if *at = s.array(t.Elem(), *at, l[1]); *at != nil {
			l[2] = l[1] // no room: an append copies
		}
	case reflect.Interface:
		s.boxed(reflect.NewAt(t, p).Elem().Elem(), unsafe.Add(p, unsafe.Sizeof(uintptr(0))))
	case reflect.Map:
		*at = s.mapOf(t, *at)
	case reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			s.walk(f.Type, unsafe.Add(p, f.Offset))
		}
	case reflect.Array:
		for i := range t.Len() {
			s.walk(t.Elem(), unsafe.Add(p, uintptr(i)*t.Elem().Size()))
		}
	case reflect.UnsafePointer:
		if *at != nil && !isSettled(*at) {
			s.raw = append(s.raw, p)
		}
	default: // a func, a channel
		pin(*at)
	}
}

// array moves n values of type t that lie at p, or n bytes of text when t is nil.
func (s *settler) array(t reflect.Type, p unsafe.Pointer, n int) unsafe.Pointer {
	size, align := uintptr(1), uintptr(1)
	if t != nil {
		size, align = t.Size(), uintptr(t.Align())
	}
	if p == nil || isSettled(p) {
		return p
	}
	if size == 0 || n == 0 {
		return unsafe.Pointer(&nothing) // not nil, and not into an object that may go
	}
	if t != nil && !movable(t) {
		pin(p)
		return p
	}
	key := from{p, t, n}
	if to, ok := s.moved[key]; ok {
		return to
	}
	to := place(p, size*uintptr(n), align)
	s.moved[key] = to
	if t != nil && holdsPointers(t) {
		for i := range n {
			s.walk(t, unsafe.Add(to, uintptr(i)*size))
		}
	}
	return to
}

// boxed moves the value v an interface holds, whose second word is at p.
func (s *settler) boxed(v reflect.Value, p unsafe.Pointer) {
	if !v.IsValid() {
		return
	}
	t, at := v.Type(), (*unsafe.Pointer)(p)
	if typeWords(t).tflag&directIface != 0 {
		if movable(t) {
			s.walk(t, p)
		} else {
			pin(*at)
		}
		return
	}
	*at = s.array(t, *at, 1)
}

func (s *settler) mapOf(t reflect.Type, p unsafe.Pointer) unsafe.Pointer {
	if p == nil || isSettled(p) {
		return p
	}
	if to, ok := s.heads[p]; ok {
		return to
	}
	m := (*mapType)(unsafe.Pointer(typeWords(t)))
	if m.flags&mapIndirect != 0 || !(t.Key().Kind() == reflect.String || !holdsPointers(t.Key())) || !movable(t.Elem()) {
		pin(p)
		return p
	}
	to := place(p, unsafe.Sizeof(mapHead{}), 8)
	if s.heads == nil {
		s.heads = map[unsafe.Pointer]unsafe.Pointer{}
	}
	s.heads[p] = to
	head := (*mapHead)(to)
	switch {
	case head.dir == nil:
	case head.dirLen == 0:
		head.dir = s.groups(t, m, head.dir, 1)
	default:
		word := unsafe.Sizeof(uintptr(0))
		head.dir = place(head.dir, uintptr(head.dirLen)*word, 8)
		tables := unsafe.Slice((*unsafe.Pointer)(head.dir), head.dirLen)
		var last, lastTo unsafe.Pointer // a table's places in the directory lie side by side
		for i, table := range tables {
			if table != last {
				last, lastTo = table, place(table, unsafe.Sizeof(mapTable{}), 8)
				moved := (*mapTable)(lastTo)
				moved.groups = s.groups(t, m, moved.groups, int(moved.mask)+1)
			}
			tables[i] = lastTo
		}
	}
	return to
}

// groups moves n groups of a map: eight control bytes, the top bit clear where the slot is taken, then the slots.
func (s *settler) groups(t reflect.Type, m *mapType, p unsafe.Pointer, n int) unsafe.Pointer {
	to := place(p, m.groupSize*uintptr(n), 8)
	if !holdsPointers(t.Key()) && !holdsPointers(t.Elem()) {
		return to
	}
	for g := range n {
		group := unsafe.Add(to, uintptr(g)*m.groupSize)
		for i := range uintptr(mapGroupSlots) {
			if *(*byte)(unsafe.Add(group, i))&0x80 == 0 {
				s.walk(t.Key(), unsafe.Add(group, m.keysOff+i*m.keyStride))
				s.walk(t.Elem(), unsafe.Add(group, m.elemsOff+i*m.elemStride))
			}
		}
	}
	return to
}

func typeWords(t reflect.Type) *rtype {
	return (*rtype)((*[2]unsafe.Pointer)(unsafe.Pointer(&t))[1])
}

// place copies size bytes at p into a settled block.
func place(p unsafe.Pointer, size, align uintptr) unsafe.Pointer {
	room := &settled.room
	if skip := -uintptr(unsafe.Pointer(unsafe.SliceData(*room))) & (align - 1); uintptr(len(*room)) >= skip+size {
		*room = (*room)[skip:]
	} else if own := []byte(nil); size > settleBlock/4 { // a block of its own: the one in use goes on
		own = newBlock(size)
		room = &own
	} else {
		*room = newBlock(settleBlock)
	}
	to := unsafe.Pointer(&(*room)[0])
	copy(*room, unsafe.Slice((*byte)(p), size))
	*room = (*room)[size:]
	return to
}

func newBlock(size uintptr) []byte {
	block := make([]byte, size)
	i, _ := blockAt(unsafe.Pointer(&block[0]))
	settled.blocks = slices.Insert(settled.blocks, i, block)
	return block
}

// blockAt is the place among the blocks, which lie by address, of one that begins at p.
func blockAt(p unsafe.Pointer) (int, bool) {
	return slices.BinarySearchFunc(settled.blocks, uintptr(p), func(b []byte, p uintptr) int {
		return cmp.Compare(uintptr(unsafe.Pointer(&b[0])), p)
	})
}

func isSettled(p unsafe.Pointer) bool {
	i, found := blockAt(p)
	return found || i > 0 && uintptr(p)-uintptr(unsafe.Pointer(&settled.blocks[i-1][0])) < uintptr(len(settled.blocks[i-1]))
}
