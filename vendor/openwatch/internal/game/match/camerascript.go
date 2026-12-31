// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
)

// A spectator's camera (0123.003, cameraCreate) runs its definition's graphs: 0B6B, which plays the free cam 055A away from
// a replay (n9). The client begins their networked states only from the server's frames, and without 055A's flight (n36
// STUConfigVarGetEntityIsOmniscientSpectator of the camera true -> n81: n31 sets gravity 0 and the move intents 0, n20 adds the
// throttle along the facing and left vectors and the up/down variable as velocity each frame, n108 caps the speed) the
// camera's mover kept its definition's walk (gravity scale 1.75, run speed 10): in game it was a body on the ground that its
// client walked (2026-11-22). So the server runs them as a body's, with the spectator's commands, and sends their frames to
// the spectator's client, the only one that holds the camera. Its client moves the camera, and no movement of it is sent
// after its create; the server flies its own copy of the camera's mover with the same commands and mods (cameraCommand) and
// puts it where the graphs put the camera (cameraPlace: 055A n79 at a followed body's head, 0D08 at a static camera), so it
// has the camera's place for the graphs that read it, the flight path (cameraFlight) and a saved camera (SaveCamera).
// Its filter has the spectator bit and no team, so it is an omniscient
// spectator; 055A tells the free cam from following by component 44's view target (n50,
// expr.ViewTargetClass), which showWatched sends.

// startCameraScript starts the graphs of the spectator's camera, once its create went to the client.
func (m *Match) startCameraScript(p *Player) {
	if p.cameraScript != nil || p.camera == 0 || p.out == nil || m.deps.Graphs == nil {
		return
	}
	def, ok := m.deps.Graphs.Definition(guidname.EntityCamera)
	var initial []int
	for _, g := range def.Graphs {
		if g.Graph != graph.NoGraph {
			initial = append(initial, g.Graph)
		}
	}
	if !ok || len(initial) == 0 {
		m.warnf("%s's camera has no graphs in the data: its free cam does not fly", p.name)
		return
	}
	eye, _ := p.spectatorView()
	position := [3]float64{float64(eye[0]), float64(eye[1]), float64(eye[2])}
	p.cameraAt, p.cameraKnown = position, true
	facing := [2]int{p.spawnYaw(), 0}
	if m.deps.Movers != nil {
		if data, found := m.deps.Movers.Find(guidname.EntityCamera, m.deps.Log); found {
			p.cameraMover = m.deps.Movers.New(position, p.spawnYaw(), m.collisionWorld(), data, collision.Mover)
		}
	}
	script, err := driver.New(driver.Config{
		Entity: p.camera, StartFrame: m.newestFrame(p), Quanta: p.quanta, Mode: m.maps.ModeGUID, Initial: initial,
		Graphs: m.deps.Graphs, RayFilters: m.deps.RayFilters, Names: m.deps.Names, Encoder: m.deps.Encoder, Rand: m.random, Log: m.controllerLog,
		Registry: m.deps.nodes(), StateTrace: m.deps.Settings.StateTrace, NoAsked: m.deps.Settings.NoAskedClasses, Controller: p.entity,
		Filter: spectatorBit, Position: &position, Facing: &facing, Rules: m.rulesFor(p),
		Wire: func(script *driver.BodyScript) {
			p.cameraScript = script
			script.World.Settings = m.modeSettings()
			script.World.ParticipantAt = modeFacts{m}.ParticipantAt // STUConfigVarGetEntityAtSlot (1165)
			script.World.CameraBookmark = func(index int) ([3]float64, [3]float64, float64, bool) { return m.cameraBookmark(p, index) }
			script.World.MoverPlace = func(entity uint32, at [3]float64) bool { return m.cameraPlace(p, entity, at) }
			script.World.Flights = func(start, goal [3]float64) ([][3]float64, bool) { return m.cameraFlight(p, start, goal) }
			script.World.OwnView = func(entity uint32) bool { return m.spectateSelf(p, entity) }
			script.World.SpectateOptions = m.spectateOptionsOf // 0B6B n14/n15's options (SpectateOptions)
			// the camera's controller is the spectator's player entity, whose component 44 names the camera as the entity it
			// controls (showWatched): 0B6B n14/n15 and 114D ask the options of GetEntityController(GetOwner)
			script.World.Controllers = func(entity uint32) (uint32, bool) {
				if entity == p.camera {
					return p.entity, true
				}
				return m.controlOf(entity)
			}
			m.holdModeSignals(script) // the mode's 0xC49, the objective 0D04 n35 takes for the Objective Camera
			m.wireFilters(script, p)
		},
	})
	if err != nil {
		m.stopCameraScript(p)
		m.warnf("%s's camera graphs could not start: %v; its free cam does not fly", p.name, err)
		return
	}
	script.AssumeCreated()
	m.logf("%s's camera runs its graphs %04X", p.name, initial)
}

// cameraCommand is one spectator command for its camera's graphs: the buttons and the action as the spectate bindings press
// them (driver.ButtonEdges), the throttle and the view. The camera stands where its mover does (cameraAt); with no mover data a
// free cam that the input flies (the throttle, or E and Q: 055A n21, n23) is no longer where the server has it. An action presses its button
// once, in the first command that carries it, as spectatorCommand takes it (a command keeps the action of the one before):
// pressed again in each command, 0D04 sent the camera a second 0x6D4, on which 0D08 n29 puts it at the static camera at once.
func (m *Match) cameraCommand(p *Player, c, before *commands.Command) {
	script := p.cameraScript
	if script == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			failure := recovered(r)
			m.warnf("%s's camera graphs failed: %v\n%s", p.name, failure, failure.Stack)
			m.stopCameraScript(p)
		}
	}()
	mv := p.cameraMover
	switch {
	case mv != nil:
		// the camera's mover steps the command as a body's does, with the mods its graphs had on (055A n31: no gravity, no
		// walk; n20: the throttle and E/Q as velocity; n108: the speed cap), so the server has the free cam where its client
		// flies it
		mv.Use(nil, m.collisionWorld())
		mv.Step(*c, float64(p.quanta)/1e6, m.tick)
		p.cameraAt, p.cameraKnown = mv.Position, true
	case m.viewTargetOf(p) == p.camera && (c.Forward != 0 || c.Right != 0 || c.Buttons&(cameraUp|cameraDown) != 0):
		p.cameraKnown = false
	}
	position := p.cameraAt
	action := c.Action
	if before != nil && before.Action == c.Action {
		action = 0
	}
	script.Run(driver.Command{
		Frame: int(c.Frame), Follows: int(c.Follows), Buttons: c.Buttons, Action: action, Forward: c.Forward, Right: c.Right,
		View: &driver.View{Yaw: c.Yaw, Pitch: c.Pitch}, Position: &position,
	})
	if mv != nil { // what the graphs have on acts on the mover from the next frame on, as a body's (TakeCommands)
		mods, pushes := statescriptMovement(script.Comp, mv)
		mv.TrackMods(mods, int(c.Frame))
		mv.TrackStatePushes(pushes, int(c.Frame))
		mv.TrackThrusts(statescriptThrusts(script.Comp), int(c.Frame))
	}
}

// cameraUp and cameraDown are the command bits of 055A's buttons 113 and 114 (E and Q), which fly the free cam up and down.
const (
	cameraUp   = 0x04
	cameraDown = 0x08
)

// cameraPlace is a camera graph's move of its mover (driver.BodyWorld.MoverPlace): the server keeps the place.
func (m *Match) cameraPlace(p *Player, entity uint32, at [3]float64) bool {
	if entity != p.camera {
		return false
	}
	p.cameraAt, p.cameraKnown = at, true
	if p.cameraMover != nil {
		p.cameraMover.Relocate(at)
	}
	return true
}

// cameraFlight is the flight path of the camera to a static camera (0D08 n5): the straight line from where the camera stands
// to the goal, which 0D08 n27 ends with the goal again and n2 flies (its SetMoverPosition puts the mover on the line). INFERRED:
// the game server's path class has no client code and its fields name no path data (m_startPosition, m_goalPosition,
// m_out_List alone), and the schema has no flight network, so the path is the line. Where the server does not know the
// camera's place, or the map's collision stands across the line (it would fly through the wall), there is none, and 0D08 n6
// n7 put the camera at the goal at once.
func (m *Match) cameraFlight(p *Player, start, goal [3]float64) ([][3]float64, bool) {
	if !p.cameraKnown || !m.lineClear(p.cameraAt, goal, collision.Shots) {
		return nil, false
	}
	return [][3]float64{p.cameraAt, goal}, true
}

// cameraBookmark is the static camera of an index as the spectator's client has it from 20312 (spectatorCamera). STUConfigVarGetCameraBookmark (0D04 n34, its index #8550 the key's: 0
// for Static Camera 1).
func (m *Match) cameraBookmark(p *Player, index int) (position, facing [3]float64, fov float64, ok bool) {
	c, ok := m.spectatorCamera(p, index)
	if !ok {
		return position, facing, 0, false
	}
	look := combat.Aim(c.yaw, c.pitch)
	return c.position, [3]float64{look[0], look[1], look[2]}, c.fov, true
}

// stopCameraScript ends the graphs of the spectator's camera: retired, the mode's signals no longer reach them.
func (m *Match) stopCameraScript(p *Player) {
	if p.cameraScript != nil {
		p.cameraScript.Retire()
		p.cameraScript = nil
	}
}

// cameraFrames sends the spectator's client the frames of its camera's graphs.
func (m *Match) cameraFrames(p *Player) {
	if p.cameraScript == nil || p.out == nil {
		return
	}
	frames, err := p.cameraScript.Frames()
	if err != nil {
		m.warnf("%s's camera graphs failed: %v", p.name, err)
		m.stopCameraScript(p)
		return
	}
	if len(frames) > 0 {
		p.out.QueueEntities(frames)
	}
}

// viewTargetOf is the second field of the player's component 44 as its client has it (expr.ViewTargetClass): a spectator's
// watched body or own camera (showWatched), else what possessionSlots names.
func (m *Match) viewTargetOf(p *Player) uint32 {
	if p.spectator() {
		if p.watchSent != 0 {
			return p.watchSent
		}
		return p.camera
	}
	return p.possessionSlots()[1]
}
