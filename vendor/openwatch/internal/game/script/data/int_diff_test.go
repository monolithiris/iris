// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package data

import (
	"encoding/json"
	"math"
	"math/rand"
	"strconv"
	"testing"
)

// oldNumberInt is Int of a json.Number as it was: the reference its fast path is held to.
func oldNumberInt(x string) int {
	if i, err := strconv.ParseInt(x, 10, 64); err == nil {
		return int(i)
	}
	f, _ := strconv.ParseFloat(x, 64)
	return int(f)
}

func intAgrees(t *testing.T, s string) {
	t.Helper()
	if got, want := Int(json.Number(s)), oldNumberInt(s); got != want {
		t.Fatalf("Int(%q) = %d, strconv's answer %d", s, got, want)
	}
}

func TestIntOfANumberAnswersAsStrconvDid(t *testing.T) {
	for _, s := range []string{
		"", "-", "+", "0", "-0", "+0", "007", "-007", "1", "-1", "+1", "12", "999999999999999999", "-999999999999999999",
		"1000000000000000000", "9223372036854775807", "9223372036854775808", "-9223372036854775808", "-9223372036854775809", "1.5", "-1.5",
		"1e3", "1E3", "0x10", "1_000", " 1", "1 ", "٣", "Inf", "NaN", "1e400", "--1", "-+1", "000000000000000000000000001",
	} {
		intAgrees(t, s)
	}
	r := rand.New(rand.NewSource(174))
	const alphabet = "0123456789012345678901234567890123456789-+.eE_x "
	for i := 0; i < 1000000; i++ {
		b := make([]byte, r.Intn(23))
		for j := range b {
			b[j] = alphabet[r.Intn(len(alphabet))]
		}
		intAgrees(t, string(b))
	}
	for i := 0; i < 1000000; i++ {
		intAgrees(t, strconv.FormatInt(int64(r.Uint64()>>uint(r.Intn(64)))*int64(1-2*r.Intn(2)), 10))
	}
}

func FuzzIntOfANumberAnswersAsStrconvDid(f *testing.F) {
	f.Add("-12")
	f.Add("1e3")
	f.Fuzz(func(t *testing.T, s string) { intAgrees(t, s) })
}

func BenchmarkIntNumber(b *testing.B) {
	n := any(json.Number("4097"))
	for b.Loop() {
		Int(n)
	}
}

func BenchmarkOldIntNumber(b *testing.B) {
	for b.Loop() {
		oldNumberInt("4097")
	}
}

// Float and Truthy of a json.Number answer as ParseFloat did, bit for bit (the sign of a zero too), for any text: their plain
// whole-number fast path is held to it. Catches: "-0" as +0, an 18-digit number rounded another way, NaN taken as true.
func TestFloatAndTruthyOfANumberAnswerAsParseFloatDid(t *testing.T) {
	agrees := func(s string) {
		t.Helper()
		f, _ := strconv.ParseFloat(s, 64)
		if got := Float(json.Number(s)); math.Float64bits(got) != math.Float64bits(f) {
			t.Fatalf("Float(%q) = %v, ParseFloat's %v", s, got, f)
		}
		if got, want := Truthy(json.Number(s)), f != 0 && !math.IsNaN(f); got != want {
			t.Fatalf("Truthy(%q) = %v, want %v", s, got, want)
		}
	}
	for _, s := range []string{"", "-", "0", "-0", "-000", "+0", "1", "-1", "007", "999999999999999999", "-999999999999999999",
		"123456789012345678", "9007199254740993", "-9007199254740993", "1.5", "NaN", "1e400", "-0.0"} {
		agrees(s)
	}
	r := rand.New(rand.NewSource(175))
	const alphabet = "0123456789012345678901234567890123456789-+.eE "
	for i := 0; i < 1000000; i++ {
		b := make([]byte, r.Intn(21))
		for j := range b {
			b[j] = alphabet[r.Intn(len(alphabet))]
		}
		agrees(string(b))
	}
	for i := 0; i < 1000000; i++ {
		agrees(strconv.FormatInt(int64(r.Uint64()>>uint(r.Intn(64)))*int64(1-2*r.Intn(2)), 10))
	}
}
