// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package securechan

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"time"
)

var _ net.Conn = (*Conn)(nil)

// maxStalls is how many reads in a row may return nothing before the connection is called stuck.
const maxStalls = 100

const (
	// defaultFrameSpan is the span of a channel unless WithFrameSpan says otherwise.
	defaultFrameSpan = 30 * time.Second
	// minFrameSpan is the shortest span WithFrameSpan may ask for.
	minFrameSpan = time.Second
)

// Option adjusts a channel.
type Option func(*options)

type options struct {
	frameSpan time.Duration
}

// WithFrameSpan sets how long a frame may take to arrive, from its first byte to its last (30 seconds by default). A
// longer one fails the channel with ErrFrameTooSlow. Client and Server refuse a span under one second with
// ErrSpanTooShort: the bound cannot be switched off.
func WithFrameSpan(d time.Duration) Option {
	return func(o *options) { o.frameSpan = d }
}

// Conn is a net.Conn whose data travels in authenticated frames over another net.Conn.
type Conn struct {
	conn       net.Conn
	send, recv *direction

	wmu     sync.Mutex // serializes writers; guards sendCtr and wbuf
	sendCtr uint64
	wbuf    []byte

	rmu     sync.Mutex // guards the read side below
	recvCtr uint64
	hdr     [headerSize]byte // the length field of the frame being read, hdrN bytes of it so far
	hdrN    int
	need    int    // the length of the body of that frame, once hdrN is complete
	bodyN   int    // how much of the body has arrived
	rbuf    []byte // the body
	plain   []byte // decrypted bytes not yet read, a slice of rbuf
	eof     bool

	span    time.Duration // how long a frame may take from its first byte to its last
	started time.Time     // when the first byte of the frame being read arrived, zero between frames; guarded by rmu

	emu sync.Mutex // guards err
	err error      // the first failure, returned by every later Read and Write

	closeOnce sync.Once
	closeErr  error
}

// Client opens the client end of a channel over conn: it sends 32 random bytes, reads the server's 32, and the
// traffic keys come from the keys, those two strings and nothing else, so no two channels share keys. It waits for the
// server, so set a deadline first if the peer may not answer. It takes conn over: closing the channel closes conn,
// and so does an error. k is spent by the call, whether it succeeds or not: a second use of the same Keys fails with
// ErrKeysUsed. A nil option is ignored.
func Client(conn net.Conn, k *Keys, opts ...Option) (*Conn, error) {
	return open(conn, k, clientToServer, rand.Reader, opts...)
}

// Server opens the server end of a channel over conn: it reads the client's 32 random bytes and sends its own. It is
// otherwise like Client.
func Server(conn net.Conn, k *Keys, opts ...Option) (*Conn, error) {
	return open(conn, k, serverToClient, rand.Reader, opts...)
}

// open runs the opening of a channel with random as the source of this end's string.
func open(conn net.Conn, k *Keys, role byte, random io.Reader, opts ...Option) (*Conn, error) {
	cfg := options{frameSpan: defaultFrameSpan}
	for _, o := range opts {
		if o != nil {
			o(&cfg)
		}
	}
	m, err := k.take()
	if err == nil && conn == nil {
		err = errNilConn
	}
	if err == nil && cfg.frameSpan < minFrameSpan {
		err = ErrSpanTooShort
	}
	if err != nil {
		if conn != nil {
			_ = conn.Close()
		}
		return nil, err
	}
	fail := func(err error) (*Conn, error) {
		_ = conn.Close()
		return nil, err
	}
	cn, sn, err := swap(conn, role, random)
	if err != nil {
		return fail(err)
	}
	c2s, s2c, err := trafficKeys(m, &cn, &sn)
	if err != nil {
		return fail(err)
	}
	c, err := newConn(conn, c2s, s2c, role)
	if err != nil {
		return fail(err)
	}
	c.span = cfg.frameSpan
	return c, nil
}

// swap exchanges the opening strings: the client sends its own, in one write, and then reads the server's; the server
// reads the client's and then sends its own.
func swap(conn net.Conn, role byte, random io.Reader) (cn, sn [openingSize]byte, err error) {
	mine, theirs := &cn, &sn
	if role == serverToClient {
		mine, theirs = &sn, &cn
	}
	send := func() error {
		if _, err := io.ReadFull(random, mine[:]); err != nil {
			return fmt.Errorf("securechan: no random bytes for the opening: %w", err)
		}
		n, err := conn.Write(mine[:])
		if err == nil && n != len(mine) {
			err = io.ErrShortWrite
		}
		return err
	}
	receive := func() error {
		have := 0
		if err := fill(conn, theirs[:], &have, nil); err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return err
		}
		return nil
	}
	if role == clientToServer {
		if err = send(); err == nil {
			err = receive()
		}
	} else if err = receive(); err == nil {
		err = send()
	}
	return cn, sn, err
}

// newConn makes the channel that carries data under the traffic keys of the two directions.
func newConn(conn net.Conn, c2s, s2c half, role byte) (*Conn, error) {
	send, recv := c2s, s2c
	sendID, recvID := clientToServer, serverToClient
	if role == serverToClient {
		send, recv, sendID, recvID = recv, send, recvID, sendID
	}
	c := &Conn{conn: conn, span: defaultFrameSpan}
	var err error
	if c.send, err = newDirection(send, sendID); err == nil {
		c.recv, err = newDirection(recv, recvID)
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}

// Format keeps key bytes and buffered plaintext out of every fmt verb.
func (c *Conn) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "securechan.Conn{}")
}

// fail records err as the channel's first failure, closes the underlying connection and returns that first failure.
func (c *Conn) fail(err error) error {
	c.emu.Lock()
	if c.err == nil {
		c.err = err
	}
	err = c.err
	c.emu.Unlock()
	c.shut()
	return err
}

func (c *Conn) failure() error {
	c.emu.Lock()
	defer c.emu.Unlock()
	return c.err
}

func (c *Conn) shut() error {
	c.closeOnce.Do(func() { c.closeErr = c.conn.Close() })
	return c.closeErr
}

// Read reads decrypted data. It buffers the rest of a frame that p cannot hold. One goroutine at a time may Read;
// concurrent calls are serialized, and which of them gets which bytes is not defined. Read returns data only from
// frames that passed authentication, and io.EOF at a clean end of the stream between frames.
//
// A read deadline does not fail the channel: Read returns the timeout, keeps whatever part of a frame has arrived, and
// the next Read goes on with it. A failed tag, a bad length, an end of the stream inside a frame, a frame that takes
// longer than the span from its first byte to its last (ErrFrameTooSlow) and any other failure of the connection do
// fail it. The span is checked whenever a read of the connection returns and whenever Read takes up a frame again, so
// a Read that blocks without a deadline still waits for a peer that goes quiet.
func (c *Conn) Read(p []byte) (int, error) {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	if err := c.failure(); err != nil {
		c.plain = nil
		return 0, err
	}
	if len(p) == 0 {
		return 0, nil
	}
	for len(c.plain) == 0 {
		if c.eof {
			return 0, io.EOF
		}
		if err := c.readFrame(); err != nil {
			return 0, err
		}
	}
	n := copy(p, c.plain)
	c.plain = c.plain[n:]
	return n, nil
}

// readFrame reads, checks and decrypts the next frame into c.plain, going on from what an earlier call received.
func (c *Conn) readFrame() error {
	if c.recvCtr >= maxFrames {
		return c.fail(ErrExhausted)
	}
	if c.late() {
		return c.fail(ErrFrameTooSlow)
	}
	if c.hdrN < headerSize {
		if err := fill(c.conn, c.hdr[:], &c.hdrN, c.tick); err != nil {
			return c.stopped(err, c.hdrN == 0)
		}
		n := int(binary.BigEndian.Uint16(c.hdr[:]))
		if n < minBody || n > maxBody {
			return c.fail(errBadLength)
		}
		c.need, c.bodyN = n, 0
		if cap(c.rbuf) < n {
			c.rbuf = make([]byte, min(maxBody, max(n, 2*cap(c.rbuf), 1024)))
		}
	}
	body := c.rbuf[:c.need]
	if err := fill(c.conn, body, &c.bodyN, c.tick); err != nil {
		return c.stopped(err, false)
	}
	plain, err := c.recv.open(c.recvCtr, body)
	if err != nil {
		return c.fail(err)
	}
	c.recvCtr++
	c.hdrN = 0
	c.started = time.Time{}
	c.plain = plain
	return nil
}

// tick is called after every read of the frame under way with the number of bytes it returned. The first byte starts
// the frame's clock, and a frame that has taken longer than the span fails.
func (c *Conn) tick(n int) error {
	switch {
	case c.started.IsZero() && n > 0:
		c.started = time.Now()
	case c.late():
		return ErrFrameTooSlow
	}
	return nil
}

// late reports whether the frame under way has taken longer than the span.
func (c *Conn) late() bool {
	return !c.started.IsZero() && time.Since(c.started) > c.span
}

// fill reads into buf[*have:] until buf is full or the reader stops it, counting what arrives in *have so that a read
// cut short can be taken up again. A reader that returns nothing, again and again, is called stuck. tick, when it is
// not nil, is called after every read with the number of bytes it returned, and an error from it ends the fill.
func fill(r io.Reader, buf []byte, have *int, tick func(n int) error) error {
	for stalls := 0; ; {
		n, err := r.Read(buf[*have:])
		*have += n
		if tick != nil {
			if terr := tick(n); terr != nil {
				return terr
			}
		}
		if *have == len(buf) {
			return nil
		}
		if err != nil {
			return err
		}
		switch {
		case n > 0:
			stalls = 0
		case stalls+1 == maxStalls:
			return io.ErrNoProgress
		default:
			stalls++
		}
	}
}

// stopped deals with a read that ended early. atStart says that no byte of the frame had arrived. Only a deadline
// leaves the channel as it was.
func (c *Conn) stopped(err error, atStart bool) error {
	switch {
	case err == io.EOF && atStart:
		c.eof = true
		return io.EOF
	case err == io.EOF:
		return c.fail(io.ErrUnexpectedEOF)
	case errors.Is(err, os.ErrDeadlineExceeded):
		return err
	}
	return c.fail(err)
}

// Write sends p as frames of at most 16384 bytes, each in one write to the underlying connection. It is safe for
// concurrent use, and the frames of one call stay together. Writing nothing sends nothing. A write that fails,
// a deadline that passes included, fails the channel, since part of a frame may have gone.
func (c *Conn) Write(p []byte) (int, error) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if err := c.failure(); err != nil {
		return 0, err
	}
	sent := 0
	for len(p) > 0 {
		chunk := p[:min(len(p), maxPlain)]
		frame, err := c.send.seal(c.frameBuffer(len(chunk)), c.sendCtr, chunk)
		if err != nil {
			return sent, c.fail(err)
		}
		c.sendCtr++
		n, err := c.conn.Write(frame)
		if err == nil && n != len(frame) {
			err = io.ErrShortWrite
		}
		if err != nil {
			return sent, c.fail(err)
		}
		sent += len(chunk)
		p = p[len(chunk):]
	}
	return sent, nil
}

// frameBuffer returns an empty buffer with room for the frame of n plaintext bytes.
func (c *Conn) frameBuffer(n int) []byte {
	need := headerSize + n + tagSize
	if cap(c.wbuf) < need {
		c.wbuf = make([]byte, 0, min(headerSize+maxBody, max(need, 2*cap(c.wbuf), 512)))
	}
	return c.wbuf[:0]
}

// Close closes the underlying connection. Every call returns the result of the first close.
func (c *Conn) Close() error {
	c.fail(net.ErrClosed)
	return c.shut()
}

// LocalAddr returns the local address of the underlying connection.
func (c *Conn) LocalAddr() net.Addr { return c.conn.LocalAddr() }

// RemoteAddr returns the remote address of the underlying connection.
func (c *Conn) RemoteAddr() net.Addr { return c.conn.RemoteAddr() }

// SetDeadline sets both deadlines of the underlying connection: a read that passes its deadline returns the timeout and
// leaves the channel as it is (unless the frame under way has outlasted the span), a write that passes its deadline
// fails it.
func (c *Conn) SetDeadline(t time.Time) error { return c.conn.SetDeadline(t) }

// SetReadDeadline sets the read deadline of the underlying connection. A Read that passes it returns the timeout,
// and the channel goes on when the next Read does, unless the frame under way has outlasted the span.
func (c *Conn) SetReadDeadline(t time.Time) error { return c.conn.SetReadDeadline(t) }

// SetWriteDeadline sets the write deadline of the underlying connection. A Write that passes it fails the channel.
func (c *Conn) SetWriteDeadline(t time.Time) error { return c.conn.SetWriteDeadline(t) }
