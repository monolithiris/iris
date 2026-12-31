// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/world"
)

// Baptiste's Immortality Field 0x1761 plays its cooldown script 0x293E on his controller, and the client ends that script itself when
// the cooldown runs out. Its undo of that end uses the instance without a check that it exists, so the game crashed 26 s
// after every field (2026-12-23): the instance may go only after a C = 1 that told its end reached the client (rollback.holds).
func TestBaptistesCooldownScriptGoesOnlyAfterTheClientUndidItsEnd(t *testing.T) {
	t.Parallel()
	const cooldownScript = 0x293E
	const twoCorrections = -1
	for name, every := range map[string]int{"no loss": 0, "every third chunk is lost": 3, "the first two C = 1 after its end are lost": twoCorrections} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			sent, lost, ended := 0, map[int]bool{}, 0
			a := newBenchWith(t, practice([2]int{1, 0}), nil)
			p := a.join(1, "Bap", 0)
			view := viewOf(t, a, p)
			a.ackDelay(p, pingTrip, func(u *world.EntityUpdate) bool {
				sent++
				if u.Entity == p.entity && every > 0 && sent%every == 0 {
					lost[u.ChunkLast] = true
				}
				if u.Entity == p.entity && every == twoCorrections && ended > 0 && len(lost) < 2 {
					for _, applied := range view.Entity(p.entity).Applied {
						if applied.Frame.Last == u.ChunkLast && applied.Tick >= ended && applied.Frame.Correction {
							lost[u.ChunkLast] = true
						}
					}
				}
				return lost[u.ChunkLast] && u.Entity == p.entity
			})
			a.spawn(p)
			a.run(2)
			a.pick(p, heroNamed(t, "Baptiste"))
			a.run(3)
			id := 0
			a.play(p, 0x10, 0.2)
			for start := a.tick; a.tick-start < 62*30; {
				a.play(p, 0, 0.016)
				live := 0
				for _, inst := range p.controller.Comp.Instances() {
					if inst.Graph.Index == cooldownScript {
						live = inst.ID
					}
				}
				if id != 0 && live == 0 && ended == 0 {
					ended = a.tick
				}
				id = max(id, live)
			}
			if id == 0 || ended == 0 {
				t.Fatalf("the cooldown script did not run and end on the controller (instance %d, end %d)", id, ended)
			}
			corrected, off, gone := 0, false, 0
			for _, applied := range view.Entity(p.entity).Applied {
				if applied.Tick < ended || lost[applied.Frame.Last] {
					continue
				}
				inst := applied.Frame.Instances[id]
				if inst != nil && inst.Gone && gone == 0 {
					gone = applied.Tick
				}
				if applied.Frame.Correction && gone == 0 {
					corrected = applied.Tick
					off = inst != nil && len(inst.States) > 0 && !inst.States[0].Active
				}
			}
			if gone == 0 {
				t.Fatal("the client was never told the script is gone")
			}
			if every == twoCorrections && len(lost) != 2 {
				t.Errorf("%d chunks lost, want two", len(lost))
			}
			if corrected == 0 || !off {
				t.Errorf("the script went %d ticks after its end with no C = 1 before it that told its states off (last at %d)", gone-ended, corrected)
			}
		})
	}
}
