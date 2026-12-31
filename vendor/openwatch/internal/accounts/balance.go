// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package accounts

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"openwatch/internal/catalog"
)

// The client keeps every balance in an i32. The field tables of the messages: 24307 at RVA 0x2cb1ae0, 24308 at 0x2cb0dd0 and
// 24309 at 0x2cb0e70 have one i32 each, at +0x78; 24313 at 0x2cb11d0 has the level as an i32 at +0x78; the record of 24300 at
// 0x2cb1280 has the level at +0x68, the credits at +0x6C, the competitive points at +0x70 and the league tokens at +0x74.
const (
	// MaxBalance is the highest credits, competitive points and league tokens.
	MaxBalance = math.MaxInt32
	// MaxLevel is less than the wire can carry. Hypothesis: the menu draws at most four digits; a game that shows level 10000
	// or more refutes it. The C++ server had the same bound (kMaxLevel in admin_api.cpp).
	MaxLevel = 9999
	// MaxBoxesPerAct is how many loot boxes one act may add. Hypothesis: 24300 at login and 24302 live must stay well under the
	// frame limits, at about 21 bytes a box (24300 +0x0); a client that fails to log in with a few thousand boxes would show
	// where the limit is.
	MaxBoxesPerAct = 1000
)

// ErrBalance is what every refused change of a balance wraps.
var ErrBalance = errors.New("the balance cannot be changed so")

// holdBalances keeps a loaded profile's balances in 0 to MaxBalance and says what it changed ("" when nothing). A file written
// by an older build or by hand can hold more: one live profile held 10000000000000 competitive points, and every 24300, 24308
// and 20807 built for it failed (2026-11-28).
func holdBalances(p *Profile) string {
	var held []string
	for _, b := range []struct {
		name string
		v    *int
	}{{"credits", &p.Credits}, {"competitive points", &p.CompPoints}, {"league tokens", &p.LeagueTokens}} {
		if v := min(max(*b.v, 0), MaxBalance); v != *b.v {
			held = append(held, fmt.Sprintf("%s %d held to %d", b.name, *b.v, v))
			*b.v = v
		}
	}
	if len(held) == 0 {
		return ""
	}
	return "; " + strings.Join(held, ", ")
}

// Change works out the new value of a balance from an operator's text: N sets it, +N adds and -N takes away. what names the
// balance in the error.
func Change(what string, current int, text string, low, high int) (int, error) {
	text = strings.TrimSpace(text)
	digits := strings.TrimLeft(text, "+-")
	if len(text)-len(digits) > 1 {
		digits = "" // more than one sign
	}
	n, err := strconv.ParseUint(digits, 10, 63)
	if err != nil {
		return 0, fmt.Errorf("%w: %s: %q is not a number, +number or -number", ErrBalance, what, text)
	}
	value := int(n)
	switch text[0] {
	case '+':
		value = current + int(n)
	case '-':
		value = current - int(n)
	}
	if value < low || value > high {
		return 0, fmt.Errorf("%w: %s would be %d, and it goes from %d to %d", ErrBalance, what, value, low, high)
	}
	return value, nil
}

// BoxCount is how many unopened loot boxes of a type the player has.
func (p *Profile) BoxCount(boxType int) int {
	n := 0
	for _, box := range p.LootBoxes {
		if box.Type == boxType {
			n++
		}
	}
	return n
}

// SetBoxes gives the player exactly count unopened boxes of a type: it adds the missing ones, or takes the last ones away.
func (p *Profile) SetBoxes(boxType, count int) (added []catalog.Box, removed int) {
	have := p.BoxCount(boxType)
	if have <= count {
		if have < count {
			added = p.AddBoxes(boxType, count-have)
		}
		return added, 0
	}
	kept := make([]catalog.Box, 0, len(p.LootBoxes)) // a new list: a message being encoded may still read the old one
	seen := 0
	for _, box := range p.LootBoxes {
		if box.Type == boxType {
			if seen++; seen > count {
				continue
			}
		}
		kept = append(kept, box)
	}
	p.LootBoxes = kept
	return nil, have - count
}
