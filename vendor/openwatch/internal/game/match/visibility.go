// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"maps"
	"openwatch/internal/game/archives"
	"openwatch/internal/game/correction"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// placeableIDs are the entity ids of the map's server-owned placeables.
func (m *Match) placeableIDs() []uint32 {
	ids := make([]uint32, len(m.maps.Placeables))
	for i, index := range m.maps.Placeables {
		ids[i] = 0x80000000 | uint32(index)
	}
	return ids
}

// spawnUpdates is the frame that ends the loading screen: the placeables, the viewer's player (and body, if it has
// one), the game mode entity, the training bots, and the bodies of the players already in the world.
func (m *Match) spawnUpdates(viewer *Player) []*world.EntityUpdate {
	var updates []*world.EntityUpdate
	// A create only for an entity the client does not have: a placeable the loading screen waits for that is also a map object
	// this match runs is created once, by its object's create (objectUpdates, with its statescript and filter word); the plain
	// placeable create of it came first in the same frame and the object's was a second create of a live entity (mode sweep:
	// Dorado 0x869/0x957, Horizon 0x293).
	running := map[uint32]bool{}
	for _, b := range m.bodies {
		running[b.Entity()] = true
	}
	for i, entity := range m.placeableIDs() {
		if running[entity] {
			continue
		}
		index := uint32(m.maps.Placeables[i])
		u := world.NewEntityUpdate(entity)
		u.Op = world.OpCreate
		u.Build = func(origin int) (*world.Record, error) { return world.CreatePlaceable(origin, index) }
		updates = append(updates, u)
	}
	updates = append(updates, m.objectUpdates(viewer)...)
	if viewer.hasBody {
		updates = append(updates, m.ownBodyUpdates(viewer)...)
	} else if viewer.camera != 0 {
		updates = append(updates, m.cameraCreate(viewer))
	}
	player := world.NewEntityUpdate(viewer.entity)
	player.Op = world.OpCreate
	player.Build = func(origin int) (*world.Record, error) { return m.playerCreate(origin, viewer, true) }
	updates = append(updates, player)
	mode := world.NewEntityUpdate(GameModeEntity)
	mode.Op = world.OpCreate
	mode.Build = m.gameModeCreate
	m.startModeRemote(viewer, mode)
	updates = append(updates, mode)
	for _, b := range m.bots {
		updates = append(updates, m.botCreates(viewer, b)...)
	}
	m.botsShown[viewer.slot] = m.tick // also with none yet: a bot an AI spawner makes later is shown to it then (showBot)
	for _, other := range m.players {
		if other != viewer && other.shownToOthers() {
			updates = append(updates, m.remoteBodyCreate(viewer, other))
		}
	}
	return updates
}

// shownToOthers reports whether other players' clients get this player's body.
func (p *Player) shownToOthers() bool { return p.inWorld() && p.hasBody }

// inWorld reports whether the other clients have this player's entity: from their spawn until they leave (a hero bot's:
// until it goes).
func (p *Player) inWorld() bool { return p.spawned && (p.out != nil || p.bot != nil) }

// ownBodyUpdates are the viewer's own body: its create has the movement state, stamped with the tick (ownBodyCreate), and
// later states come as the owner's records (package correction).
func (m *Match) ownBodyUpdates(viewer *Player) []*world.EntityUpdate {
	state := viewer.pose()
	create := world.NewEntityUpdate(viewer.body)
	create.Op = world.OpCreate
	create.Movement = state
	create.Build = func(origin int) (*world.Record, error) { return m.bodyCreate(origin, viewer, state, true) }
	return []*world.EntityUpdate{m.startBodyScript(viewer, create)}
}

// remoteBodyCreate is another player's body (bodyCreate): placed by its transform and a movement block at rest, then
// moved by movement records from the next frame on.
func (m *Match) remoteBodyCreate(viewer, other *Player) *world.EntityUpdate {
	viewer.seen.add(other.body, false)
	update := world.NewEntityUpdate(other.body)
	update.Op = world.OpCreate
	update.Build = func(origin int) (*world.Record, error) { return m.bodyCreate(origin, other, nil, false) }
	if m.missionPeer(viewer, other) {
		// The mission's team body script uses the possessor when it binds the HUD row (0x194F n93/n95). The name and
		// portrait read the controller while the health bar can use the body directly. Wait for the link on this viewer.
		body := update.Entity
		m.combat.Observers().CreatedAfter(viewer, other, update, func() bool {
			shown := viewer.shown[other.entity]
			return !m.missionPeer(viewer, other) || (shown != nil && shown.possessed == body)
		})
	} else {
		m.combat.Observers().Created(viewer, other, update)
	}
	return update
}

func (m *Match) missionPeer(viewer, other *Player) bool {
	return m.waves != nil && other.modeBody && other.bot == nil && viewer.team == other.team && !viewer.spectator()
}

// RemoteMovements implements server.Match: a movement record in every frame for each other player's body and each body pet,
// whether it stands still
// or not, as the retail server sent them (OW2's live traffic); the first in the frame after the body's create. And the
// viewer's own body's state, which its client checks its prediction against (package correction). The map's objects
// that are drawn from a record have theirs in their own time (objectMovements, staticMovements), and the ones that stand
// still yield their place in a frame that cannot carry every record: no body's record waits behind one.
func (m *Match) RemoteMovements(sp server.Player) []*world.EntityUpdate {
	viewer := m.playerOf(sp)
	if viewer == nil {
		return nil
	}
	if viewer.frameRound == m.frameRound {
		m.frameRound++ // asked again with no Update between: what the viewers share is worked out again
	}
	viewer.frameRound = m.frameRound
	updates := viewer.remote.begin()
	m.fogStep(viewer)
	defer func() { viewer.remote.list = updates }()
	for _, other := range m.players {
		if other == viewer || !viewer.seen.has(other.body) {
			continue
		}
		if !viewer.seen.seen[other.body] {
			viewer.seen.add(other.body, true)
			m.tellNPCPools(viewer, other)
			continue
		}
		u := viewer.remote.update(other.body, other.shownMovement())
		u.Relative = true
		m.sawBodyRecord(viewer, other.body, u.Movement) // the client's ring of the body's records (bots_seen.go)
		if viewer.fog.keepsBack(u) {
			continue
		}
		updates = append(updates, u)
	}
	updates = m.petMovements(viewer, updates)
	if u := m.parkedBodyMovement(viewer); u != nil {
		updates = append(updates, u)
	}
	defer func() { m.recordMovements(viewer, updates); m.traceRemote(viewer, updates) }()
	if shown, ok := m.botsShown[viewer.slot]; ok && m.tick-shown >= botRecordDelay {
		for _, b := range m.bots {
			if viewer.seen.has(b.Entity) && !viewer.seen.seen[b.Entity] {
				viewer.seen.add(b.Entity, true) // a shooter's statescript is sent from the frame after its create
			}
			if b.RecordDue(m.tick, m.every) {
				u := viewer.remote.update(b.Entity, b.Movement(m.tick, m.deps.gravityOf(b.Body)))
				// the client counts a body's spring offsets from the bottom of their range: left at 0 a bot's collision shape sat 2.5 m
				// under its feet (measured in the client's physics proxies), so a bot at rest sends the steps of offset 0
				rest := m.deps.restOf(b.Body)
				u.Movement.Spring, u.Relative = [2]int{rest, rest}, true
				m.sawRecord(viewer, b, u.Movement) // the client's ring of the bot's records (bots_seen.go)
				updates = append(updates, u)
			}
		}
		m.forgetGoneBots(viewer)
	}
	turn := m.standingTurn(viewer)
	updates = m.objectMovements(viewer, turn, updates)
	updates = m.staticMovements(viewer, turn, updates)
	updates = m.madeMovements(viewer, turn, updates)
	updates = append(updates, m.fireTargets(viewer)...)
	m.queueTargetTags(viewer)
	if viewer.handover != nil {
		// no record of either body while the 44 is in flight: the client predicts the one it takes from when the 44 comes, and
		// resets the ring of the one it leaves (takeHandover; petMovements, parkedBodyMovement)
	} else if own := m.deps.Settings.Corrector.OwnRecord(correctionPlayer{viewer}, m.tick); own != nil {
		m.agreement.Corrections++
		eventlog.OwnRecord(*own.Movement.Frame)
		// a hand-over waits until the client has stepped past the records that rewind the body before its riding state (possessorApplied)
		if mv, _ := viewer.steered(); viewer.pending != nil && own.Entity == viewer.body && viewer.bodyScript != nil && mv != nil {
			viewer.ownRecords = append(viewer.ownRecords, [2]int{mv.Corrected, viewer.bodyScript.Frame})
		}
		updates = append(updates, own)
	}
	return updates
}

// remoteRoom is a viewer's list of movement records and the records made for it. Both are used again only when the server gave them back
// (MovementsSent): whoever else asks RemoteMovements keeps what it got.
type remoteRoom struct {
	list []*world.EntityUpdate // the last call's
	made []*world.EntityUpdate // the records update made, used of them in list
	used int
	back bool
}

// begin is an empty list for the next records.
func (r *remoteRoom) begin() []*world.EntityUpdate {
	if !r.back {
		*r = remoteRoom{list: make([]*world.EntityUpdate, 0, len(r.list)+4)} // about as many as last tick
	}
	r.used, r.back = 0, false
	return r.list[:0]
}

// update is world.NewEntityUpdate of a movement record. What a used one goes against is the server's to write (server.Client.relate).
func (r *remoteRoom) update(entity uint32, state *world.Movement) *world.EntityUpdate {
	if r.used == len(r.made) {
		r.made = append(r.made, world.NewEntityUpdate(entity))
	}
	u := r.made[r.used]
	r.used++
	u.Entity, u.Movement, u.Relative, u.Yields = entity, state, false, false
	return u
}

// MovementsSent implements server.MovementsReuser.
func (m *Match) MovementsSent(sp server.Player) {
	if viewer := m.playerOf(sp); viewer != nil {
		viewer.remote.back = true
	}
}

// parkedBodyMovement is the movement record of the viewer's own body while their controls drive a pet (driving.go), as
// another player's body's; nil while they drive their own. Stock: when component 44's slot 0 leaves the body, the client
// runs (body, none), which (no component 59 on that possessor, component 28 on the body) resets the body's
// movement-state ring as a remote body's ((c28+0x3C0); game/heroes/dva.md 10.2), so the client
// no longer predicts it: only records place it. Without them the parked body (D.Va's pilot, attached to the mech by
// 0x26A n74) stayed on the owner's client where its last prediction left it.
//
// The record is of the newest frame the client sent a command for (the pet's: one command stream drives whichever body slot 0
// names), once a frame. The ring reset lets the first record in
// whatever its frame, but each later one must be above the newest state, unsigned, and a frame the client
// ran: stamped at the packet frame they stepped over its commands and ran ahead of the owner's command frames. Control coming
// back ((body, player)) does not reset the ring, so the body's mover counts these records as corrected: its own record
// after the return is of a later command, never its stale pre-drive history, which the client would leave out.
func (m *Match) parkedBodyMovement(viewer *Player) *world.EntityUpdate {
	releasing := viewer.handover != nil && viewer.handover.pet == nil // the client has not taken its body back yet (releaseAtApply)
	if viewer.driven() == nil && !releasing || !viewer.hasBody || viewer.mover == nil {
		return nil
	}
	frame := int(viewer.queue.LastFrame())
	if frame == 0 || frame > m.tick || (viewer.mover.HasCorrected && frame <= viewer.mover.Corrected) {
		return nil
	}
	viewer.mover.Corrected, viewer.mover.HasCorrected = frame, true
	u := world.NewEntityUpdate(viewer.body)
	u.Movement = viewer.movement()
	u.Movement.Frame = world.FramePtr(frame)
	// The parked body's record goes to the owner while their controls drive a pet. The owner's client compares it as a
	// correction of its own body. The correction code (correction.Movement) always carries WorldFrameFlag; without it here
	// the client's state loses the flag, and the first real correction after the hand-back mismatches on +0x0 (flags).
	u.Movement.Flags |= correction.WorldFrameFlag
	// The client predicts on from these records when the controls come back, so they name the last input as the corrections do: the
	// mover's command frame, not the other clients' tick (movementOf), else the first correction after the return differed on +0x24
	// (live pw6 2026-12-06: the client's -1 against the pick's stamp 0x681; 0x13C4 against 0x13C5).
	state := viewer.mover.Snapshot(frame)
	u.Movement.InputFrame = correction.InputFrame(&state)
	return u
}

// playerOf finds the match's player for the server's handle.
func (m *Match) playerOf(sp server.Player) *Player {
	if p, ok := sp.(*Player); ok {
		return p
	}
	return nil
}

// destroyForOthers destroys a player's body on every other client that has it.
func (m *Match) destroyForOthers(p *Player, body uint32) {
	for _, other := range m.players {
		if other != p && other.seen.has(body) {
			other.Untrack(body)
			if other.out != nil {
				destroy := world.NewEntityUpdate(body)
				destroy.Op = world.OpDestroy
				other.out.QueueEntities([]*world.EntityUpdate{destroy})
			}
		}
	}
}

// showPlayers keeps the viewer's client up to date on the players in the world: their cards (its own one too), each
// other player's entity, created with their id, and from the next tick on a frame with the team list entry and their
// pick, sent again when the pick changes. A player who left goes. Every player, teammate or enemy, as retail does: 288D
// keeps enemies out of the list. A few new players per tick, so that their cards fit in one datagram with the rest. Each
// card goes once more cardAgainTicks later, which redraws the team list after the portrait frames loaded.
func (m *Match) showPlayers(viewer *Player) {
	m.sendOwnCard(viewer)
	cards := 0 // other players' cards this tick, new ones and ones sent again
	for _, other := range m.players {
		if other == viewer {
			continue
		}
		m.showPlayer(viewer, other, &cards)
	}
}

// sendOwnCard sends the viewer its own player card, and again once after cardAgainTicks.
func (m *Match) sendOwnCard(viewer *Player) {
	out := viewer.out
	if !viewer.cardSent {
		viewer.cardSent = true
		viewer.cardAgain.Set(m.tick + cardAgainTicks)
		out.QueueReliable(messages.PlayerCardID, ownCardMessage(viewer))
	} else if viewer.cardAgain.IsSet() && m.tick >= viewer.cardAgain.Get() {
		viewer.cardAgain.Clear()
		out.QueueReliable(messages.PlayerCardID, ownCardMessage(viewer))
	}
}

const ffaHUDHeroVar = 11669 // 0xF74 n23 records the hero for the top HUD (0xF75 n7 and n24).

// showPlayer brings the viewer's picture of one other player up to date: the create and card of a new one (at most
// newPlayersPerTick of cards a tick, counted in cards), the destroy of one that left, the team list entry, possession and fire.
func (m *Match) showPlayer(viewer, other *Player, cards *int) {
	out := viewer.out
	shown := viewer.shown[other.entity]
	if other.npc() {
		// its body is shown as a training bot's (showNewcomers), and its player entity as a training bot's controller: its body's
		// AI controller with its body in 44 by an update (npcControllerCreate, showAIPossessor), else the name-only one. Either is
		// what the kill notices name (NoticeEntity), "ELIMINATED: TROOPER" (a bare "ELIMINATED" without it, live)
		if shown == nil && other.inWorld() {
			shown = &shownController{created: m.tick}
			viewer.shown[other.entity] = shown
			create := world.NewEntityUpdate(other.entity)
			create.Op = world.OpCreate
			create.Build = func(origin int) (*world.Record, error) { return m.npcControllerCreate(origin, other) }
			out.QueueEntities([]*world.EntityUpdate{create})
		}
		if shown != nil {
			m.showAIPossessor(viewer, other, shown)
		}
		return
	}
	if !other.inWorld() {
		if shown != nil {
			delete(viewer.shown, other.entity)
			destroy := world.NewEntityUpdate(other.entity)
			destroy.Op = world.OpDestroy
			out.QueueEntities([]*world.EntityUpdate{destroy})
		}
		return
	}
	if shown == nil {
		if *cards == newPlayersPerTick {
			return
		}
		*cards++
		shownNow := &shownController{script: newStream(other.entity), created: m.tick}
		shownNow.cardAgain.Set(m.tick + cardAgainTicks)
		viewer.shown[other.entity] = shownNow
		var card jamcodec.Message
		if other.isPracticePartner() {
			card = cardMessage(other)
		} else {
			card = m.notices.Card(noticePlayer{viewer}, noticePlayer{other})
		}
		out.QueueReliable(messages.PlayerCardID, card)
		create := world.NewEntityUpdate(other.entity)
		create.Op = world.OpCreate
		create.Build = func(origin int) (*world.Record, error) { return m.playerCreate(origin, other, false) }
		out.QueueEntities([]*world.EntityUpdate{create})
		return
	}
	// The mission HUD uses the peer's controller frame to resolve the
	// portrait. Reliable lobby cards can arrive before a game frame that
	// is delayed or retransmitted. Keep the refresh pending in that case.
	if shown.cardAgain.IsSet() && m.tick >= shown.cardAgain.Get() && *cards < newPlayersPerTick &&
		(m.maps.ModeGUID != archives.StormRisingMode || !shown.script.DataInFlight()) {
		*cards++
		shown.cardAgain.Clear()
		out.QueueReliable(messages.PlayerCardID, cardMessage(other))
	}
	var pick uint64
	picked := m.controllerHeroOf(other) // the hero he plays, or his pick in a mission's line-up (round 15: none showed)
	if picked.IsSet() {
		pick = picked.Get()
	}
	lineupPick := picked.IsSet() && m.lineup(other) // the remote mission controller shows the pick in the line-up
	var locked uint64
	if !m.maps.FreeForAll && viewer.team == other.team {
		locked = m.lockedPick(other) // an enemy's client is not told a pick before its body is out
	}
	// The FFA HUD reads the ranked player's score and hero from that player's controller.
	var scoreID, score int
	var scoreHero uint64
	if m.maps.FreeForAll && other.controller != nil {
		comp := other.controller.Comp
		scoreID = comp.Names().LeaderScore()
		if v := comp.EntityVar(scoreID, false); v != nil {
			score = expr.Int(v.Value())
		}
		if v := comp.EntityVar(ffaHUDHeroVar, false); v != nil {
			hero, _ := v.Value().(expr.Asset)
			scoreHero = hero.GUID
		}
	}
	showTeam := teamListed(viewer, other) && m.tick > shown.created
	if showTeam &&
		(shown.script.Last() == 0 || picked != shown.pick || lineupPick != shown.lineupPick || locked != shown.locked ||
			score != shown.ffaScore || scoreHero != shown.ffaHero) {
		var extra []statescript.Variable
		if scoreID != 0 {
			extra = append(extra, statescript.Variable{ID: scoreID, Value: statescript.Int(score)})
		}
		if scoreHero != 0 {
			extra = append(extra, statescript.Variable{ID: ffaHUDHeroVar, Value: statescript.Asset(scoreHero)})
		}
		frame, err := heroselect.TeamEntryFrame(pick, locked, extra...)
		if lineupPick {
			frame, err = heroselect.LineupEntryFrame(m.deps.Encoder, m.deps.Graphs.Graph(statescript.TeamEntry.Index),
				m.deps.Graphs.Graph(m.controller.MissionGraph.Index), pick)
		}
		if err != nil {
			m.warnf("the team list frame failed: %v", err)
			return
		}
		out.QueueEntities([]*world.EntityUpdate{shown.script.FullFrame(frame)})
		shown.pick, shown.lineupPick, shown.locked = picked, lineupPick, locked
		shown.ffaScore, shown.ffaHero = score, scoreHero
	}
	if showTeam && (lineupPick || shown.preview.hero != 0) {
		if other.hasBody {
			shown.preview = heroAppearance{}
		} else {
			m.showLineupPreview(viewer, other, shown)
		}
	}
	if viewer.spectator() && !other.spectator() && other.controller != nil && m.tick > shown.created && m.sends() {
		m.showController(viewer, other, shown)
	}
	m.showPossession(viewer, other, shown)
	m.showFire(viewer, other, shown)
}

// showLineupPreview sends the pawnless teammate's appearance to native preloader.
func (m *Match) showLineupPreview(viewer, other *Player, shown *shownController) {
	preview := func() heroAppearance {
		if other.picked.IsSet() && m.lineup(other) {
			return other.previewOf(other.picked.Get())
		}
		return heroAppearance{}
	}
	current := preview()
	if current == shown.preview {
		return
	}
	shown.preview = current
	update := world.NewEntityUpdate(other.entity)
	update.Op = world.OpUpdate
	update.Build = func(origin int) (*world.Record, error) {
		value := preview() // a retried record uses the current selection
		if other.hasBody {
			value = other.appearanceOf(other.hero, other.skin)
		}
		return world.Update(origin, world.Components{{Index: 75, Values: []any{value.hero, value.theme, value.weapon}}})
	}
	viewer.out.QueueEntities([]*world.EntityUpdate{update})
}

// lockedPick is the hero a player has locked in with no body of it yet, as his controller's graph holds it: 288B's #2114 and
// #13161 on his entity (the assemble: the bodies come at its end, 0C90 n1682). 0 when he has a body, has not locked, or his
// controller runs no graph (a pick there makes the body at once). His team list row on the other clients reads the same two
// variables (288B n18 m_hero), so without them it shows the question mark until he spawns.
func (m *Match) lockedPick(p *Player) uint64 {
	if p.hasBody || p.controller == nil {
		return 0
	}
	if v := p.controller.Comp.EntityVar(heroselect.Picked, false); v == nil || !expr.Truthy(v.Value()) {
		return 0
	}
	if v := p.controller.Comp.EntityVar(heroselect.PickedHero, false); v != nil {
		if hero, ok := v.Value().(expr.Asset); ok {
			return hero.GUID
		}
	}
	return 0
}

// teamListed reports whether the viewer's client is sent another player's team list entry (288D, TeamEntryFrame): not when
// either of them is a spectator. 288D n3 posts its entity (134F.025) to the local player's hero select 288B (n15 -> n273
// n23 n18: one row of list v3179 each) unless its condition STUConfigVarIsCosmeticallyHostileEntity
// calls the entity an enemy, and a teamless spectator is hostile to team 1 alone (
// driver.teamHostileTo). So a spectator's client listed every player of team 0 beside the spectator itself, and every team 0
// client listed the spectator beside its team: with team 0 full, seven rows in a list for a team of six (20301's team +0x61,
// which hands out). The client crashed when a spectator joined a full game (community report), not in one with
// room on team 0 (INFERRED: the faulting address was not seen). The stock spectator has no team: the game struct lists it
// on none (gameStruct), and neither is it on a team list.
func teamListed(viewer, other *Player) bool {
	return !viewer.spectator() && !other.spectator()
}

// showFire tells a client when another player catches fire or is put out: field 36 of component 64, which the client
// reads through the player's body (onfire's package doc) once it has their possession. Nothing is sent for a player who
// never burned. The meter itself (19, 20) is the owner's alone.
func (m *Match) showFire(viewer, other *Player, shown *shownController) {
	if shown.possession == nil {
		return
	}
	on := other.fire.OnFire()
	if on == shown.onFire {
		return
	}
	shown.onFire = on
	viewer.queueHUDUpdate(other.entity, func() world.Component {
		currentOn := other.fire.OnFire()
		return onfire.Stats(nil, nil, &currentOn)
	}, func() world.Component {
		return onfire.Stats(nil, nil, &on)
	})
}

// showPossession is another player's 44 (their body) and 75 (their hero) on the viewer's client, once that client has
// both their entity and their body, and again after a switch. The Tab board shows the hero of every row from 75
// , and 44 makes the client set the body's possessor (43, the comp 44 hook
// ), by which it names the body and finds their On Fire flag. The
// hook's re-possess resets the input and the mover only for a possessor with component 59, which only
// the local player has; a ch3 record of the body likewise feeds a possessor's 59 only.
func (m *Match) showPossession(viewer, other *Player, shown *shownController) {
	if m.tick <= shown.created || !other.hasBody || !viewer.seen.has(other.body) {
		return
	}
	// Live death-camera targets belong to the owner. Other clients only see the player body or its pets.
	slots := other.possessionSlots()
	for i, slot := range slots {
		if m.bodyPet(slot) == nil {
			slots[i] = other.body
		} else if !viewer.seen.has(slot) {
			return // the pet's create comes first
		}
	}
	now := possession{other.body, other.hero.GUID, other.skin, slots}
	if shown.possession != nil && *shown.possession == now {
		return
	}
	components := possessionOf(other)
	components[0] = slotsComponent(slots)
	if last := shown.possession; last != nil && last.body == now.body && last.hero == now.hero && last.skin == now.skin {
		components = components[:1] // only the controls moved: the 44 goes alone
	}
	told := now // now stays off the heap: most ticks tell nothing
	shown.possession = &told
	m.missionCardAgain(shown)
	update := world.NewEntityUpdate(other.entity)
	update.Op = world.OpUpdate
	update.Build = func(origin int) (*world.Record, error) { return world.Update(origin, components) }
	shown.queuePossession(viewer, update)
}

// A stale 44 removes the client's link to its current body.
// On loss let showPlayer build the current link on the next tick.
func (shown *shownController) queuePossession(viewer *Player, update *world.EntityUpdate) {
	update.Resend = false
	update.Stream = possessionDelivery{shown, shown.possession.body}
	viewer.out.QueueEntities([]*world.EntityUpdate{update})
}

type possessionDelivery struct {
	shown *shownController
	body  uint32
}

func (p possessionDelivery) Arrived(int) {
	if p.shown.possession != nil && p.shown.possession.body == p.body {
		p.shown.possessed = p.body
	}
}

func (p possessionDelivery) Lost(int) {
	if p.shown.possession != nil && p.shown.possession.body == p.body {
		p.shown.possession = nil
	}
}

// showAIPossessor names the body of an AI player shown as its body's AI controller (npcControllerCreate) in the controller's
// 44, by an update once the viewer's client has the body, and again for each new body: as a training bot's (botCreates), so
// that the client links the body to its controller (the possessor table and the body's 43, from 44's update listener alone).
func (m *Match) showAIPossessor(viewer, other *Player, shown *shownController) {
	if !other.hasBody || !viewer.seen.has(other.body) || shown.possession != nil && shown.possession.body == other.body {
		return
	}
	if _, ok := m.aiControllerDefinition(other.ownBodyGUID()); !ok {
		return // the name-only controller: no 44
	}
	shown.possession = &possession{body: other.body}
	shown.queuePossession(viewer, aiPossessorUpdate(other.entity, other.body))
}

// showBotNames names each training bot's body on the viewer's client, once the client has had the bot for
// botRecordDelay ticks and again for a bot made again under a new body: component 29 with its name (m_battleTag) alone,
// which the plate over the bot shows (0D24 own.4444). The bodies' definitions carry no 29 at their create; the update
// alone is taken. A bot with an AI controller is not named so: its body is made without PlayerPath (botCreate) and holds no
// 29; the client names it through its controller.
func (m *Match) showBotNames(viewer *Player) {
	for _, b := range m.bots {
		if b.Dead || viewer.botsNamed[b.Entity] {
			continue
		}
		if _, ok := m.botControllerDefinition(b); ok && b.NoticeEntity != 0 {
			continue
		}
		if shown, ok := m.combat.BotShownAt(viewer.slot, b.Entity); !ok || m.tick-shown < botRecordDelay {
			continue
		}
		if viewer.botsNamed == nil {
			viewer.botsNamed = map[uint32]bool{}
		}
		viewer.botsNamed[b.Entity] = true
		name := b.Name
		update := world.NewEntityUpdate(b.Entity)
		update.Op = world.OpUpdate
		update.Build = func(origin int) (*world.Record, error) {
			return world.Update(origin, world.Components{{Index: 29, Values: []any{nil, name}}})
		}
		viewer.out.QueueEntities([]*world.EntityUpdate{update})
	}
}

// cardMessage is 20308 with the player's card. The client keeps the card unless it has one with a newer +0x30 for the
// same id, such as a friend's from the lobby. No chat text.
func cardMessage(p *Player) jamcodec.Message {
	return jamcodec.Message{"+0x78": false, "+0x80": p.card}
}

// ownCardMessage is cardMessage for the player's own client, which draws the player's chat lines with the name on it.
func ownCardMessage(p *Player) jamcodec.Message {
	if p.ownTag == "" {
		return cardMessage(p)
	}
	card := maps.Clone(p.card)
	card["+0x40"] = p.ownTag
	return jamcodec.Message{"+0x78": false, "+0x80": card}
}
