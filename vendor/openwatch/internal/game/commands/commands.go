// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package commands reads the client's input record: what it pressed, frame by frame. It ends every client
// datagram.
//
// The client never sends its position (only the message channel and this record have writers,
// ), so a server that shows a player to others has to move the player itself.
//
// Layout:
//
//	1 bit present, u32 length in bits, then u16 latency ms, u8 key flags, u8 count (0..32: 0 when the client's buffer holds
//	none), and the
//	commands oldest first. The first is complete:
//	    u32 frame | throttles | s16 yaw | s16 pitch | 24 bits buttons | u8 action |
//	    [buttons & 0x10000: u8 sub-frame, s16, s16] | u16 extra
//	Each later one is a change against the one before:
//	    frame + 1 if bit 0, else + U(2, 6 bits or 32) | bit 0 = the same command again, else
//	    throttles | bit -> pitch += S(8, 10) | bit -> yaw += S(8, 10) | bit -> extra += S(5, 8) |
//	    bit -> buttons | bit -> action | [sub-frame data]
//	Throttles: bit present; bit compact: 1 -> bit (0 = none, 1 = 3 bits direction), else bit ->
//	s8 right, bit -> s8 forward.
//
// Angles are s16 units of 2 pi / 65536; forward is (sin yaw, 0, cos yaw) and right (-cos yaw, 0, sin yaw). The
// pitch is positive looking down. One command frame is one tick of the game.
//
// Each entry of a record has its own frame number, and numbers can be missing between two of them. No datagram was lost then: the
// client's clock skipped those frames. When a packet frame is ahead of the command clock, Clock_resync moves the clock to
// that frame plus the lead and starts the list of new ticks behind it, and the command sampler samples one command for each tick of the list
// (CommandBuffer_AddCommand). The writer sends an entry's distance to the one before: 1 bit when it is 1, else
// that bit and 2 or 6 more. The client has no command, no prediction and no state for a skipped frame. Command.Follows, the number
// of the entry before, is how Queue knows a skipped frame from a lost one.
//
// The extra is the client's view delay in ms (clock +0x98 plus +0x9C, times 1000: how far in the past it draws
// other bodies). The sub-frame data (command +0x12, 0xFF when not sent; the two angles +0x0E, +0x10) says when
// in the frame a click came, as 255ths, and where it aimed then (unverified: yaw first, as in the main pair). The
// client's own hit test runs at the view time of the frame: the frame's time less (extra +
// round((1 - sub-frame / 255) * frame ms)) ms.
package commands

import (
	"errors"
	"fmt"

	"openwatch/internal/bits"
)

const (
	// MaxCommands is the most commands one record holds.
	MaxCommands = 32
	subframe    = 0x10000
	// NoSubframe is the sub-frame of a command that has none.
	NoSubframe = 0xFF
)

// Buttons.
const (
	Fire      = 0x01
	Secondary = 0x02
	Jump      = 0x40
	Crouch    = 0x80
)

// directions are the compact throttles as (forward, right).
var directions = [8][2]int{{0, 127}, {127, 127}, {127, 0}, {127, -127}, {0, -127}, {-127, -127}, {-127, 0}, {-127, 127}}

// ErrInput is the error of a record that cannot be read.
var ErrInput = errors.New("commands: bad input record")

// Command is one command frame of the client.
type Command struct {
	Frame    uint32
	Forward  int
	Right    int
	Yaw      int
	Pitch    int
	Buttons  int
	Action   int
	Extra    int // the view delay, ms
	Subframe int // when in the frame the click came, 255ths
	// ClickYaw and ClickPitch are the aim at that moment; HasClick says whether the command has one.
	ClickYaw   int
	ClickPitch int
	HasClick   bool
	// Follows is the number of the command before it in the same record, 0 for the first, whose predecessor is not known. The
	// frames between the two are ones the client's clock skipped (see the package comment).
	Follows uint32
}

// ViewDelay is the number of seconds before the frame's time at which the client drew the bodies it aimed at
func (c Command) ViewDelay(quanta int) float64 {
	return float64((c.Extra+c.subframeLead(quanta))&0xFFFF) * 0.001
}

// StepDelay is ViewDelay as the mover step's time info has it: the whole milliseconds as a float32 times
// float32 0.001, not the float32 of the double. After glorp-doom's commands.StepDelay. MEASURED there (STEPTIME, check 22
// 2026-11-03 19:00, 5615 time infos): w is 3D591688 for Extra 53, 3D6147AF for 55 and 3D851EB9 for 65, where float32(0.053) is
// 3D591687.
func (c Command) StepDelay(quanta int) float32 {
	return float32((c.Extra+c.subframeLead(quanta))&0xFFFF) * float32(0.001)
}

// subframeLead is how many whole milliseconds before the frame's end the sub-frame came: round((1 - sub-frame/255) * the
// quantum in ms), half away from zero.
func (c Command) subframeLead(quanta int) int {
	lead := (1.0 - float64(c.Subframe)/255) * float64(quanta/1000)
	if lead >= 0 {
		return int(lead + 0.5)
	}
	return int(lead - 0.5)
}

// ClickLead is how many seconds before the frame's time the click came, which the shooter's aim record keeps as its lead
// (+0x30; CODE: the setter writes round((1 - sub-frame/255) * quantum ms) / 1000 only for a command with the
// sub-frame button, after commit d26c181e); 0 for a command without a click.
func (c Command) ClickLead(quanta int) float64 {
	if !c.HasClick {
		return 0
	}
	return float64(c.subframeLead(quanta)) * 0.001
}

// KeptTime is the time in seconds the client keeps its own body's state of a command frame at (CODE 0x805A99 to 0x805AB3: the quantum
// times 1e-6 times the frame, each in float32). It drifts from the frame's own time as the frames grow: 13 ms ahead at 14.8 million.
func KeptTime(frame, quanta int) float64 {
	quantum := float32(float32(quanta) * float32(1e-6))
	return float64(float32(quantum * float32(frame)))
}

// Aim is the (yaw, pitch) of a shot: the aim at the click when the command has one.
func (c Command) Aim() (yaw, pitch int) {
	if !c.HasClick {
		return c.Yaw, c.Pitch
	}
	return c.ClickYaw, c.ClickPitch
}

// bounded reads the bits of one record: a read that would go past the end the record declares fails and ends the record.
type bounded struct {
	in   *bits.Reader
	end  int // the bit the record ends at
	over bool
}

func (b *bounded) room(count int) bool {
	if b.over || b.in.Pos()+count > b.end {
		b.over = true
		return false
	}
	return true
}

func (b *bounded) Bits(count int) uint64 {
	if !b.room(count) {
		return 0
	}
	return b.in.Bits(count)
}

func (b *bounded) Bit() bool { return b.Bits(1) == 1 }

func (b *bounded) Signed(count int) int64 {
	if !b.room(count) {
		return 0
	}
	return b.in.Signed(count)
}

func unsigned(r *bounded, widths []int, full int) uint64 {
	for _, w := range widths {
		if r.Bit() {
			return r.Bits(w)
		}
	}
	return r.Bits(full)
}

func signed(r *bounded, widths []int) int {
	for _, w := range widths {
		if r.Bit() {
			return int(r.Signed(w))
		}
	}
	return int(r.Signed(16))
}

func throttles(r *bounded, forward, right int) (int, int) {
	if !r.Bit() {
		return forward, right
	}
	if r.Bit() {
		if !r.Bit() {
			return 0, 0
		}
		d := directions[r.Bits(3)]
		return d[0], d[1]
	}
	if r.Bit() {
		right = int(r.Signed(8))
	}
	if r.Bit() {
		forward = int(r.Signed(8))
	}
	return forward, right
}

// click reads the sub-frame data, which a command has only with the sub-frame button.
func (c *Command) click(r *bounded) {
	if c.Buttons&subframe == 0 {
		c.Subframe, c.HasClick, c.ClickYaw, c.ClickPitch = NoSubframe, false, 0, 0
		return
	}
	c.Subframe = int(r.Bits(8))
	c.ClickYaw, c.ClickPitch, c.HasClick = int(r.Signed(16)), int(r.Signed(16)), true
}

// Read reads the commands of the record at the reader, oldest first; nil when there is none. The fields must lie within
// the length the record declares: one that runs past it is refused. The reader is left after the last field.
func Read(in *bits.Reader) ([]Command, error) {
	return ReadInto(in, nil)
}

// ReadInto is Read with caller-owned scratch. If dst has room, the result uses
// the same array. After an error dst may hold a partially decoded record.
func ReadInto(in *bits.Reader, dst []Command) ([]Command, error) {
	if in.Left() == 0 || !in.Bit() {
		return nil, nil
	}
	length := in.Bits(32)
	if length > uint64(in.Left()) {
		return nil, fmt.Errorf("%w: the record says %d bits, %d are left", ErrInput, length, in.Left())
	}
	r := &bounded{in: in, end: in.Pos() + int(length)}
	r.Bits(16 + 8) // latency, key flags
	count := int(r.Bits(8))
	if r.over {
		return nil, overrun(length)
	}
	if count == 0 {
		// the writer writes 0 when its buffer holds no command (+0x4D8 < 1) and no command after it: a record of none
		return nil, nil
	}
	if count > MaxCommands {
		return nil, fmt.Errorf("%w: %d commands", ErrInput, count)
	}
	first := Command{Frame: uint32(r.Bits(32))}
	first.Forward, first.Right = throttles(r, 0, 0)
	first.Yaw, first.Pitch = int(r.Signed(16)), int(r.Signed(16))
	first.Buttons, first.Action = int(r.Bits(24)), int(r.Bits(8))
	first.click(r)
	first.Extra = int(r.Bits(16))
	if cap(dst) < count {
		dst = make([]Command, count)
	}
	out := dst[:count:count]
	out[0] = first
	for i := 1; i < count; i++ {
		last := out[i-1]
		next := last
		next.Follows = last.Frame
		if r.Bit() {
			next.Frame = last.Frame + uint32(unsigned(r, []int{2, 6}, 32))
		} else {
			next.Frame = last.Frame + 1
		}
		if !r.Bit() {
			out[i] = next
			continue
		}
		next.Forward, next.Right = throttles(r, last.Forward, last.Right)
		if r.Bit() {
			next.Pitch += signed(r, []int{8, 10})
		}
		if r.Bit() {
			next.Yaw += signed(r, []int{8, 10})
		}
		if r.Bit() {
			next.Extra = (next.Extra + signed(r, []int{5, 8})) & 0xFFFF
		}
		if r.Bit() {
			next.Buttons = int(r.Bits(24))
		}
		if r.Bit() {
			next.Action = int(r.Bits(8))
		}
		next.click(r)
		out[i] = next
	}
	if r.over {
		return nil, overrun(length)
	}
	return out, nil
}

func overrun(length uint64) error {
	return fmt.Errorf("%w: the fields run past the record's %d bits", ErrInput, length)
}

// Queue hands each command frame of the overlapping windows over once, oldest first: a command only when its frame is
// after every frame handed over before it, the earlier commands of its own record included. The client's records only go
// forward: a frame below its newest is refused and the same frame merged into it.
type Queue struct {
	last    uint32
	started bool
	refused uint32 // the newest frame of the last record that admit refused; 0: none
}

// Reset clears the queue's frame watermark for a server-initiated restart.
// Unsolicited backward frame jumps during steady play are rejected.
func (q *Queue) Reset() {
	q.last = 0
	q.started = false
	q.refused = 0
}

// New returns the commands not handed over yet.
func (q *Queue) New(commands []Command) []Command { return q.Take(commands, nil) }

// Take is New with a say on each command it would hand over: one that admit refuses is not handed over.
func (q *Queue) Take(commands []Command, admit func(Command) bool) []Command {
	if len(commands) == 0 {
		return nil
	}
	q.refused = 0
	var fresh []Command
	for _, c := range commands {
		if q.started && c.Frame <= q.last {
			continue
		}
		if admit != nil && !admit(c) {
			q.refused = max(q.refused, c.Frame)
			continue
		}
		fresh = append(fresh, c)
		q.last, q.started = c.Frame, true
	}
	return fresh
}

// Received is the newest frame of the client's commands: the newest handed over, or a later one of the last record that
// admit refused.
func (q *Queue) Received() uint32 { return max(q.LastFrame(), q.refused) }

// Pace bounds what one client's commands make the server simulate against real time, which the packet frame keeps. A
// command is taken while its frame is at most ClientLead frames past the client's clock, which starts at its first frame (or
// the packet frame, the later) and runs Rate frames a packet frame, never behind the packet frame; and while the frames
// it steps (its jump from the one taken before, 1 to MaxStep) are within the credit the packet frames earn at Rate and a
// slack, at most MaxCredit.
//
// A command more than MaxStep behind the clock leaves what the commands from it to the clock and the lead cost, at most
// 2 * MaxStep of the credit: the jump over what is refused and the commands from there to the clock. When a player's network
// came back after 5.5 s with its commands in one burst (live, 2026-12-22 03:11), the oldest took all the credit, and every
// command after them was refused for 3.1 s.
type Pace struct {
	Rate      float64 // the client's command frames a packet frame
	MaxStep   int     // the most frames one command makes the server step
	MaxCredit int     // the most frames a client may have the server step at once
	// ClientLead is how far the client leads the packet frame at most, in command frames (the client-constants table's
	// commands.client_lead, CODE: 16). The client's command frame is the packet frame it last received plus its lead (:
	// the round trip in command frames, capped at 16), and the packet frame it received is never past the server's
	// tick, so a command past the server's clock by more than the lead is not the client's (after
	// commit 0eb759c9).
	ClientLead int
	clock      float64
	credit     float64
	tick       int
	last       int64
	started    bool
	rejected   int
}

const paceSlack = 1.0 / 8

// TakeRejected returns and clears the count of commands rejected by Admit since the last call.
func (p *Pace) TakeRejected() int {
	n := p.rejected
	p.rejected = 0
	return n
}

// Admit reports whether a command of the frame is taken at the packet frame tick.
func (p *Pace) Admit(frame uint32, tick int) bool {
	f := int64(frame)
	most := float64(p.MaxCredit)
	if !p.started {
		p.clock, p.credit, p.tick = float64(max(f, int64(tick))), most, tick
	}
	if ticks := tick - p.tick; ticks > 0 {
		p.clock += float64(ticks) * p.Rate
		p.credit = min(most, p.credit+float64(ticks)*p.Rate*(1+paceSlack))
	}
	p.tick = tick
	// A command may be ahead of the client's clock by the client's lead, the client's own bound.
	if float64(f) > max(p.clock, float64(tick))+float64(p.ClientLead) {
		p.rejected++
		return false
	}
	cost := int64(1)
	if p.started {
		cost = min(max(f-p.last, 1), int64(p.MaxStep))
	}
	left := p.credit - float64(cost)
	reserve := min(float64(2*p.MaxStep), p.clock+float64(p.ClientLead)-float64(f))
	if left < 0 || float64(f+int64(p.MaxStep)) < p.clock && left < reserve {
		p.rejected++
		return false
	}
	p.credit = left
	p.last, p.started = f, true
	return true
}

// LastFrame is the newest command frame handed over, 0 before the first.
func (q *Queue) LastFrame() uint32 {
	if !q.started {
		return 0
	}
	return q.last
}

// LimitViewDelay holds each command's view delay (ViewDelay) to at most limitMs milliseconds, lowering Extra; a command
// within the limit is left as it is. The view delay is the client's own claim of how far back it drew the bodies it aimed
// at, so a client could otherwise claim the whole of the shots' history for every shot.
func LimitViewDelay(input []Command, quanta, limitMs int) (limited int) {
	for i := range input {
		c := &input[i]
		lead := c.subframeLead(quanta)
		if (c.Extra+lead)&0xFFFF <= limitMs {
			continue
		}
		c.Extra = max(limitMs-lead, 0)
		limited++
	}
	return limited
}
