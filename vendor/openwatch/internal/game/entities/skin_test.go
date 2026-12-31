// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/graph"
)

// skinHost gives every master the skin theme 0x1637, golden.
type skinHost struct{ Host }

func (skinHost) Filter(uint32) (uint64, bool) { return 0, false }
func (skinHost) SkinOf(uint32) (uint32, bool) { return 0x1637, true }

// Catches: a made entity of a hero (Torbjorn's turret, Symmetra's teleporter) created without its master's skin theme, which
// the stock client drew in the look of Echo's Duplicate copies: the create's flags carry 0x01|0x40 and the theme follows them
func TestAMadeEntityCreateCarriesItsMastersSkinTheme(t *testing.T) {
	t.Parallel()
	e := &Entity{ID: 7, Master: 3, Definition: 0x0400000000000ABC, Record: graph.Entity{}}
	e.set = &Set{cfg: Config{Host: skinHost{}, TransformOnlyCreates: true}, byID: map[uint32]*Entity{7: e}}
	rec, err := e.Create(0)
	if err != nil {
		t.Fatal(err)
	}
	data, err := rec.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	r := bits.NewReader(data)
	r.Bit()
	switch {
	case r.Bit():
		r.Bits(12)
	case r.Bit():
		r.Bits(20)
	default:
		r.Bits(32)
	}
	flags := r.Bits(8)
	if flags&0x41 != 0x41 {
		t.Fatalf("create flags %#x carry no skin theme", flags)
	}
	if theme, golden := r.Bits(32), r.Bit(); theme != 0x1637 || !golden {
		t.Errorf("skin theme %#x golden %v, want 0x1637 golden", theme, golden)
	}
}
