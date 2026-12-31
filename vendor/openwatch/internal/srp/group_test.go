// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package srp

import (
	"math/big"
	"testing"
)

// arctanInv is arctan(1/n) * 2^bits, truncated, by the alternating series.
func arctanInv(n int64, bits uint) *big.Int {
	nn := big.NewInt(n * n)
	term := new(big.Int).Div(new(big.Int).Lsh(big.NewInt(1), bits), big.NewInt(n))
	sum := new(big.Int).Set(term)
	for k := int64(3); term.Sign() != 0; k += 2 {
		term.Div(term, nn)
		part := new(big.Int).Div(term, big.NewInt(k))
		if (k/2)%2 == 1 {
			sum.Sub(sum, part)
		} else {
			sum.Add(sum, part)
		}
	}
	return sum
}

// piFloor is floor(pi * 2^bits) from Machin's formula pi = 16 arctan(1/5) - 4 arctan(1/239), computed with guard bits.
func piFloor(bits uint) *big.Int {
	const guard = 96
	pi := new(big.Int).Mul(big.NewInt(16), arctanInv(5, bits+guard))
	pi.Sub(pi, new(big.Int).Mul(big.NewInt(4), arctanInv(239, bits+guard)))
	return pi.Rsh(pi, guard)
}

func TestGroupIsTheFormula(t *testing.T) {
	n := new(big.Int).Lsh(big.NewInt(1), 3072)
	n.Sub(n, new(big.Int).Lsh(big.NewInt(1), 3008))
	n.Sub(n, big.NewInt(1))
	inner := piFloor(2942)
	inner.Add(inner, big.NewInt(1690314))
	n.Add(n, inner.Lsh(inner, 64))
	if n.Cmp(groupN) != 0 {
		t.Fatalf("the formula gives %x, the constant is %x", n, groupN)
	}
	if groupN.BitLen() != 3072 || len(nBytes) != groupLen {
		t.Errorf("N has %d bits and %d bytes", groupN.BitLen(), len(nBytes))
	}
	if groupG.Cmp(big.NewInt(5)) != 0 {
		t.Errorf("g = %v", groupG)
	}
}
