// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"math"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/projectiles"
)

// A shot record carries its spread as the client's reader takes it: a presence bit after the shot counter, then the
// 32 bits of the cone in radians into the record's +0x08, which the other clients' spawner lays the shot's projectiles with
// . A record with no spread has the bit clear, and reads as before.
// Catches: a spread volley's record sent with no cone (its copies on the other clients flying straight along the aim), or a
// cone written where the reader does not take it.
func TestAShotRecordCarriesItsCone(t *testing.T) {
	t.Parallel()
	for _, cone := range []float32{0.0349066, 0} {
		record := projectiles.ShotRecord{Frame: 120, Instance: 7, State: 14, Activation: 3, Origin: [3]float64{1, 2, 3},
			Direction: [3]float64{0, 0, 1}, IDs: []uint32{0x80000005, 0x80000006}, Volleys: 1, Cone: cone}
		data, _ := projectiles.ShotEvents([]projectiles.ShotRecord{record}).Bytes()
		c, err := readCh2(bits.NewReader(data))
		if err != nil {
			t.Fatalf("cone %v: %v", cone, err)
		}
		if len(c.Shots) != 1 {
			t.Fatalf("cone %v: %d shots read", cone, len(c.Shots))
		}
		s := c.Shots[0]
		if math.Float32bits(s.Cone) != math.Float32bits(cone) || s.Instance != 7 || s.State != 14 ||
			s.Origin != [3]float32{1, 2, 3} || len(s.IDs) != 2 || s.IDs[1] != 0x80000006 {
			t.Errorf("cone %v: read %+v", cone, s)
		}
	}
}
