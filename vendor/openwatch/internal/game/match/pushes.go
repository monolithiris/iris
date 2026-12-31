// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/runtime"
)

// pushWatch is what stepPushes saw of a body since the push given at at: whether it has been in the air after it (the
// knock's own hop aside) and whether its jump flag was set at the last tick.
type pushWatch struct {
	at          float64
	air, jumped bool
}

// stepPushes ends the push of each body that landed after it, or that jumped (a jump of its own): a death from the world
// after that is its own, not the pusher's (combat.EndPush). It runs after the kill volumes (stepObjects), so a landing inside
// one or on a kill floor is still the pusher's kill. INFERRED from glorp-doom's Match.stepPushes, whose sources are none
// about 1.74 nor measured in the game: Blizzard's Workshop text of Set Environment Credit Player (PTR 2020-10-20: "die to
// the environment before landing on the ground"), Geoff Goodman on stream (2019-02: "landing on flat ground should erase
// environmental kill credit") and KarQ's tests (r/OverwatchUniversity cuwneg, 2019-08). While a graph the pusher launched
// on the body still runs (Rocket Punch's 0D07, the uppercut's 0E7D) the body's touch-downs are the knock's own hops (0D07
// pops its target at 1 m/s and slides it on), not a landing.
// shortcut: a self-hit's end of an enemy's push (a blast of its own with self damage, glorp-doom's Player.Push) is not
// ported; add it when a rocket jump after a push is credited wrongly.
func (m *Match) stepPushes() {
	for _, p := range m.players {
		if p.gone || !p.hasBody || m.combat.IsDead(p) {
			continue
		}
		push, at, ok := m.combat.PushOf(p.body)
		if !ok {
			continue
		}
		jumped := p.mover.Flags()&mover.Jumped != 0 // set by a jump, cleared by a push's lift
		if p.pushWatch.at != at {
			p.pushWatch = pushWatch{at: at, jumped: jumped}
		}
		switch {
		case jumped && !p.pushWatch.jumped:
			m.combat.EndPush(p.body)
		case m.knocking(p, push.Instigator):
			p.pushWatch.air = false
		case p.pushWatch.air && !p.mover.Airborne():
			m.combat.EndPush(p.body)
		case p.mover.Airborne():
			p.pushWatch.air = true
		}
		p.pushWatch.jumped = jumped
	}
}

// knocking reports whether a graph the pusher launched still runs on p's body.
func (m *Match) knocking(p *Player, by uint32) bool {
	return p.bodyScript != nil && slices.ContainsFunc(p.bodyScript.Comp.Instances(), func(inst *runtime.Instance) bool {
		return inst.Launched && inst.Instigator == by
	})
}
