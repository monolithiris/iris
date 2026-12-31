// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package jamcodec

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"testing"
)

func loadSchemas(t *testing.T) *Schemas {
	t.Helper()
	raw, err := os.ReadFile("../../data/schemas_174.json")
	if err != nil {
		t.Fatal(err)
	}
	s, err := Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// fromVector turns the JSON form of a vector's value into an encodable one: {"$bytes": hex} becomes []byte.
func fromVector(t *testing.T, v any) any {
	t.Helper()
	switch x := v.(type) {
	case map[string]any:
		if h, ok := x["$bytes"]; ok && len(x) == 1 {
			b, err := hex.DecodeString(h.(string))
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
		out := make(Message, len(x))
		for k, item := range x {
			out[k] = fromVector(t, item)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = fromVector(t, item)
		}
		return out
	}
	return v
}

func mustHex(t *testing.T, text string) []byte {
	t.Helper()
	b, err := hex.DecodeString(text)
	if err != nil {
		t.Fatalf("bad hex %q: %v", text, err)
	}
	return b
}

// same reports whether a decoded value equals the one read from a vector file.
func same(got, want any) error {
	switch w := want.(type) {
	case map[string]any:
		if h, ok := w["$bytes"]; ok {
			if g, isBytes := got.([]byte); isBytes && hex.EncodeToString(g) == h.(string) {
				return nil
			}
			return fmt.Errorf("blob %v, want %v", got, h)
		}
		g, ok := got.(Message)
		if !ok || len(g) != len(w) {
			return fmt.Errorf("struct %v, want %v", got, want)
		}
		for k, item := range w {
			if err := same(g[k], item); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
		}
		return nil
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return fmt.Errorf("array %v, want %v", got, want)
		}
		for i := range w {
			if err := same(g[i], w[i]); err != nil {
				return fmt.Errorf("[%d]: %w", i, err)
			}
		}
		return nil
	case bool:
		if got == w {
			return nil
		}
	case string:
		if got == w {
			return nil
		}
	case json.Number:
		switch g := got.(type) {
		case uint64:
			if u, err := strconv.ParseUint(w.String(), 10, 64); err == nil && u == g {
				return nil
			}
		case int64:
			if i, err := strconv.ParseInt(w.String(), 10, 64); err == nil && i == g {
				return nil
			}
		case float64:
			if f, err := w.Float64(); err == nil && f == g && !math.IsNaN(g) {
				return nil
			}
		}
	}
	return fmt.Errorf("%v (%T), want %v (%T)", got, got, want, want)
}

// Catches: a lobby message in other bytes than the client reads.
// Oracle: 707 values that codecs written apart from each other (Gamayun's and Gibraltar's among them) turn into the same
// bytes; the file's "about" tells how they were made.
func TestAgreementVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/jamcodec_agreement.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Messages []struct {
			CRC   string `json:"crc"`
			ID    uint32 `json:"id"`
			Value any    `json:"value"`
			Hex   string `json:"hex"`
		} `json:"messages"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&file); err != nil {
		t.Fatal(err)
	}
	if len(file.Messages) != 707 {
		t.Fatalf("%d vectors", len(file.Messages))
	}
	s := loadSchemas(t)
	for _, c := range file.Messages {
		n, err := strconv.ParseUint(c.CRC, 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		crc := uint32(n)
		want := mustHex(t, c.Hex)
		body, err := s.Encode(crc, c.ID, fromVector(t, c.Value).(Message))
		if err != nil || !bytes.Equal(body, want) {
			t.Fatalf("%s/%d: encoded %x (%v), want %s", c.CRC, c.ID, body, err, c.Hex)
		}
		got, err := s.Decode(crc, c.ID, want, true)
		if err != nil {
			t.Fatalf("%s/%d: %v", c.CRC, c.ID, err)
		}
		if err := same(got, c.Value); err != nil {
			t.Fatalf("%s/%d: %v", c.CRC, c.ID, err)
		}
	}
}
