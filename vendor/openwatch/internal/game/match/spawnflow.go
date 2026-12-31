// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
)

// How a player whose controller runs from its graph (fromGraph) comes into the world. The pick makes no body. The graph
// keeps it (0x3369), and once the assembly is over and the player is in a spawn room it asks the mode by 0x685. The mode's
// spawn manager (0C8F) answers by 0x687 with a point that has the team's tag, and StateHero asks for the hero there
// (driver.BodyWorld.Spawn, controllerSpawn).
//
// A dead body's graph 0C8E sends the request when the respawn time is over, and the controller's Respawn
// (controllerRespawn) puts the pawn at the point named. That is where combat's timer would have acted, which is off for
// such a body. StateHero and Respawn themselves are the server's alone: nodes/spawn.go.

// RespawnFromGraph reports whether the graphs bring this player back, so that combat.died does not do it by its timer: a
// controller script is there to answer the request, and the body runs the mode's graph for bodies,
// which sends it (modeBody). Where no controller graph runs (the Practice Range's controller is the hand one, a dummy bot has none)
// the body's request still goes to the mode, which has no entry for it there (modePlay.spawnAnswered is false for 0x13C0) and
// answers nothing, as in: combat's timer brings the body back.
func (p *Player) RespawnFromGraph() bool {
	return p.controller != nil && p.modeBody || p.m.downs(p) // a mission's player is downed and revived, never remade (downed.go)
}

// modeBodyGraph is the body script the mode names for the player's team (0C8E in every 1.74 mode that has one): the mode plays it on
// every hero, whatever runs the player's controller, after commit e1d46d4a (match/controller.go
// teamBodyScript). Beside the respawn request (n2, 0x685) and the room's heal (n35) it makes the hero-swap prompt: the room 0D62 n1
// holds 0x723 on the bodies inside while the mode holds the room's 0x724 up, 0C8E n30 takes it, n66 -> n41 -> n42 holds 0x68A on
// the controller, and n42's n149 runs the client-only n145, which holds 0x725 and makes the client show the prompt. Gated on a
// controller run from its graph, the Practice Range's bodies ran none of it and had no prompt.
func (m *Match) modeBodyGraph(p *Player) (int, bool) {
	entry, ok := m.modeTeamOf(p)
	return entry.Body, ok && entry.Body != graph.NoGraph
}

// fromGraph reports whether the controller's graph makes the player's bodies.
func (m *Match) fromGraph(p *Player) bool { return m.controllerFromGraph() && p.controller != nil }

// controllerSpawn makes the hero a StateHero of the controller asks for, at the place it names. A player who has that hero
// is left alone, as the engine does too with the second request that follows every respawn; if the body is dead, it is for
// Respawn.
func (m *Match) controllerSpawn(p *Player, r nodes.HeroRequest) {
	hero, ok := m.pickable(p, r.Hero)
	if !ok {
		m.warnf("%s's controller asks for the unknown hero %X", p.name, r.Hero)
		return
	}
	if p.gone || p.hasBody && p.hero.GUID == hero.GUID && (m.combat.IsDead(p) || p.skinFor(hero.GUID) == p.skin) {
		return
	}
	var at spawnPoint
	if p.hasBody && !m.combat.IsDead(p) && !r.HasPosition {
		// a hero change on a living pawn keeps where it stands and which way it faces unless its order names a place (a vector),
		// whatever spawn point it names: a pick in the spawn room reaches the StateHero through the mode's 0x687, whose point is
		// the room's (0xC90 n50 -> n51 0x685, n2 -> n3 -> n5 -> n1 -> n95 -> n0 reading `v17153 ? v17154 : v8370`), and the
		// retail game keeps the hero where it was picked; after commit 5a7f3bfb (controller.go
		// ChangeHero, its `living` case). The place request STUStatescriptStateReloader (n220), whose servicing would write v17153/v17154, is
		// not modelled (gap-room-hero-change-place).
		at = m.placeOfPawn(p)
	} else {
		at = m.spawnPlaceOf(p, r.Point, r.Position, r.HasPosition, r.Yaw, r.HasYaw)
	}
	m.logf("%s's controller spawns %s at (%.2f, %.2f, %.2f) facing %.0f", p.name, hero.Name, at.position[0], at.position[1], at.position[2], at.yaw)
	m.switchHeroAt(p, hero, &at)
	m.sendController(p)
}

// dropPawn is the engine's side of the end of the player's controller's StateHero (nodes.PawnDropper): the player has no pawn
// until a StateHero makes one again. Its body, living or dead, goes from every client and its script ends (a pet it drives goes
// with it, and the controls come back: NewBody), as switchHeroAt takes the old body when it makes a new one; the next body is a
// new entity, made where the next order puts it; the ultimate charge is noted for a next body of the same hero (keepUltimate:
// a respawn's rule; whether a round's reset keeps it is UNKNOWN). The player entity's 44 and 75 keep naming the gone body until
// the next one: UNKNOWN what retail sends for "no pawn". After commit 53c435bd (controller.go
// dropPawn).
func (m *Match) dropPawn(p *Player) {
	if p.gone || !p.hasBody {
		return
	}
	old := p.body
	m.keepUltimate(p, p.hero.GUID)
	if p.freshRound {
		p.ultKept = ultKept{} // a round's reset: the next body is a first spawn (markFreshRound)
	}
	m.endPetsAtReset(p, old)
	m.stopBodyScript(p)
	m.combat.ForgetVitals(old)
	if e := p.killCamExit; e != nil {
		e.possession = nil
	}
	p.hasBody = false
	p.NewBody()
	if p.out != nil && p.spawned {
		destroy := world.NewEntityUpdate(old)
		destroy.Op = world.OpDestroy
		p.out.QueueEntities([]*world.EntityUpdate{destroy})
	}
	m.destroyForOthers(p, old)
	m.logf("%s's pawn %08X is gone: the controller's StateHero ended", p.name, old)
}

// endPetsAtReset ends the player's pets but the body when a round's reset takes the pawn (dropPawn, reached two ways, both on the
// mode's 0x669 at the Escort, Assault and Hybrid side swaps and the Elimination rounds: the end of a controller's StateHero, and
// resetFillerPawn for a filler with no controller graph), the set Control's round change ends (0x1CB's 0x5D1: n72 GetAllPets,
// n255 all but the owner, n73 DestroyEntity). INFERRED (user-approved rule): no graph does it at the reset, as none of 0x669's
// listeners (0xC90, 0x13A4, 0x13C1, 0x636) nor the deployables' own graphs end a pet, and the client build has no trace of it:
// STUStatescriptStateHero, STUStatescriptActionGetAllPets and STUStatescriptActionDestroyAllPrimaryPossessables are absent from
// it (server-only), so retail's server did it. The same list (petsOf) and the same destroy as the graph's DestroyEntity; petsOf
// lists only what stands, so the pets a 0x5D1 already ended are not destroyed twice. Body pets (D.Va's mech) go with the body
// in NewBody (retireBodyPets).
func (m *Match) endPetsAtReset(p *Player, body uint32) {
	pets, known := m.petsOf(p.entity)
	if !known {
		return
	}
	for _, id := range pets {
		if e := m.made.Get(id); e != nil && !e.Body && id != body {
			m.made.DestroyEntity(p.entity, id)
		}
	}
}

// controllerRespawn is a Respawn action of the controller: the player's pawn comes back as the same hero at the place
// named. A living one does too: the order 0x5D1 at the end of a round gets here by 0x1CB and the spawn manager. A pawn that
// is not the player's body is left alone (before the first body a request names no pawn and asks
// nothing of the engine); one asked to come back where it lies (m_isResurrection, InPlace: a resurrection) is made again where it stands,
// facing as it faces, after commit 5a7f3bfb (controller.go Respawn).
func (m *Match) controllerRespawn(p *Player, r nodes.RespawnRequest) {
	if p.gone || !p.hasBody {
		return
	}
	for _, target := range r.Targets {
		// The pawn may be a pet the player drives: Echo's Duplicate copy holds all three possession slots, so the mode's 0x5D1 at a
		// round change reaches the copy's 0x1CB, whose 0x685 brings the controller's Respawn with the copy as its target (n70 ->
		// n163; the controller's 0x13C1 n73). It brings Echo back as a death's respawn would; the copy goes with the new body.
		if target != p.body && !(p.driving != nil && p.driving.ID == target) {
			continue
		}
		if r.InPlace && m.waves == nil {
			// a resurrection brings back the hero that died (dropDeadPick): made as the pick, it was a second hero at the corpse,
			// beside the dying one the kill cam exit holds for up to 1 s (beginDeathKillCamExit). Not in a mission: it never
			// respawns, so a pick made while down comes with the revive (round 27 item 10, as stepDowned's)
			m.dropDeadPick(p)
		}
		if r.InPlace && m.reviveInPlace(p) {
			return
		}
		old, oldScript := p.body, p.bodyScript
		at := m.placeOfPawn(p)
		var kept []retainedBodyVar
		if r.InPlace {
			kept = m.retainRevivedState(p)
		}
		if !r.InPlace {
			at = m.spawnPlaceOf(p, r.Point, r.Position, r.HasPosition, r.Yaw, r.HasYaw)
		}
		m.logf("%s's controller respawns %s at (%.2f, %.2f, %.2f) facing %.0f", p.name, p.hero.Name, at.position[0], at.position[1], at.position[2], at.yaw)
		hero := p.hero
		if picked, ok := m.pickable(p, p.picked.Get()); p.picked.IsSet() && ok {
			hero = picked
			p.picked.Clear()
		}
		moved := false
		if !r.InPlace {
			hero, moved = m.fillerHeroAt(p, hero) // chosen before the body, as any pick is (fillerHeroAt)
		}
		var cooldowns []keptCooldown
		wasDead := m.combat.IsDead(p)
		if hero.GUID == p.hero.GUID && wasDead { // a living pawn's respawn (a round's end) begins them at 0, as before
			cooldowns = keptCooldowns(p, r.InPlace)
		}
		m.switchHeroAt(p, hero, &at)
		if moved {
			renameFiller(p)
		}
		if p.bot != nil && m.maps.FreeForAll && wasDead && !r.InPlace && !m.over() && m.controlReleased() {
			// The controller can respawn a bot whose current hero was never set by StateHero.
			m.controllerHeroChanged(p)
		}
		restoreBodyState(p, kept)
		if r.InPlace && m.waves != nil {
			m.revived = append(m.revived, revivedBody{p: p, old: old, body: p.body})
			m.forwardRevived(oldScript, p)
		}
		restoreCooldowns(p, cooldowns)
		m.combat.ForgetVitals(old)
		m.combat.CancelRespawn(p) // the death is undone: its wait must not make the player again later (s75)
		m.tellSpawned(p)
		if r.InPlace {
			m.holdRevived(p)
		}
		return
	}
}

// reviveInPlace is a resurrection (a Respawn with m_isResurrection) of a dead player's own hero: retail brings the same body back
// where it lies, and the client plays the body's rise from its death pose (its ragdoll reset when the dead bit 0x2000 leaves the
// movement record, mover_set_dead_flag), where a new body made the corpse vanish and a fresh hero stand there (player
// report 2026-12-04, "it doesn't play the res animation for the player that gets revived"). The client has no resurrection
// code of its own (no name or string on either build); its death of the body ends from what the server sends: the health
// (combat.Revive), the movement record without the dead bit, and the dead variable 0x1DE false (the death graph 0x1CB holds its
// death cameras under n6, a switch on it). A hero picked while dead was dropped before (dropDeadPick). It reports whether
// the body was revived. A mission's revive (m.waves) keeps its new body: it can put the player on safe ground and carries the
// graph state its host declares (retainRevivedState).
//
// The body is not told "spawned" (tellSpawned), INFERRED from the graphs (#763): Resurrect sends its own 0x67 after the Respawn, with
// which 0x26A n54 fills the ultimate of D.Va's pilot (Call Mech) and 0xB8B n79 does what its n77 does on 0x13. With 0x13 as well,
// 0x26A n6 made a pilot with no mech a new one.
func (m *Match) reviveInPlace(p *Player) bool {
	if m.waves != nil {
		return false
	}
	if !m.combat.Revive(p) {
		return false
	}
	p.picked.Clear()
	if p.bodyScript != nil {
		p.bodyScript.Comp.Set(0x1DE, false) // combat.deadVar
	}
	m.logf("%s's body %08X is revived where it lies", p.Describe(), p.body)
	m.holdRevived(p)
	return true
}

// dropDeadPick drops a hero the player picked while dead (pickedWhileDead), for a resurrection: it brings back the hero that died,
// and the pick is gone, so the next respawn is that hero too (user decision 2026-12-06; HYPOTHESIS for retail, which the client
// data does not show: Resurrect's targets 0xCA n90 are the dead bodies, whatever their player picked). It came back as the pick,
// at the resurrect spot. The controller frame goes again so the hero select screen no longer names the pick.
func (m *Match) dropDeadPick(p *Player) {
	if !p.picked.IsSet() {
		return
	}
	m.selectLog(p, "pick dropped", "%s's pick of %X while dead is dropped: the resurrection brings back %s", p.name, p.picked.Get(), p.hero.Name)
	p.picked.Clear()
	m.sendController(p)
}

// bodyRespawn is a Respawn action on a body's graph (driver.BodyWorld.RespawnPawns): its targets are other players' dead pawns,
// each put back by the engine as its controller's Respawn puts its own. Mercy's Resurrect 0xCA n20 is one (m_targets #536, the
// dead teammate it picked; m_isResurrection true, in place). Only the controller's world had the hook: a body's Respawn reached no
// engine and the Resurrect ran its whole cast and cooldown and revived nobody (s75, the public server's "Resurrect not working").
//
// A practice robot brings itself back 3 s after its death (0xBA8 n18, the one body graph that asks it for its own body). A player in one,
// and a bodyguard, come back by the mode's rules instead.
func (m *Match) bodyRespawn(r nodes.RespawnRequest) {
	for _, target := range r.Targets {
		if p := m.bodyOwner(target); p != nil {
			if target == r.Controller && !r.InPlace && (p.bot == nil || p.bot.pocket) {
				continue
			}
			m.controllerRespawn(p, nodes.RespawnRequest{
				Controller: r.Controller, Targets: []uint32{target}, Point: r.Point, Position: r.Position, HasPosition: r.HasPosition,
				Yaw: r.Yaw, HasYaw: r.HasYaw, InPlace: r.InPlace,
			})
		}
	}
}

// tellSpawned tells the respawned body's statescript the engine's "spawned", game message 0013.024 (ids message.spawned): no graph
// sends it, and 61 graphs take it as the hero coming back (every weapon graph refills its clip, 0x12E n20 AmmoInClip =
// AmmoClipMax; Moira's 0xF76 refills her resource; the death graph 0x1CB n39 plays the client's 0.5 s respawn presentation; the
// server-only 0xBA4 resets its tally). The client ran 0x1CB's presentation at a respawn when the C++ server sent it there
// ; whether retail sends it at a first
// spawn or a hero change is HYPOTHESIS, so only a respawn sends it: a controller's respawn order and the respawn timer
// (arena.SwitchHero, the Practice Range's and every mode's without a controller). An NPC's body is told it at every make
// already (startBodyScript). Its parameters (0xC6, 0x5D, 0x21F) are not read, so none is sent. It returns how many nodes took it.
func (m *Match) tellSpawned(p *Player) int {
	script := p.bodyScript
	if script == nil || p.hero.NPC {
		return 0
	}
	taken := 0
	m.bodyTold(script, func() { taken = script.Comp.SendMessage(m.deps.Names.AI().Spawned, nil, p.body) })
	m.logf("%s's body %08X is told spawned (%d nodes take it)", p.Describe(), p.body, taken)
	return taken
}

// spawnPlaceOf is the place a request names: the spawn point's, else the request's position, else that of the entity it
// names, else the player's own spawn point. A facing in the request goes before the point's.
func (m *Match) spawnPlaceOf(p *Player, point uint32, position expr.Vec3, hasPosition bool, yaw float64, hasYaw bool) spawnPoint {
	at := p.spawn
	if known, ok := m.modePlay.points[point]; ok {
		at = spawnPoint{position: [3]float64{known.Position.X, known.Position.Y, known.Position.Z}, yaw: yawOfRotation(known.Rotation)}
	} else if hasPosition {
		at.position = [3]float64{position.X, position.Y, position.Z}
	} else if place, ok := m.entityPlace(point); ok {
		// an order that names an entity that is no spawn point puts the body where that entity is, after
		// commit 5a7f3bfb (spawnpoints.go placeSpawn, positionOf)
		at.position = place
	} else {
		m.warnf("%s is to spawn at the point %08X, which the map does not have: the match's own rule places the body", p.name, point)
	}
	if hasYaw {
		at.yaw = yaw
	}
	return at
}

// yawOfRotation is the facing, in degrees, of a placeable's rotation (a quaternion, x y z w): where its forward axis
// points, measured
// as the C++ server's spawn table (the removed data/game_maps_174.json) measured its points.
func yawOfRotation(q [4]float64) float64 {
	x, y, z, w := q[0], q[1], q[2], q[3]
	return math.Atan2(2*(x*z+w*y), 1-2*(x*x+y*y)) * 180 / math.Pi
}

// entityPlace is where an entity the match places stands (a player's body or entity, at its feet); false for none.
func (m *Match) entityPlace(entity uint32) ([3]float64, bool) {
	if entity == 0 {
		return [3]float64{}, false
	}
	facts, ok := searchWorld{m}.Facts(entity)
	return facts.Position, ok
}

// placeOfPawn is where the player's pawn stands and which way it faces, as a place to make the next body at.
func (m *Match) placeOfPawn(p *Player) spawnPoint {
	return spawnPoint{position: p.mover.Position, yaw: float64(p.mover.Yaw) * 360 / 65536}
}

// waitPoint is where a player of the team waits until its first body (the join mover; a match with no controller graph makes its
// bodies there), after commit 539bca2b (match/spawnpoints.go): the first point, in the map's chunk
// order, that carries the spawn tag the mode keeps for the team now (mode.spawn_tags, modescript.Runner.SpawnTag), as the spawn
// manager 0xC8F's lists take them (n1 and n2). Before the mode has written its tag the data names no room: the player waits at
// the first point of the map whose team is the team's or every team's, else the map's first point (UNKNOWN, gap-spawn-room-volumes:
// where the engine keeps a player with no body before the mode runs; followWaitPoints moves the waiting player to its list once
// the mode writes it). False with no spawn point at all. The pick of a body's point stays the spawn manager's (nodes.pickEntity,
// the client's), and a placed body stands on its point as the data places it (spawnPlaceOf).
func (m *Match) waitPoint(team int) (spawnPoint, bool) {
	var room [1]spawnPoint // the first alone, on the stack: the players who wait ask every tick
	points := m.appendWaitPoints(room[:0], team, 1)
	if len(points) == 0 {
		return spawnPoint{}, false
	}
	return points[0], true
}

// waitPoints are all the points of the team's wait room, in the order waitPoint takes its first from: every point, in the map's chunk
// order, that carries the spawn tag the mode keeps for the team now; before the mode has written its tag the points whose team is the
// team's or every team's (maps.Spawns), else the map's first point alone. Empty with no spawn point at all. A set of bodies the match
// makes together (the fill's bots) takes one point each, as the spawn manager's candidate list gives one to each body.
func (m *Match) waitPoints(team int) []spawnPoint { return m.appendWaitPoints(nil, team, 0) }

// appendWaitPoints appends waitPoints to out, the first most of them (0: all).
func (m *Match) appendWaitPoints(out []spawnPoint, team, most int) []spawnPoint {
	full := func() bool { return most > 0 && len(out) >= most }
	if r := m.modePlay.mode; r != nil {
		if tag, ok := r.SpawnTag(team); ok && tag != 0 {
			for _, point := range m.modePlay.pointList {
				if slices.Contains(point.Tags, tag) {
					out = append(out, spawnPoint{[3]float64{point.Position.X, point.Position.Y, point.Position.Z}, yawOfRotation(point.Rotation)})
					if full() {
						break
					}
				}
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	for _, s := range m.maps.Spawns {
		if s.Team == team || s.Team == -1 {
			out = append(out, spawnPoint{s.Position, s.Yaw})
			if full() {
				break
			}
		}
	}
	if len(out) == 0 && len(m.maps.Spawns) > 0 {
		s := m.maps.Spawns[0]
		out = append(out, spawnPoint{s.Position, s.Yaw})
	}
	return out
}

// followWaitPoints keeps every player who has no body yet at its team's wait point, which moves when the mode writes or changes
// its spawn tags: the join mover is made again there. A hero bot waits at its owner's spot and is left alone.
func (m *Match) followWaitPoints() {
	for _, p := range m.players {
		if p.gone || p.hasBody || p.bot != nil || p.mover == nil {
			continue
		}
		if at, ok := m.waitPoint(p.team); ok && at != p.spawn {
			p.spawn = at
			p.mover = p.newMover() // made there again: a mover with no map yet walks on a flat floor at its start height
		}
	}
}

// reviveInvincibleFor is how long a body a resurrection (a Respawn with m_isResurrection, InPlace) made again takes no damage.
// SOURCE: Overwatch Wiki, Mercy (Resurrect), "2.25 seconds of invulnerability" for the resurrected ally; the user confirmed it
// for retail ("the res should be 2.25"), and that a Workshop dummy bot gets none. No graph of the data holds it:
// STUStatescriptActionRespawn has no client object and the original server's code did what it does to the body (KNOWN-GAPS
// gap-respawn). The PhaseOut of type ENEMY that 0x00CB and 0x0EC6 play refuses other shooters only; this hold refuses every
// package that is not Lethal (combat.refuses), a Workshop Damage with a Null damager and the body's own damage too.
// shortcut: a wiki number; measure a retail resurrection (when the ally first takes damage) to set it from the game.
const reviveInvincibleFor = 2.25

// holdRevived holds a resurrected body invincible (combat.SetInvincible, keyed by the match's reviveHold) for
// reviveInvincibleFor; stepRevived lets it go. A Workshop dummy bot gets no hold (TestWorkshopResurrectedDummyBotIsHurtAtOnce).
func (m *Match) holdRevived(p *Player) {
	if p.bot != nil && p.bot.dummy {
		return
	}
	if p.revivedBody != 0 && p.revivedBody != p.body {
		m.combat.SetInvincible(p.revivedBody, &m.reviveHold, false)
	}
	p.revivedBody, p.revivedUntil = p.body, m.now+reviveInvincibleFor
	m.combat.SetInvincible(p.body, &m.reviveHold, true)
}

// stepRevived lets a resurrected body's hold go when its time is over or the player has another body.
func (m *Match) stepRevived() {
	for _, p := range m.players {
		if p.revivedBody != 0 && (m.now >= p.revivedUntil || p.body != p.revivedBody) {
			m.combat.SetInvincible(p.revivedBody, &m.reviveHold, false)
			p.revivedBody = 0
		}
	}
}
