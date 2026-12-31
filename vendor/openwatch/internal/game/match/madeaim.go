// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// aimMadeHead turns a made pawn's head toward the target its controller engages as the client's AimRotate update turns its aim
// : from the head's direction toward the way it wants, at the latest engage state's
// rates (driver.AIEngine.AimTurnRates), once a frame of world.TickSeconds. It replaces, for an engaged pawn, the server's own
// turn (madeHead.turnAt: a math.Remainder delta clamped to the rate and wrapped again, at the top orientation record's rates
// first, the Trooper's n28 4 and 12, where the client's aim turns at its aim state's, the Trooper's n29 2 and 12). False when
// the pawn holds no target or its engage state names no rates: the head then turns by turnAt toward the way it walks or an
// aim-along state's, which are not the aim object's.
//
// An AimLead state first solves its aim point (aimLead); when the solve fails the head keeps its aim and does not turn that
// frame, as the client's update returns before the turn.
func (m *Match) aimMadeHead(h *madeHead, e *entities.Entity, g *madeGun, from combat.Vec) bool {
	target, _, _, _ := m.made.ShooterAim(e.ID)
	yawRate, pitchRate, rated := m.made.AimTurnRates(e.ID)
	if target == 0 || !rated {
		return false
	}
	if lead, leads := m.made.AimLead(e.ID, 0); leads {
		point, solved := m.aimLead(e, target, from, lead)
		if !solved {
			h.hold(g.wantAim(from))
			return true
		}
		h.point, h.pointTick = point, m.tick
	}
	h.aimTurn(g.wantAim(from), yawRate, pitchRate, float32(world.TickSeconds))
	return true
}

// aimLead is the aim point of an AimLead state: the target's point (aimPoint; the
// client's is its target hard point, else its place plus 1 up), the muzzle from, the target's velocity times the state's
// multiplier (its y dropped where the state says so), and the projectile speed its weapon graph names (aimLeadSpeed); false
// when the target has no point or the solve finds none.
func (m *Match) aimLead(e *entities.Entity, target uint32, from combat.Vec, lead driver.AimLead) (combat.Vec, bool) {
	p, ok := m.aimPoint(e.ID, target)
	if !ok {
		return combat.Vec{}, false
	}
	return m.leadTo(e, target, from, p, lead)
}

func (m *Match) leadTo(e *entities.Entity, target uint32, from, p combat.Vec, lead driver.AimLead) (combat.Vec, bool) {
	vel := m.targetVelocity(target)
	v := driver.AimVec{lead.Multiplier * float32(vel[0]), lead.Multiplier * float32(vel[1]), lead.Multiplier * float32(vel[2])}
	if lead.IgnoreVertical {
		v[1] = 0
	}
	weapon := aimWeaponGraph(e, lead.WeaponGraph)
	speed := aimWeaponValue(weapon, lead.SpeedVar, driver.AimLeadDefaultSpeed)
	var t driver.AimVec
	var solved bool
	if lead.Ballistic {
		gravity := aimWeaponValue(weapon, lead.GravityVar, driver.AimBallisticDefaultGravity)
		offset := aimWeaponValue(weapon, lead.OffsetVar, 0)
		t, solved = driver.AimBallisticPoint(aimVec(p), aimVec(from), v, speed, gravity, offset)
	} else {
		t, solved = driver.AimLeadPoint(aimVec(p), aimVec(from), v, speed)
	}
	if !solved {
		return combat.Vec{}, false
	}
	return combat.Vec{float64(t[0]), float64(t[1]), float64(t[2])}, true
}

// aimLeadSpeed is the projectile speed of a lead: the local variable lead.SpeedVar of the instance of lead.WeaponGraph that
// runs on the aiming pawn, driver.AimLeadDefaultSpeed when
// there is no such instance or variable.
func (m *Match) aimLeadSpeed(e *entities.Entity, lead driver.AimLead) float32 {
	return aimWeaponValue(aimWeaponGraph(e, lead.WeaponGraph), lead.SpeedVar, driver.AimLeadDefaultSpeed)
}

func aimWeaponGraph(e *entities.Entity, graph uint64) *runtime.Instance {
	if script := e.Script(); script != nil && graph != 0 {
		return script.Comp.Running(int(uint32(graph)))
	}
	return nil
}

func aimWeaponValue(inst *runtime.Instance, id int, fallback float32) float32 {
	if inst != nil {
		if v := inst.FindVar(expr.InstanceScope, id, false); v != nil && v.Value() != nil {
			return float32(expr.Float(v.Value()))
		}
	}
	return fallback
}

// targetVelocity is the velocity of a lead's target (the client's target record +0x2F0): a player's body's mover's, else a
// made entity's; none when neither is known.
func (m *Match) targetVelocity(target uint32) [3]float64 {
	if p := m.playerByEntity(target); p != nil && p.hasBody && p.mover != nil {
		return p.mover.Velocity
	}
	if v, ok := m.made.Velocity(target); ok {
		return [3]float64{float64(v.X), float64(v.Y), float64(v.Z)}
	}
	return [3]float64{}
}

// aimTurn is one frame of the client's aim turn (driver.AimTurn) of the head toward a wanted unit direction, and what it is late
// by after it (behind): nothing once it is on the wanted way.
func (h *madeHead) aimTurn(want combat.Vec, yawRate, pitchRate, dt float32) {
	out, on := driver.AimTurn(headAim(h.yaw, h.pitch), aimVec(want), yawRate, pitchRate, dt)
	wantYaw, wantPitch := aimAngles(want)
	if on {
		h.yaw, h.pitch, h.lateYaw, h.latePitch = wantYaw, wantPitch, 0, 0
		return
	}
	h.yaw, h.pitch = aimAngles(combat.Vec{float64(out[0]), float64(out[1]), float64(out[2])})
	h.lateYaw, h.latePitch = math.Remainder(h.yaw-wantYaw, 2*math.Pi), h.pitch-wantPitch
}

// hold keeps the head where it points while it wants a way (a lead that found no point): it is late by the whole difference,
// so its shots go where it points (behind).
func (h *madeHead) hold(want combat.Vec) {
	wantYaw, wantPitch := aimAngles(want)
	h.lateYaw, h.latePitch = math.Remainder(h.yaw-wantYaw, 2*math.Pi), h.pitch-wantPitch
}

// headAim is the direction of a head's yaw and pitch (aimAngles: pitch upward positive) in the client's float32.
func headAim(yaw, pitch float64) driver.AimVec {
	return aimVec(combat.Vec{math.Sin(yaw) * math.Cos(pitch), math.Sin(pitch), math.Cos(yaw) * math.Cos(pitch)})
}

func aimVec(v combat.Vec) driver.AimVec {
	return driver.AimVec{float32(v[0]), float32(v[1]), float32(v[2])}
}
