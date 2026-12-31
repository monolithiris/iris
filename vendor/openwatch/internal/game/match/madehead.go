// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/world"
)

// madeHead is the aim of a made pawn as it turns at the rates its controller's states name (driver.AIEngine.AimRates), the server
// engine's part: the AI states are client stubs, and the client draws what the records say (world.Movement.Aim, world.AimPose)
// with no turning of its own, so a head told the target's way in one record snaps there.
type madeHead struct {
	yaw, pitch         float64 // the way it points, radians, as atan2(x, z) and asin(y)
	yawRate, pitchRate float64 // the latest rates named, radians a second
	lateYaw, latePitch float64 // the way it points less the way it wants, this frame
	// walk is the way its body walks (atan2(x, z)) and walkTick the tick it walked so (madeAIMoveCommand): with no target and no
	// aim along a way the head turns that way, as a pawn with no head faces it.
	walk     float64
	walkTick int
	// point is the aim point its engage state's lead solved, at pointTick (madeaim.go): what it wants to aim at that frame
	// in place of its target's own point.
	point     combat.Vec
	pointTick int
}

// aimAngles are a unit direction's yaw and pitch.
func aimAngles(d combat.Vec) (yaw, pitch float64) {
	return math.Atan2(d[0], d[2]), math.Asin(math.Max(-1, math.Min(1, d[1])))
}

// behind is a wanted direction turned by what the head is late. The offset, not the head's own direction, keeps each hard point's
// own line to the target (012B's two entries), and a head that has arrived shoots exactly where it wants. A nil head (a pawn whose
// controller never named rates) is not late.
func (h *madeHead) behind(want combat.Vec) combat.Vec {
	if h == nil || (h.lateYaw == 0 && h.latePitch == 0) {
		return want
	}
	yaw, pitch := aimAngles(want)
	yaw += h.lateYaw
	pitch = math.Max(-math.Pi/2, math.Min(math.Pi/2, pitch+h.latePitch))
	return combat.Vec{math.Sin(yaw) * math.Cos(pitch), math.Sin(pitch), math.Cos(yaw) * math.Cos(pitch)}
}

// turn moves the head toward a wanted direction for one frame.
func (h *madeHead) turn(wantYaw, wantPitch float64) { h.turnAt(wantYaw, wantPitch, h.yawRate) }

// turnAt is turn with the yaw at most yawRate radians a second.
func (h *madeHead) turnAt(wantYaw, wantPitch, yawRate float64) {
	step := func(by, rate float64) float64 {
		limit := rate * world.TickSeconds
		return math.Max(-limit, math.Min(limit, by))
	}
	h.yaw = math.Remainder(h.yaw+step(math.Remainder(wantYaw-h.yaw, 2*math.Pi), yawRate), 2*math.Pi)
	h.pitch += step(wantPitch-h.pitch, h.pitchRate)
	h.lateYaw, h.latePitch = math.Remainder(h.yaw-wantYaw, 2*math.Pi), h.pitch-wantPitch
}

// orientedYaw is the yaw a pawn's view takes this frame toward want, the way it walks (both 16-bit view units), from where it
// points: turned at the chase rate of its controller's default facing record when that faces the desired velocity
// (driver.AIEngine.WalkFacingRate), else at the yaw rate of its top orientation record when that is a basic one
// (driver.Turn), else all the way. A nil engine turns all the way.
func orientedYaw(engine *driver.AIEngine, from, want int) int {
	if engine == nil {
		return want
	}
	rate, faces := engine.WalkFacingRate()
	if !faces {
		o, ok := engine.Orientation()
		if !ok || o.Kind != driver.OrientationBasic {
			return want
		}
		rate = o.YawRate
	}
	unit := 2 * math.Pi / 65536
	yaw := driver.Turn(float32(float64(from)*unit), float32(float64(want)*unit), rate, float32(world.TickSeconds))
	return wrapYaw(int(math.RoundToEven(float64(yaw) / unit)))
}

// aimFrom is where a unit's aim starts: the hard point its fire control names, else its eye. CODE: takes the
// entity's place and eye height when there is no hard point.
func (m *Match) aimFrom(entity uint32, point uint64, eye combat.Vec) combat.Vec {
	if point != 0 {
		if at, ok := (searchWorld{m}).HardPoint(entity, point); ok {
			return combat.Vec{at[0], at[1], at[2]}
		}
	}
	return eye
}

// turnMadeHeads turns the aim of each made pawn whose controller has named aim rates, once a frame, before its shots. A pawn starts
// looking the way it faces, and keeps the last rates named when its states no longer name any. Measured from the first hard point
// of its fire control, else its eye (aimFrom).
func (m *Match) turnMadeHeads() {
	for id := range m.madeHeads {
		if m.made.Get(id) == nil {
			delete(m.madeHeads, id)
		}
	}
	for _, e := range m.made.Entities() {
		yawRate, pitchRate, named := m.made.ShooterAimRates(e.ID)
		h := m.madeHeads[e.ID]
		if h == nil {
			if !named {
				continue
			}
			if m.madeHeads == nil {
				m.madeHeads = map[uint32]*madeHead{}
			}
			h = &madeHead{yaw: e.Yaw}
			m.madeHeads[e.ID] = h
		}
		if named {
			h.yawRate, h.pitchRate = yawRate, pitchRate
		}
		if e.Body && m.pawnDriven(e) {
			// a pawn its AI charges along its facing (B.O.B.'s 0x1537 n9) keeps that facing (its view locks, n3) and its head with it
			h.yaw, h.pitch, h.lateYaw, h.latePitch = e.Yaw, 0, 0, 0
			continue
		}
		g := &madeGun{m: m, e: e}
		from := m.aimFrom(e.ID, pointAt(m.made.FireControlPoints(e.ID), 0), m.combat.EyeOf(g))
		if m.aimMadeHead(h, e, g, from) {
			continue
		}
		wantYaw, wantPitch := aimAngles(g.wantAim(from))
		turnRate := h.yawRate
		if target, _, along, _ := m.made.ShooterAim(e.ID); target == 0 && !along && h.walkTick == m.tick {
			// toward the way it walks: at its default facing's chase rate when that faces the desired velocity (orientedYaw)
			if rate, faces := m.made.WalkFacingRate(e.ID); faces {
				turnRate = float64(rate)
			}
		}
		h.turnAt(wantYaw, wantPitch, turnRate)
	}
}

// steered is a body pet's command with its body turned the way its head points (B.O.B.: a body the mover turns, so its record's yaw
// and pitch are what the clients draw and it has no pose of its own). A pet whose controller names no rates, or that its AI
// charges, keeps its view.
func (m *Match) steered(e *entities.Entity, c commands.Command) commands.Command {
	h := m.madeHeads[e.ID]
	if h == nil || m.pawnDriven(e) {
		return c
	}
	c.Yaw = wrapYaw(int(math.RoundToEven(h.yaw * 65536 / (2 * math.Pi))))
	c.Pitch = int(math.RoundToEven(-h.pitch * 65536 / (2 * math.Pi)))
	return c
}

// fireTargets are the updates of the made controllers' fire controls (component 70) whose target changed for this client. The client
// answers STUConfigVarGetAITarget from them alone, and draws Torbjorn's
// turret's beam on it (0x1688 n97).
func (m *Match) fireTargets(viewer *Player) []*world.EntityUpdate {
	if m.made == nil {
		return nil
	}
	var updates []*world.EntityUpdate
	for e := range m.made.Each() {
		slot, target, ok := m.made.FireSlot(e)
		if !ok || !viewer.seen.has(e.ID) || !viewer.seen.seen[e.ID] {
			delete(viewer.firesTold, e.ID)
			continue
		}
		if viewer.firesTold[e.ID] == target {
			continue
		}
		if viewer.firesTold == nil {
			viewer.firesTold = map[uint32]uint32{}
		}
		viewer.firesTold[e.ID] = target
		list := []world.FireTarget{}
		if target != 0 {
			list = append(list, world.FireTarget{Slot: uint32(slot), Entity: target})
		}
		update := world.NewEntityUpdate(e.ID)
		update.Op = world.OpUpdate
		update.Build = func(origin int) (*world.Record, error) {
			return world.Update(origin, world.Components{{Index: 70, Values: []any{list}}})
		}
		updates = append(updates, update)
	}
	return updates
}
