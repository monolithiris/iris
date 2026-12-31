// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"errors"
	"fmt"
	"math"

	"openwatch/internal/bits"
)

// Ch2 is an entity block's projectile channel as the server writes it (package projectiles): the shot records, then at
// most one projectile state.
type Ch2 struct {
	Shots []Shot
	State *ProjectileState
}

// Empty reports whether the channel ran with nothing in it.
func (c *Ch2) Empty() bool { return len(c.Shots) == 0 && c.State == nil }

// Shot is a shot record (projectiles.WriteShot): its frame, its spread (0 when the record has none), the volley's instance and
// state, and the projectiles it starts.
type Shot struct {
	Frame           uint32
	Counter         uint32
	Cone            float32
	Instance, State uint32
	Origin          [3]float32
	IDs             []uint32
}

// ProjectileState is a projectile state record: its frame, whether it is finished, where it is, and the bodies it struck.
type ProjectileState struct {
	Baseline, Frame uint32
	Finished        bool
	Position        [3]float32
	Velocity        *[3]float32
	Impacts, Count  uint32
	Struck          []uint32
	// Stuck is the tail's stick block, nil when the record has no tail or the tail says not stuck (a pointer, so a golden
	// dump lists the stick fields only for a projectile that is stuck).
	Stuck *StuckState
}

// StuckState is a stuck projectile: held where it stuck until frame Until, on Carrier (0: none) at Offset in its frame.
type StuckState struct {
	Sticks  uint32 // the stick count +0x17C (0: the baseline's)
	Until   uint32
	Carrier uint32
	Offset  [3]float32
	// Facing is the stuck direction +0x1A0 as its two u16 angles (yaw, pitch; projectiles.PackDirection), 0 0 when the
	// baseline's.
	Facing [2]uint16
}

var errCh2 = errors.New("a projectile channel the server does not write")

// readCh2 reads the channel after its own bit (projectiles' ShotEvents, Turn, Finish and Release).
func readCh2(r *bits.Reader) (*Ch2, error) {
	c := &Ch2{}
	if r.Bit() {
		var last uint32
		for first := true; r.Bit(); first = false {
			s := Shot{}
			if first {
				s.Frame = uint32(r.VarB())
			} else {
				switch {
				case !r.Bit():
					s.Frame = last + uint32(r.Bits(4))
				case !r.Bit():
					s.Frame = last + uint32(r.Bits(8))
				default:
					s.Frame = last + uint32(r.Bits(32))
				}
			}
			last = s.Frame
			if err := readShot(r, &s); err != nil {
				return c, err
			}
			c.Shots = append(c.Shots, s)
			if r.Err() != nil {
				return c, r.Err()
			}
		}
	}
	if r.Bit() {
		s := &ProjectileState{Baseline: uint32(r.VarB())}
		s.Frame = s.Baseline + uint32(r.VarB())
		if err := readProjectileState(r, s); err != nil {
			return c, err
		}
		c.State = s
	}
	return c, r.Err()
}

// readShot reads a shot record after its frame (projectiles.WriteShot, form 2).
func readShot(r *bits.Reader, s *Shot) error {
	s.Counter = counter(r)
	if r.Bit() { // the spread: 32 bits into the record's +0x08
		s.Cone = math.Float32frombits(uint32(r.Bits(32)))
	}
	if r.Bit() {
		return fmt.Errorf("%w: another form", errCh2)
	}
	s.Instance, s.State = w16(r), w16(r)
	r.Bits(6) // the activation
	if !r.Bit() {
		w16(r) // the volleys
	}
	w16(r)
	for i := range s.Origin {
		s.Origin[i] = r.F32()
	}
	r.Bits(32) // the direction, yaw16 and pitch16
	if !r.Bit() {
		return r.Err()
	}
	n := w16(r)
	id := shotEntity(r)
	s.IDs = append(s.IDs, id)
	for i := uint32(1); i < n; i++ {
		if r.Bit() {
			id++
		} else if r.Bit() {
			id -= counter(r)
		} else {
			id += counter(r)
		}
		s.IDs = append(s.IDs, id)
	}
	return r.Err()
}

// readProjectileState reads a projectile state record against a blank baseline (projectiles' StateRecord, TurnRecord,
// FinishedRecord).
func readProjectileState(r *bits.Reader, s *ProjectileState) error {
	s.Finished = r.Bit()
	if r.Bit() {
		return fmt.Errorf("%w: +260", errCh2)
	}
	if s.Finished {
		r.Bits(2) // the two bits only a finished state reads
	}
	for i := range s.Position {
		s.Position[i] = r.F32()
	}
	if !s.Finished && r.Bit() {
		var v [3]float32
		for i := range v {
			v[i] = r.F32()
		}
		s.Velocity = &v
	}
	if r.Bit() {
		s.Impacts = count(r)
	}
	if r.Bit() {
		return fmt.Errorf("%w: list +96", errCh2)
	}
	if r.Bit() { // list +176, the bodies struck
		if !r.Bit() {
			return fmt.Errorf("%w: list +176's form", errCh2)
		}
		for r.Bit() {
			kind := uint32(r.Bits(2))
			s.Struck = append(s.Struck, 0x80000000|kind<<29|uint32(r.VarB()))
		}
	}
	if r.Bit() {
		return fmt.Errorf("%w: list +208", errCh2)
	}
	if r.Bit() {
		s.Count = count(r)
	}
	for _, part := range []string{"hits +264", "S", "+368", "+432", "+436"} {
		if r.Bit() {
			return fmt.Errorf("%w: %s", errCh2, part)
		}
	}
	if r.Bit() {
		return readStuck(r, s)
	}
	return r.Err()
}

// readStuck reads the tail, the stick block, as far as the server writes it.
func readStuck(r *bits.Reader, s *ProjectileState) error {
	var sticks uint32
	if r.Bit() {
		sticks = count(r)
	}
	if !r.Bit() { // not stuck: nothing more
		return r.Err()
	}
	st := &StuckState{Sticks: sticks}
	s.Stuck = st
	if r.Bit() {
		if r.Bit() {
			st.Until = uint32(r.Bits(32))
		} else {
			st.Until = uint32(r.Bits(16))
		}
	}
	if r.Bit() {
		return fmt.Errorf("%w: tail +0x184", errCh2)
	}
	if r.Bit() {
		if r.Bit() {
			kind := uint32(r.Bits(2))
			st.Carrier = 0x80000000 | kind<<29 | uint32(r.VarB())
		}
	}
	if r.Bit() {
		return fmt.Errorf("%w: tail +0x18C", errCh2)
	}
	if r.Bit() {
		if r.Bit() {
			for i := range st.Offset {
				st.Offset[i] = r.F32()
			}
		}
	}
	if r.Bit() { // a byte view at the next byte of the payload: two u16
		r.Align()
		st.Facing = [2]uint16{uint16(r.Bits(16)), uint16(r.Bits(16))}
	}
	return r.Err()
}

// count is projectiles' writeCount: 1 + 4 bits, 01 + 8, 00 + 32.
func count(r *bits.Reader) uint32 {
	switch {
	case r.Bit():
		return uint32(r.Bits(4))
	case r.Bit():
		return uint32(r.Bits(8))
	}
	return uint32(r.Bits(32))
}

// w16 is projectiles' writeW16: 0 + 4 bits, 10 + 8, 11 + 16.
func w16(r *bits.Reader) uint32 {
	switch {
	case !r.Bit():
		return uint32(r.Bits(4))
	case !r.Bit():
		return uint32(r.Bits(8))
	}
	return uint32(r.Bits(16))
}

// counter is projectiles' writeCounter: 0 + 4 bits, 1 + 8 below 0xFF, 1 + 0xFF + 32.
func counter(r *bits.Reader) uint32 {
	if !r.Bit() {
		return uint32(r.Bits(4))
	}
	if v := uint32(r.Bits(8)); v != 0xFF {
		return v
	}
	return uint32(r.Bits(32))
}

// shotEntity is projectiles' writeEntity: 2 type bits, then 0 + 8 bits, 1 + 16 below 0xFFFF, 1 + 0xFFFF + 32.
func shotEntity(r *bits.Reader) uint32 {
	kind := uint32(r.Bits(2))
	var value uint32
	if !r.Bit() {
		value = uint32(r.Bits(8))
	} else if value = uint32(r.Bits(16)); value == 0xFFFF {
		value = uint32(r.Bits(32))
	}
	return 0x80000000 | kind<<29 | value
}
