// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// gameSpeedClass is the game speed state (STUStatescriptStateScaleTime): while on, the game runs at m_timeScalar of its speed (the tutorial's
// COMPLETE! screen, 0xB59 pos 239: 0.375).
const gameSpeedClass = "STUStatescriptStateScaleTime"

// gameSpeed keeps the frames the client's class sends (its begin, its end and its
// write, +): at its begin the frame it takes effect, the frame now plus m_syncFrameCount (none below 0);
// at its end the frame it stops, the frame now plus the same. Its payload is the state's on bit and, when on, the first frame,
// else the last. The client puts the speed on its game speed list itself from the node's fields; the server keeps the same
// entry (runtime.Component.Speeds) and Speed reduces the list as the client does.
//
// What the speed slows (READ, s196b): the list is the world's (+0x188). Its one rate reader for the game is the world clock's
// step (the clock system (world)): dt * Speed(the clock's command frame, +0x60) * the
// clock's rate (+0xf8, 20307), called through by the game frame and. That scaled dt is what
// feeds the command frame accumulator with (: +0x50 += dt * 1e6 us, at most 150 ms; a command frame per
// 16000 us, the fixed tick), and what the world's systems update with. So a
// slow motion runs fewer command frames per second; each one is still a whole fixed tick (the move's step is the fixed
// tick, 16000 * 1e-6), and the statescript clock counts command frames. The other two readers are presentation:
// (with the frame's fraction of a tick, +0x50 / 16000) picks interpolation while the game is slowed or paused,
// is property 0x153 of (speed squared times a value). So the server slows its ticks by the same list
// (match.TickRate, server runner): the same command frames, at the same rate as the clients run them.
func registerGameSpeed(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &gameSpeed{Base: runtime.Base{State: s}} }, gameSpeedClass)
}

// Stock check: begin = clock + max(eval m_syncFrameCount @+0xe8, 0) into +0x1c8
// unless a mirrored tick is pending; the list entry holds {speed m_timeScalar @+0x100, begin, begin +
// max(eval m_fadeInFrameCount @+0xf0, 0), end, end + max(eval m_fadeOutFrameCount @+0xf8, 0)}; the end sets end = clock + the same
// delay (unless pending with reason 6) and the ramp out from +0xf8. The pending test (READ: instance vt+0xe8 =
// on the entity instance) is true while the client applies the server's record of this very state
// ; it then reads the payload
// before the begin or end takes the tick. So a sent state begins and ends at the server's ticks, in the client's clock:
// the payload adds the component's ClockOffset (the mode entity's frames count from the match's making).
type gameSpeed struct {
	runtime.Base
	begin, end int
	// clientBegin and clientEnd are begin and end in the client's clock (runtime.Component.ClockOffset at the time).
	clientBegin, clientEnd int
	// entry is the state's entry on the component's list while it is on (nil once it ended).
	entry *runtime.SpeedEntry
}

func (g *gameSpeed) delay() int {
	return g.frames("m_syncFrameCount")
}

// frames is a frame count field of the node, none below 0 (the begin's and end's max(eval, 0)).
func (g *gameSpeed) frames(name string) int {
	if field := g.Field(name); field != nil {
		return max(expr.Int(g.Evaluate(field, false)), 0)
	}
	return 0
}

// OnEnter puts the state's entry on the list: {m_timeScalar, begin, begin + m_fadeInFrameCount, 0, 0}. The
// entries that have ramped out go first.
func (g *gameSpeed) OnEnter() {
	g.begin = g.Inst.Comp.Frame + g.delay()
	g.clientBegin = g.begin + g.Inst.Comp.ClockOffset
	speed := 1.0
	if field := g.Field("m_timeScalar"); field != nil {
		speed = expr.Float(g.Evaluate(field, false))
	}
	c := g.Inst.Comp
	kept := c.Speeds[:0]
	for _, e := range c.Speeds {
		if e.End == 0 || e.EndOut == 0 || uint32(c.Frame+c.ClockOffset) < e.EndOut {
			kept = append(kept, e)
		}
	}
	begin := uint32(g.clientBegin)
	g.entry = &runtime.SpeedEntry{Speed: float32(speed), Begin: begin, BeginIn: begin + uint32(g.frames("m_fadeInFrameCount"))}
	c.Speeds = append(kept, g.entry)
}

// OnEnd gives the entry its ramp out: from the end frame over m_fadeOutFrameCount frames.
func (g *gameSpeed) OnEnd(finished bool) {
	g.end = g.Inst.Comp.Frame + g.delay()
	g.clientEnd = g.end + g.Inst.Comp.ClockOffset
	if g.entry != nil {
		g.entry.End = uint32(g.clientEnd)
		g.entry.EndOut = g.entry.End + uint32(g.frames("m_fadeOutFrameCount"))
		g.entry = nil
	}
}

func (g *gameSpeed) Payload() runtime.Payload {
	if g.Active {
		return runtime.Payload{"which": true, "value": g.clientBegin & 0xFFFFFFFF}
	}
	return runtime.Payload{"which": false, "value": g.clientEnd & 0xFFFFFFFF}
}

// Speed is the game speed of a component's entries at a frame of the client's clock (a server tick): the reducer
// multiplies, for every entry, 1 - (1 - speed) * f, where f rises from 0 at Begin to 1 at BeginIn and falls back to 0 from
// End to EndOut; an entry before its Begin or past its EndOut counts 1. Unsigned frames and single floats, as the client.
func Speed(c *runtime.Component, frame int) float64 {
	return float64(SpeedOf(c.Speeds, frame))
}

// SpeedOf is Speed over a list of entries (several components' together: the client's list is the world's).
func SpeedOf(entries []*runtime.SpeedEntry, frame int) float32 {
	f := uint32(frame)
	speed := float32(1)
	for _, e := range entries {
		var w float32
		switch {
		case f >= e.Begin && f < e.BeginIn:
			w = float32(f-e.Begin) / float32(e.BeginIn-e.Begin)
		case f < e.BeginIn:
			continue
		default:
			w = 1
		}
		if e.End != 0 && e.EndOut != 0 && f >= e.End {
			if f >= e.EndOut {
				continue
			}
			w *= 1 - float32(f-e.End)/float32(e.EndOut-e.End)
		}
		speed *= 1 - (1-e.Speed)*w
	}
	return speed
}
