// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"encoding/binary"
	"math"
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
)

// Each flag of a HealthPool state goes into the pool byte the client registers under its name (world.PoolFlags,
// ): m_transient +0x10, m_recoverable +0x11, m_actAsUnrecoverable +0x12, m_intrinsic +0x13. Doomfist's
// shield 0x0DF3 n0 is transient and unrecoverable; 0x12F n187 is recoverable and not intrinsic; a pool with the own
// pool's flags is still added to the base pool. The client's flagged sums add only a recoverable pool that
// does not act as unrecoverable. Catches: m_transient written into m_actAsUnrecoverable's byte, m_isIntrinsic into
// m_recoverable's.
func TestAPoolPartCarriesEachFlagInTheByteOfItsName(t *testing.T) {
	v := NewVitals(1, 200, 0, 0)
	if v.Hold("not intrinsic", nodes.Pool{Kind: world.HealthPool, Most: 50, Start: 50, NotIntrinsic: true}) != Given {
		t.Fatal("not intrinsic pool not given")
	}
	if v.Hold("own", nodes.Pool{Kind: world.HealthPool, Most: 25, Start: 25}) != Given {
		t.Fatal("own pool not given")
	}
	if v.Hold("transient", nodes.Pool{Kind: world.HealthPool, Most: 10, Start: 10, Temporary: true, Unrecoverable: true}) != Given {
		t.Fatal("transient pool not given")
	}
	if v.Hold("acts unrecoverable", nodes.Pool{Kind: world.HealthPool, Most: 5, Start: 5, ActAsUnrecoverable: true}) != Given {
		t.Fatal("acting unrecoverable pool not given")
	}
	values := v.Component([]int{world.HealthPool}).Values
	for slot, want := range map[int][4]byte{1: {0, 1, 0, 0}, 2: {1, 0, 0, 1}, 3: {0, 1, 1, 1}} {
		b, _ := values[world.HealthPool*world.PoolsPerKind+slot].([]byte)
		if len(b) != 20 || [4]byte(b[16:]) != want {
			t.Errorf("part %d = %v, want flag bytes %v", slot, b, want)
		}
	}
	if b := values[world.HealthPool*world.PoolsPerKind+4]; b != nil {
		t.Errorf("the own pool became a part: %v", b)
	}
	if p := v.Pools(); p.FlaggedNow[world.HealthPool] != 200+50+25 {
		t.Errorf("flagged health = %v, want 275: the not intrinsic part counts, the transient and acting ones do not", p.FlaggedNow[world.HealthPool])
	}
}

// A temporary part's decay goes out in whole points, its maximum the same as its amount: with fractions the HUD's health
// and maximum fell a moment apart (The Best Defense, 0DDD n3 on 0DF3 n0's pool).
func TestATemporaryPartGoesOutInWholePoints(t *testing.T) {
	v := NewVitals(1, 250, 0, 0)
	if v.Hold("best defense", nodes.Pool{Kind: world.ShieldsPool, Most: 30, Start: 30, Temporary: true, ID: 0x249D}) != Given {
		t.Fatal("temporary pool not given")
	}
	for _, step := range []struct{ take, want float32 }{{0.3, 30}, {0.4, 30}, {0.3, 29}, {28.5, 1}} {
		v.HurtParts(0x249D, float64(step.take))
		b, _ := v.Component([]int{world.ShieldsPool}).Values[world.ShieldsPool*world.PoolsPerKind+1].([]byte)
		if len(b) != 20 {
			t.Fatalf("no temporary part: %v", b)
		}
		most := math.Float32frombits(binary.LittleEndian.Uint32(b[4:]))
		now := math.Float32frombits(binary.LittleEndian.Uint32(b[8:]))
		if most != step.want || now != step.want {
			t.Fatalf("after taking %v: sent %v of %v, want %v of %v", step.take, now, most, step.want, step.want)
		}
	}
}

// Five Best Defense parts at the graph's cap of 150 (0DF3 n3/n6/n0 gives min(gain, 150 - now)), a little decay and the
// top-up back to 150: the parts go out whole and add up to 150, and so do the HUD's totals. Each rounded up on its own,
// they showed 151 (the user, 2026-11-12: "best defense can go up past 150").
func TestTemporaryPartsAtTheCapShowTheCap(t *testing.T) {
	v := NewVitals(1, 250, 0, 0)
	for i := range 5 {
		v.Hold(i, nodes.Pool{Kind: world.ShieldsPool, Most: 30, Start: 30, Temporary: true, ID: 0x249D})
	}
	v.HurtParts(0x249D, 0.3)
	v.Hold(5, nodes.Pool{Kind: world.ShieldsPool, Most: 0.3, Start: 0.3, Temporary: true, ID: 0x249D})
	if now, most := v.shownTotals(); now != 400 || most != 400 {
		t.Fatalf("totals %v of %v, want 400 of 400", now, most)
	}
	values := v.Component([]int{world.ShieldsPool}).Values
	var sum float32
	for slot := 1; slot <= 6; slot++ {
		b, _ := values[world.ShieldsPool*world.PoolsPerKind+slot].([]byte)
		if len(b) != 20 {
			t.Fatalf("slot %d: no temporary part: %v", slot, b)
		}
		most := math.Float32frombits(binary.LittleEndian.Uint32(b[4:]))
		now := math.Float32frombits(binary.LittleEndian.Uint32(b[8:]))
		if now != most || now < 1 || now != float32(math.Trunc(float64(now))) {
			t.Fatalf("slot %d sent %v of %v, want a whole point or more, the same as its maximum", slot, now, most)
		}
		sum += now
	}
	if sum != 150 {
		t.Fatalf("the parts add up to %v, want 150", sum)
	}
}

// The HUD's number and maximum (shownTotals, for SetHealth) count a decaying temporary part in whole points, as the bar.
func TestTheHUDTotalsCountATemporaryPartInWholePoints(t *testing.T) {
	v := NewVitals(1, 250, 0, 0)
	v.Hold("best defense", nodes.Pool{Kind: world.ShieldsPool, Most: 30, Start: 30, Temporary: true, ID: 0x249D})
	v.HurtParts(0x249D, 0.7)
	if now, most := v.shownTotals(); now != 280 || most != 280 {
		t.Fatalf("totals %v of %v, want 280 of 280", now, most)
	}
	v.HurtParts(0x249D, 0.3)
	if now, most := v.shownTotals(); now != 279 || most != 279 {
		t.Fatalf("totals %v of %v, want 279 of 279", now, most)
	}
}
