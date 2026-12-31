// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import "openwatch/internal/game/fixedrand"

// clientRandoms is the client's table of random words, which its spread models draw from (package fixedrand: the 16,384
// words fills from SFMT-19937 seeded with 1).
var clientRandoms = fixedrand.Table

// clientRandomIndex is: the index a spread model draws a projectile's turns from, by the shot's seed, the shot's
// number in its volley and the projectile's place in the shot: the low 16 bits of the table's word at 131 seed + 23 number +
// 3 place, modulo 16384.
func clientRandomIndex(seed uint16, number, place int) uint32 {
	at := 131*uint32(seed) + 23*uint32(number) + 3*uint32(place)
	return uint32(uint16(clientRandoms()[at&0x3FFF])) & 0x3FFF
}
