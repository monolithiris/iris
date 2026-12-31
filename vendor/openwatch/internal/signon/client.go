// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"openwatch/internal/securechan"
	"openwatch/internal/srp"
)

// Default times of a launcher's side.
const (
	DefaultDialTimeout   = 10 * time.Second
	DefaultSignInTimeout = 60 * time.Second // the server's answer to a wrong password waits a while on purpose
)

// ClientOption changes how SignIn works.
type ClientOption func(*clientOptions)

type clientOptions struct {
	rand          io.Reader
	srp           []srp.Option
	signInTimeout time.Duration
	packageID     [sha256.Size]byte
}

// WithRand reads the sign-in's random values from r instead of crypto/rand.
func WithRand(r io.Reader) ClientOption { return func(o *clientOptions) { o.rand = r } }

// WithPackageID reports the storage package the launcher applied. Zero reports
// no package; each channel carries this value in its first authenticated frame.
func WithPackageID(id [sha256.Size]byte) ClientOption {
	return func(o *clientOptions) { o.packageID = id }
}

// WithSRP passes options on to the srp package's client (the tests lower its floor of iterations).
func WithSRP(opts ...srp.Option) ClientOption {
	return func(o *clientOptions) { o.srp = append(o.srp, opts...) }
}

// Session is a launcher's signed-in session: what the server said in its welcome, and the keys its channels are
// derived from. It is used for the game's whole run, and keeps no password.
type Session struct {
	Welcome    Welcome
	addr       string
	reached    netip.Addr // the address the sign-in's connection reached
	fallbackIP netip.Addr // validated IP pinned during Probe so ssh.exe cannot be DNS-rebound
	id         [idLen]byte
	key        []byte
	transcript []byte
	packageID  [sha256.Size]byte
	next       atomic.Uint32
	consentMu  sync.Mutex
	consented  string
}

// FallbackIP returns the validated IP address pinned during Probe for the SSH fallback host, if any.
func (s *Session) FallbackIP() netip.Addr {
	s.consentMu.Lock()
	defer s.consentMu.Unlock()
	return s.fallbackIP
}

func (s *Session) setFallbackIP(ip netip.Addr) {
	s.consentMu.Lock()
	s.fallbackIP = ip
	s.consentMu.Unlock()
}

func (s *Session) setConsentedDigest(d string) {
	s.consentMu.Lock()
	s.consented = d
	s.consentMu.Unlock()
}

func (s *Session) consentedDigest() string {
	s.consentMu.Lock()
	defer s.consentMu.Unlock()
	return s.consented
}

// Reached is the address the sign-in's connection reached: the server the player signed in to, whatever its name
// resolves to later.
func (s *Session) Reached() netip.Addr { return s.reached }

// Format prints the session's welcome only, never its keys.
func (s *Session) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "signon.Session{lobby %s, game %s}", s.Welcome.Lobby, s.Welcome.Game)
}

// SignIn proves identity's password to the sign-in service at addr and returns the session. The password is used once,
// here, and kept nowhere; the caller should drop it. Every refusal, whatever its cause, is ErrSignInFailed; an error
// of the connection itself is returned as it is.
func SignIn(ctx context.Context, addr, identity string, password []byte, opts ...ClientOption) (*Session, error) {
	o := clientOptions{rand: rand.Reader, signInTimeout: DefaultSignInTimeout}
	for _, opt := range opts {
		opt(&o)
	}
	client, A, err := srp.NewClient(o.rand, identity, o.srp...)
	if err != nil {
		return nil, ErrSignInFailed
	}
	dialer := net.Dialer{Timeout: DefaultDialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp4", addr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	var reached netip.Addr
	if tcp, ok := conn.RemoteAddr().(*net.TCPAddr); ok {
		reached = tcp.AddrPort().Addr().Unmap()
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if err := conn.SetDeadline(time.Now().Add(o.signInTimeout)); err != nil {
		return nil, err
	}
	joinHost, _, splitErr := net.SplitHostPort(addr)
	if splitErr != nil {
		joinHost = ""
	}
	// Welcome needs IPv4:port; a dialed DNS name becomes the IPv4 this tcp4 dial reached.
	if joinHost != "" {
		if _, err := netip.ParseAddr(joinHost); err != nil {
			if !reached.Is4() {
				return nil, fmt.Errorf("%w: join host %q needs an IPv4 dial", errProtocol, joinHost)
			}
			joinHost = reached.String()
		}
	}
	if len(joinHost) > maxJoinHost {
		return nil, fmt.Errorf("%w: join host is too long", errProtocol)
	}
	hello := append([]byte(magic), kindSignIn, byte(len(identity)))
	hello = append(append(hello, identity...), A...)
	hello = append(hello, byte(len(joinHost)))
	hello = append(hello, joinHost...)
	if _, err := conn.Write(hello); err != nil {
		return nil, err
	}
	r := bufio.NewReader(conn)
	status, err := readByte(r)
	if err != nil {
		return nil, refusedOr(err)
	}
	if status != statusGo {
		return nil, ErrSignInFailed
	}
	saltLen, err := readByte(r)
	if err != nil {
		return nil, err
	}
	if saltLen == 0 || saltLen > maxSalt {
		return nil, ErrSignInFailed
	}
	salt, err := readFull(r, int(saltLen))
	if err != nil {
		return nil, err
	}
	head, err := readFull(r, 4+groupLen)
	if err != nil {
		return nil, err
	}
	m1, err := client.Finish(password, salt, binary.BigEndian.Uint32(head), head[4:])
	if err != nil {
		return nil, ErrSignInFailed
	}
	if _, err := conn.Write(m1); err != nil {
		return nil, err
	}
	if status, err = readByte(r); err != nil {
		return nil, refusedOr(err)
	}
	if status != statusGo {
		return nil, ErrSignInFailed
	}
	rest, err := readFull(r, proofLen+idLen+2)
	if err != nil {
		return nil, err
	}
	sess, err := client.Verify(rest[:proofLen])
	if err != nil {
		return nil, ErrSignInFailed // the server did not prove it holds the account's record
	}
	n := binary.BigEndian.Uint16(rest[proofLen+idLen:])
	if n > maxWelcome {
		return nil, errProtocol
	}
	text, err := readFull(r, int(n))
	if err != nil {
		return nil, err
	}
	tag, err := readFull(r, proofLen)
	if err != nil {
		return nil, err
	}
	if !hmac.Equal(tag, welcomeMAC(sess.Key(), sess.Transcript(), rest[proofLen:proofLen+idLen], text)) {
		return nil, ErrSignInFailed
	}
	s := &Session{addr: addr, reached: reached, key: sess.Key(), transcript: sess.Transcript(), packageID: o.packageID}
	copy(s.id[:], rest[proofLen:])
	if err := json.Unmarshal(text, &s.Welcome); err != nil {
		return nil, fmt.Errorf("%w: the welcome does not read", errProtocol)
	}
	s.Welcome.ServerVersion = sanitizeInfoText(s.Welcome.ServerVersion)
	s.Welcome.ServerCommit = sanitizeInfoText(s.Welcome.ServerCommit)
	if s.Welcome.ServerProtocol < 0 {
		s.Welcome.ServerProtocol = 0
	}
	if s.Welcome.Integrity != nil {
		if err := s.Welcome.Integrity.Validate(); err != nil {
			return nil, fmt.Errorf("%w: %v", errProtocol, err)
		}
		if s.Welcome.RequiresIntegrityConsent() {
			s.Welcome.Integrity.Digest = strings.ToLower(strings.TrimSpace(s.Welcome.Integrity.Digest))
		}
	}
	return s, nil
}

// refusedOr turns the end of a connection the server closed into a refusal.
func refusedOr(err error) error {
	if closedByPeer(err) {
		return ErrSignInFailed
	}
	return err
}

// closedByPeer reports whether err is the end of a connection the other side closed: an end of stream, or a reset
// (Windows reports one as WSAECONNRESET or WSAECONNABORTED, 10054 and 10053).
func closedByPeer(err error) bool {
	for _, closed := range []error{io.EOF, io.ErrUnexpectedEOF, syscall.ECONNRESET, syscall.ECONNABORTED,
		syscall.Errno(10054), syscall.Errno(10053)} {
		if errors.Is(err, closed) {
			return true
		}
	}
	return false
}

// Channel opens the session's next channel: a new connection to the sign-in service, sealed under keys of the session
// and the channel's index.
func (s *Session) Channel(ctx context.Context) (net.Conn, error) {
	return s.ChannelWithPackageID(ctx, s.packageID)
}

// ChannelWithPackageID reports content verified after the user signed in.
func (s *Session) ChannelWithPackageID(ctx context.Context, packageID [sha256.Size]byte) (net.Conn, error) {
	index := s.next.Add(1) - 1
	keys, err := securechan.DeriveKeys(s.key, s.transcript, index)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: DefaultDialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(DefaultChannelTimeout)); err != nil {
		stop()
		conn.Close()
		return nil, err
	}
	pre := append([]byte(magic), kindChannel)
	pre = append(pre, s.id[:]...)
	if _, err := conn.Write(appendU32(pre, index)); err != nil {
		stop()
		conn.Close()
		return nil, err
	}
	sealed, err := securechan.Client(conn, keys)
	if err != nil {
		stop()
		conn.Close()
		if closedByPeer(err) {
			if s.Welcome.RequiresIntegrityConsent() && s.consentedDigest() != s.Welcome.Integrity.Digest {
				return nil, fmt.Errorf("%w: %w", ErrChannelRefused, ErrIntegrityConsentRequired)
			}
			return nil, ErrChannelRefused
		}
		return nil, err
	}
	if _, err := sealed.Write(packageID[:]); err != nil {
		stop()
		sealed.Close()
		return nil, err
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		stop()
		sealed.Close()
		return nil, err
	}
	if !stop() {
		sealed.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, net.ErrClosed
	}
	return sealed, nil
}
