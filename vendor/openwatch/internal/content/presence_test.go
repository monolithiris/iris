// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"math"
	"strings"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/jamcodec"
)

func id16Of(t *testing.T, v any) [2]uint64 {
	t.Helper()
	m := v.(Message)
	lo, ok1 := jamcodec.Uint(m["+0x0"])
	hi, ok2 := jamcodec.Uint(m["+0x8"])
	if !ok1 || !ok2 || len(m) != 2 {
		t.Fatalf("not a 16-byte id: %v", v)
	}
	return [2]uint64{lo, hi}
}

// The client's readers, as read in its code.

func samplePresences() []Presence {
	var out []Presence
	for _, name := range []string{"Bot", "Alpha", "Zoë", strings.Repeat("Long", 40)} {
		id := accounts.ID(name)
		for _, last := range []int64{0, 1_800_000_000, -5, math.MaxInt64} {
			for status := StatusOnline; status <= StatusOffline; status++ {
				for _, own := range []bool{true, false} {
					out = append(out, Presence{AccountLo: id, BattleTag: accounts.BattleTag(name, id), LastOnline: last, Status: status, Own: own})
				}
			}
		}
	}
	for _, id := range []uint64{0x10000000, 0x1FFFFFFF, 0x1B0B0000} {
		out = append(out, Presence{AccountLo: id, BattleTag: accounts.BattleTag("Edge", id), Status: StatusOnline})
	}
	return out
}

// A record's parent (+0x10) is zero for the account and the account for its game account, never the record itself:
// a record that is its own parent sends the client round its parent chain for ever.
// Catches: a presence record that is its own parent, on whose chain the real client loops for ever; no end-to-end test covers presence.
func TestEveryRecordHasAParentThatIsNotItself(t *testing.T) {
	for _, p := range samplePresences() {
		records := p.Records()
		account := id16Of(t, records[0].(Message)["+0x0"])
		if account != [2]uint64{p.AccountLo, jamcodec.DefaultHigh} {
			t.Fatalf("%+v: the account record is of %x", p, account)
		}
		if parent := id16Of(t, records[0].(Message)["+0x10"]); parent != [2]uint64{} {
			t.Fatalf("%+v: the account record's parent is %x", p, parent)
		}
		if p.Own {
			continue
		}
		game := id16Of(t, records[1].(Message)["+0x0"])
		if parent := id16Of(t, records[1].(Message)["+0x10"]); parent != account || parent == game {
			t.Fatalf("%+v: the game account %x has the parent %x", p, game, parent)
		}
		lo, hi := game[0], game[1]
		// What the client takes a game account id for: type 2 in the top byte, a region, the program in the low
		// word of the high half, and a low word that is not zero.
		if hi>>56 != 2 || (hi>>32)&0xFF == 0 || uint32(hi) != programPro || uint32(lo) == 0 {
			t.Fatalf("%+v: %x is no Overwatch game account id", p, game)
		}
		if lo != p.AccountLo^ProAccountBits || lo == p.AccountLo {
			t.Fatalf("%+v: the game account's low half %x", p, lo)
		}
	}
}

// --- the recorded retail session ---
