// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math/rand"
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// readsDynamicByChains is readsDynamic as it was before the breadth-first search: every chain followed to depth 8.
func readsDynamicByChains(s *runtime.State, depth int) bool {
	if depth > 8 {
		return false
	}
	for _, v := range s.Watched() {
		for _, link := range v.Links {
			if link.State == s || !link.State.Active {
				continue
			}
			if !isStackClass(link.State.Node.Class) || readsDynamicByChains(link.State, depth+1) {
				return true
			}
		}
	}
	return false
}

// The breadth-first readsDynamic answers what following every chain answered, on random graphs of stacks and other states,
// active and not, with self links, cycles and chains longer than the depth cut.
func TestReadsDynamicAnswersAsEveryChainDoes(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(1))
	classes := []string{"STUStatescriptStateStack", stuname.STUStatescriptStateStackAnimParam, "STUStatescriptStateChaseVar"}
	trues := 0
	for round := 0; round < 3000; round++ {
		n := 2 + rng.Intn(14)
		if round%10 == 0 {
			n = 20 + rng.Intn(20) // more stacks than readsDynamic's list holds on the stack
		}
		states := make([]*runtime.State, n)
		for i := range states {
			class := classes[rng.Intn(2)]
			if rng.Intn(8) == 0 {
				class = classes[2]
			}
			states[i] = &runtime.State{Node: &graph.Node{Class: class}, Active: true}
		}
		vars := make([]*runtime.Var, 1+rng.Intn(n))
		for i := range vars {
			vars[i] = &runtime.Var{}
			for range rng.Intn(4) {
				vars[i].Links = append(vars[i].Links, runtime.Link{State: states[rng.Intn(n)]})
			}
		}
		for _, s := range states {
			for range rng.Intn(3) {
				s.Watch(vars[rng.Intn(len(vars))])
			}
		}
		for _, s := range states {
			s.Active = rng.Intn(6) != 0
		}
		for _, s := range states {
			for depth := 0; depth <= 9; depth++ {
				want := readsDynamicByChains(s, depth)
				if got := readsDynamic(s, depth); got != want {
					t.Fatalf("round %d, depth %d: %v, every chain says %v", round, depth, got, want)
				}
				if want {
					trues++
				}
			}
		}
	}
	if trues == 0 {
		t.Fatal("no graph had a dynamic read")
	}
}
