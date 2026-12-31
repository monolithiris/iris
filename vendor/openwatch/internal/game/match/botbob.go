// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// B.O.B. as a player or a bot falls in as he does to Ashe and walks from then on, at his own 2.2 m/s (DATA). The fall and his stance are
// 0x1537's, which Ashe's ultimate 0x1536 n3 plays on him: n64 and n65 give his set the category 0x28:21D, without which it poses him
// in the first frame of his fall 0xA0:60CB, 3 to 5 m over the ground he walks on (DATA, set 0x966; live 2026-12-29). So the script
// stays on him for good. Its charge n33 is left out by the flag that says it is over (#7121, n54), and with it all that has him stand.
const (
	bobHero   = guidname.HeroBOB
	bobScript = 0x1537

	// the parameters 0x1536 n3 gives: the charge's seconds, those he stays (0x1536 n26: for good), and how far he was thrown up
	bobRunSeconds  = 0x5D4
	bobStaySeconds = 0x5D3
	bobThrownUp    = 0x326
	bobStays       = 9999.0

	bobRanVar   = 7121 // the charge is over
	bobFallVar  = 8612 // over 0 for the fall's first half second
	bobFalls    = 38   // the fall's animation
	bobFallEnds = 67   // the action that ends it; only the charge's animations run it
	bobWaits    = 77   // waits for the ground and begins the charge: ended, as #7121 is not sent to his own client, which would begin it
	bobThrown   = 195  // throws him forward, 10 m/s for 0.5 s

	bobThrow = 6.0 // metres of floor he needs ahead for it
)

// stepBobs plays each B.O.B.'s new body its way in, and ends the fall once he stands, as the script's charge would (n177).
func (m *Match) stepBobs() {
	for _, p := range m.players {
		if p.hero.GUID != bobHero || p.gone || !p.hasBody || p.bodyScript == nil || p.mover == nil || m.combat.IsDead(p) {
			continue
		}
		comp := p.bodyScript.Comp
		inst := comp.Running(bobScript)
		if inst == nil {
			g := m.deps.Graphs.Graph(bobScript)
			if g == nil || p.bobBody == p.body {
				continue
			}
			p.bobBody = p.body
			if o := m.chargeOf(p); o != nil {
				p.mover.Yaw = o.mover.Yaw
			}
			inst = comp.Launch(runtime.Launch{Graph: g, Sender: p.body, Params: &runtime.Params{ByID: map[int]expr.Value{
				bobRunSeconds: data.Float(0), bobStaySeconds: data.Float(bobStays), bobThrownUp: data.Float(0),
			}}})
			if inst == nil {
				continue
			}
			inst.WriteRestarting(expr.VarRef{Scope: expr.InstanceScope, ID: bobRanVar}, data.Float(1))
			if !m.floorAhead(p, bobThrow) {
				endNode(inst, bobThrown)
			}
		}
		endNode(inst, bobWaits)
		left := inst.FindVar(expr.InstanceScope, bobFallVar, false)
		if nodeOn(inst, bobFalls) && !p.mover.Airborne() && (left == nil || expr.Float(left.Value()) <= 0) {
			inst.RunNode(inst.Graph.Node(bobFallEnds), nil)
		}
	}
}

// bobFalls reports whether the player is a B.O.B. on his way in.
func (p *Player) bobFalls() bool {
	if p.hero.GUID != bobHero || p.bodyScript == nil {
		return false
	}
	inst := p.bodyScript.Comp.Running(bobScript)
	return inst != nil && nodeOn(inst, bobFalls)
}

// floorAhead reports whether the player can be moved that far the way he faces: no wall, and floor all the way.
func (m *Match) floorAhead(p *Player, far float64) bool {
	w := m.baseWorld()
	if w == nil {
		return true
	}
	dx, dz := math.Sincos(float64(p.mover.Yaw) * 2 * math.Pi / 65536)
	at, f := p.mover.Position, floor{w: w}
	if _, hit := f.Wall(at[0], at[1]+strafeChest, at[2], dx, dz, far); hit {
		return false
	}
	for d := 1.0; d <= far; d++ {
		if _, ok := f.Ground(at[0]+dx*d, at[2]+dz*d, at[1]+strafeChest, at[1]-strafeDrop); !ok {
			return false
		}
	}
	return true
}

func nodeOn(inst *runtime.Instance, pos int) bool {
	for _, st := range inst.States() {
		if st.Node.Pos == pos && st.Active {
			return true
		}
	}
	return false
}

func endNode(inst *runtime.Instance, pos int) {
	for _, st := range inst.States() {
		if st.Node.Pos == pos && st.Active {
			st.End(false)
		}
	}
}
