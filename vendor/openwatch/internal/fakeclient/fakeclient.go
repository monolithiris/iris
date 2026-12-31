// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package fakeclient plays the 1.74 client's side of a lobby connection, for offline smoke tests: it does the
// handshake with the keys of a Battle.net sign-in, announces the protocol groups, logs in with the sign-in's
// session key and strictly decodes every message the server sends back.
package fakeclient

import (
	"crypto/hmac"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"openwatch/internal/jamcipher"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamframe"
	"openwatch/internal/jamgroups"
	"openwatch/internal/jamhandshake"
)

const (
	helloClient = "HELLO PRO CLIENT\x00"
	helloServer = "HELLO PRO SERVER\x00"
	nonceSize   = 32
	// challengeSize is the server's answer to the hello: 32 bytes, the difficulty, then its nonce.
	challengeSize = 2*nonceSize + 1
	ioTimeout     = 10 * time.Second
)

// ErrServerProof is returned when the server does not prove it holds the sign-in's keys.
var ErrServerProof = errors.New("fakeclient: bad server proof")

// ErrReceiveTimeout is returned when Until has no matching message before its deadline.
var ErrReceiveTimeout = errors.New("fakeclient: not seen")

// SignIn is what a Battle.net sign-in gave the client: the connection id and keys of its lobby referral, and the
// session key its lobby login repeats.
type SignIn struct {
	CID        uint64
	Keys       jamhandshake.Keys
	SessionKey []byte
}

// Handshake runs the client's side of the lobby handshake on conn, as the 1.74 client does with its referral's
// keys: the connection id and a nonce, the proof keyed by k0, the server's proof checked with k1, then the
// state block. It returns the stream ciphers: tx to the server (k3), rx from it (k2).
func Handshake(conn net.Conn, cid uint64, keys jamhandshake.Keys) (tx, rx *jamcipher.Cipher, err error) {
	if err := conn.SetDeadline(time.Now().Add(ioTimeout)); err != nil {
		return nil, nil, err
	}
	defer conn.SetDeadline(time.Time{})
	if _, err := conn.Write([]byte(helloClient)); err != nil {
		return nil, nil, err
	}
	hello := make([]byte, len(helloServer))
	if _, err := io.ReadFull(conn, hello); err != nil {
		return nil, nil, err
	}
	if string(hello) != helloServer {
		return nil, nil, fmt.Errorf("fakeclient: bad server hello %q", hello)
	}
	cn := make([]byte, nonceSize)
	if _, err := rand.Read(cn); err != nil {
		return nil, nil, err
	}
	if _, err := conn.Write(append(binary.LittleEndian.AppendUint64(nil, cid), cn...)); err != nil {
		return nil, nil, err
	}
	challenge := make([]byte, challengeSize)
	if _, err := io.ReadFull(conn, challenge); err != nil {
		return nil, nil, err
	}
	sn := challenge[nonceSize+1:]
	schedule := keys.Derive(cn, sn)
	if _, err := conn.Write(append(binary.LittleEndian.AppendUint64(nil, 1), schedule.ClientProof...)); err != nil {
		return nil, nil, err
	}
	proof := make([]byte, len(schedule.ServerProof))
	if _, err := io.ReadFull(conn, proof); err != nil {
		return nil, nil, err
	}
	if !hmac.Equal(proof, schedule.ServerProof) {
		return nil, nil, ErrServerProof
	}
	if rx, err = jamcipher.New(schedule.ServerToClient); err != nil {
		return nil, nil, err
	}
	if tx, err = jamcipher.New(schedule.ClientToServer); err != nil {
		return nil, nil, err
	}
	blob := make([]byte, jamhandshake.StateBlobSize)
	if _, err := io.ReadFull(conn, blob); err != nil {
		return nil, nil, err
	}
	rx.Crypt(blob)
	return tx, rx, nil
}

// Client is a connected fake client.
type Client struct {
	conn    net.Conn
	tx, rx  *jamcipher.Cipher
	reader  *jamframe.Reader
	schemas *jamcodec.Schemas
	crcAt   map[int]uint32 // wire index to group CRC
	wireOf  map[uint32]int
	pending []Result // read, and not yet returned because Until stopped before them
}

// Dial connects and does the handshake with the sign-in's keys.
func Dial(addr string, schemas *jamcodec.Schemas, signIn SignIn) (*Client, error) {
	conn, err := net.DialTimeout("tcp", addr, ioTimeout)
	if err != nil {
		return nil, err
	}
	c := &Client{conn: conn, schemas: schemas, crcAt: map[int]uint32{}, wireOf: map[uint32]int{}}
	if c.tx, c.rx, err = Handshake(conn, signIn.CID, signIn.Keys); err != nil {
		conn.Close()
		return nil, err
	}
	c.reader = jamframe.NewReader(c.rx)
	return c, nil
}

// Close ends the connection.
func (c *Client) Close() error { return c.conn.Close() }

func (c *Client) sendPayload(payload []byte) error {
	frame, err := jamframe.Encode(c.tx, payload)
	if err != nil {
		return err
	}
	_, err = c.conn.Write(frame)
	return err
}

// Announce lists the protocol groups the client speaks, in wire order (the first is wire 1).
func (c *Client) Announce(groups []uint32) error {
	payload := []byte{jamframe.ControlWire, jamframe.Announce}
	payload = binary.LittleEndian.AppendUint32(payload, uint32(len(groups)))
	for i, g := range groups {
		payload = binary.LittleEndian.AppendUint32(payload, g)
		c.crcAt[i+1] = g
		c.wireOf[g] = i + 1
	}
	return c.sendPayload(payload)
}

// Send sends one message.
func (c *Client) Send(crc, id uint32, value jamcodec.Message) error {
	wire, ok := c.wireOf[crc]
	if !ok {
		return fmt.Errorf("fakeclient: group %08X is not announced", crc)
	}
	header, err := c.schemas.Header(crc, byte(wire), id)
	if err != nil {
		return err
	}
	body, err := c.schemas.Encode(crc, id, value)
	if err != nil {
		return err
	}
	return c.sendPayload(append(header, body...))
}

// Result is one message the server sent.
type Result struct {
	CRC   uint32
	ID    uint32
	Size  int
	Value jamcodec.Message
	Err   error
}

// Drain reads for d and decodes every message strictly; control frames are skipped.
func (c *Client) Drain(d time.Duration) []Result {
	out := c.pending
	c.pending = nil
	end := time.Now().Add(d)
	buf := make([]byte, 1<<20)
	for time.Now().Before(end) {
		c.conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		n, err := c.conn.Read(buf)
		for _, f := range c.reader.Feed(buf[:n]) {
			if r, ok := c.decode(f); ok {
				out = append(out, r)
			}
		}
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return out
		}
	}
	return out
}

// Until reads and decodes the server's messages until done is true of one or wait has passed. It returns the
// messages up to that one, and an error when none was or the connection failed first.
func (c *Client) Until(done func(Result) bool, wait time.Duration) ([]Result, error) {
	var out []Result
	take := func(results []Result) bool {
		for i, r := range results {
			out = append(out, r)
			if done(r) {
				c.pending = append(c.pending, results[i+1:]...)
				return true
			}
		}
		return false
	}
	queued := c.pending
	c.pending = nil
	if take(queued) {
		return out, nil
	}
	end := time.Now().Add(wait)
	buf := make([]byte, 1<<20)
	for time.Now().Before(end) {
		c.conn.SetReadDeadline(time.Now().Add(min(300*time.Millisecond, time.Until(end))))
		n, err := c.conn.Read(buf)
		var results []Result
		for _, f := range c.reader.Feed(buf[:n]) {
			if r, ok := c.decode(f); ok {
				results = append(results, r)
			}
		}
		if take(results) {
			return out, nil
		}
		if err != nil {
			var ne net.Error
			if !errors.As(err, &ne) || !ne.Timeout() {
				return out, err
			}
		}
	}
	return out, fmt.Errorf("%w within %v", ErrReceiveTimeout, wait)
}

// decode is the message of a frame; ok is false for a control frame.
func (c *Client) decode(f []byte) (r Result, ok bool) {
	if len(f) == 0 || f[0] == jamframe.ControlWire {
		return Result{}, false
	}
	crc, known := c.crcAt[int(f[0])]
	if !known {
		return Result{Err: fmt.Errorf("fakeclient: wire %d was never announced", f[0])}, true
	}
	id, body, err := c.schemas.Split(crc, f)
	if err != nil {
		return Result{CRC: crc, Err: err}, true
	}
	v, err := c.schemas.Decode(crc, id, body, true)
	return Result{CRC: crc, ID: id, Size: len(body), Value: v, Err: err}, true
}

// Login sends an empty login (21800) carrying the sign-in's session key. The groups must be announced first.
func (c *Client) Login(signIn SignIn) error {
	login, err := c.schemas.Empty(jamgroups.OutConnect, 21800)
	if err != nil {
		return err
	}
	if err := withSessionKey(login, signIn.SessionKey); err != nil {
		return err
	}
	return c.Send(jamgroups.OutConnect, 21800, login)
}

// withSessionKey puts a session key in a login's Battle.net part.
func withSessionKey(login jamcodec.Message, sessionKey []byte) error {
	battleNet := jamcodec.MessageAt(login, "+0xB8")
	if battleNet == nil {
		return fmt.Errorf("fakeclient: the login has no Battle.net part")
	}
	key := make([]any, len(sessionKey))
	for i, b := range sessionKey {
		key[i] = uint64(b)
	}
	battleNet["+0x20"] = key
	return nil
}

// Captured is the bytes of a frame in a client message log (wire=N off=M len=K, then the hex).
func Captured(logPath string, wire, offset int) ([]byte, error) {
	text, err := os.ReadFile(logPath)
	if err != nil {
		return nil, err
	}
	re := regexp.MustCompile(fmt.Sprintf(`wire=%d off=%d len=\d+\n([0-9a-f ]*)\n`, wire, offset))
	m := re.FindSubmatch(text)
	if m == nil {
		return nil, fmt.Errorf("fakeclient: no wire=%d off=%d frame in %s", wire, offset, logPath)
	}
	return hex.DecodeString(strings.ReplaceAll(string(m[1]), " ", ""))
}

func parseAnnounce(frame []byte) ([]uint32, error) {
	if len(frame) < 4 {
		return nil, errors.New("fakeclient: short announcement")
	}
	n := int(binary.LittleEndian.Uint32(frame))
	if len(frame) < 4+4*n {
		return nil, errors.New("fakeclient: short announcement")
	}
	out := make([]uint32, n)
	for i := range out {
		out[i] = binary.LittleEndian.Uint32(frame[4+4*i:])
	}
	return out, nil
}

// LoadSchemas reads the client's message schemas from a data folder.
func LoadSchemas(dataDir string) (*jamcodec.Schemas, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, "schemas_174.json"))
	if err != nil {
		return nil, err
	}
	return jamcodec.Load(raw)
}
