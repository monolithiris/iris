// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"math/rand"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/game/script/data"
)

var oldPathPart = regexp.MustCompile(`^(\w+)((?:\[\d+\])*)$`)
var oldIndexPart = regexp.MustCompile(`\[(\d+)\]`)

// oldFieldAt is FieldAt as it was with regexps: the reference its replacement is held to.
func oldFieldAt(fields data.Object, path string) any {
	var value any = fields
	for _, part := range strings.Split(path, ".") {
		match := oldPathPart.FindStringSubmatch(part)
		obj, ok := value.(data.Object)
		if match == nil || !ok {
			return nil
		}
		value = obj[match[1]]
		for _, idx := range oldIndexPart.FindAllStringSubmatch(match[2], -1) {
			n, _ := strconv.Atoi(idx[1])
			list, ok := value.(data.List)
			if !ok || n >= len(list) {
				return nil
			}
			value = list[n]
		}
	}
	return value
}

func fieldAtSample() data.Object {
	inner := data.Object{"b": "leaf", "é": "accent", "c": data.List{"x"}}
	return data.Object{
		"a": inner, "é": "accent", "a_1": 7, "": "empty name", "Z9": data.List{data.List{"deep", inner}, inner, "two"},
		"l": data.List{inner}, "n": nil,
	}
}

func fieldAtAgrees(t *testing.T, path string) {
	t.Helper()
	fields := fieldAtSample()
	got, want := FieldAt(fields, path), oldFieldAt(fields, path)
	if !sameValue(got, want) {
		t.Fatalf("FieldAt(%q) = %v, the regexp's answer %v", path, got, want)
	}
}

// sameValue compares two answers of FieldAt: leaves by value, maps and lists by their shape and a key every sample object has.
func sameValue(a, b any) bool {
	switch x := a.(type) {
	case data.Object:
		y, ok := b.(data.Object)
		return ok && len(x) == len(y) && x["b"] == y["b"] && x["a_1"] == y["a_1"]
	case data.List:
		y, ok := b.(data.List)
		return ok && len(x) == len(y)
	}
	return a == b
}

// Every path, well formed or not, gets the answer the regexps gave: pieces that make valid and broken parts, unicode letters and
// digits (\w and \d are ASCII), a newline ($ is the end of the text only), invalid UTF-8 and indexes that overflow.
func TestFieldAtAnswersAsTheRegexpsDid(t *testing.T) {
	for _, path := range []string{
		"", ".", "a.", ".a", "a..b", "a.b", "a.b.c", "a.c[0]", "a.c[1]", "Z9[0][1].b", "Z9[0][1].c[0]", "Z9[1].b", "Z9[2]", "Z9[3]",
		"Z9[]", "Z9[", "Z9]", "Z9[0", "Z9[0]x", "Z9[0]]", "Z9[[0]", "Z9[-1]", "Z9[+1]", "Z9[٣]", "Z9[99999999999999999999999]",
		"Z9[9223372036854775807]", "Z9[00]", "é", "a.é", "a\n", "a\n.b", "\xff", "a\xff", "a_1", "a_1[0]", "n", "n.b", "n[0]", "l[0].b",
		"l[0][0]", "missing", "missing.b", "missing[0]",
	} {
		fieldAtAgrees(t, path)
	}
	pieces := []string{"a", "b", "c", "Z9", "l", "n", "a_1", "é", "_", ".", ".", "[", "]", "[0]", "[1]", "[2]", "[00]", "[9]", "[99999999999999999999]", "0", "-", " ", "\n", "\xff", "٣"}
	r := rand.New(rand.NewSource(174))
	for i := 0; i < 300000; i++ {
		var b strings.Builder
		for n := r.Intn(7); n >= 0; n-- {
			b.WriteString(pieces[r.Intn(len(pieces))])
		}
		fieldAtAgrees(t, b.String())
	}
}

func FuzzFieldAtAnswersAsTheRegexpsDid(f *testing.F) {
	f.Add("Z9[0][1].b")
	f.Add("a..b[")
	f.Fuzz(func(t *testing.T, path string) { fieldAtAgrees(t, path) })
}

func BenchmarkFieldAt(b *testing.B) {
	fields := fieldAtSample()
	for b.Loop() {
		FieldAt(fields, "m_gameMessage")
		FieldAt(fields, "Z9[0][1].b")
	}
}

func BenchmarkOldFieldAt(b *testing.B) {
	fields := fieldAtSample()
	for b.Loop() {
		oldFieldAt(fields, "m_gameMessage")
		oldFieldAt(fields, "Z9[0][1].b")
	}
}
