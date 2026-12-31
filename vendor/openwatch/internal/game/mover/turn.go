// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/commands"
)

// The view's controllers of the body. Before its step the client holds the command's yaw and pitch to the limits of the
// statescript's view locks (ViewLock), which marks nothing. In the step a turn state of the statescript
// steers the yaw at a rate and keeps the pitch; otherwise the view step holds the yaw and the pitch within the mods'
// limits (indexes 28 to 31, in degrees) and +-89 degrees, and a yaw or a pitch it held marks the state 0x200000
// . Each acts from the tick after the statescript's frame that turned it on, as the mods do (TrackMods).

// Steer is a turn state (a type-7 mover controller, STUStatescriptStateSteer) while it is on: the yaw turns at a rate in degrees per
// second, less dt x Accel x the right axis a tick, back toward 0 by dt x Decay a tick with no axis, within +-Cap; the
// command's yaw and pitch are not taken. Key tells one begin of a turn state from another: a new one starts at rate 0.
type Steer struct {
	Accel, Decay, Cap float64
	Key               [3]int
}

// ViewLock is the view's limits the statescript's view locks set (STUStatescriptStateLimitAim), in radians: the yaw within
// YawLow..YawHigh, the command's yaw moved by a whole turn to within half a turn of Yaw (the yaw of the lock begun last)
// first, and the pitch within PitchLow..PitchHigh.
type ViewLock struct{ Yaw, YawLow, YawHigh, PitchLow, PitchHigh float64 }

const (
	steeringFlag = 0x40 // a turn state steers the yaw
	yawLowMod    = 28
	yawHighMod   = 29
	pitchLowMod  = 30
	pitchHighMod = 31
	// the mods' limits with none on (viewNoLimit) and how far from 0 the right axis must be for a turn state to steer
	// (axisDead) are the table's (mover.view.*, rules).
	axisUnit          float32 = 0.007874016
	piF               float32 = 3.14159265
	twoPiF            float32 = 6.28318531
	defaultPitchLimit float32 = 1.55334306 // +-89 degrees in radians (mover.view.pitch_limit)
)

// Steering is the flag of the state while a turn state steers the body.
const Steering = steeringFlag

// view is what the view's controllers keep: the turn state and the view lock in force and the ones the statescript
// turned on for later ticks, and the turn's rate (state +208, radians per second).
type view struct {
	steer, nextSteer *Steer
	steerFrom        int
	lock, nextLock   *ViewLock
	lockFrom         int
	steering         bool
	key              [3]int
	rate             float64
	hasModLimits     bool
	modYawLow        float64
	modYawHigh       float64
	modPitchLow      float64
	modPitchHigh     float64
}

// TrackSteer follows the turn state the statescript has on after it ran command frame frame (nil: none).
func (m *Mover) TrackSteer(s *Steer, frame int) {
	if s != nil {
		copied := *s
		s = &copied
	}
	m.view.nextSteer, m.view.steerFrom = s, frame+1
}

// SteeringAt reports whether scripted steering will handle the next command
// at frame, so a caller can express its direction in the body's current axes.
func (m *Mover) SteeringAt(frame int) bool {
	if m.NoViewControls {
		return false
	}
	if frame >= m.view.steerFrom {
		return m.view.nextSteer != nil
	}
	return m.view.steer != nil
}

// TrackViewLock follows the view's limits the statescript's view locks set after it ran command frame frame (nil: none).
func (m *Mover) TrackViewLock(l *ViewLock, frame int) {
	if l != nil {
		copied := *l
		l = &copied
	}
	m.view.nextLock, m.view.lockFrom = l, frame+1
}

// SteerRate is the turn's rate of the last tick in radians per second (state +208); 0 when none ever steered.
func (m *Mover) SteerRate() float64 { return m.view.rate }

// lockedCommand is the command a tick runs: held to the view locks' limits in force from their frame on, as the client
// holds it before its step.
func (m *Mover) lockedCommand(command commands.Command, frame int) commands.Command {
	v := &m.view
	if frame >= v.lockFrom {
		v.lock = v.nextLock
	}
	if v.lock == nil || m.NoViewControls {
		return command
	}
	return v.lock.clamp(command)
}

// clamp is the client's hold of a command to a lock's limits: the yaw is moved by a whole turn to within
// half a turn of the lock's own, then the yaw and the pitch are each held within their limits, and when either was held
// both words are written back. When HasClick is set, the sub-frame click aim is held to the same limits. It marks nothing.
func (l *ViewLock) clamp(c commands.Command) commands.Command {
	c.Yaw, c.Pitch = l.clampPair(c.Yaw, c.Pitch)
	if c.HasClick {
		c.ClickYaw, c.ClickPitch = l.clampPair(c.ClickYaw, c.ClickPitch)
	}
	return c
}

func (l *ViewLock) clampPair(yawIn, pitchIn int) (int, int) {
	yaw := f32(float64(int16(yawIn)) * float64(pitchRadians))
	pitch := f32(float64(int16(pitchIn)) * float64(pitchRadians))
	if f32(yaw+float64(piF)) < l.Yaw {
		yaw = f32(yaw + float64(twoPiF))
	} else if f32(yaw-float64(piF)) > l.Yaw {
		yaw = f32(yaw - float64(twoPiF))
	}
	held := false
	if yaw < l.YawLow {
		yaw, held = l.YawLow, true
	} else if yaw > l.YawHigh {
		yaw, held = l.YawHigh, true
	}
	if pitch < l.PitchLow {
		pitch, held = l.PitchLow, true
	} else if pitch > l.PitchHigh {
		pitch, held = l.PitchHigh, true
	}
	if held {
		return int(int16(int(roundAway(f32(yaw * float64(pitchUnits)))))),
			int(int16(int(roundAway(f32(pitch * float64(pitchUnits))))))
	}
	return yawIn, pitchIn
}

// ClampCommand returns command with its view aim (Yaw, Pitch) and, when HasClick is set,
// its sub-frame click aim (ClickYaw, ClickPitch) clamped to +-89 degrees (pitchLimit) and
// any active ViewLock, Steer, or movement-mod view constraints for command.Frame.
// Values already within those constraints are returned untouched.
func (m *Mover) ClampCommand(command commands.Command) commands.Command {
	if m == nil || m.r == nil {
		command.Pitch = clampPitchLimit(command.Pitch, defaultPitchLimit)
		if command.HasClick {
			command.ClickPitch = clampPitchLimit(command.ClickPitch, defaultPitchLimit)
		}
		return command
	}
	frame := int(command.Frame)
	v := &m.view
	lock := v.lock
	if frame >= v.lockFrom {
		lock = v.nextLock
	}
	if lock != nil && !m.NoViewControls {
		command = lock.clamp(command)
	}
	steer := v.steer
	if frame >= v.steerFrom {
		steer = v.nextSteer
	}
	if steer != nil && !m.NoViewControls {
		pitch := clampPitchLimit(m.Pitch, m.r.pitchLimit)
		command.Yaw, command.Pitch = m.Yaw, pitch
		if command.HasClick {
			command.ClickYaw, command.ClickPitch = m.Yaw, pitch
		}
		return command
	}
	yawLow, yawHigh := f32(-m.r.viewNoLimit*float64(degree)), f32(m.r.viewNoLimit*float64(degree))
	pitchLow, pitchHigh := yawLow, yawHigh
	if !m.NoViewControls && v.hasModLimits {
		yawLow, yawHigh = v.modYawLow, v.modYawHigh
		pitchLow, pitchHigh = v.modPitchLow, v.modPitchHigh
	}
	command.Yaw, command.Pitch, _ = m.clampViewPair(command.Yaw, command.Pitch, yawLow, yawHigh, pitchLow, pitchHigh)
	if command.HasClick {
		command.ClickYaw, command.ClickPitch, _ = m.clampViewPair(command.ClickYaw, command.ClickPitch, yawLow, yawHigh, pitchLow, pitchHigh)
	}
	return command
}

func (m *Mover) clampViewPair(yawIn, pitchIn int, yawLow, yawHigh, pitchLow, pitchHigh float64) (int, int, bool) {
	yaw := f32(float64(int16(yawIn)) * float64(pitchRadians))
	middle := f32(f32(yawLow+yawHigh) * 0.5)
	if f32(middle+float64(piF)) < yaw {
		yawLow, yawHigh = f32(yawLow+float64(twoPiF)), f32(yawHigh+float64(twoPiF))
	} else if f32(middle-float64(piF)) > yaw {
		yawLow, yawHigh = f32(yawLow-float64(twoPiF)), f32(yawHigh-float64(twoPiF))
	}
	heldYaw := math.Max(math.Min(yaw, yawHigh), yawLow)
	pitch, heldPitch := m.limitedPitch(pitchIn, pitchLow, pitchHigh)
	yawOut := yawIn
	if heldYaw != yaw {
		yawOut = int(int16(int(roundAway(f32(heldYaw * float64(pitchUnits))))))
	}
	pitchOut := pitchIn
	if heldPitch {
		pitchOut = pitch
	}
	return yawOut, pitchOut, heldYaw != yaw || heldPitch
}

func clampPitchLimit(units int, limit float32) int {
	radians := f32(float64(units) * float64(pitchRadians))
	p := math.Max(-float64(limit), math.Min(float64(limit), radians))
	if p == radians {
		return units
	}
	return int(roundAway(f32(p * float64(pitchUnits))))
}

// aim takes the yaw and pitch of a tick: a turn state's, or the command's held within the mods' view limits.
func (m *Mover) aim(command commands.Command, active []*Mod, dt float64, frame int) {
	v := &m.view
	if frame >= v.steerFrom {
		v.steer = v.nextSteer
	}
	if m.NoViewControls {
		v.steer = nil
	}
	m.flags &^= steeringFlag
	if v.steer != nil {
		if !v.steering || v.key != v.steer.Key {
			v.steering, v.key, v.rate = true, v.steer.Key, 0
		}
		m.flags |= steeringFlag
		m.Yaw = m.steered(*v.steer, command.Right, dt)
		return
	}
	v.steering = false
	m.limitView(command, active)
}

// limitView holds the command's yaw and pitch within the mods' view limits, as the client's view step does: the yaw pair
// moved by a whole turn when its middle is more than half a turn from the command's yaw, the pitch also within +-89
// degrees; either held marks the state 0x200000. A yaw the limits leave alone stays the command's own.
func (m *Mover) limitView(command commands.Command, active []*Mod) {
	yawLow, yawHigh := f32(-m.r.viewNoLimit*float64(degree)), f32(m.r.viewNoLimit*float64(degree))
	pitchLow, pitchHigh := yawLow, yawHigh
	m.view.hasModLimits = false
	if !m.NoViewControls && len(active) > 0 {
		yawLow, yawHigh = viewPair(intent(active, yawLowMod, -m.r.viewNoLimit), intent(active, yawHighMod, m.r.viewNoLimit))
		pitchLow, pitchHigh = viewPair(intent(active, pitchLowMod, -m.r.viewNoLimit), intent(active, pitchHighMod, m.r.viewNoLimit))
		m.view.hasModLimits = true
		m.view.modYawLow, m.view.modYawHigh = yawLow, yawHigh
		m.view.modPitchLow, m.view.modPitchHigh = pitchLow, pitchHigh
	}
	yaw := f32(float64(int16(command.Yaw)) * float64(pitchRadians))
	middle := f32(f32(yawLow+yawHigh) * 0.5)
	if f32(middle+float64(piF)) < yaw {
		yawLow, yawHigh = f32(yawLow+float64(twoPiF)), f32(yawHigh+float64(twoPiF))
	} else if f32(middle-float64(piF)) > yaw {
		yawLow, yawHigh = f32(yawLow-float64(twoPiF)), f32(yawHigh-float64(twoPiF))
	}
	heldYaw := math.Max(math.Min(yaw, yawHigh), yawLow)
	pitch, heldPitch := m.limitedPitch(command.Pitch, pitchLow, pitchHigh)
	m.Pitch = pitch
	m.Yaw = command.Yaw
	if heldYaw != yaw {
		m.Yaw = int(int16(int(roundAway(f32(heldYaw * float64(pitchUnits))))))
	}
	if heldYaw != yaw || heldPitch {
		m.flags |= turnHeld
	}
}

// viewPair is a pair of the mods' view limits in degrees as radians, the lower first.
func viewPair(low, high float64) (float64, float64) {
	if high < low {
		low, high = high, low
	}
	return f32(low * float64(degree)), f32(high * float64(degree))
}

// steered is the yaw a turn state turns the body to this tick, in float32 as the client's controller: the rate goes by
// the right axis or decays, the yaw by the rate.
func (m *Mover) steered(s Steer, right int, dt float64) int {
	v := &m.view
	accel, decay, top := f32(s.Accel*float64(degree)), f32(s.Decay*float64(degree)), f32(s.Cap*float64(degree))
	step := f32(dt)
	axis := f32(float64(max(-127, min(127, right))) * float64(axisUnit))
	rate := f32(v.rate - f32(f32(step*accel)*axis))
	if math.Abs(axis) < float64(m.r.axisDead) {
		d := f32(step * decay)
		if rate > 0 {
			rate = max(f32(rate-d), 0)
		} else if f32(d+rate) < 0 {
			rate = f32(d + rate)
		} else {
			rate = 0
		}
	}
	if !(rate < top) {
		rate = top
	}
	if !(rate > -top) {
		rate = -top
	}
	v.rate = rate
	yaw := f32(f32(rate*step) + f32(float64(int16(m.Yaw))*float64(pitchRadians)))
	if yaw > float64(piF) {
		yaw = f32(yaw - float64(twoPiF))
	} else if yaw < -float64(piF) {
		yaw = f32(yaw + float64(twoPiF))
	}
	return int(max(-32768, min(32767, roundAway(f32(yaw*float64(pitchUnits))))))
}

// roundAway is the client's float32 rounding to a whole number: trunc(x + 0.5) or trunc(x - 0.5).
func roundAway(x float64) float64 {
	if x >= 0 {
		return math.Trunc(f32(x + 0.5))
	}
	return math.Trunc(f32(x - 0.5))
}

// limitedPitch is the state's pitch of a command's pitch, held to the low and high limits (radians) and to +-89 degrees,
// and whether a limit held it.
func (m *Mover) limitedPitch(units int, low, high float64) (int, bool) {
	radians := f32(float64(units) * float64(pitchRadians))
	p := radians
	if !(p < high) {
		p = high
	}
	if !(p > low) {
		p = low
	}
	p = math.Max(-float64(m.r.pitchLimit), math.Min(float64(m.r.pitchLimit), p))
	return int(roundAway(f32(p * float64(pitchUnits)))), p != radians
}
