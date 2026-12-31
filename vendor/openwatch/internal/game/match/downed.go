// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// A mission's incapacitation (docs/RETRIBUTION.md, "Round 5"), played by the game's own graphs (DATA, graph F45, 125E,
// 125B, 100B):
//
// - The mission mode's team 0 body script 0xF45 (the 0C5 record's m_teams[0].m_bodyScript) sets #8837 = 45 at its entry (n119)
// and plays 0x125E (n32) for the body's life. The authored team body runs through the shared body-script engine;
// startDowned supplies the older standalone fallback only when that team body is unavailable.
// - 0x125E waits on the dead flag (#478e) and the mode's #10335e (0x100B n122 sets it 3 s into the play stage). Dead, its
// countdown #8836e runs from #8837 to 0 (n18) unless a teammate revives; at 0 it sends 0x709 to the mode, whose 0x100B n24
// ends the mission lost (n130, 0x71B). It plays 0x125B on the teammates within 10 m (n15, n62); 0x125B holds 0x9FB on the
// downed body while its player stands within #422 = 3.2 m (n0, n15), and 0x125E then fills #9841e up to #9842e (n33), the
// revive time: the difficulty's base (#14338: 3, 3, 4, 5 s) plus #688, which each down adds to and which decays at 1/30 per
// second (n56, n55). Full, it sends 0x6FB to the body, where 0xF45 n6 resurrects it (STUStatescriptActionRespawn).
// - The player stays down: the respawn waits (downedWait), as 0xF45 sends no respawn time.
//
// The Respawn action of 0xF45 n6 is deferred until outside the executing component. A fallback without the team body
// also polls the original revive progress, through stepDowned.
const (
	downedGraph      = 0x125E
	downedSecondsVar = 8837
	downedSeconds    = 45
	downedLeftVar    = 8836 // the countdown's seconds left (0x125E n18, #8836e)
	reviveProgress   = 9841
	reviveNeeded     = 9842
	// reviveDroneVar is #9941e, the revive drone's entity definition: 0xF45's entry (n2 -> n22) sets it to 0x1AA5, and 0x125E's
	// switch on it (state 21) makes the drone (CreateEntity of #9941e) and plays 0xE9F on it (its attach and effects 0x1D31/0x1D32).
	// Unset, 0x125E made no drone (round 45, live: "reviving has no respawn-drone animation"). DATA: graphs XML 0xF45, 0x125E, 0xE9F.
	reviveDroneVar = 9941
	// downedWait is a downed player's respawn wait: never within a mission (the graphs end it lost first).
	//lint:ignore U1000 kept for work in progress on this branch; not called yet
	downedWait = 1e6
)

// downs reports whether the player is downed rather than killed when its health runs out: a player of a mission's team.
func (m *Match) downs(p *Player) bool { return m.waves != nil && p.bot == nil && p.team == 0 }

// startDowned plays the incapacitation graph on a mission player's new body (0xF45 n119, n32).
func (m *Match) startDowned(p *Player, script *driver.BodyScript) {
	if !m.downs(p) || script == nil {
		return
	}
	script.World.Safe = m.missionGround
	if p.modeBody {
		return // the authored team body starts its own incapacitation graph
	}
	g := m.deps.Graphs.Graph(downedGraph)
	if g == nil {
		m.warnf("no incapacitation graph %X in the data", downedGraph)
		return
	}
	script.Comp.Set(reviveDroneVar, expr.Asset{GUID: guidname.EntityReviveDrone}) // 0xF45's entry n2 -> n22, which the server does not run
	script.Comp.Launch(runtime.Launch{Graph: g, Policy: runtime.LaunchKeep, Sender: p.body, Instigator: p.body,
		Schema: []runtime.VarValue{{Scope: expr.InstanceScope, ID: downedSecondsVar, Value: downedSeconds}}})
}

// startMissionCamera plays round 22's slice of the mission's body script 0xF45 (introSlice) on a mission player's new body
// once: live round 25, the teammate cards of the mission HUD came on only when the first special's cut-scene launched it on
// the bodies, and stayed (INFERRED: the client runs 0xF45's own parts, the cards' among them, once its instance is on the body;
// retail ran 0xF45 on every mission body for the whole mission, 0x0230000000000025's m_bodyScript). The slice waits on 0x9DB.
func (m *Match) startMissionCamera(p *Player, script *driver.BodyScript) {
	if !m.downs(p) || script == nil || p.modeBody {
		return
	}
	if body, ok := m.modeBodyGraph(p); ok && body != introGraph { // a slice of the mode's own body script: another mode's has none
		return
	}
	if slice := m.introSlice(); slice != nil {
		script.Comp.Launch(runtime.Launch{Graph: slice, Policy: runtime.LaunchKeep, Sender: p.body, Instigator: p.body})
	}
}

// safeGround reports whether no kill volume of the map holds the point or lies within safeDepth under it: the last ground 0x125E
// keeps and puts a downed body back on (driver.BodyWorld.Safe). Live 2026-10-28 (match C62F): a player who fell in a canal
// stayed there down, out of his teammate's reach, and his countdown's end (0x709) lost the mission 45 s later. The depth is the
// server's (INFERRED): a canal's floor (-2.25) lies 1.7 m over Rialto's volume (top -3.91), its quays (0.3) 4.2 m.
func (m *Match) safeGround(point [3]float64) bool { return m.safeOver(point, safeDepth) }

func (m *Match) safeOver(point [3]float64, depth float64) bool {
	below := [3]float64{point[0], point[1] - depth, point[2]}
	for _, v := range m.volumes {
		if v.Lethal() && (v.Inside(point) || v.Inside(below)) {
			return false
		}
	}
	// Some authored worlds (including Uprising's London) encode lethal
	// boundaries as collision solids rather than damage-area placeables.
	// Use the same geometry the character mover tests, at the existing depth.
	if m.earlier() && m.deps != nil && m.deps.Collision != nil {
		if world := m.collisionWorld(); world != nil {
			if _, inside := world.OutOfWorld(point); inside {
				return false
			}
			if _, inside := world.OutOfWorld(below); inside {
				return false
			}
		}
	}
	return true
}

const (
	safeDepth = 2.0
	// bodyDepth is bodySafeGround's depth, INFERRED between two floors measured on Rialto: a canal's bed lies up to 1.66 m over the
	// volume, the rotunda's floor 1.71 m and the extraction terrace's 1.84 m. At safeDepth a player downed there went back to the
	// street, behind the doors that shut as the hold begins.
	bodyDepth = 1.68
)

// missionGround is STUConfigVarIsPositionOnMainPathIsland for a mission body (driver.BodyWorld.Safe): the point is on one of the map's
// authored main islands and bodySafeGround. A ledge or a roof beside the way kills no one, but no teammate gets there: a body downed on
// one lies on the last main ground too. Without navigation it is bodySafeGround.
func (m *Match) missionGround(point [3]float64) bool {
	if grid := m.navigation(); grid != nil {
		if island, on := grid.ColumnIsland(f32x3(point)); !on || !island.Main {
			return false
		}
	}
	return m.bodySafeGround(point)
}

// bodySafeGround is missionGround's part about the world's kills: the ground under the point is safeGround, and no other
// kill marker of the world's kills (stepKillVolumes) is there either: no out-of-world solid holds it or lies within bodyDepth under
// it (the maps without a damage area, King's Row, Havana..., have those under their drops instead), and it is no not-walkable clip
// floor over a marker (clipOverMarker). 0x125E asks it of the body's own place: alive, to keep the last safe ground #10384e (n116
// -> n120 on the ground, the cast hit of n97 -> n89 -> n85 in the air), and down, whether to move the body there (n320 -> n324 ->
// n415 -> n420 TeleportTo 1.8 s after the down, then n424 sets 653 CanResurrect), so a body downed over a death plane lies, and is
// revived, on #10384e. s94 (PvE report "Resurrections in death planes cause players to be resurrected onto the death plane and
// dying instantly again"): safeGround alone missed the out-of-world solids and the clip floors, so a body the world downed there
// read safe, stayed, and was revived into the marker. The ground is the first under the point within bodyGroundReach (n97's cast
// length): a down in the air is judged by the ground the falling body lands on (stepDeadBody), and
// no ground there is not safe. INFERRED: the client's answer is native and not read; read as "the world does not kill a body
// standing there", the server's own kills (killvolumes.go).
func (m *Match) bodySafeGround(point [3]float64) bool {
	w := m.baseWorld()
	if w == nil {
		return m.safeOver(point, bodyDepth)
	}
	g, ok := w.Ground(point[0], point[2], point[1]+bodyGroundAbove, point[1]-bodyGroundReach, collision.Mover)
	if !ok {
		return false
	}
	ground := [3]float64{point[0], g.Y, point[2]}
	below := [3]float64{ground[0], ground[1] - bodyDepth, ground[2]}
	return m.safeOver(ground, bodyDepth) && m.inKillMarker(ground) == "" && m.inKillMarker(below) == "" && m.clipOverMarker(ground) == ""
}

const (
	bodyGroundAbove = 0.5  // m: the ground under a point is looked for from this far over it (a foot on a step)
	bodyGroundReach = 40.0 // m: down to this far under it, 0x125E n97's castLength
)

// stepDowned revives the downed players whose revive is full (0x125E n33 reached #9842e). 0xF45 n6's resurrect is a Respawn with
// m_isResurrection true, in place (DATA), and a respawn gives a new body where the old one lay (docs/KNOWN-GAPS.md, the respawn in
// place; main's controllerRespawn): the client keeps a death of its own on the body that died, which no message ends. Live
// 2026-11-03 (match A2C3, 21:52:49): a revive on the kept body left its player lying on the ground, unable to move, while the
// server had him alive at full health and the units shot him.
// Authored team bodies take the deferred Respawn action instead, retaining their declared incapacitation state.
func (m *Match) stepDowned() {
	for _, p := range m.players {
		if !m.downs(p) || p.modeBody || p.gone || !p.hasBody || p.bodyScript == nil || !m.combat.IsDead(p) {
			continue
		}
		comp := p.bodyScript.Comp
		got, need := comp.EntityVar(reviveProgress, false), comp.EntityVar(reviveNeeded, false)
		if got == nil || need == nil || expr.ToFloat(need.Value(), 0) <= 0 || expr.ToFloat(got.Value(), 0) < expr.ToFloat(need.Value(), 0) {
			continue
		}
		old, hero, at := p.body, p.hero, m.placeOfPawn(p)
		// round 27 (item 10): a hero picked while down (pickedWhileDead) waited for a respawn, which a mission never gives
		// (its players are revived): it comes with the revive. INFERRED: retail's own rule for a downed pick is not read.
		if picked, ok := m.pickable(p, p.picked.Get()); p.picked.IsSet() && ok {
			hero = picked
			p.picked.Clear()
		}
		m.switchHeroAt(p, hero, &at)
		m.combat.ForgetVitals(old)
		m.tellSpawned(p)
		m.logf("%s is revived", p.name)
	}
}

// logBledOut names the downed players whose countdown ran out, as the mission ends (round 44: live match 3D2F's loss at 04:55:46
// was Test's down of 04:55:01 running out, 0x125E n16's 0x709 into 0x100B n24 -> n25 -> 0x71B with reason 0x450 = 2, not the
// count of the living players, n18 -> n19, reason 1; the log said neither).
func (m *Match) logBledOut() {
	for _, p := range m.players {
		if !m.downs(p) || p.gone || p.bodyScript == nil || !m.combat.IsDead(p) {
			continue
		}
		if v := p.bodyScript.Comp.EntityVar(downedLeftVar, false); v != nil && expr.ToFloat(v.Value(), 1) <= 0 {
			m.logf("%s's down ran out (%d s unrevived): the mission is lost", p.name, downedSeconds)
		}
	}
}
