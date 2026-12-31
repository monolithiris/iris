// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package link is the game link's UDP transport, server side.
//
// verified in client behavior:
//
// - A datagram is a 34-byte header followed by an AES-256-GCM encrypted payload:
// +0 tag[12] the first 12 bytes of the GCM tag
// +12 u32 connection id << 4 | kind (the id is 20600 +0x28, stored at conn+4)
// +16 u32 seq +20 u32 ack +24 u64 ack_bits
// +32 u8 flags SYN 1, ACK 2, FIN 4
// +33 u8 0xAD
// The additional data is the 22 header bytes after the tag. The nonce is the 8-byte salt of 20600 (+0x18 client
// to server, +0x20 server to client; we send 0) and the u32 seq. The first key of 20600 encrypts what the
// client sends, the second what the server sends.
// - kind 0 carries no payload, 1 is a world frame, 15 a bulk fragment.
// - ack is the next seq expected from the other side, bit k of ack_bits = seq ack-1-k arrived. A seq below the
// expected one is dropped. The transport resends nothing: lost reliable messages must be sent
// again by the layer above.
// - The client sends SYN until it gets SYN|ACK, then its datagrams carry ACK. FIN
// closes the connection.
package link

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"sync"
)

// Sizes and markers of a datagram.
const (
	HeaderSize  = 34
	TagSize     = 12
	Magic       = 0xAD
	MaxDatagram = 0x4F0 // the client's inline send buffer; bigger datagrams were never tested
	AckWindow   = 64
)

// Flags.
const (
	SYN = 1
	ACK = 2
	FIN = 4
)

// Kinds.
const (
	KindControl = 0
	KindFrame   = 1
)

// Packet is one datagram's content.
type Packet struct {
	Conn    uint32
	Kind    uint8
	Seq     uint32
	Ack     uint32
	AckBits uint64
	Flags   uint8
	Payload []byte
}

// putHeader writes the header, the 22 bytes after the tag, into h.
func (p Packet) putHeader(h []byte) {
	binary.LittleEndian.PutUint32(h[0:], (p.Conn<<4)|uint32(p.Kind&0xF))
	binary.LittleEndian.PutUint32(h[4:], p.Seq)
	binary.LittleEndian.PutUint32(h[8:], p.Ack)
	binary.LittleEndian.PutUint64(h[12:], p.AckBits)
	h[20] = p.Flags
	h[21] = Magic
}

// PeekConnection is the connection id of a datagram, read before decrypting (it is not encrypted). ok is false
// when it is not a datagram of this link.
func PeekConnection(datagram []byte) (conn uint32, ok bool) {
	if len(datagram) < HeaderSize || datagram[HeaderSize-1] != Magic {
		return 0, false
	}
	return binary.LittleEndian.Uint32(datagram[TagSize:]) >> 4, true
}

// Cipher seals what the server sends and opens what the client sends, with the keys of one 20600.
type Cipher struct {
	in, out cipher.AEAD
	saltIn  [8]byte
	saltOut [8]byte

	mu     sync.Mutex
	sealed bool   // Seal has sealed a datagram
	last   uint32 // the sequence number it sealed last
	span   uint64 // how far the sequence numbers sealed have come since the first
}

var (
	// ErrKey is returned for a key that is not 32 bytes.
	ErrKey = errors.New("link: the link uses 32-byte keys")
	// ErrSameKey is returned when both directions would have one key and one salt: a datagram could then be sent
	// back to its sender as the other side's, and the two directions would share each sequence number's stream.
	ErrSameKey = errors.New("link: both directions have the same key and salt")
	// ErrSeqUsed is returned by Seal for a sequence number that is not after the last one sealed, or that would
	// come round to the first: a nonce sealed twice gives away the key's authentication.
	ErrSeqUsed = errors.New("link: sequence number already sealed")
)

// NewCipher returns the Cipher of a link. keyIn opens what the client sends, keyOut seals what the server sends;
// the salts are 0 as the client sends them.
func NewCipher(keyIn, keyOut []byte) (*Cipher, error) {
	return newCipher(keyIn, keyOut, 0, 0)
}

// NewSaltedCipher is NewCipher with the salts of a 20600: saltIn (+0x18) for what the client sends, saltOut (+0x20)
// for what the server sends.
func NewSaltedCipher(keyIn, keyOut []byte, saltIn, saltOut uint64) (*Cipher, error) {
	return newCipher(keyIn, keyOut, saltIn, saltOut)
}

func newCipher(keyIn, keyOut []byte, saltIn, saltOut uint64) (*Cipher, error) {
	if len(keyIn) != 32 || len(keyOut) != 32 {
		return nil, ErrKey
	}
	if saltIn == saltOut && bytes.Equal(keyIn, keyOut) {
		return nil, ErrSameKey
	}
	in, err := newGCM(keyIn)
	if err != nil {
		return nil, err
	}
	out, err := newGCM(keyOut)
	if err != nil {
		return nil, err
	}
	c := &Cipher{in: in, out: out}
	binary.LittleEndian.PutUint64(c.saltIn[:], saltIn)
	binary.LittleEndian.PutUint64(c.saltOut[:], saltOut)
	return c, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithTagSize(block, TagSize)
}

// nonceSize is the salt and the sequence number.
const nonceSize = 12

// nonce writes a datagram's nonce into n, nonceSize bytes.
func nonce(n []byte, salt [8]byte, seq uint32) []byte {
	copy(n, salt[:])
	binary.LittleEndian.PutUint32(n[8:], seq)
	return n
}

// Seal builds a datagram: the tag, the header and the encrypted payload. The sequence number is the nonce, so each
// Seal of a Cipher takes one after the one before (in serial order, as the window counts). Once the numbers sealed
// have come 2^32 from the first, the Cipher seals nothing more: a connection must then end, so ErrSeqUsed is fatal
// to it.
func (c *Cipher) Seal(p Packet) ([]byte, error) { return c.SealInto(nil, p) }

// SealInto is Seal with the datagram written over room, no part of the payload, or into a new slice when room is too small.
func (c *Cipher) SealInto(room []byte, p Packet) ([]byte, error) {
	c.mu.Lock()
	if c.sealed {
		step := p.Seq - c.last
		if step == 0 || step >= 0x80000000 || c.span+uint64(step) >= 1<<32 {
			c.mu.Unlock()
			return nil, ErrSeqUsed
		}
		c.span += uint64(step)
	}
	c.sealed, c.last = true, p.Seq
	c.mu.Unlock()

	// the tag, the header, the ciphertext: sealed in place after the header, the tag it ends with moved to the front
	size := HeaderSize + len(p.Payload) + TagSize
	if cap(room) < size+nonceSize {
		room = make([]byte, size+nonceSize)
	}
	out, seq := room[:size:size], room[size:size+nonceSize] // the nonce behind the datagram: one of its own went to the heap
	header := out[TagSize:HeaderSize]
	p.putHeader(header)
	sealed := c.out.Seal(out[HeaderSize:HeaderSize], nonce(seq, c.saltOut, p.Seq), p.Payload, header)
	copy(out[:TagSize], sealed[len(sealed)-TagSize:])
	return room[:HeaderSize+len(sealed)-TagSize], nil
}

// Open is the packet of a datagram, or false when it does not decrypt with these keys.
func (c *Cipher) Open(datagram []byte) (Packet, bool) {
	if len(datagram) < HeaderSize || len(datagram) > MaxDatagram || datagram[HeaderSize-1] != Magic {
		return Packet{}, false
	}
	h := datagram[TagSize:HeaderSize]
	word := binary.LittleEndian.Uint32(h[0:])
	seq := binary.LittleEndian.Uint32(h[4:])
	size := len(datagram) - HeaderSize + TagSize
	room := make([]byte, size+nonceSize)
	sealed := append(room[:0:size], datagram[HeaderSize:]...)
	sealed = append(sealed, datagram[:TagSize]...)
	payload, err := c.in.Open(sealed[:0], nonce(room[size:], c.saltIn, seq), sealed, h) // in place: the copy is the call's own
	if err != nil {
		return Packet{}, false
	}
	return Packet{
		Conn: word >> 4, Kind: uint8(word & 0xF), Seq: seq, Ack: binary.LittleEndian.Uint32(h[8:]),
		AckBits: binary.LittleEndian.Uint64(h[12:]), Flags: h[20], Payload: payload,
	}, true
}

// ReceiveWindow is what we got from the client, for the ack and ack_bits of our next header.
type ReceiveWindow struct {
	Expected uint32
	Bits     uint64
}

// IsNew says whether Accept would take this packet, without taking it.
func (w *ReceiveWindow) IsNew(seq uint32) bool { return seq-w.Expected < 0x80000000 }

// Accept takes a packet; false for one older than the expected one: the client drops those too.
func (w *ReceiveWindow) Accept(seq uint32) bool {
	if !w.IsNew(seq) {
		return false
	}
	shift := seq - w.Expected + 1
	if shift < AckWindow {
		w.Bits = w.Bits<<shift | 1
	} else {
		w.Bits = 1
	}
	w.Expected = seq + 1
	return true
}

// Delivery says whether the client got our packet seq, by its ack and ack_bits. known is false while it is not
// known yet.
func Delivery(seq, ack uint32, ackBits uint64) (arrived, known bool) {
	back := ack - 1 - seq
	if back >= 0x80000000 {
		return false, false // newer than anything acked yet
	}
	if back >= AckWindow {
		return false, true // it fell out of the window unacked
	}
	return ackBits>>back&1 == 1, true
}
