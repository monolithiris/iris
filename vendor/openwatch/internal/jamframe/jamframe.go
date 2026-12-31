// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package jamframe is the framing on the encrypted JAM stream: a 3-byte big-endian length, then the payload.
//
// A payload starts with two bytes. The first is the wire index of the protocol group, which the client
// announces at the start of the connection (index 0 is reserved for control frames). The second is the
// message offset inside that group.
package jamframe

import (
	"encoding/binary"
	"errors"
	"fmt"

	"openwatch/internal/jamcipher"
)

// Sizes in the framing.
const (
	lengthSize   = 3 // the big-endian length in front of a payload
	headerSize   = 6 // an announcement: wire index, message offset and a u32 count of groups
	groupCRCSize = 4
	countOffset  = 2
)

// Control frames, on wire index 0.
const (
	ControlWire = 0
	Announce    = 0 // the client lists its protocol groups
	Ping        = 3 // keep-alive, answered with Pong
)

// Replies to control frames.
var (
	Connected = []byte{0x00, 0x02} // reply to the announcement
	Pong      = []byte{0x00, 0x03}
)

// MaxPayload is the largest payload a 3-byte length can describe.
const MaxPayload = 1<<24 - 1

// FrameSize is the size of the frame Encode makes of a payload of n bytes.
func FrameSize(n int) int { return lengthSize + n }

// ErrTooLarge is returned for a payload that does not fit in a frame.
var ErrTooLarge = errors.New("jamframe: payload too large for a frame")

// ErrShortAnnouncement is returned for an announcement that is shorter than it says.
var ErrShortAnnouncement = errors.New("jamframe: announcement is shorter than its count")

// ErrFrameTooLong is a Reader's error once a length above its limit arrives.
var ErrFrameTooLong = errors.New("jamframe: a frame is longer than the limit")

// Encode frames and encrypts one payload; the caller sends the result in one write. payload is not changed.
func Encode(c *jamcipher.Cipher, payload []byte) ([]byte, error) {
	if len(payload) > MaxPayload {
		return nil, fmt.Errorf("%w: %d bytes", ErrTooLarge, len(payload))
	}
	frame := make([]byte, lengthSize, lengthSize+len(payload))
	frame[0], frame[1], frame[2] = byte(len(payload)>>16), byte(len(payload)>>8), byte(len(payload))
	frame = append(frame, payload...)
	return c.Crypt(frame), nil
}

// ParseAnnouncement returns the protocol group CRCs of an Announce control frame, in wire order (index 1 first).
func ParseAnnouncement(frame []byte) ([]uint32, error) {
	if len(frame) < headerSize {
		return nil, ErrShortAnnouncement
	}
	count := uint64(binary.LittleEndian.Uint32(frame[countOffset:]))
	if uint64(len(frame)) < headerSize+groupCRCSize*count {
		return nil, ErrShortAnnouncement
	}
	groups := make([]uint32, count)
	for i := range groups {
		groups[i] = binary.LittleEndian.Uint32(frame[headerSize+groupCRCSize*i:])
	}
	return groups, nil
}

// Reader decrypts incoming bytes and splits them into frames.
type Reader struct {
	cipher *jamcipher.Cipher
	buffer []byte
	limit  int // the longest payload taken; 0: any
	err    error
}

// NewReader returns a Reader that decrypts with c.
func NewReader(c *jamcipher.Cipher) *Reader { return &Reader{cipher: c} }

// NewLimitedReader returns a Reader that decrypts with c and stops at a frame whose length is above limit: from
// then on Feed returns no frame and Err returns ErrFrameTooLong.
func NewLimitedReader(c *jamcipher.Cipher, limit int) *Reader {
	return &Reader{cipher: c, limit: limit}
}

// Err is ErrFrameTooLong once a frame above the limit arrived, else nil.
func (r *Reader) Err() error { return r.err }

// Feed decrypts data and returns every complete frame received so far. data is not changed.
func (r *Reader) Feed(data []byte) [][]byte {
	if r.err != nil {
		return nil
	}
	r.buffer = append(r.buffer, r.cipher.Crypt(append([]byte(nil), data...))...)
	var frames [][]byte
	for len(r.buffer) >= lengthSize {
		size := int(r.buffer[0])<<16 | int(r.buffer[1])<<8 | int(r.buffer[2])
		if r.limit > 0 && size > r.limit {
			r.err = fmt.Errorf("%w: %d bytes, the limit is %d", ErrFrameTooLong, size, r.limit)
			r.buffer = nil
			return frames
		}
		if len(r.buffer) < lengthSize+size {
			break
		}
		frames = append(frames, append([]byte(nil), r.buffer[lengthSize:lengthSize+size]...))
		r.buffer = r.buffer[lengthSize+size:]
	}
	if len(r.buffer) == 0 {
		r.buffer = nil
	} else if cap(r.buffer) > 256<<10 && len(r.buffer) < 4096 {
		r.buffer = append([]byte(nil), r.buffer...)
	}
	return frames
}
