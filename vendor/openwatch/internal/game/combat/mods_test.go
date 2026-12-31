// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat_test

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/game/combat"
)

// Catches: a damage or healing modifier that scales a strike or a heal by the wrong factor.
// Oracle: 240 cases of testdata/status_scaled.txt that Gibraltar's retired C++ worked out (ccc8a8563c). It proves that the two
// programs agree, not that the client does.
func TestTheScalingOfGibraltarsCases(t *testing.T) {
	f, err := os.Open("testdata/status_scaled.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	bits := func(s string) float64 {
		n, err := strconv.ParseUint(s, 16, 64)
		if err != nil {
			t.Fatal(err)
		}
		return math.Float64frombits(n)
	}
	cases := 0
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		ask, answer, ok := strings.Cut(line, "\t")
		w := strings.Fields(ask)
		if !ok || len(w) != 20 || w[0] != "status" || w[1] != "scaled" {
			t.Fatalf("a case that does not read: %q", line)
		}
		amount, heal := bits(w[2]), w[3] != "0"
		var m [2]combat.Mods
		at := 4
		for k := range m {
			for a := range m[k].Add {
				m[k].Add[a] = bits(w[at])
				at++
			}
			for a := range m[k].Mul {
				m[k].Mul[a] = bits(w[at])
				at++
			}
		}
		got := combat.Scaled(amount, heal, &m[0], &m[1])
		if want := strings.TrimSpace(answer); fmt.Sprintf("%016x", math.Float64bits(got)) != want {
			t.Errorf("%s: %016x, want %s", ask, math.Float64bits(got), want)
		}
		cases++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if cases != 240 {
		t.Fatalf("%d cases, want 240", cases)
	}
}
