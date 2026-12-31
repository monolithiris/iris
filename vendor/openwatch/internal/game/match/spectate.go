// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/server"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// A spectator's camera is the view target of its player entity: the possessor's (44) second field,
// m_currentViewTarget at +0xD4 (Xref's notes on component 44: its change hook and every local-player system read it
// live). The client's accessor of the local player's view target has
// 54 callers, the camera and the HUD among them. A player's own 44 names its body in all three fields; a spectator's
// names only the body it watches, so its camera follows that body and nothing of it is possessed (seen in game). With
// no body to watch the camera stands at the player entity, which a spectator's create puts at its spawn's eye.
//
// The spectator's controls come as the action byte of its commands. The client's table maps an action to a
// logical button, and the logical buttons' table names them
// by the input bindings of the spectator's mode (096, mode xECB97841): action 10 is SPECTATE NEXT (button 91), 11
// SPECTATE PREVIOUS, 14 SPECTATE TOGGLE 3P, 17 to 28 SPECTATE PLAYER 1 to 12 (97 to 108) and 41 SPECTATE TARGET UNDER
// RETICLE (109); 29 to 37 are STATIC CAMERA 1 to 9 and 38 OBJECTIVE CAMERA (staticcam.go). Seen in game: 41 and 14 when the spectator clicked
// and pressed keys. The default bindings (STUGenericSettings_DefaultInput) put LOCK ON on the left mouse button, TARGET
// UNDER RETICLE on the right and TOGGLE 3P on Space (key names INFERRED from the same keys' play bindings); NEXT and
// PREVIOUS are on gamepad buttons only. Retail's left and right click cycle the players and Space goes to the free cam
// (user, 2026-11-22), so the server takes them so (spectatorCommand); the client's graph 055A reads them otherwise for an
// omniscient camera, and the server runs 055A only for its flight (camerascript.go). The client's spectate message,
// 42700 (ClientOutSpectate {u32 flags, u32 operation}), is sent only by the node STUStatescriptActionSetLocalPlayerSpectateOptions (the
// camera's 114D n11), which sets the flags of the spectator component (84, +0x68); the server keeps them too (SpectateOptions).
const (
	spectateNext     = 10
	spectatePrevious = 11
	spectateSelf     = 12 // SPECTATE SELF (93): the own camera
	spectateToggle3P = 14 // Space: the free cam (user)
	spectatePlayer1  = 17 // to spectatePlayer1 + 11: players 1 to 6 are the first team's, 7 to 12 the second's
	spectateReticle  = 41 // the right mouse button: the player before (user)
	// spectateLockOn is SPECTATE LOCK ON (110), a button of the spectator's mode: its commands' bits 0x01 to 0x40 are that
	// mode's buttons 111 to 116 and 110, 0x10
	// Lock On, the left mouse button: the next player (user).
	spectateLockOn = 0x10
)

// cameraCreate is the spectator's camera on its own client (guidname.EntityCamera).
func (m *Match) cameraCreate(viewer *Player) *world.EntityUpdate {
	position, turn := viewer.spectatorView()
	state := &world.Movement{
		Position: [3]float64{float64(position[0]), float64(position[1]), float64(position[2])}, Yaw: viewer.spawnYaw(),
	}
	u := world.NewEntityUpdate(viewer.camera)
	u.Op = world.OpCreate
	u.Movement = state
	u.Build = func(origin int) (*world.Record, error) {
		o := world.DefaultCreate()
		o.Flags = bodyFlags
		o.Position, o.Rotation = position, turn
		o.Movement = state
		o.FrameBack = world.CreateFrameBack(m.tick) // at the tick, as a body's create (world.CreateFrameBack)
		return world.Create(origin, guidname.EntityCamera, world.Components{{Index: 26, Values: []any{uint64(spectatorBit)}}}, o)
	}
	return u
}

// watchable are the players a spectator can watch: those whose bodies are in the world, in the match's order.
func (m *Match) watchable() []*Player {
	var out []*Player
	for _, p := range m.players {
		if p.shownToOthers() {
			out = append(out, p)
		}
	}
	return out
}

// showWatched sends a spectator's client its view target: the body of the player it watches (the first one it can
// watch until it chooses), again when that body changes (a hero switch makes a new one), once the client has it.
func (m *Match) showWatched(viewer *Player) {
	if !viewer.spectator() {
		return
	}
	if viewer.watching == nil || !viewer.watching.shownToOthers() {
		viewer.watching = nil
		if players := m.watchable(); len(players) > 0 && !viewer.freeCam {
			viewer.watching = players[0]
		}
	}
	target := viewer.watching
	body := viewer.camera // nobody to watch: the spectator's own camera, retail's free cam (user, 2026-11-22)
	switch {
	case viewer.staticOn:
		body = viewer.staticView
	case target != nil:
		if !viewer.seen.has(target.body) {
			return
		}
		body = target.body
	}
	if viewer.watchSent == body {
		return
	}
	viewer.watchSent = body
	if body != viewer.camera {
		viewer.cameraKnown = false // its client holds the camera at the body (055A n79): known again once the server places it so
	}
	camera := viewer.camera
	update := world.NewEntityUpdate(viewer.entity)
	update.Op = world.OpUpdate
	update.Build = func(origin int) (*world.Record, error) {
		return world.Update(origin, world.Components{{Index: 44, Values: []any{camera, body, camera}}})
	}
	viewer.out.QueueEntities([]*world.EntityUpdate{update})
	if viewer.staticOn {
		return // showStatic logged it
	}
	if target == nil {
		m.logf("%s watches nobody: it looks through its own camera, the free cam", viewer.name)
		return
	}
	m.logf("%s watches %s", viewer.name, target.name)
}

// spectateSelf puts a spectator's view on its own camera, the free cam, which stays until a click or a Spectate Player: Space
// and Spectate Self (spectatorCommand), and its camera's STUStatescriptActionSpectateSelf (055A's entry n53, so a spectator
// starts there; 0D08 n15). False for an entity that is not the spectator's camera.
func (m *Match) spectateSelf(p *Player, entity uint32) bool {
	if !p.spectator() || entity != p.camera {
		return false
	}
	if !p.freeCam || p.watching != nil || p.staticOn {
		m.logf("%s (spectator) goes to its own camera", p.name)
	}
	p.watching, p.staticOn, p.freeCam = nil, false, true
	return true
}

// spectatorCommand is a spectator's command: its spectate controls choose whom it watches, an action once, in the
// first command that carries it (a command keeps the action of the one before unless it changes it), Lock On at its
// press. Its buttons and actions are logged.
func (m *Match) spectatorCommand(p *Player, c, before *commands.Command) {
	var held int
	if before != nil {
		held = before.Buttons
	}
	if c.Buttons != held {
		m.logf("%s (spectator): buttons 0x%X", p.name, c.Buttons)
	}
	if pressed := c.Buttons &^ held; pressed&spectateLockOn != 0 {
		m.watchNext(p, 1)
	}
	if c.Action != 0 && (before == nil || before.Action != c.Action) {
		m.logf("%s (spectator): action %d", p.name, c.Action)
	}
	switch {
	case c.Action == 0 || before != nil && before.Action == c.Action:
	case c.Action == spectateNext:
		m.watchNext(p, 1)
	case c.Action == spectatePrevious, c.Action == spectateReticle:
		m.watchNext(p, -1)
	case c.Action == spectateToggle3P, c.Action == spectateSelf:
		m.spectateSelf(p, p.camera)
	case c.Action >= spectatePlayer1 && c.Action < spectatePlayer1+2*roomTeamSlots:
		m.watch(p, m.spectatedPlayer(c.Action-spectatePlayer1))
	case c.Action >= staticCamera1 && c.Action <= objectiveCamera && p.cameraScript != nil:
		// the camera's own graphs take the key (0D04 n34 asks the static camera, or n27 to n33 sum the objective's 0xC49 that
		// n35 holds; 0D08 flies or puts the camera there, and the client's 0D08 n15 goes to its own camera): the spectator
		// looks through its camera, the free cam (cameraBookmark)
		p.watching, p.staticOn, p.freeCam = nil, false, true
		m.logf("%s goes to camera key %d with its camera", p.name, c.Action-staticCamera1+1)
	case c.Action >= staticCamera1 && c.Action < staticCamera1+maxStaticCameras:
		m.showStatic(p, c.Action-staticCamera1) // no camera graphs: the server's own view entity
	case c.Action == objectiveCamera:
		m.showObjective(p)
	}
}

// roomTeamSlots is how many players of a team Spectate Player numbers.
const roomTeamSlots = 6

// watch makes the spectator watch the player, off a static camera; nil leaves it as it is.
func (m *Match) watch(p, target *Player) {
	if target != nil {
		p.watching, p.staticOn, p.freeCam = target, false, false
	}
}

// watchNext moves a spectator's watch on by step among the players it can watch.
func (m *Match) watchNext(p *Player, step int) {
	players := m.watchable()
	if len(players) == 0 {
		return
	}
	at := -1
	for i, o := range players {
		if o == p.watching {
			at = i
		}
	}
	if at < 0 && step < 0 {
		at = 0
	}
	p.watching, p.staticOn, p.freeCam = players[((at+step)%len(players)+len(players))%len(players)], false, false
}

// spectatedPlayer is Spectate Player n+1: the n-th player of the first team, from 6 on of the second; in a free-for-all
// the n-th of everyone. nil when there is no such player.
func (m *Match) spectatedPlayer(n int) *Player {
	team := 0
	if n >= roomTeamSlots && !m.maps.FreeForAll {
		team, n = 1, n-roomTeamSlots
	}
	for _, o := range m.watchable() {
		if !m.maps.FreeForAll && o.team != team {
			continue
		}
		if n == 0 {
			return o
		}
		n--
	}
	return nil
}

// spectatorView is where a spectator's player entity and camera stand: its spawn point at the eye, facing as the
// spawn does.
func (p *Player) spectatorView() (position [3]float32, rotationOf [4]float32) {
	at := p.spawn.position
	at[1] += eyeHeight(p)
	return floats(at), rotation(p.spawnYaw())
}

// spawnYaw is the spawn's facing in units of 1/65536 turn.
func (p *Player) spawnYaw() int { return int(p.spawn.yaw * 65536 / 360) }

// SpectateOptions is a spectator's 42700 {+0x78 options, +0x7C set type}: STUStatescriptActionSetLocalPlayerSpectateOptions (
// the camera's 114D n11, m_options 1 m_setType 0 at the client-only button 120) sends it and changes its own spectator
// component's flags (84, +0x68) the same way (spectateFlags). The server keeps them, so that its copy of the camera's 0B6B
// switches as the client's does (n14 and n15, STUConfigVarUXAreSpectateOptionsSet: a networked state its client takes only
// from the server's frames): options 1 or 8 on, n15 begins n17 (the movement mod of float 23 = 0); 8, n14 plays 11BB in place
// of the camera's other graphs.
func (m *Match) SpectateOptions(sp server.Player, value jamcodec.Message) {
	p := m.playerOf(sp)
	if p == nil || !p.spectator() {
		return
	}
	m.recordMessage(p, recordedSpectate, value)
	options, okOptions := jamcodec.Int(value["+0x78"])
	setType, okType := jamcodec.Int(value["+0x7c"])
	if !okOptions || !okType {
		m.logf("%s's spectate options %v have no options or set type, dropped", p.name, value)
		return
	}
	p.spectateOptions = spectateFlags(p.spectateOptions, uint64(uint32(options)), int(setType))
	m.logf("%s's spectate options: %#x (set type %d of %#x)", p.name, p.spectateOptions, setType, options)
}

// spectateFlags is the client's change of the spectator component's flags: 0 toggles the options
// , 1 sets them, 2 clears them, any other leaves the flags. A toggle and a set keep one of the
// view bits 0x10, 0x20 and 0x40 at most: the first that the toggled flags (a set: the options) have, 0x40 only as they have it.
func spectateFlags(flags, options uint64, setType int) uint64 {
	view := func(to, from uint64) uint64 {
		switch {
		case from&0x10 != 0:
			return to&^0x70 | 0x10
		case from&0x20 != 0:
			return to&^0x70 | 0x20
		}
		return to&^0x70 | from&0x40
	}
	switch setType {
	case 0:
		return view(flags^options, flags^options)
	case 1:
		return view(flags|options, options)
	case 2:
		return flags &^ options
	}
	return flags
}

// spectateOptionsOf is the flags of an entity's spectator component (driver.BodyWorld.SpectateOptions): a spectator's player
// entity has those its 42700 set, every other entity none.
func (m *Match) spectateOptionsOf(entity uint32) (uint64, bool) {
	for _, p := range m.players {
		if p.entity == entity && p.spectator() {
			return p.spectateOptions, true
		}
	}
	return 0, true
}

// showController sends a spectator's client another player's controller graph (the team controller 0C90 that the mode's
// m_controllerScript names) as its root instance alone: one plain (H = 0) full frame on the player's entity, with no state
// and no variable. The spectator's team bar needs it: the camera's 0B6B n1 plays 0B6C, whose n33 shows MatchStatus (04C4)
// into #11389, and that screen's team lists (Spectator_ShowTeam0UnitFrames and 1) draw the items of its Players list, each
// with HeroIcon, UltimateAmount and IsDead; only placeholders came of 0B6C itself (n26 to n29, for slots with nobody). A
// player's item comes of 1A36 on that player's entity, which only 0C90's client-only entry n172 plays (n171): for a local
// player that is an omniscient spectator (n11) it takes the player's possessed body (n2) and adds the item (n17
// STUStatescriptStateUXMatchPlayer, m_hero GetEntityHero of the body). 1A36 reads its own variables and the bodies' alone.
// The controller's frames went to its own client alone (controllerFrames), so a spectator saw the bars empty (user,
// 2026-11-23). A team player's client keeps the 288D team entry on that entity (teamListed) and gets none of this.
//
// The instance alone, not the runner's copy: the runner holds what the spectator's client must not run on another player's
// entity. Its hero select 288B and the filter state n6 (STUStatescriptStateHeroSelect, whose begin adds a filter to
// the state entity's component 74), and the switch notice controllerNotice writes into the switcher's and each teammate's
// runner (v4513 to v4515): n244's Watch posts "%1$s switched to %2$s (was %3$s)." (n241, unless Respawn As Random Hero,
// n240), so each copy would post it once more. With no variable n242 (v4513 != v4514) stays false. 0C90's other client-only
// entries do nothing there (read in the data): n153 (colorblind settings) and n225 and n227 (0x113E, the kill feed 0xDEA)
// begin only for LocalPlayer == Owner (n155, n224); n214 plays the HUD 20E4, whose HUD is behind the same test (n24) and whose
// own match player item (n3, n10) needs #23604 on the master entity, which no graph writes. INFERRED that the client runs a
// remote instance's client-only entries, as it does the owner's (20E4 ran on a spectator's client from its own controller,
// 2026-11-22). The Practice Range's controller 13C1 plays no 1A36.
func (m *Match) showController(viewer, other *Player, shown *shownController) {
	ctrl := other.controller
	if shown.controllerOf != ctrl {
		next := driver.NewStream(other.entity)
		if shown.controller != nil {
			next.NumberAfter(shown.controller.Last()) // a new runner: its chunk goes on past the last one's
		}
		shown.controller, shown.controllerOf, shown.controllerLost = next, ctrl, false
	}
	s := shown.controller
	if s.FullLost() && !shown.controllerLost {
		shown.controllerLost = true
		m.warnf("error: %s's controller frame for %s was dropped: its team bar stays empty", other.name, viewer.name)
	}
	if s.Last() > 0 {
		return // sent: the frame never changes
	}
	instances := ctrl.Comp.Instances()
	if len(instances) == 0 {
		return
	}
	root := instances[0]
	snap := &driver.Snapshot{K: ctrl.Frame, Instances: map[int]driver.InstanceInfo{
		root.ID: {Graph: root.Graph.Index, Owner: driver.WireOwner(root)},
	}}
	if m.controllerReplica == nil {
		m.controllerReplica = observers.NewReplica(m.deps.Graphs, m.deps.Encoder)
	}
	frame, err := m.controllerReplica.FullFrame(driver.Source{Comp: ctrl.Comp, Frame: ctrl.Frame}, snap)
	if err != nil {
		m.warnf("%s's controller frame for %s failed: %v", other.name, viewer.name, err)
		return
	}
	viewer.out.QueueEntities([]*world.EntityUpdate{s.Full(frame, snap)})
	m.logf("%s (spectator) is sent %s's controller %04X", viewer.name, other.name, root.Graph.Index)
}
