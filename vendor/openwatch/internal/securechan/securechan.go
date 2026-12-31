// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package securechan carries a byte stream over a net.Conn inside AES-256-GCM frames, keyed from the session key
// and transcript of a password sign-in.
//
// DeriveKeys gives the keys of a channel from the session and the channel's index. Each Keys starts one channel
// only, and a channel does not use them for its traffic: it opens with 32 random bytes from the client and then 32
// from the server, and the traffic keys come from HKDF over the derived keys with those 64 bytes as salt. So two
// channels never share traffic keys, whatever their index, and a recorded stream does not replay on a new connection.
// Altered opening bytes only make the first frame fail.
//
// A frame is a big-endian uint16 n and then n bytes of AES-256-GCM output (ciphertext, then the 16-byte tag), with
// 17 <= n <= 16400. The nonce is the direction's 4-byte IV prefix and the frame's 8-byte big-endian counter, which
// counts the frames of one direction from 0 and is never sent. The additional data is "openwatch securechan v1", the
// direction (1 client to server, 2 server to client) and n as a big-endian uint16. A direction stops with
// ErrExhausted before its counter reaches 2^40.
//
// A failed tag, a bad length, an end of the stream inside a frame, a frame that is too slow and a failed write close
// the underlying connection and poison the channel: every later Read and Write returns the first error. A replayed,
// dropped, duplicated, reordered or reflected frame fails its tag. A read deadline does not poison it: Read returns
// the timeout, keeps the part of a frame that has arrived and goes on with it at the next Read. But a frame must
// arrive within a span of its first byte (30 seconds, or what WithFrameSpan sets), or the channel fails with
// ErrFrameTooSlow: a peer cannot hold a channel by sending a frame a byte at a time. The span is checked whenever a
// read returns, so a reader that blocks without a deadline must still bound a peer that goes quiet.
//
// The end of the stream is not authenticated: a clean end between frames reads as io.EOF, and a party on the path
// can cut the stream at any frame boundary, so the protocol above must know where its data ends. Frame sizes are
// not hidden, and keys are not zeroed in memory.
package securechan

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
)

const (
	label       = "openwatch securechan v1"
	openInfo    = label + " open"
	openingSize = 32
	keySize     = 32
	ivSize      = 4
	nonceSize   = ivSize + 8
	tagSize     = 16

	headerSize = 2
	maxPlain   = 16384
	minBody    = 1 + tagSize
	maxBody    = maxPlain + tagSize
	maxFrames  = 1 << 40

	clientToServer byte = 1
	serverToClient byte = 2
)

// Errors of the channel. All of them are final: the channel does not recover.
var (
	// ErrAuth is the error of a frame that fails authentication: a length out of range, a wrong tag, or a frame
	// that was replayed, dropped, duplicated, reordered or sent back the way it came.
	ErrAuth = errors.New("securechan: frame failed authentication")
	// ErrExhausted is the error of a direction whose frame counter has reached 2^40.
	ErrExhausted = errors.New("securechan: frame counter exhausted")
	// ErrFrameTooSlow is the error of a Read that finds a frame still unfinished a span after its first byte. It is
	// not a timeout: the channel does not recover.
	ErrFrameTooSlow = errors.New("securechan: a frame took longer than the span to arrive")
	// ErrKeyLength is returned by DeriveKeys for a session key or transcript that is not 32 bytes.
	ErrKeyLength = errors.New("securechan: the session key and the transcript are 32 bytes each")
	// ErrNoKeys is returned by Client and Server for keys that DeriveKeys did not return.
	ErrNoKeys = errors.New("securechan: keys were not derived")
	// ErrKeysUsed is returned by Client and Server for keys that already started a channel.
	ErrKeysUsed = errors.New("securechan: these keys already started a channel")
	// ErrSpanTooShort is returned by Client and Server for a WithFrameSpan under one second.
	ErrSpanTooShort = errors.New("securechan: the frame span is at least one second")

	errBadLength = fmt.Errorf("%w: length out of range", ErrAuth)
	errPlainSize = errors.New("securechan: a frame holds 1 to 16384 bytes")
	errNilConn   = errors.New("securechan: no connection")
)

// half is the key and the IV prefix of one direction.
type half struct {
	key [keySize]byte
	iv  [ivSize]byte
}

// keyMaterial is what a Keys points to. used is set by the channel that takes the keys.
type keyMaterial struct {
	c2s, s2c half
	used     atomic.Bool
}

// Keys holds what DeriveKeys gave for one channel. It starts one channel only, and so do all copies of it.
type Keys struct{ m *keyMaterial }

// Format keeps the key bytes out of every fmt verb.
func (Keys) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "securechan.Keys{}")
}

// take marks the keys used and returns their material, or fails if they are missing or already used.
func (k *Keys) take() (*keyMaterial, error) {
	if k == nil || k.m == nil {
		return nil, ErrNoKeys
	}
	if !k.m.used.CompareAndSwap(false, true) {
		return nil, ErrKeysUsed
	}
	return k.m, nil
}

// info is the context string of the key derivation of a channel.
func info(channel uint32) string {
	return string(binary.BigEndian.AppendUint32([]byte(label), channel))
}

// DeriveKeys expands the session key and transcript hash of a sign-in into the keys of one channel; both must be 32
// bytes. channel numbers the channels of the session.
func DeriveKeys(sessionKey, transcript []byte, channel uint32) (*Keys, error) {
	if len(sessionKey) != keySize || len(transcript) != keySize {
		return nil, ErrKeyLength
	}
	okm, err := hkdf.Key(sha256.New, sessionKey, transcript, info(channel), okmSize)
	if err != nil {
		return nil, err
	}
	defer clear(okm)
	m := new(keyMaterial)
	m.c2s, m.s2c = split(okm)
	return &Keys{m: m}, nil
}

// okmSize is the length of what a derivation gives: the key and IV prefix of each direction.
const okmSize = 2 * (keySize + ivSize)

// split cuts 72 bytes into the keys of the two directions.
func split(okm []byte) (c2s, s2c half) {
	copy(c2s.key[:], okm[0:32])
	copy(c2s.iv[:], okm[32:36])
	copy(s2c.key[:], okm[36:68])
	copy(s2c.iv[:], okm[68:72])
	return c2s, s2c
}

// trafficKeys derives the keys a channel carries its data under: HKDF over the 72 bytes DeriveKeys gave, salted with
// the client's opening string and then the server's.
func trafficKeys(base *keyMaterial, cn, sn *[openingSize]byte) (c2s, s2c half, err error) {
	var secret [okmSize]byte
	defer clear(secret[:])
	copy(secret[0:], base.c2s.key[:])
	copy(secret[32:], base.c2s.iv[:])
	copy(secret[36:], base.s2c.key[:])
	copy(secret[68:], base.s2c.iv[:])
	salt := make([]byte, 0, 2*openingSize)
	salt = append(append(salt, cn[:]...), sn[:]...)
	okm, err := hkdf.Key(sha256.New, secret[:], salt, openInfo, okmSize)
	if err != nil {
		return half{}, half{}, err
	}
	defer clear(okm)
	c2s, s2c = split(okm)
	return c2s, s2c, nil
}

// direction seals or opens the frames of one direction.
type direction struct {
	aead cipher.AEAD
	iv   [ivSize]byte
	id   byte
}

func newDirection(h half, id byte) (*direction, error) {
	block, err := aes.NewCipher(h.key[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &direction{aead: aead, iv: h.iv, id: id}, nil
}

func (d *direction) nonce(counter uint64) [nonceSize]byte {
	var n [nonceSize]byte
	copy(n[:ivSize], d.iv[:])
	binary.BigEndian.PutUint64(n[ivSize:], counter)
	return n
}

func (d *direction) additional(n int) [len(label) + 3]byte {
	var a [len(label) + 3]byte
	copy(a[:], label)
	a[len(label)] = d.id
	binary.BigEndian.PutUint16(a[len(label)+1:], uint16(n))
	return a
}

// seal appends to dst the frame that carries plaintext as the counter-th of its direction.
func (d *direction) seal(dst []byte, counter uint64, plaintext []byte) ([]byte, error) {
	if counter >= maxFrames {
		return dst, ErrExhausted
	}
	if len(plaintext) < 1 || len(plaintext) > maxPlain {
		return dst, errPlainSize
	}
	n := len(plaintext) + tagSize
	nonce, ad := d.nonce(counter), d.additional(n)
	dst = binary.BigEndian.AppendUint16(dst, uint16(n))
	return d.aead.Seal(dst, nonce[:], plaintext, ad[:]), nil
}

// open authenticates body, the counter-th frame of its direction after the length field, and decrypts it in place.
func (d *direction) open(counter uint64, body []byte) ([]byte, error) {
	if counter >= maxFrames {
		return nil, ErrExhausted
	}
	if len(body) < minBody || len(body) > maxBody {
		return nil, errBadLength
	}
	nonce, ad := d.nonce(counter), d.additional(len(body))
	plain, err := d.aead.Open(body[:0], nonce[:], body, ad[:])
	if err != nil {
		return nil, ErrAuth
	}
	return plain, nil
}
