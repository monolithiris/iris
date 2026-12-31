// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// Moved is a movement-state block as a client reads it: the state, and how many frames before the block's base its
// command frame is (the packet frame on ch3, world.CreateBase in a create).
type Moved struct {
	world.Movement
	Back int
	// Block is the animation state's 256 bytes as the client has them after the record (+0x180), zeros with none.
	Block [0x100]byte
}

// FrameOf is the block's command frame against its base.
func (m Moved) FrameOf(base uint32) uint32 { return base - uint32(m.Back) }

var errMovement = errors.New("servertest: a movement block the server does not write")

// readMovement reads a movement-state block in the order world.WriteMovement writes it.
func readMovement(r *bits.Reader) (Moved, error) {
	var m Moved
	if r.Bit() {
		for k := 0; k < 4; k++ {
			if r.Bit() {
				m.Flags |= uint32(r.Bits(8)) << (8 * k)
			}
		}
	}
	if r.Bit() {
		return m, fmt.Errorf("%w: +4 is not the 1/1024 grid", errMovement)
	}
	if r.Bit() {
		switch {
		case r.Bit():
			m.Back = int(r.Bits(4))
		case r.Bit():
			m.Back = int(r.Bits(10))
		default:
			m.Back = int(r.Bits(32))
		}
	}
	if r.Bit() {
		if r.Bit() {
			m.Break = int(r.Signed(8))
		} else {
			m.Break = int(int32(r.Bits(32)))
		}
	}
	m.Pitch = int(int16(selected(r, 8, 10, 16)))
	if r.Bit() {
		m.AirTicks = int(delta(r, 4, 10))
	}
	if r.Bit() { // +20, the frame of the last knockback: a byte against the reference 0xFFFFFFFF, or 32 bits; the server writes none
		if r.Bit() {
			r.Signed(8)
		} else {
			r.Bits(32)
		}
	}
	if r.Bit() {
		m.Gravity = float64(delta(r, 8, 10, 24)) / world.PositionUnits
	}
	if r.Bit() { // +28, the scale the client draws the entity at, at 1/1024 from 1.0 (a scaled map object: the tutorial's spawn door)
		m.Scale = 1 + float64(delta(r, 8, 10, 24))/world.PositionUnits
	}
	input := r.Bit()
	switch {
	case !input:
	case !r.Bit():
		m.InputFrame = world.FramePtr(world.NoInput)
	default:
		if r.Bit() {
			return m, fmt.Errorf("%w: +36's form", errMovement)
		}
		m.InputFrame = world.FramePtr(int(r.Bits(32)))
	}
	if r.Bit() {
		if r.Bit() {
			return m, fmt.Errorf("%w: +40's form", errMovement)
		}
		m.CrouchFrame = world.FramePtr(int(r.Bits(32)))
	}
	for i := range m.Throttles {
		if r.Bit() {
			m.Throttles[i] = int(r.Signed(8))
		}
	}
	if input {
		for i := range m.InputThrottles {
			if r.Bit() {
				m.InputThrottles[i] = int(r.Signed(8))
			}
		}
	}
	m.Yaw = int(uint16(selected(r, 8, 10, 16)))
	m.Tilt = int(uint16(selected(r, 8, 10, 16)))
	m.Roll = int(uint16(selected(r, 8, 10, 16)))
	for i := range m.Position {
		m.Position[i] = float64(selected(r, 8, 10, 24)) / world.PositionUnits
	}
	if r.Bit() {
		for i := range m.Velocity {
			m.Velocity[i] = float64(selected(r, 8, 10, 24)) / world.PositionUnits
		}
	}
	for part := 0; part < 9; part++ {
		if !r.Bit() {
			continue
		}
		switch part {
		case 0:
			if err := readPull(r, &m); err != nil {
				return m, err
			}
		case 1:
			if err := readRope(r, &m); err != nil {
				return m, err
			}
		case 2:
			if err := readRoll(r, &m); err != nil {
				return m, err
			}
		case 3:
			if err := readClimb(r, &m); err != nil {
				return m, err
			}
		case 4:
			if r.Bits(3) != 7 {
				return m, fmt.Errorf("%w: a turn rate's form", errMovement)
			}
			m.SteerRate = float64(r.F32())
		case 5:
			if err := readLedge(r, &m); err != nil {
				return m, err
			}
		case 6:
			if err := readAim(r, &m); err != nil {
				return m, err
			}
		default:
			return m, fmt.Errorf("%w: optional part %d", errMovement, part)
		}
	}
	if r.Bit() {
		m.Parent = &world.Parent{Entity: uint32(r.Bits(32)), Key: uint32(r.Bits(32))}
	}
	if r.Bit() {
		m.Spring[0] = int(delta(r, 8, 12, 17))
	}
	if r.Bit() {
		m.SpringSpeed = float64(delta(r, 8, 10, 24)) / world.PositionUnits
	}
	if r.Bit() {
		m.Spring[1] = int(delta(r, 8, 12, 17))
	}
	if r.Bit() {
		if err := readPose(r, &m); err != nil {
			return m, err
		}
	}
	if r.Bit() {
		for k := 0; k < 3; k++ {
			if r.Bit() {
				if k == 1 {
					m.Fall = float64(r.F32())
				} else {
					r.Bits(32)
				}
			}
		}
	}
	return m, r.Err()
}

// readRoll reads the roll block after its present bit, as the client's 0xc60f30 reads it (world's rollPart): against no base;
// five floats on the 1/1024 grid; the frame as a signed difference from 0; three bits.
func readRoll(r *bits.Reader, m *Moved) error {
	if !r.Bit() {
		return fmt.Errorf("%w: a roll block against a base", errMovement)
	}
	b := &world.RollBlock{}
	for i := range b.Values {
		if r.Bit() {
			b.Values[i] = float64(delta(r, 8, 10, 24)) / world.PositionUnits
		}
	}
	if r.Bit() {
		b.Frame = uint32(delta(r, 4, 10))
	}
	b.Glide, b.Other, b.Armed = r.Bit(), r.Bit(), r.Bit()
	m.Rolling = b
	return nil
}

// readRope reads the rope block after its present bit, as the client's 0xc60dc0 reads it (world's ropePart): against no base.
func readRope(r *bits.Reader, m *Moved) error {
	if !r.Bit() {
		return fmt.Errorf("%w: a rope block against a base", errMovement)
	}
	b := &world.RopeBlock{}
	if r.Bit() {
		b.Status = uint8(r.Bits(8))
	}
	if r.Bit() {
		b.Length = float64(delta(r, 8, 10, 24)) / world.PositionUnits
	}
	if r.Bit() {
		b.Rate = float64(delta(r, 8, 10, 24)) / world.PositionUnits
	}
	if r.Bit() {
		b.Frames = uint16(r.Bits(16))
	}
	m.Rope = b
	return nil
}

// readClimb reads the wall climb's block after its present bit (world's climbPart); its ticks are kept against the
// reference 0.
func readClimb(r *bits.Reader, m *Moved) error {
	if !r.Bit() {
		return fmt.Errorf("%w: a climb block against a base", errMovement)
	}
	b := &world.ClimbBlock{}
	for _, v := range []*uint8{&b.Status, &b.Side} {
		if r.Bit() {
			*v = uint8(r.Bits(8))
		}
	}
	for _, t := range []*uint32{&b.StatusTick, &b.StartTick, &b.AwayTick} {
		if r.Bit() {
			*t = uint32(delta(r, 4, 10))
		}
	}
	if r.Bit() {
		b.Entry = uint32(delta(r, 3, 10))
	}
	if r.Bit() {
		for i := range b.Normal {
			if r.Bit() {
				b.Normal[i] = float64(delta(r, 8, 10, 24)) / world.PositionUnits
			}
		}
	}
	m.Climb = b
	return nil
}

// readPull reads the pull block after its present bit, as the client's 0xc602f0 reads it (world's pullPart): against no base;
// the status byte; the progress point as raw floats per present part; the count in 16 bits.
func readPull(r *bits.Reader, m *Moved) error {
	if !r.Bit() {
		return fmt.Errorf("%w: a pull block against a base", errMovement)
	}
	b := &world.PullBlock{}
	if r.Bit() {
		b.Status = uint8(r.Bits(8))
	}
	if r.Bit() {
		for k := range b.Progress {
			if r.Bit() {
				b.Progress[k] = float64(r.F32())
			}
		}
	}
	if r.Bit() {
		b.Count = uint16(r.Bits(16))
	}
	m.Pull = b
	return nil
}

// readLedge reads the ledge block after its present bit, as the client's 0xc5c800 reads it (world's ledgePart); a form the server never
// writes is an error.
func readLedge(r *bits.Reader, m *Moved) error {
	const units = 256 // the block's grid is 1/256
	if !r.Bit() {
		return fmt.Errorf("%w: a ledge block against a base", errMovement)
	}
	b := &world.LedgeBlock{}
	if r.Bit() {
		b.Status = uint16(r.Bits(8))
	}
	for _, v := range []*float64{&b.Duration, &b.Elapsed, &b.Speed} {
		if r.Bit() {
			*v = float64(delta(r, 8, 10, 24)) / units
		}
	}
	if r.Bit() {
		return fmt.Errorf("%w: a ledge block's +0x0c", errMovement)
	}
	if r.Bit() {
		for i := range b.Edge {
			if r.Bit() {
				b.Edge[i] = float64(delta(r, 8, 10, 24)) / units
			}
		}
	}
	if r.Bit() {
		if !r.Bit() {
			return fmt.Errorf("%w: a ledge block's yaw is not raw", errMovement)
		}
		b.Yaw = float64(r.F32())
	}
	if r.Bit() {
		if !r.Bit() {
			return fmt.Errorf("%w: a ledge block's number of points is not raw", errMovement)
		}
		b.Path = make([][3]float64, r.Bits(8))
	}
	for i := range b.Path {
		if !r.Bit() {
			return fmt.Errorf("%w: point %d of a ledge block is absent", errMovement, i)
		}
		for k := range b.Path[i] {
			if !r.Bit() {
				return fmt.Errorf("%w: point %d of a ledge block is not raw", errMovement, i)
			}
			b.Path[i][k] = float64(r.F32())
		}
	}
	m.Ledge = b
	return nil
}

// selected reads a value behind a present bit and a unary width selector (world's selector); 0 when absent.
func selected(r *bits.Reader, widths ...int) int64 {
	if !r.Bit() {
		return 0
	}
	k := 0
	for !r.Bit() {
		k++
		if k >= len(widths) {
			return 0
		}
	}
	return r.Signed(widths[k])
}

// delta reads a signed value after its present bit (world's delta): the first width whose bit is set, else 32 bits.
func delta(r *bits.Reader, widths ...int) int64 {
	for _, width := range widths {
		if r.Bit() {
			return r.Signed(width)
		}
	}
	return int64(int32(r.Bits(32)))
}

// readMovementRecord reads a ch3 record: its 12-bit length, which counts itself, a 0 bit and the block. The reader ends
// where the length says the record ends.
func readMovementRecord(r *bits.Reader) (Moved, error) {
	return readRecord(r, 0, nil)
}

// readRecord reads a ch3 record of packet frame tick: whole, or against a state of the ring. A reference the ring does not have is an
// error here, where the client drops the record without a word (0x7ca130): the server is not to send one.
func readRecord(r *bits.Reader, tick uint32, ring []ringRecord) (Moved, error) {
	start := r.Pos()
	length := int(r.Bits(12))
	var m Moved
	var err error
	if r.Bit() {
		var back int64
		switch {
		case r.Bit():
			back = int64(r.Bits(4))
		case r.Bit():
			back = int64(r.Bits(10))
		default:
			back = int64(r.Bits(32))
		}
		frame := tick - uint32(back)
		at := slices.IndexFunc(ring, func(k ringRecord) bool { return k.frame == frame })
		if at < 0 {
			return m, fmt.Errorf("%w: a record of frame %d against frame %d, which the ring does not have", errMovement, tick, frame)
		}
		m, err = readAgainst(r, ring[at].state, frame, tick)
	} else {
		m, err = readMovement(r)
	}
	if err != nil {
		return m, err
	}
	if r.Pos() != start+length {
		return m, fmt.Errorf("%w: the block ends at bit %d of a record of %d", errMovement, r.Pos()-start, length)
	}
	return m, nil
}

// ringRecord is a movement record in the client's ring of an entity.
type ringRecord struct {
	state Moved
	frame uint32
}

// moveRings are the entities' rings of movement records as the client keeps them: a record goes in when it is newer than the ring's
// newest (0x64A970, 0xC5B640), and the oldest goes out past the ring's 64 (match.record_ring). A create or a destroy ends a ring.
type moveRings map[uint32][]ringRecord

// read reads a ch3 record of an entity and keeps it in the entity's ring.
func (rings moveRings) read(r *bits.Reader, entity, tick uint32) (Moved, error) {
	m, err := readRecord(r, tick, rings[entity])
	if err != nil {
		return m, err
	}
	frame := m.FrameOf(tick)
	ring := rings[entity]
	if n := len(ring); n == 0 || ring[n-1].frame < frame {
		if n == 64 {
			ring = ring[1:]
		}
		rings[entity] = append(ring, ringRecord{state: m, frame: frame})
	}
	return m, nil
}

// readAgainst reads a movement-state block against a reference, in the order world.MovementRecordAgainst writes it.
func readAgainst(r *bits.Reader, base Moved, baseFrame, frame uint32) (Moved, error) {
	m := Moved{Movement: base.Movement, Block: base.Block}
	if r.Bit() {
		for k := 0; k < 4; k++ {
			if r.Bit() {
				m.Flags ^= uint32(r.Bits(8)) << (8 * k)
			}
		}
	}
	const form = "a field the server writes as its reference's"
	for range 3 { // +4, +8, +12
		if r.Bit() {
			return m, fmt.Errorf("%w: %s", errMovement, form)
		}
	}
	m.Pitch = int(int16(int64(base.Pitch) + selected(r, 8, 10, 16)))
	if r.Bit() {
		m.AirTicks += int(delta(r, 4, 10))
	}
	if r.Bit() { // +20
		return m, fmt.Errorf("%w: %s", errMovement, form)
	}
	if r.Bit() {
		m.Gravity += float64(delta(r, 8, 10, 24)) / world.PositionUnits
	}
	if r.Bit() { // +28
		return m, fmt.Errorf("%w: %s", errMovement, form)
	}
	kept, keptThrottles := baseFrame, base.Throttles
	if base.InputFrame != nil && uint32(*base.InputFrame) != baseFrame {
		kept, keptThrottles = uint32(*base.InputFrame), base.InputThrottles
	}
	input := r.Bit()
	switch {
	case !input:
		m.InputFrame = nil
	case !r.Bit():
		m.InputFrame = world.FramePtr(int(kept))
	default:
		if r.Bit() {
			return m, fmt.Errorf("%w: +36's form", errMovement)
		}
		m.InputFrame = world.FramePtr(int(r.Bits(32)))
	}
	if r.Bit() { // +40
		return m, fmt.Errorf("%w: %s", errMovement, form)
	}
	for i := range m.Throttles {
		if r.Bit() {
			m.Throttles[i] = int(r.Signed(8))
		}
	}
	if input {
		m.InputThrottles = keptThrottles
		for i := range m.InputThrottles {
			if r.Bit() {
				m.InputThrottles[i] = int(r.Signed(8))
			}
		}
	}
	m.Yaw = int(uint16(int64(base.Yaw) + selected(r, 8, 10, 16)))
	m.Tilt = int(uint16(int64(base.Tilt) + selected(r, 8, 10, 16)))
	m.Roll = int(uint16(int64(base.Roll) + selected(r, 8, 10, 16)))
	for i := range m.Position {
		m.Position[i] += float64(selected(r, 8, 10, 24)) / world.PositionUnits
	}
	if r.Bit() {
		for i := range m.Velocity {
			m.Velocity[i] += float64(selected(r, 8, 10, 24)) / world.PositionUnits
		}
	}
	for part := 0; part < 10; part++ { // the optional sub-structures and the parent
		if r.Bit() {
			return m, fmt.Errorf("%w: %s", errMovement, form)
		}
	}
	if r.Bit() {
		m.Spring[0] += int(delta(r, 8, 12, 17))
	}
	if r.Bit() {
		m.SpringSpeed += float64(delta(r, 8, 10, 24)) / world.PositionUnits
	}
	if r.Bit() {
		m.Spring[1] += int(delta(r, 8, 12, 17))
	}
	if r.Bit() { // the animation state: a biped block against the reference's bytes (world.animPart)
		if r.Bit() {
			readMask(r, &m.Block)
		}
		m.Biped = world.BipedOf(m.Block)
	}
	if r.Bit() { // +832
		return m, fmt.Errorf("%w: %s", errMovement, form)
	}
	return m, r.Err()
}

// readAim reads the aim points as the client's 0xc5c4f0 -> 0xc5fbf0 does (its presence bit already read): the base bit (the
// server writes against none), the count as an integer against 0, each direction as a group bit and per float a bit and 32 raw
// bits, then each fourth word as an integer against 0 (the server writes 0).
func readAim(r *bits.Reader, m *Moved) error {
	if !r.Bit() {
		return fmt.Errorf("%w: aim points against a base", errMovement)
	}
	n := 0
	if r.Bit() {
		if r.Bit() {
			n = int(r.Signed(8))
		} else {
			n = int(int32(r.Bits(32)))
		}
	}
	if n < 0 || n > world.MaxAimPoints {
		return fmt.Errorf("%w: %d aim points", errMovement, n)
	}
	points := make([][3]float64, n)
	for i := range points {
		if !r.Bit() {
			continue
		}
		for k := range 3 {
			if r.Bit() {
				points[i][k] = float64(math.Float32frombits(uint32(r.Bits(32))))
			}
		}
	}
	m.Aim = world.NewAimPoints(points)
	for range points {
		if r.Bit() {
			return fmt.Errorf("%w: an aim point's fourth word", errMovement)
		}
	}
	return nil
}

// readMask reads the bytes 0x1778e80 marks over the block: a bit per 64 bytes, then per 16 a bit, a bit per word, a bit and 8
// bits per byte; the rest stays.
func readMask(r *bits.Reader, block *[0x100]byte) {
	for group := 0; group < 0x100; group += 0x40 {
		if !r.Bit() {
			continue
		}
		for run := group; run < group+0x40; run += 0x10 {
			if !r.Bit() {
				continue
			}
			for word := run; word < run+0x10; word += 4 {
				if !r.Bit() {
					continue
				}
				for k := word; k < word+4; k++ {
					if r.Bit() {
						block[k] = byte(r.Bits(8))
					}
				}
			}
		}
	}
}

// readPose reads the animation state's marked bytes as the client's 0xc5fd10 -> 0x1778e80 does (its presence bit already read),
// against a base of zeros; offsets 98, 99 and 100 are the aim updater's yaw, pitch and dead (0xc158b0), a biped block (world.BipedPose)
// is read as one.
func readPose(r *bits.Reader, m *Moved) error {
	if !r.Bit() {
		return fmt.Errorf("%w: +384 unchanged", errMovement)
	}
	readMask(r, &m.Block)
	block := m.Block
	if block[109] != 0 { // a biped block: its turn spring byte is set (world.BipedPose.Block), a turret's and a layer's leave it 0
		m.Biped = world.BipedOf(block)
		return nil
	}
	m.Pose = world.AimPose{Present: true, Yaw: (float32(block[98]) - 128) / 127, Pitch: (float32(block[99]) - 128) / 127, Dead: block[100] != 128}
	// a layer instead of the aim (world.AimPose.Alias): the alias at offset 6 and the phase's u16 at 12, (u16-32768)/65534+0.5 (0xC9000)
	if alias := uint32(block[6]) | uint32(block[7])<<8 | uint32(block[8])<<16 | uint32(block[9])<<24; alias != 0 {
		phase := uint16(block[12]) | uint16(block[13])<<8
		m.Pose = world.AimPose{Present: true, Alias: alias, Phase: float32((float64(phase)-32768)/65534 + 0.5)}
	}
	return nil
}
