// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"weak"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/query"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// An Attach (STUStatescriptStateAttach) holds its owner on its parent entity while it is on: the client's type-8 mover modifier
// makes the body's movement
// state the parent's frame with the offset as its position, no rotation of its own and no velocity, and with a yaw field turns
// the body to the parent's rotation times that yaw. The server holds the body there after each of its steps (holdAttached,
// after the moves the graph made, TakeMove), a training bot in its walk's place (holdAttachedBot) and a made entity where its
// own graph's Attach holds it (made.go AttachedPlace: Reinhardt's barrier 0x...11A, graph 0x96 n5 to its master's bone 0x8C at
// (0, 0, 0.2)). HYPOTHESIS (gap-made-entities): the parent's frame is its feet turned by its yaw (a body's, a bot's or a made
// entity's), as the rope's anchor takes an entity's frame; with a bone the offset is in that bone's
// frame posed as the parent's model is now (searchWorld.nodePoint), with a hard point from that hard point's place
// (searchWorld.HardPoint). Refuted by a recording of a held body against its parent. After commit c6a7e5c6 (match/attached.go).

// attachment is where an Attach of the component holds its entity and the yaw it faces (turns: the attach gives one), with the
// parent: the first one that is on and names a parent the match knows (a body, a bot or a made entity) other than the entity.
func (m *Match) attachment(comp *runtime.Component) (place [3]float64, yaw float64, turns bool, parent uint32, ok bool) {
	if comp == nil {
		return place, 0, false, 0, false
	}
	place, yaw, turns, parent, _, ok = m.attachmentIn(comp.Entity, nodes.ActiveAttachments(comp))
	return place, yaw, turns, parent, ok
}

// attachmentIn is attachment over a list of Attaches that are on, for the entity, with the one it took.
func (m *Match) attachmentIn(entity uint32, list []nodes.Attachment) (place [3]float64, yaw float64, turns bool, parent uint32, took nodes.Attachment, ok bool) {
	w := searchWorld{m}
	for _, a := range list {
		facts, known := w.Facts(a.Parent)
		if !known || facts.Entity == entity {
			continue
		}
		held := a.Offset
		if a.Kept {
			held = a.Second // the kept-place path holds it at its second point from its second step on (nodes.Attachment)
		}
		place = inFrame(w.attachOrigin(facts, a), facts.Yaw, held)
		if a.Bone != 0 {
			// the offset in the bone's frame, the bone posed as the parent's model is now (searchWorld.nodePoint)
			if at, _, posed := w.aimedNodePoint(facts.Entity, a.Bone, a.Offset); posed {
				place = at
			}
		}
		return place, facts.Yaw + a.Yaw*s16PerDegree, a.Turns, facts.Entity, a, true
	}
	return place, 0, false, 0, nodes.Attachment{}, false
}

// attachOrigin is the origin of the parent's frame an Attach holds in: the parent's feet, or its hard point when the Attach
// names one (nodes.Attachment.HardPoint, HYPOTHESIS).
func (w searchWorld) attachOrigin(facts query.Facts, a nodes.Attachment) [3]float64 {
	if a.HardPoint != 0 {
		if at, ok := w.HardPoint(facts.Entity, a.HardPoint); ok {
			return at
		}
	}
	return facts.Position
}

// inFrame is the world place of a point of a parent's frame: its origin and its yaw (s16 units).
func inFrame(origin [3]float64, yaw float64, v expr.Vec3) [3]float64 {
	offset := yawTurned([3]float64{v.X, v.Y, v.Z}, yaw)
	return [3]float64{origin[0] + offset[0], origin[1] + offset[1], origin[2] + offset[2]}
}

// keptMove moves a body that a kept-place Attach holds (nodes.Attachment.Kept: the RIP-Tire, 0x233 n160) as the client's
// ground phase does. The client keeps the body's place in the parent's frame (the movement state's local place,
// read by) and tests it against the radius of the segment from the offset to the second point, both in
// that frame. Within it the place stays as it was;
// farther, or not held on this parent at the step before, the body is put back at the offset (: the offset lifted by
// the shape, taken to the world by, MoverShape_SetPosition: no sweep). Then writes into the ground record
// where the parent's frame holds that place now less where the body's shape stands (the parent's motion since the last step,
// swept by the character move, mover.carry), and the phase gives the velocity (second point less the place) over the step
// , which the same move sweeps: a wall stops the tire whether Junkrat or
// the velocity takes it there (U-0150: held at the second point with no sweep, the tire cast 0.9 m from a Hanamura arcade
// wall stood behind it and drove out of the map). So the body moves in one sweep from where the last step left it in the
// world to where the parent's frame puts the second point now. It returns the body's place in the parent's frame after the
// move (the local place the next step tests) and in the world.
// shortcut: the move is the mover's Slide (the character move with no gravity, spring or ground snap); the offset and the
// second point are in the parent's yawed frame, as attachmentIn takes them (no bone: no kept Attach of the 1.74 data names
// one). held is the body's place in the parent's frame and from its world place where the hold left it at the step before (nil:
// not held on this parent then); the body starts from there, not from where the command's own step took it: the kept-place
// modifier's ground phase replaces the walk's, so
// walk input, gravity or a step-up of the command's step does not move a held tire.
func (m *Match) keptMove(mv *mover.Mover, a nodes.Attachment, held, from *[3]float64) ([3]float64, [3]float64, bool) {
	w := searchWorld{m}
	facts, ok := w.Facts(a.Parent)
	if !ok {
		return [3]float64{}, [3]float64{}, false
	}
	origin := w.attachOrigin(facts, a)
	local := func(p [3]float64) [3]float64 {
		return yawTurned([3]float64{p[0] - origin[0], p[1] - origin[1], p[2] - origin[2]}, -facts.Yaw)
	}
	if held != nil && from != nil && (a.Radius < 0 || segmentDistance(*held, a.Offset, a.Second) <= a.Radius) {
		mv.Relocate(*from) // where the last step's sweep left the shape: the parent's motion since then is swept below
	} else {
		mv.Relocate(inFrame(origin, facts.Yaw, a.Offset))
	}
	target := inFrame(origin, facts.Yaw, a.Second)
	at, _ := mv.Slide([3]float64{target[0] - mv.Position[0], target[1] - mv.Position[1], target[2] - mv.Position[2]})
	return local(at), at, true
}

// segmentDistance is the distance of p from the segment from a to b, as measures it (the projection clamped to
// the segment's ends).
func segmentDistance(p [3]float64, a, b expr.Vec3) float64 {
	ab := [3]float64{b.X - a.X, b.Y - a.Y, b.Z - a.Z}
	ap := [3]float64{p[0] - a.X, p[1] - a.Y, p[2] - a.Z}
	near := [3]float64{a.X, a.Y, a.Z}
	if along, length := ap[0]*ab[0]+ap[1]*ab[1]+ap[2]*ab[2], ab[0]*ab[0]+ab[1]*ab[1]+ab[2]*ab[2]; along > 0 {
		k := 1.0
		if along < length {
			k = along / length
		}
		near = [3]float64{a.X + k*ab[0], a.Y + k*ab[1], a.Z + k*ab[2]}
	}
	return math.Sqrt((p[0]-near[0])*(p[0]-near[0]) + (p[1]-near[1])*(p[1]-near[1]) + (p[2]-near[2])*(p[2]-near[2]))
}

// s16PerDegree is a degree in the s16 angle units of a body's yaw.
const s16PerDegree = 65536.0 / 360

// yawTurned turns a vector of an entity's space by its yaw (s16 units), as the mover turns the rope's attach point.
func yawTurned(v [3]float64, yaw float64) [3]float64 {
	s, c := math.Sincos(yaw * 2 * math.Pi / 65536)
	return [3]float64{v[0]*c + v[2]*s, v[1], v[2]*c - v[0]*s}
}

// heldBy reports whether a component's entity is held by an Attach to the parent body. HYPOTHESIS (gap-made-entities): a body held to another is no
// obstacle to it (a held body at an offset of 0 stands in its parent's capsule and would push it on for as long as it is held);
// the ground phase clears the state flag 0x80000, whose meaning for the contacts is not read.
func (m *Match) heldBy(comp *runtime.Component, parent uint32) bool {
	_, _, _, to, ok := m.attachment(comp)
	return ok && to == parent
}

// attachMemos are the Attach states each held mover's statescript had on, by frame (holdAttached). The key is weak: a memo does
// not keep its mover alive, and a gone mover's memo (a few Attachments) stays until the clear, as before. Held by plain pointers,
// up to 1024 gone bodies' movers stayed with their histories and engine bodies, about 100 KB each (load run 2026-11-25).
type attachMemos map[weak.Pointer[mover.Mover]]attachMemo

// attachMemo is a mover's Attaches on after the statescript's run of frame (now) and of the frame before it (before; known
// when that frame was taken).
// held is the last frame it held the body, kept the last frame a hold was kept off while an end was in flight, 0 for none.
// unsure is the Unsure frame before a hold that began on an undecided apply in the air (holdAttached), 0 for none.
type attachMemo struct {
	frame              int
	before, now        []nodes.Attachment
	known              bool
	held, kept, unsure int
	// placed is the last frame the hold put the body on its parent placedOn (the client's mover then has that parent:
	// the kept-place path keeps the body's place from there, keptMove), 0 for none.
	placed   int
	placedOn uint32
	placedAt [3]float64 // the body's place in placedOn's frame at placed
	placedIn [3]float64 // and in the world
}

// holdAttached puts a body where its Attach holds it, after the body's step: the place, no velocity (Relocate), and the yaw
// when the attach gives one. The Attaches are those on before this frame's statescript ran: the client's modifier acts in the
// step of the frame after its state's begin and still in the frame of its end (its list +0x500 entries are [first, after
// last) frames, the step before the statescript in a frame), as the mover takes the movement mods (TrackMods). LIVE
// 2026-11-14 Junkrat's RIP-Tire (0x233 n160 ends with n73's 1.4 s): runs 113435 and 123656, the client held the tire one frame
// past the server's last (+0x360 Junkrat against none at 21742 and 8385). owner is the player whose client predicts the body, nil or a bot for one no client owns.
func (m *Match) holdAttached(mv *mover.Mover, script *driver.BodyScript, owner *Player) {
	if mv == nil || script == nil {
		return
	}
	client := owner != nil && owner.bot == nil
	frame := script.Frame // a parked body's mover takes no step, so its history has no frame of the command
	if m.attachedSeen == nil {
		m.attachedSeen = attachMemos{}
	}
	key := weak.Make(mv)
	memo := m.attachedSeen[key]
	if memo.frame != frame {
		memo.before, memo.known = memo.now, memo.frame == frame-1
		memo.frame = frame
	}
	memo.now = nodes.ActiveAttachments(script.Comp)
	if len(m.attachedSeen) > 1024 {
		clear(m.attachedSeen) // shortcut: the memos of gone bodies are dropped all at once; key them by body if a frame's loss shows
	}
	defer func() { m.attachedSeen[key] = memo }()
	list := memo.now
	if memo.known {
		list = memo.before
	}
	place, yaw, turns, parent, a, ok := m.attachmentIn(script.Comp.Entity, list)
	if !ok {
		return
	}
	if memo.held < frame-1 {
		// A mover whose attachments are seen for the first time waits one frame, as the client's type-8 modifier does: the
		// modifier acts from the frame after its state's begin (its +0x500 list entries are [first, after last) frames), so a
		// body that has just entered a hand-over or a create has no modifier in its first step. Without the wait the server
		// holds one frame early (+0x360 the parent against none on the client): Junkrat's RIP-Tire at the hand-over (0x233 n160,
		// kept, the tire's mover's first driven command).
		if !memo.known && memo.held == 0 {
			memo.held = frame // mark seen so the next consecutive frame, with memo.known true, proceeds
			return
		}
		// The owner's client has not begun the states an end in flight begins (BodyScript.EndInFlight), nor any state after the
		// body's full frame while it has acknowledged no chunk of its statescript. It applies the end's chunk after the steps of
		// the apply frame A (BodyWorld.AppliedAt), finishes the late state in its run of A+1, and the type-8 modifier of the
		// Attach that begins acts from A+2: LIVE probe 2026-11-14 (run 20261114-131659, D.Va's pilot at her spawn, 0x26A n84's
		// end of 3772 begins n83): the server's apply 3776, the client's modifier list entry [3778, -1); the server's hold from
		// 3772 gave 2-3 move rows an entry (+0x360 the mech against none). Run 20261114-133419 had the entry at A+1 (2778,
		// [2779, -1)): the apply's own frame is undecided (AppliedAt), A+2 is the frame its majority gives.
		// shortcut: any end in flight holds a new Attach off, not only the one that began it; tell them apart if a body
		// ever gets an Attach its client predicts while another end is in flight.
		// A bot has no client: nothing acknowledges its stream, and its base stays nil for good (Charge pinned no hero bot).
		unseen := client && script.Stream != nil && script.Stream.Base() == nil
		if inFlight := script.EndInFlight(); inFlight || unseen {
			memo.kept = frame
			return
		}
		if at, ok := script.EndApplied(); ok && frame <= at+1 && memo.kept < at-1 {
			// An end applied with no frame of the Attach in flight (0 ms: n84's end of 2341 applied at 2341) holds it off the
			// same: the client's modifier acts from A+2 here too (LIVE 2026-11-20 DVa_ultimate_2 0 ms, run 112500: the server's
			// hold from 2342 sent +0x360 the mech and flag 0x100000 against none, AirTicks 0x3B against 0x3C).
			memo.kept = at - 1
		}
		if memo.kept != 0 && frame < memo.kept+3 {
			if client && frame == memo.kept+2 {
				// The client began its hold here or at the next frame: it applied the end's chunk at A = kept+1 either
				// before its step of A or after it, and the ack does not tell which (LATENCY 80 matrix 2026-11-19, D.Va's mech
				// entry, same A: 3 of 6 runs held at A+1, a record there put her pilot back 1.4 m for a frame). The hold
				// begins at A+2 on the server; the record of A+1 does not go (mover.Snapshot.Unsure).
				mv.Unsure(frame)
				if h := mv.History(); len(h) > 1 && h[len(h)-1].Frame == frame && h[len(h)-2].Frame == frame-1 &&
					h[len(h)-1].AirTicks > h[len(h)-2].AirTicks {
					memo.unsure = frame // the step took an air tick the client may not have; on the ground both count none
				}
			}
			return
		}
	}
	// No record of such a hold in the air goes: the client that held from A+1 took no air tick there and the server's step did,
	// so each held record differs in AirTicks (+0x10) alone (LATENCY 80, 2026-11-20 DVa_ultimate_2: 6 of 20 runs, 0x40
	// against 0x41 at A+2; an Unsure A+2 only moved the row to A+3). The client takes the count from the first record
	// that goes; none goes before the take, after which the held body is not the client's to predict (live 2026-11-20, 80 ms:
	// D.Va's pilot about 11 frames before the mech's take; Echo's body 12 frames before Duplicate's take of any of 7 heroes,
	// the hold ending after the release; no other hero's Attach took this path in 16 rows; none at 0 ms).
	// shortcut: a hold that ends with the body still the client's gets the AirTicks row at its first record after it.
	if memo.unsure != 0 && (frame == memo.unsure+1 || memo.held == frame-1 && memo.held > memo.unsure) {
		mv.Unsure(frame)
	} else {
		memo.unsure = 0
	}
	memo.kept, memo.held = 0, frame
	var local, world [3]float64
	kept := false
	if a.Kept {
		var held, from *[3]float64
		if memo.placed == frame-1 && memo.placedOn == parent {
			held, from = &memo.placedAt, &memo.placedIn
		}
		local, world, kept = m.keptMove(mv, a, held, from)
	}
	if !kept {
		mv.Relocate(place)
		local, world = [3]float64{a.Offset.X, a.Offset.Y, a.Offset.Z}, place
	}
	memo.placed, memo.placedOn, memo.placedAt, memo.placedIn = frame, parent, local, world
	if turns {
		mv.Yaw = int(int16(int(math.Round(yaw))))
	}
	if client && !m.clientHasEntity(owner, parent) {
		// The owner's client has no create of the parent yet (D.Va's new mech at Call Mech's end, 0x26A n9): its mover takes
		// a parent it does not know as none and the place in the parent's frame as a world place (live 2026-11-18
		// DVa_ultimate_2 77962 and 43992: the record put her pilot at the map's origin, 13.5 m and 12 m off, two frames
		// before her controls went to the mech). Held at the world place, its record names no parent until the create arrived.
		return
	}
	mv.HeldOn(parent, uint32(a.Bone), local, a.Turns && !a.Kept) // the key as madeHeldRecord's
}

// holdAttachedBot holds a training bot an Attach of its statescript holds where it holds it, standing; false when none does
// (or the bot runs none, or is dead). Let go, the bot walks on from there.
func (m *Match) holdAttachedBot(b *bots.Bot, tick int) bool {
	g := m.guns[b]
	if b.Dead || g == nil || g.failed || g.script == nil {
		return false
	}
	place, yaw, turns, _, ok := m.attachment(g.script.Comp)
	if !ok {
		return false
	}
	m.landFlight(b, tick) // the attach takes it from a push's flight
	b.Carry(tick, place)
	if turns {
		b.Yaw = math.Remainder(yaw, 65536)
	}
	return true
}

// teleportOther is a TeleportTo of another entity than the graph's body: a player's living body is put there (its mover
// rest), a training bot is put there and given a flight with no push, which lands it from there. Any other entity is not moved
// (false). After commit 91f8bac6 (match/attached.go). HYPOTHESIS for a player's body: its owner's
// client is told by the correction of its server-moved states only, and the charge's release (0x7D n108) comes 0.1 s after
// its pin ended (gap-charge-interactions).
func (m *Match) teleportOther(entity uint32, to expr.Vec3) bool {
	place := [3]float64{to.X, to.Y, to.Z}
	for _, p := range m.players {
		if p.gone || !p.hasBody || p.body != entity || p.mover == nil {
			continue
		}
		p.mover.Relocate(place)
		// a server-forced move the owner's client is told of by its body's records (Match.Teleport): the Workshop's Teleport
		// left the client where it was, so the Doomfist parkour's start teleport put no one at the start (live 2026-11-10)
		p.mover.Discontinue()
		p.teleported, p.teleportedAt = true, int(p.queue.LastFrame())
		p.inputPosed = true
		return true
	}
	for _, b := range m.bots {
		if b.Entity != entity || b.Dead {
			continue
		}
		m.landFlight(b, m.tick)
		b.Place(place, [3]float64{}, 0, m.tick)
		m.botMover(b) // a flight with no push lands it from there
		return true
	}
	return false
}

// forcedMove is a TeleportTo of a body by a map object's graph (objectHost.MoveTo): the body is put there as by teleportOther,
// and a player's is a server-forced move as the test command's (Match.Teleport): its break counter is raised and its owner gets
// its records until one of a frame after the move, so the owner's client takes the place with no replay.
func (m *Match) forcedMove(entity uint32, to expr.Vec3) bool {
	if !m.teleportOther(entity, to) {
		return false
	}
	for _, p := range m.players {
		if p.body == entity && p.mover != nil && p.hasBody && !p.gone {
			p.mover.Discontinue()
			p.teleported, p.teleportedAt = true, int(p.queue.LastFrame())
			p.inputPosed = true
			at := p.mover.Position
			m.logf("%s was put at (%.3f, %.3f, %.3f) by a map object's graph", p.Describe(), at[0], at[1], at[2])
			break
		}
	}
	return true
}

// attachedTurn is the whole rotation (x, y, z, w) an Attach to a parent's bone holds the component's entity in: the client's
// held state has an identity rotation in the bone's frame, composed through the bone's matrix in the parent's live
// pose, so the entity turns with the bone (aimedNodePoint: the parent's aim sheet), then by
// the parent's yaw, the attach's own yaw last. false when the first Attach that is on names no bone or no pose.
func (m *Match) attachedTurn(comp *runtime.Component) ([4]float32, bool) {
	if comp == nil {
		return [4]float32{}, false
	}
	w := searchWorld{m}
	for _, a := range nodes.ActiveAttachments(comp) {
		facts, known := w.Facts(a.Parent)
		if !known || facts.Entity == comp.Entity {
			continue
		}
		if a.Bone == 0 {
			return [4]float32{}, false
		}
		_, turn, posed := w.aimedNodePoint(facts.Entity, a.Bone, a.Offset)
		if !posed {
			return [4]float32{}, false
		}
		own := yawQuat(a.Yaw * math.Pi / 180)
		return quatMul(quatMul(yawQuat(facts.Yaw*2*math.Pi/65536), turn), own), true
	}
	return [4]float32{}, false
}

// yawQuat is the rotation about +Y by an angle (radians), x, y, z, w.
func yawQuat(a float64) [4]float32 {
	return [4]float32{0, float32(math.Sin(a / 2)), 0, float32(math.Cos(a / 2))}
}

// quatMul is the product a*b (b first, then a), x, y, z, w.
func quatMul(a, b [4]float32) [4]float32 {
	return [4]float32{
		a[3]*b[0] + a[0]*b[3] + a[1]*b[2] - a[2]*b[1],
		a[3]*b[1] - a[0]*b[2] + a[1]*b[3] + a[2]*b[0],
		a[3]*b[2] + a[0]*b[1] - a[1]*b[0] + a[2]*b[3],
		a[3]*b[3] - a[0]*b[0] - a[1]*b[1] - a[2]*b[2],
	}
}
