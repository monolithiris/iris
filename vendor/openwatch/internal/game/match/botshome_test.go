// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/runtime"
)

// A training shooter pushed off its home walks back: its 0xB92 n10 is "at home" while it is within 0.4 m of the place it
// noted (#7138) and STUConfigVarAIIsPathFollowing does not hold, so a push away begins the false
// branch n12 (the move back), which never began while the bots only stood.
func TestAPushedShooterBeginsItsWayHome(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	if len(m.bots) == 0 {
		t.Skip("no training bots in the data")
	}
	a.run(1)
	shooters := 0
	for _, b := range m.bots {
		if br := m.brains[b.NoticeEntity]; br != nil && !br.failed && shooter(br) {
			if mv := (arena{m}).BotMover(b); mv != nil {
				mv.KnockFrom(func([3]float64) ([3]float64, bool) { return [3]float64{6, 5, 0}, true })
				shooters++
			}
		}
	}
	if shooters == 0 {
		t.Skip("no shooter (0xB92) bot with a mover in the data")
	}
	begun := 0
	seen := map[*botBrain]bool{}
	for range 62 * 4 {
		a.step()
		for _, br := range m.brains {
			if s := shooterState(br, 12); s != nil && s.Active && !seen[br] {
				seen[br] = true
				begun++
			}
		}
	}
	if begun == 0 {
		t.Errorf("none of %d pushed shooters began 0xB92 n12 (the way home)", shooters)
	}
}

// shooterState is the state of node pos of the brain's 0xB92 instance, nil without one.
func shooterState(br *botBrain, pos int) *runtime.State {
	if br == nil || br.script == nil || br.script.Comp == nil {
		return nil
	}
	for _, in := range br.script.Comp.Instances() {
		if in.Graph == nil || in.Graph.Index != 0xB92 {
			continue
		}
		for _, s := range in.States() {
			if s.Node != nil && s.Node.Pos == pos {
				return s
			}
		}
	}
	return nil
}

// shooter says the brain runs the shooter's graph 0xB92.
func shooter(br *botBrain) bool {
	if br == nil || br.script == nil || br.script.Comp == nil {
		return false
	}
	for _, in := range br.script.Comp.Instances() {
		if in.Graph != nil && in.Graph.Index == 0xB92 {
			return true
		}
	}
	return false
}
