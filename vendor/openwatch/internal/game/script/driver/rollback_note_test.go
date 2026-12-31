// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math/rand"
	"testing"
)

// Catches: a look that keeps fewer keys of the stepping (note's told looks list no keys while none is held) answering
// otherwise than a value kept for every key a look found changed: a key reads true when its last change was the stepping's,
// reverts included.
func TestRollbackNoteAnswersAsEveryChangeNoted(t *testing.T) {
	random := rand.New(rand.NewSource(3))
	snap := func(values []int) *Snapshot {
		s := newSnapshot(0)
		for id, v := range values {
			s.Vars.Put(VarKey{1, id}, SnapVar{Value: float64(v)})
		}
		return s
	}
	for round := range 300 {
		values := make([]int, 5)
		r := &rollback{seen: snap(values), stepped: map[Key]bool{}}
		every := map[Key]bool{}
		for look := range 40 {
			for range random.Intn(3) {
				values[random.Intn(len(values))] = random.Intn(3)
			}
			now, stepping := snap(values), random.Intn(3) == 0
			for _, k := range appendHeldChanges(nil, r.seen, now) {
				every[k] = stepping
			}
			r.note(&BodyScript{}, now, stepping)
			for id := range values {
				if k := (Key{Kind: KindVar, A: 1, B: id}); r.stepped[k] != every[k] {
					t.Fatalf("round %d look %d: %s reads %v, the last change of it was the stepping's: %v", round, look, k, r.stepped[k], every[k])
				}
			}
		}
	}
}
