// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package scripttest is what the script packages' tests share: finding the repository's data folder, reading a
// package's test vectors, loading the graph data once, and reading and writing values in the form the vectors use.
package scripttest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/ids"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/paths"
)

// FindData is the repository's data folder.
func FindData(t testing.TB) string {
	t.Helper()
	dir, err := paths.FindData()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// Vectors reads testdata/<name>.json of the package under test into v (numbers stay json.Number).
func Vectors(t testing.TB, name string, v any) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := data.Decode(raw, v); err != nil {
		t.Fatal(err)
	}
}

// Graphs is the graph data of the install on this PC, loaded once, at its first use. Without an install the test is skipped.
func Graphs(t testing.TB) *graph.Store {
	t.Helper()
	return gamedatatest.Graphs(t)
}

var (
	namesOnce sync.Once
	names     *expr.Names
)

// Names are the names of the tables the build ships (ids, roles and client constants), built once: what a test gives the
// components and contexts it makes where the match gives its own.
func Names() *expr.Names {
	namesOnce.Do(func() { names = expr.NewNames(ids.Default(), roles.Default(), clientconst.Default()) })
	return names
}

// Float reads a float written as the hex of its float64 bits.
func Float(hexBits string) float64 {
	var bits uint64
	for _, c := range hexBits {
		bits <<= 4
		switch {
		case c >= '0' && c <= '9':
			bits |= uint64(c - '0')
		default:
			bits |= uint64(c-'a') + 10
		}
	}
	return math.Float64frombits(bits)
}

// Encode is a value in the form the vectors use: a list led by a one-letter tag.
func Encode(v expr.Value) []any {
	switch x := v.(type) {
	case nil:
		return []any{"n"}
	case bool:
		if x {
			return []any{"b", 1}
		}
		return []any{"b", 0}
	case int:
		return []any{"i", x}
	case float64:
		return []any{"f", FloatBits(x)}
	case expr.Asset:
		return []any{"a", x.GUID}
	case expr.Vec3:
		return []any{"v", FloatBits(x.X), FloatBits(x.Y), FloatBits(x.Z)}
	case expr.Entity:
		return []any{"e", x.ID}
	case expr.Handle:
		return []any{"h", x.Kind, x.Instance, x.State, x.Extra}
	case expr.Color:
		return []any{"c", uint32(x)}
	case expr.Array:
		items := make([]any, len(x))
		for i, item := range x {
			items[i] = Encode(item)
		}
		return []any{"t", items}
	case expr.Map:
		items := make([]any, len(x.Items))
		for i, item := range x.Items {
			items[i] = []any{Encode(item.Key), Encode(item.Value)}
		}
		return []any{"m", items}
	case []any:
		items := make([]any, len(x))
		for i, item := range x {
			items[i] = Encode(item)
		}
		return []any{"t", items}
	case string:
		return []any{"s", x}
	}
	return []any{"?"}
}

// FloatBits is a float as the hex of its float64 bits.
func FloatBits(x float64) string {
	const digits = "0123456789abcdef"
	bits := math.Float64bits(x)
	out := make([]byte, 16)
	for i := 15; i >= 0; i-- {
		out[i] = digits[bits&0xF]
		bits >>= 4
	}
	return string(out)
}

// Same reports whether an encoded value read from the vectors (numbers as json.Number) equals one encoded here.
func Same(want any, got []any) bool {
	a, _ := json.Marshal(want)
	b, _ := json.Marshal(got)
	return string(a) == string(b)
}

// Sha256 is the hex SHA-256 of some bytes.
func Sha256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Int is a number read from the vectors.
func Int(v any) int { return data.Int(v) }
