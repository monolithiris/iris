// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package jamhandshake is the lobby handshake: hello strings, nonce exchange, key proofs and the 292-byte
// state blob.
//
// The client keys the handshake with the four 64-byte keys of its login-service referral, k0 to k3, which the
// server looks up by the connection id the client sends first. Each keys an HMAC-SHA256 over the two
// nonces: k0 the client's proof, k1 the server's proof, k2 the stream from the server and k3 the stream
// to it.
package jamhandshake

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"openwatch/internal/jamcipher"
)

var (
	helloClient = []byte("HELLO PRO CLIENT\x00")
	helloServer = []byte("HELLO PRO SERVER\x00")
)

const (
	difficulty        = 0
	clientMessageSize = 40 // a u64 (the hello's connection id, the proof's counter we ignore), then a 32-byte nonce or proof
	nonceSize         = 32
	// StateBlobSize is the length of the state message that completes the handshake.
	StateBlobSize = 292
	// StateBlobKeySize is the required length in bytes of the state-blob HMAC signing key.
	StateBlobKeySize = 64
	// StateBlobKeyEnv is the environment variable holding a 128-char hex state-blob HMAC key for headless servers.
	StateBlobKeyEnv = "OPENWATCH_STATE_BLOB_KEY"
)

var defaultBlobKey struct {
	mu  sync.RWMutex
	key []byte
}

// SetDefaultStateBlobKey installs (or clears when nil) the 64-byte state-blob HMAC key loaded from the user's
// local client profile. OpenWatch ships no hardcoded signing key.
func SetDefaultStateBlobKey(key []byte) error {
	if key == nil {
		defaultBlobKey.mu.Lock()
		defaultBlobKey.key = nil
		defaultBlobKey.mu.Unlock()
		return nil
	}
	if len(key) != StateBlobKeySize {
		return fmt.Errorf("jamhandshake: state blob key has %d bytes, want %d", len(key), StateBlobKeySize)
	}
	cp := append([]byte(nil), key...)
	defaultBlobKey.mu.Lock()
	defaultBlobKey.key = cp
	defaultBlobKey.mu.Unlock()
	return nil
}

// DefaultStateBlobKey returns a copy of the configured default state-blob key, or nil if none is set.
func DefaultStateBlobKey() []byte {
	defaultBlobKey.mu.RLock()
	k := defaultBlobKey.key
	defaultBlobKey.mu.RUnlock()
	if len(k) == StateBlobKeySize {
		return append([]byte(nil), k...)
	}
	if raw := strings.TrimSpace(os.Getenv(StateBlobKeyEnv)); raw != "" {
		if b, err := hex.DecodeString(raw); err == nil && len(b) == StateBlobKeySize {
			return b
		}
	}
	return nil
}

// Errors a peer that does not speak the handshake causes.
var (
	ErrBadHello       = errors.New("jamhandshake: bad hello")
	ErrNoKeys         = errors.New("jamhandshake: no referral keys for connection id")
	ErrBadProof       = errors.New("jamhandshake: client proof does not match")
	ErrAddress        = errors.New("jamhandshake: the local address is not IPv4")
	ErrNoStateBlobKey = errors.New("jamhandshake: state blob key is not configured (run 'openwatch client prepare --game <path>' or set " + StateBlobKeyEnv + ")")
)

// Keys are the four keys of a client's Battle.net referral, k0 to k3, as the client holds them.
type Keys [4][64]byte

// KeySource gives the referral keys of the connection id a client sends first; an error refuses the client.
// It is called before the client has proved anything, with an id the client chose, so it must be a lookup
// without side effects (a referral used up or renewed by a lookup could be burnt or kept alive by anyone who
// guesses its id) and safe for concurrent use.
type KeySource func(cid uint64) (Keys, error)

// decoyKeys stand in for refused keys, so that a refusal does the work of a check; a proof made with them is
// still refused.
var decoyKeys = func() Keys {
	var k Keys
	for i := range k {
		for j := range k[i] {
			k[i][j] = byte(0x40*i + j + 1)
		}
	}
	return k
}()

// check refuses keys that let an observer or a forger in: a key of zeros (the proofs then show the stream keys,
// and anyone passes the proof) or a key used twice.
func (k *Keys) check() error {
	var zero [64]byte
	for i := range k {
		if subtle.ConstantTimeCompare(k[i][:], zero[:]) == 1 {
			return fmt.Errorf("k%d is all zero", i)
		}
		for j := range i {
			if subtle.ConstantTimeCompare(k[i][:], k[j][:]) == 1 {
				return fmt.Errorf("k%d equals k%d", i, j)
			}
		}
	}
	return nil
}

// Schedule is what the referral keys make of the client nonce cn and the server nonce sn.
type Schedule struct {
	ClientProof    []byte // HMAC(k0, cn || sn): the client sends it, the server checks it
	ServerProof    []byte // HMAC(k1, sn || cn): the server sends it, the client checks it
	ServerToClient []byte // HMAC(k2, cn || sn): the key of the stream from the server
	ClientToServer []byte // HMAC(k3, sn || cn): the key of the stream to the server
}

// Derive returns the schedule of the client nonce cn and the server nonce sn.
func (k *Keys) Derive(cn, sn []byte) Schedule {
	return Schedule{
		ClientProof:    mac(k[0][:], cn, sn),
		ServerProof:    mac(k[1][:], sn, cn),
		ServerToClient: mac(k[2][:], cn, sn),
		ClientToServer: mac(k[3][:], sn, cn),
	}
}

func mac(key, first, second []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(first)
	m.Write(second)
	return m.Sum(nil)
}

// Conn is what the handshake needs of a connection; a net.Conn satisfies it.
type Conn interface {
	io.ReadWriter
	LocalAddr() net.Addr
}

// Channel is the two encrypted streams of one connection, its sequence number and the client's connection id.
type Channel struct {
	Tx  *jamcipher.Cipher // server to client
	Rx  *jamcipher.Cipher // client to server
	Seq uint32
	CID uint64 // the connection id the client sent first
}

// Handshaker runs the server side of the handshake. The zero value is not ready; use New.
type Handshaker struct {
	Rand    io.Reader        // random bytes for the nonce
	Now     func() time.Time // the sequence number starts from the time
	Timeout time.Duration    // how long the whole handshake may take; 0: no limit
	// Address is an explicit IPv4 endpoint advertised through a port forward; zero uses LocalAddr.
	Address netip.AddrPort
	// BlobKey optionally overrides the default 64-byte state-blob HMAC signing key for this handshaker.
	BlobKey []byte

	weakKeys bool // take zero or repeated keys, as the sources sent them: for the tests that compare with them
}

// New returns a Handshaker using the system's random source and clock, and a 30 second timeout.
func New() *Handshaker {
	return &Handshaker{Rand: rand.Reader, Now: time.Now, Timeout: 30 * time.Second}
}

// Server runs the handshake on conn and returns the encrypted channel. connID, the server's own number for the
// connection, goes into the sequence number; keys gives the referral keys of the connection id the client sends.
// When conn has deadlines and Timeout is above 0, Server sets one deadline for the whole handshake and clears it
// before it returns.
func (h *Handshaker) Server(conn Conn, connID uint32, keys KeySource) (ch *Channel, err error) {
	if d, ok := conn.(interface{ SetDeadline(time.Time) error }); ok && h.Timeout > 0 {
		if err := d.SetDeadline(time.Now().Add(h.Timeout)); err != nil {
			return nil, err
		}
		defer func() {
			if clear := d.SetDeadline(time.Time{}); clear != nil && err == nil {
				ch, err = nil, clear
			}
		}()
	}
	if err := h.greet(conn); err != nil {
		return nil, err
	}
	cid, clientNonce, err := h.readHello(conn)
	if err != nil {
		return nil, err
	}
	// Refused keys go on like a wrong proof, with the same work, so that a peer cannot tell which ids are signing in.
	referral, refused := keys(cid)
	if refused != nil {
		referral = decoyKeys
	}
	if weak := referral.check(); weak != nil && refused == nil && !h.weakKeys {
		refused = weak
	}
	serverNonce, err := h.challenge(conn)
	if err != nil {
		return nil, err
	}
	proof, err := h.readValue(conn)
	if err != nil {
		return nil, err
	}
	schedule := referral.Derive(clientNonce, serverNonce)
	proved := hmac.Equal(proof, schedule.ClientProof)
	if refused != nil {
		return nil, fmt.Errorf("%w %d: %w", ErrNoKeys, cid, refused)
	}
	if !proved {
		return nil, ErrBadProof
	}

	seq := uint32(h.Now().UnixMilli()) ^ connID<<16
	tx, err := jamcipher.New(schedule.ServerToClient)
	if err != nil {
		return nil, err
	}
	rx, err := jamcipher.New(schedule.ClientToServer)
	if err != nil {
		return nil, err
	}

	// The client compares this address or port with the dialed endpoint.
	// An advertisement uses the same fields behind a one-to-one forward.
	local := h.Address
	if !local.IsValid() {
		local, err = netip.ParseAddrPort(conn.LocalAddr().String())
	}
	if err != nil || !local.Addr().Is4() || local.Port() == 0 {
		return nil, fmt.Errorf("%w: %s", ErrAddress, local)
	}
	key := h.BlobKey
	if len(key) == 0 {
		key = DefaultStateBlobKey()
	}
	blob, err := BuildStateBlobWithKey(key, seq, local.Addr().As4(), local.Port())
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write(append(append([]byte(nil), schedule.ServerProof...), tx.Crypt(blob)...)); err != nil {
		return nil, err
	}
	return &Channel{Tx: tx, Rx: rx, Seq: seq, CID: cid}, nil
}

// greet reads the client's hello and answers with the server's.
func (h *Handshaker) greet(conn Conn) error {
	hello, err := h.read(conn, len(helloClient))
	if err != nil {
		return err
	}
	if !bytes.Equal(hello, helloClient) {
		return fmt.Errorf("%w: %q", ErrBadHello, hello)
	}
	_, err = conn.Write(helloServer)
	return err
}

// readHello reads the client's connection id and nonce.
func (h *Handshaker) readHello(conn Conn) (cid uint64, nonce []byte, err error) {
	message, err := h.read(conn, clientMessageSize)
	if err != nil {
		return 0, nil, err
	}
	return binary.LittleEndian.Uint64(message), message[8:], nil
}

// challenge sends the difficulty and the server's nonce, and returns the nonce.
func (h *Handshaker) challenge(conn Conn) ([]byte, error) {
	serverNonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(h.Rand, serverNonce); err != nil {
		return nil, err
	}
	// 32 random bytes, the difficulty byte, then our nonce.
	reply := make([]byte, nonceSize, 2*nonceSize+1)
	if _, err := io.ReadFull(h.Rand, reply); err != nil {
		return nil, err
	}
	reply = append(append(reply, difficulty), serverNonce...)
	if _, err := conn.Write(reply); err != nil {
		return nil, err
	}
	return serverNonce, nil
}

func (h *Handshaker) readValue(conn Conn) ([]byte, error) {
	message, err := h.read(conn, clientMessageSize)
	if err != nil {
		return nil, err
	}
	return message[8:], nil
}

// read reads exactly count bytes, or fails when the peer closes early or the deadline passes.
func (h *Handshaker) read(conn Conn, count int) ([]byte, error) {
	data := make([]byte, count)
	if _, err := io.ReadFull(conn, data); err != nil {
		return nil, fmt.Errorf("client closed: %w", err)
	}
	return data, nil
}

// BuildStateBlobWithKey builds the 292-byte state message signed with key (must be 64 bytes).
func BuildStateBlobWithKey(key []byte, seq uint32, address [4]byte, port uint16) ([]byte, error) {
	if len(key) != StateBlobKeySize {
		return nil, ErrNoStateBlobKey
	}
	blob := make([]byte, 256)
	for i := range blob {
		blob[i] = byte(i)
	}
	blob[0] = 0x02
	copy(blob[1:5], address[:])
	binary.LittleEndian.PutUint16(blob[5:7], port)
	blob[255] = 0xFF
	signed := append(append([]byte(nil), blob[:176]...), blob[208:256]...)
	m := hmac.New(sha256.New, key)
	m.Write(signed)
	copy(blob[176:208], m.Sum(nil))

	out := make([]byte, 0, StateBlobSize)
	out = append(out, blob...)
	out = appendID(out, seq, 5, 0xBEEF)
	out = append(out, make([]byte, 6)...)
	out = appendID(out, seq, 13, 0)
	out = binary.LittleEndian.AppendUint16(out, port)
	out = append(out, address[:]...)
	return binary.LittleEndian.AppendUint32(out, 1), nil
}

// appendID writes the "<IBHBH" part of a peer or channel id: seq, 0, kind, 1, tail.
func appendID(out []byte, seq uint32, kind, tail uint16) []byte {
	out = binary.LittleEndian.AppendUint32(out, seq)
	out = append(out, 0x00)
	out = binary.LittleEndian.AppendUint16(out, kind)
	out = append(out, 0x01)
	return binary.LittleEndian.AppendUint16(out, tail)
}
