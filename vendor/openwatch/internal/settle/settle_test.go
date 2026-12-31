// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package settle

import (
	"fmt"
	"maps"
	"reflect"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"unsafe"
)

type settleNode struct {
	Name   string
	Next   *settleNode
	Links  []settleLink
	Fields map[string]any
	ByID   map[int]*settleNode
	Any    any
	Self   unsafe.Pointer
	Run    func() int
}

type settleLink struct {
	To   *settleNode
	Text []string
}

type settleLocked struct {
	Mu   sync.Mutex
	made map[string]*int
}

// settleSample is a ring of nodes with every kind of value the game data holds.
func settleSample(n int) *settleNode {
	first := &settleNode{Name: "n0", ByID: map[int]*settleNode{}}
	last := first
	for i := range n {
		node := &settleNode{Name: "n" + strconv.Itoa(i+1), ByID: map[int]*settleNode{i: last}, Any: []any{strconv.Itoa(i), last, nil, 7.5 + float64(i), [2]string{"a", strconv.Itoa(i)}, struct{ P *settleNode }{last}}}
		node.Fields = map[string]any{"list": []any{i, "text" + strconv.Itoa(i), map[string]any{}}, "none": nil, "empty": []any{}, "gone": 1}
		delete(node.Fields, "gone")
		node.Self = *(*unsafe.Pointer)(unsafe.Pointer(&node.Fields))
		node.Links = make([]settleLink, 1, 4)
		node.Links[0] = settleLink{last, []string{"x" + strconv.Itoa(i), ""}}
		node.Run = func() int { return i }
		last.Next, first.ByID[i] = node, node
		last = node
	}
	last.Next = first
	return first
}

// What Data gives holds what it was given, with its rings and shared parts, after the collector has gone over a heap without the original.
func TestSettledDataIsWhatItWas(t *testing.T) {
	if !settles() {
		t.Fatal("this Go version's maps are not laid out as Data takes them")
	}
	for _, n := range []int{0, 1, 7, 8, 9, 200, 3000} {
		v := Data(settleSample(n))
		var waste []any
		for range 3 { // what the settled data lost would be written over
			runtime.GC()
			for i := range 20000 {
				waste = append(waste, fmt.Sprint(i), map[string]any{"a": i})
			}
		}
		runtime.KeepAlive(waste)
		want, got := settleSample(n), v
		for i := range n + 1 {
			if !isSettled(unsafe.Pointer(got)) || got.Name != want.Name || len(got.ByID) != len(want.ByID) || !reflect.DeepEqual(got.Fields, want.Fields) {
				t.Fatalf("%d: node %d is %+v, want %+v", n, i, got, want)
			}
			if i > 0 {
				list, before := got.Any.([]any), v
				for before.Next != got {
					before = before.Next
				}
				if list[0] != strconv.Itoa(i-1) || list[1] != before || list[2] != nil || list[3] != 6.5+float64(i) || list[4] != [2]string{"a", strconv.Itoa(i - 1)} ||
					list[5] != (struct{ P *settleNode }{before}) || got.ByID[i-1] != before || v.ByID[i-1] != got && i > 1 || got.Run() != i-1 {
					t.Fatalf("%d: node %d holds %v, by id %v", n, i, list, got.ByID)
				}
				if got.Self != *(*unsafe.Pointer)(unsafe.Pointer(&got.Fields)) {
					t.Fatalf("%d: node %d's unsafe pointer does not follow its map", n, i)
				}
				if len(got.Links) != 1 || cap(got.Links) != 1 || got.Links[0].To != before || got.Links[0].Text[0] != "x"+strconv.Itoa(i-1) {
					t.Fatalf("%d: node %d's links are %v", n, i, got.Links)
				}
			}
			got, want = got.Next, want.Next
		}
		if got != v {
			t.Fatalf("%d: the ring does not close", n)
		}
		if again := Data(v); again != v {
			t.Fatalf("%d: settled data moved again", n)
		}
	}
}

// Maps of every size answer, miss and range as before, whatever their keys.
func TestSettledMapsAnswer(t *testing.T) {
	for n := range 40 {
		for _, n := range []int{n, n * n * n / 8} {
			was := map[uint64][3]string{}
			for i := range n {
				was[uint64(i)*0x9E3779B97F4A7C15] = [3]string{strconv.Itoa(i)}
			}
			got := Data(was)
			if _, ok := got[1]; ok || !maps.Equal(got, was) {
				t.Fatalf("a map of %d changed", n)
			}
		}
	}
	type key struct{ p *int }
	k := key{new(int)}
	if m := Data(map[key]string{k: "held"}); m[k] != "held" {
		t.Fatal("a map with pointer keys lost one")
	}
	big := Data(map[string][40]string{"a": {39: "z"}})
	runtime.GC()
	if big["a"][39] != "z" {
		t.Fatal("a map with large values lost one")
	}
}

// Data with a lock in it goes on being written, so it stays where the collector sees it.
func TestSettleLeavesLockedDataWhereItIs(t *testing.T) {
	l := &settleLocked{}
	held := Data([]any{l})
	if held[0] != any(l) {
		t.Fatal("a value with a lock was copied")
	}
	l = nil
	held[0].(*settleLocked).made = map[string]*int{"a": new(int)}
	runtime.GC()
	if held[0].(*settleLocked).made["a"] == nil {
		t.Fatal("what a locked value holds was let go")
	}
}
