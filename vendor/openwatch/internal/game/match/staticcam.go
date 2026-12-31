// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"openwatch/internal/game/mapobjs"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/server"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/vec"
)

// A spectator's Static Camera 1 to 9: actions 29 to 37 of its commands (the client's action table; logical
// buttons 133 to 141 of the spectator's bindings). In the client the camera graph 0D04 (run by 0B6B on the spectator's
// camera, 0123.003) takes the button's entry of the spectator component (84, +0x58), which only the game server's 20312
// {u64 key, vec3 position, vec3 facing, u32 index, f32} fills, and
// sends its camera 0x6D4 with it. STUConfigVarGetCameraBookmark looks the entry up by the button's index and the map's GUID
// , so the key is the map. The places were the game server's data and
// are in no client file. So the server makes its own (and answers the bookmark from them, cameraBookmark, where the camera
// runs its graphs: 0D08 then flies the camera there; this view entity is for a camera without graphs): one over each objective point's
// zone (the map's objects that run a point's graph and have an area, as startPoints takes them) in the table's order,
// then one over the first spawn point of each team, nine at most. Each stands as the client's
// Objective Camera stands from the point it shows (0D04 pos 29): staticBack behind it along the facing (from the first
// spawn point towards the objective; a spawn point's own) and staticUp over it, pulled in where a wall is in the way
// (pos 31 casts a sphere from the point), and it looks at the point. The spectator's view goes there as it goes to a
// body: its player entity names the view entity as its view target (44, showWatched). The spectator's client is sent
// the same cameras in 20312 (sendStaticCameras), as the original servers filled its component.
const (
	staticCamera1 = 29 // to staticCamera1 + maxStaticCameras - 1
	// maxStaticCameras is how many Static Camera bindings the spectator's mode has.
	maxStaticCameras = 9
	// objectiveCamera is OBJECTIVE CAMERA (logical button 142), which 0D04 pos 30 takes as #8550 = 9.
	objectiveCamera = 38
	staticBack      = 7.0
	staticUp        = 3.0
	// staticClearance is how far a camera that a wall pulled in stands off it: the radius of 0D04's sphere cast.
	staticClearance = 0.5
)

// The Objective Camera is 0D04's own sum (pos 27 to 33) from game message 0xC49, which its state pos 35 takes (0x4E7 to
// #8792, 0x92 to #634, 0x3BA to #8793): the mode graphs hold it up for everyone, the place 1.5 m over the objective
// (0xF4A pos 460 and 0xEC2 pos 394: the objective's entity, the flag clear), and the payload's graph 0x1225 pos 286 with
// its own facing and the flag set. The camera stands at the place + (0, 2, 8), or with the flag 7 m behind it along the
// facing and 3 m up; a sphere cast of 10 m from the place towards it (pos 31) puts it where the cast hits; it looks at
// the place (pos 36). Where the camera runs its graphs the server's 0D04 holds 0xC49 as a body's script does
// (camerascript.go, holdModeSignals) and flies the camera there itself (spectatorCommand); this is for a camera without them.

// objectiveView is the Objective Camera of a camera without graphs; false: such a camera holds none of the mode's messages.
func (m *Match) objectiveView() (staticCamera, bool) {
	return staticCamera{}, false
}

// cameraPointKinds are the graphs of a control point (0xE8E), whose areas the static cameras look at (main's pointKinds).
var cameraPointKinds = []int{0xE8E}

// runsAnyGraph reports whether the object runs one of the graphs (main's runsAny).
func runsAnyGraph(o mapobjs.Object, kinds []int) bool {
	for _, g := range kinds {
		if _, ok := o.Runs(g); ok {
			return true
		}
	}
	return false
}

// staticCamera is where a static camera stands, its view's yaw and pitch (the commands' angle units) and its field of view.
type staticCamera struct {
	position   [3]float64
	yaw, pitch int
	fov        float64
}

// cameraFov is the field of view of the server's static cameras: the free cam's own (055A n158 sets #9362 to 70 at its
// start). The 20312's f32 is a camera's field of view (SaveCameraBookmark sends its m_cameraFov, #9362, in that place of its
// 21620), and a static key gives it to the camera (0D04 n37 0x17BA -> 055A n237 #9362): an f32 of 0 made its view 0 degrees
// wide (INFERRED from the graphs; 055A n222 caps it at #34497 only from above).
const cameraFov = 70

// staticCameras are the match's static cameras, in their buttons' order.
func (m *Match) staticCameras() []staticCamera {
	from, spawned := m.firstSpawn()
	var cams []staticCamera
	for _, o := range m.deps.Objects.Objects(m.maps.MapGUID, m.maps.ModeGUID) {
		if len(cams) == maxStaticCameras {
			return cams
		}
		if len(o.Area) == 0 || !runsAnyGraph(o, cameraPointKinds) {
			continue
		}
		var at [3]float64 // the middle of the area's boxes
		for _, box := range o.Area {
			for i := range at {
				at[i] += box.Centre[i] / float64(len(o.Area))
			}
		}
		facing := [3]float64{0, 0, 1}
		if flat := vec.Sub(at, from); spawned && math.Hypot(flat[0], flat[2]) > 0 {
			facing = vec.Normalize([3]float64{flat[0], 0, flat[2]})
		}
		cams = append(cams, m.staticCameraAt(at, facing))
	}
	teams := map[int]bool{}
	for _, sp := range m.maps.Spawns {
		if len(cams) == maxStaticCameras {
			break
		}
		if teams[sp.Team] {
			continue
		}
		teams[sp.Team] = true
		yaw := sp.Yaw * math.Pi / 180
		facing := [3]float64{math.Sin(yaw), 0, math.Cos(yaw)}
		cams = append(cams, m.staticCameraAt(combat.Along(sp.Position, facing, staticBack), facing))
	}
	return cams
}

// firstSpawn is where the first spawn point of the first team stands, else the map's first; false on a map with none.
func (m *Match) firstSpawn() ([3]float64, bool) {
	for _, sp := range m.maps.Spawns {
		if sp.Team == 0 {
			return sp.Position, true
		}
	}
	if len(m.maps.Spawns) > 0 {
		return m.maps.Spawns[0].Position, true
	}
	return [3]float64{}, false
}

// staticCameraAt is the camera that shows the point at, standing behind it along facing (a unit vector).
func (m *Match) staticCameraAt(at, facing [3]float64) staticCamera {
	eye := combat.Along(at, facing, -staticBack)
	eye[1] += staticUp
	return m.cameraLooking(at, eye, vec.Length(vec.Sub(eye, at)))
}

// cameraLooking is a camera at eye that looks at the point at, pulled in to staticClearance off what a cast of length
// from at towards eye hits.
func (m *Match) cameraLooking(at, eye [3]float64, length float64) staticCamera {
	if d := vec.Sub(eye, at); vec.Length(d) > 0 {
		direction := vec.Normalize(d)
		if w := m.raysWorld(); w != nil {
			if hit, _, blocked := w.RayHit(at, direction, length, collision.Shots, nil); blocked && hit < length {
				eye = combat.Along(at, direction, max(hit-staticClearance, 0))
			}
		}
	}
	look := [3]float64{0, 0, 1}
	if vec.Length(vec.Sub(at, eye)) > 0 {
		look = vec.Normalize(vec.Sub(at, eye))
	}
	turn := 65536 / (2 * math.Pi) // combat.Aim's angle units
	return staticCamera{
		position: eye,
		yaw:      int(math.Round(math.Atan2(look[0], look[2]) * turn)),
		pitch:    int(math.Round(math.Asin(-look[1]) * turn)),
		fov:      cameraFov,
	}
}

// showStatic puts a spectator's view on its n-th static camera (0 for Static Camera 1). A button with no camera does
// nothing.
func (m *Match) showStatic(p *Player, n int) {
	c, ok := m.spectatorCamera(p, n)
	if !ok || p.out == nil {
		return
	}
	m.showCamera(p, c)
	m.logf("%s looks through static camera %d", p.name, n+1)
}

// spectatorCamera is the camera of a spectator's Static Camera key (0 for Static Camera 1), as its client has it from
// 20312: the one it saved there (SaveCamera, or a match before on the map: gamehost.PlayerSpec.Cameras), else the server's.
func (m *Match) spectatorCamera(p *Player, index int) (staticCamera, bool) {
	if c, saved := p.bookmarks[index]; saved {
		return c, true
	}
	cams := m.staticCameras()
	if index < 0 || index >= len(cams) {
		return staticCamera{}, false
	}
	return cams[index], true
}

// showObjective puts a spectator's view on the Objective Camera; nothing while no graph holds the objective up.
func (m *Match) showObjective(p *Player) {
	c, ok := m.objectiveView()
	if !ok || p.out == nil {
		m.logf("%s pressed Objective Camera: no objective is held up", p.name)
		return
	}
	m.showCamera(p, c)
	m.logf("%s looks through the objective camera", p.name)
}

// sendStaticCameras fills the spectator component of a spectator's client with the static cameras (20312, one a camera:
// {key, position, facing, index, f32 field of view}). The client's store keeps an entry by its key and index, and
// its reader takes the entry of the map's GUID and the button's index, so the key is the map's GUID.
func (m *Match) sendStaticCameras(p *Player) {
	for i := range max(len(m.staticCameras()), maxBookmark+1) {
		if c, ok := m.spectatorCamera(p, i); ok {
			m.sendStaticCamera(p, i, c)
		}
	}
}

// sendStaticCamera is one camera of 20312: the client's entry of the index, which a later one of the index replaces.
func (m *Match) sendStaticCamera(p *Player, index int, c staticCamera) {
	if p.out == nil {
		return
	}
	look := combat.Aim(c.yaw, c.pitch)
	p.out.QueueReliable(messages.StaticCameraID, jamcodec.Message{"+0x78": jamcodec.Message{
		"+0x0": m.maps.MapGUID, "+0x8": floatsMessage(c.position), "+0x14": floatsMessage(look), "+0x20": int64(index), "+0x24": c.fov,
	}})
}

// maxBookmark is the highest index a spectator may save a camera at: 0D04's #8550 is 0 to 8 for the Static Camera keys and 9
// for the Objective Camera.
const (
	maxBookmark      = 9
	saveCameraBurst  = 10
	saveCameraRefill = 2.0
	maxCameraSaves   = 64
)

// SaveCamera is a spectator's 21620 {+0x78 u32 index, +0x7C f32 field of view}: STUStatescriptActionSaveCameraBookmark
// (0D04 n7, a Static Camera key while 055A n100 holds #8556, the modifier button 111) online sends it (: the message
// , its index the node's m_index #8550 and its float m_cameraFov #9362) and keeps nothing itself;
// offline (a replay) it writes its own store. The server keeps the camera where its mover stands, looking as the spectator's
// last command looks, at the index and answers it in 20312, which the client's store keeps by index: the next press of that
// key flies there (cameraBookmark). The id is verified in client behavior: the message's descriptor (slot 2,
// ) holds 0x5474 at +0x1C. The client keeps the 20312 entries in the spectator component 84, which
// it makes empty with the component and never saves: each match needs them again from the server.
func (m *Match) SaveCamera(sp server.Player, value jamcodec.Message) {
	p := m.playerOf(sp)
	if p == nil {
		return
	}
	if !p.refused.cameraRate.allow(m.now, saveCameraBurst, saveCameraRefill) {
		if n := p.refused.rateLog.Hit("save camera"); n > 0 {
			m.logf("%s's camera save dropped: rate limit exceeded (%d so far)", p.name, n)
		}
		return
	}
	m.recordMessage(p, recordedCamera, value)
	index, ok := jamcodec.Int(value["+0x78"])
	fov, _ := value["+0x7c"].(float64)
	if !ok || index < 0 || index > maxBookmark || !p.spectator() || !p.cameraKnown || p.lastCommand == nil {
		m.logf("%s's camera save %v is not kept", p.name, value)
		return
	}
	if !(fov > 0 && fov < 180) {
		fov = cameraFov
	}
	c := staticCamera{position: p.cameraAt, yaw: p.lastCommand.Yaw, pitch: p.lastCommand.Pitch, fov: fov}
	if p.bookmarks == nil {
		p.bookmarks = map[int]staticCamera{}
	}
	p.bookmarks[int(index)] = c
	m.sendStaticCamera(p, int(index), c)
	if p.account != 0 && p.bot == nil {
		m.keepCameraSave(gamehost.CameraSaved{Account: p.account, Match: m.id, Camera: gamehost.SavedCamera{
			Map: m.maps.MapGUID, Index: int(index), Position: c.position, Yaw: c.yaw, Pitch: c.pitch, FOV: c.fov}})
	}
	m.logf("%s saved its camera at %.1f as key %d", p.name, c.position, index+1)
}

// keepCameraSave deduplicates pending camera saves by (account, index) and caps pending slots at maxCameraSaves.
func (m *Match) keepCameraSave(save gamehost.CameraSaved) {
	for i := range m.cameraSaves {
		if m.cameraSaves[i].Account == save.Account && m.cameraSaves[i].Camera.Index == save.Camera.Index {
			m.cameraSaves[i] = save
			return
		}
	}
	if len(m.cameraSaves) >= maxCameraSaves {
		return
	}
	m.cameraSaves = append(m.cameraSaves, save)
}

// TakeCameraSaves implements server.CameraKeeper: the cameras the spectators saved since the last call, once, for the lobby
// to keep in their profiles.
func (m *Match) TakeCameraSaves() []gamehost.CameraSaved {
	out := m.cameraSaves
	m.cameraSaves = nil
	return out
}

// floatsMessage is a vec3 field of a message.
func floatsMessage(v [3]float64) jamcodec.Message {
	return jamcodec.Message{"+0x0": v[0], "+0x4": v[1], "+0x8": v[2]}
}

// showCamera puts a spectator's view on a camera: its view entity (guidname.EntityCamera, made on its client at the first
// press and moved at the next ones) goes there, and showWatched names it as the view target.
func (m *Match) showCamera(p *Player, c staticCamera) {
	state := &world.Movement{Position: c.position, Yaw: c.yaw, Pitch: c.pitch}
	if p.staticView == 0 {
		p.NewBody() // the next of the player's ids; a spectator's bodies are its camera and this one
		p.staticView = p.body
		u := world.NewEntityUpdate(p.staticView)
		u.Op = world.OpCreate
		u.Movement = state
		u.Build = func(origin int) (*world.Record, error) {
			o := world.DefaultCreate()
			o.Flags = bodyFlags
			o.Position, o.Rotation = floats(c.position), rotation(c.yaw)
			o.Movement = state
			// at the tick: the camera's jumps at the next presses are records the client takes only above the create's
			// frame (world.CreateFrameBack); one frame back, the camera stayed at the first one on the client.
			o.FrameBack = world.CreateFrameBack(m.tick)
			return world.Create(origin, guidname.EntityCamera, world.Components{{Index: 26, Values: []any{uint64(spectatorBit)}}}, o)
		}
		p.out.QueueEntities([]*world.EntityUpdate{u})
	} else {
		p.staticBreaks++
		state.Break = p.staticBreaks // a jump: the client starts the entity's place over there
		u := world.NewEntityUpdate(p.staticView)
		u.Movement = state
		p.out.QueueEntities([]*world.EntityUpdate{u})
	}
	p.staticOn = true
}
