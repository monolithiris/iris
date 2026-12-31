// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package rpc is the login RPC server: WebSocket without TLS (the relay in the game removes it), BGS RPC
// frames, and the sign-in.
//
// The sign-in, step by step:
//
// 1. ConnectionService.Connect. The client lists the listener services it offers; the server answers with
// the server time and ids.
// 2. AuthenticationServer.Logon. The server answers with AuthenticationClient.OnLogonComplete at once, as the
// account its caller names for the connection, with a session key drawn for this sign-in. The client
// needs no login form and no ticket, with or without a cached one.
// 3. GameUtilities.ProcessTask. The server answers with a ReferralInfo that sends the client to the lobby,
// with the four keys and the connection id drawn for this sign-in.
//
// A response goes to service id 254 and repeats the token of the request. A notification names the listener by
// its hash and by the id the client gave it, and uses a token from the server's own counter.
//
// With a Queue, a logon beyond its limit waits (queue.go).
//
// The server closes nothing of its own accord once a logon has succeeded: the game takes a closed stream for a lost
// Battle.net connection and signs in again (D32). It then sends a keep-alive every 21 seconds. A connection ends when
// the client closes it, when its sign-in takes longer than the sign-in time, when a signed-in or waiting connection
// sends nothing for the idle time, when the server refuses or ends it, or when the server stops. A logon refused with a
// code is answered with that code in OnLogonComplete, which the client shows on its login screen, and stays open until
// its sign-in time ends. A refusal without a code and End send ForceDisconnect before the close (see end).
package rpc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/bnet/protocol"
	"openwatch/internal/logx"
	"openwatch/internal/signin"
	"openwatch/internal/tasks"
)

// Defaults of a Config's zero fields.
const (
	DefaultMaxConns         = 32
	DefaultMaxMessage       = 0x200000 // the client's own sender refuses anything longer
	DefaultHandshakeTimeout = 10 * time.Second
	DefaultSignInTimeout    = 30 * time.Second
	DefaultIdleTimeout      = 2 * time.Minute // the game sends a keep-alive every 21 seconds
	DefaultWriteTimeout     = 10 * time.Second
	closeWait               = 5 * time.Second // for the client's answer to the server's close
)

// The values of a logon result that are the same for every account.
const (
	accountHigh     uint64 = 0x0100000000000000
	gameAccountHigh uint64 = 0x020000010050726F // the type 2, region 1 and the Overwatch program "Pro"
	email                  = "player@localhost"
	region                 = 1
	geoipCountry           = "US"
)

// Peer is a client's connection as the server's caller sees it.
type Peer struct {
	Conn    net.Conn      // as the listener returned it
	Request *http.Request // the WebSocket upgrade request
}

// Profile is an account's Battle.net identity.
type Profile struct {
	AccountID     uint64 // the low word of the Battle.net account id
	GameAccountID uint64 // the low word of the Overwatch game account id
	BattleTag     string
}

// Refusal is an Identify error that the client is shown: the logon is answered with its Battle.net error code alone
// (protocol.LogonRefusal), and the client shows that code's text on its login screen.
type Refusal struct {
	Code   uint32
	Reason string // for the log
}

func (r *Refusal) Error() string { return r.Reason }

// Config is what a Server needs. LobbyPort, Store, Identify and Profile are required; other zero fields take the
// defaults.
type Config struct {
	// LobbyPort is the lobby TCP port in ReferralInfo hostv4.
	LobbyPort int
	// JoinHost is the host (no port) the joiner dialed for password sign-in; nil or empty means 127.0.0.1.
	JoinHost func(Peer) string
	Store    *signin.Store
	Identify func(Peer) (account string, err error) // an error refuses the sign-in; a *Refusal tells the client why
	Profile  func(account string) (Profile, error)  // an error refuses the sign-in
	// Patched is asked of each identified connection: whether its game has the change of the install add-on whose events the
	// server offers. The answer goes with the sign-in (signin.Store.IssuePatched). nil: no game has it.
	Patched func(Peer) bool
	// Admit, when set, is asked about each connection before a byte of it is read: an error closes it at once,
	// without a slot. The error says whose connection it was.
	Admit  func(net.Conn) error
	Log    logx.Logger
	Now    func() time.Time // the wall clock
	Uptime func() uint32    // seconds since the server started
	// Queue is the login queue the server's logons take places from, which other servers may share; nil: no limit.
	Queue *Queue

	MaxConns         int
	MaxMessage       int           // the longest message a client may send, in bytes
	HandshakeTimeout time.Duration // to read the WebSocket upgrade request
	SignInTimeout    time.Duration // from the upgrade to a successful logon
	IdleTimeout      time.Duration // the longest a signed-in connection may send nothing
	WriteTimeout     time.Duration // to write one frame
}

// Server is the login RPC server.
type Server struct {
	cfg Config

	mu       sync.Mutex
	conns    map[net.Conn]struct{}
	accounts map[net.Conn]*conn // each identified connection
	stopped  bool
	wg       sync.WaitGroup
	refusals logx.Limiter
}

// New checks a configuration and returns a Server.
func New(cfg Config) (*Server, error) {
	switch {
	case cfg.LobbyPort < 1 || cfg.LobbyPort > 65535:
		return nil, errors.New("rpc: the lobby port is out of range")
	case cfg.Store == nil || cfg.Identify == nil || cfg.Profile == nil:
		return nil, errors.New("rpc: a store, Identify and Profile are required")
	}
	if cfg.JoinHost == nil {
		cfg.JoinHost = func(Peer) string { return "127.0.0.1" }
	}
	if cfg.Log == nil {
		cfg.Log = discard{}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Uptime == nil {
		start := time.Now()
		cfg.Uptime = func() uint32 { return uint32(time.Since(start).Seconds()) }
	}
	defaults := []struct {
		value *time.Duration
		def   time.Duration
	}{
		{&cfg.HandshakeTimeout, DefaultHandshakeTimeout}, {&cfg.SignInTimeout, DefaultSignInTimeout},
		{&cfg.IdleTimeout, DefaultIdleTimeout}, {&cfg.WriteTimeout, DefaultWriteTimeout},
	}
	for _, d := range defaults {
		if *d.value == 0 {
			*d.value = d.def
		}
	}
	if cfg.MaxConns <= 0 {
		cfg.MaxConns = DefaultMaxConns
	}
	if cfg.MaxMessage <= 0 {
		cfg.MaxMessage = DefaultMaxMessage
	}
	return &Server{cfg: cfg, conns: map[net.Conn]struct{}{}, accounts: map[net.Conn]*conn{}}, nil
}

type discard struct{}

func (discard) Infof(string, ...any) {}
func (discard) Warnf(string, ...any) {}

// Serve answers the connections of l until ctx ends, then closes them and returns once they are done. It
// returns the listener's error when it fails otherwise. A Server serves once.
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	closeAll := func() {
		l.Close()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.stopped = true
		for conn := range s.conns {
			conn.Close()
		}
	}
	stop := context.AfterFunc(ctx, closeAll)
	defer stop()
	s.cfg.Log.Infof("[bnet] RPC (WebSocket %s) listening on %s", Subprotocol, l.Addr())
	for {
		conn, err := l.Accept()
		if err != nil {
			closeAll()
			s.wg.Wait()
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("rpc: %w", err)
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			// serveConn contains a panic of its own; this contains one in Admit, before it is served.
			if tasks.Contain(s.cfg.Log, "an RPC connection", func() {
				if s.admit(conn) && s.track(conn) {
					s.serveConn(conn)
				}
			}) {
				s.untrack(conn)
			}
		}()
	}
}

// admit asks Admit about a connection, and closes it when Admit refuses it.
func (s *Server) admit(conn net.Conn) bool {
	if s.cfg.Admit == nil {
		return true
	}
	err := s.cfg.Admit(conn)
	if err == nil {
		return true
	}
	if n := s.refusals.Hit(err.Error()); n > 0 {
		s.cfg.Log.Warnf("[bnet] %s refused: %v (x%d)", conn.RemoteAddr(), err, n)
	}
	conn.Close()
	return false
}

// track remembers an open connection, or closes it when the server is full or stopping.
func (s *Server) track(conn net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.stopped:
	case len(s.conns) >= s.cfg.MaxConns:
		if n := s.refusals.Hit("full"); n > 0 {
			s.cfg.Log.Warnf("[bnet] %s refused: %d connections are open already (x%d)", conn.RemoteAddr(), len(s.conns), n)
		}
	default:
		s.conns[conn] = struct{}{}
		return true
	}
	conn.Close()
	return false
}

// untrack forgets a closed connection; its place, or its turn in the queue, goes to the queue.
func (s *Server) untrack(nc net.Conn) {
	nc.Close()
	s.mu.Lock()
	delete(s.conns, nc)
	c := s.accounts[nc]
	delete(s.accounts, nc)
	s.mu.Unlock()
	if c != nil && s.cfg.Queue != nil {
		if _, waited := s.cfg.Queue.leave(c); waited {
			c.logf("   %s leaves the queue", c.account)
		}
	}
}

// End closes every connection signed in, or waiting, as the account, under whatever spelling of its name, as a kick
// does, and returns how many there were.
func (s *Server) End(account string) int {
	s.mu.Lock()
	var ended []*conn
	for _, c := range s.accounts {
		if accounts.SameName(c.account, account) {
			ended = append(ended, c)
		}
	}
	s.mu.Unlock()
	for _, c := range ended {
		c.mu.Lock()
		c.end(closePolicy, "ended by the server")
		c.mu.Unlock()
	}
	return len(ended)
}

func (s *Server) serveConn(conn net.Conn) {
	defer s.untrack(conn)
	defer func() {
		if v := recover(); v != nil {
			s.cfg.Log.Warnf("[bnet] [%s] dropped after a %v\n%s", conn.RemoteAddr(), &tasks.Panic{Value: v}, tasks.Stack())
		}
	}()
	start := time.Now()
	r, br, err := upgrade(conn, start.Add(s.cfg.HandshakeTimeout))
	if err != nil {
		s.cfg.Log.Infof("[bnet] [%s] %v", conn.RemoteAddr(), err)
		return
	}
	ws := &webSocket{conn: conn, r: br, maxMessage: s.cfg.MaxMessage, writeTimeout: s.cfg.WriteTimeout}
	c := s.newConn(Peer{Conn: conn, Request: r}, ws.sendBinary)
	c.closeConn = func(code int, reason string) {
		if ws.sendClose(code, reason) {
			_ = conn.SetReadDeadline(time.Now().Add(closeWait))
		}
	}
	c.abort = func() { conn.Close() }
	c.logf("connected")
	defer c.logf("disconnected")
	signInBy := start.Add(s.cfg.SignInTimeout)
	for {
		// The sign-in has its time; a signed-in or waiting connection lives while it sends something within the idle
		// time: the game's keep-alive runs from the Connect on, also while it waits (a game waited 3 min 42 s in the
		// queue, past the idle time, and stayed). A connection the server is closing keeps the wait its close set.
		loggedOn := c.loggedOn()
		if !ws.isClosed() {
			deadline := signInBy
			if loggedOn {
				deadline = time.Now().Add(s.cfg.IdleTimeout)
			}
			if err := conn.SetReadDeadline(deadline); err != nil {
				return
			}
		}
		text, payload, err := ws.readMessage()
		if err != nil {
			var timeout net.Error
			timedOut := errors.As(err, &timeout) && timeout.Timeout() && !ws.isClosed()
			switch {
			case timedOut && !loggedOn:
				c.warnf("closing: the sign-in took longer than %v", s.cfg.SignInTimeout)
				ws.sendClose(closeNormal, "sign-in time is over")
			case timedOut:
				c.logf("closing: nothing came for %v", s.cfg.IdleTimeout)
				ws.sendClose(closeNormal, "idle")
			case !errors.Is(err, errClosed) && !errors.Is(err, net.ErrClosed) && !ws.isClosed():
				c.logf("closing: %v", err)
			}
			return
		}
		switch {
		case ws.isClosed():
		case text:
			c.logf("a text message of %d bytes, ignored", len(payload))
		default:
			func() {
				c.mu.Lock()
				defer c.mu.Unlock()
				s.dispatch(c, payload)
			}()
		}
	}
}

func (ws *webSocket) sendBinary(payload []byte) error { return ws.writeFrame(opBinary, payload) }

// conn is the sign-in state of one client connection.
type conn struct {
	server    *Server
	peer      Peer
	name      string
	send      func([]byte) error
	closeConn func(code int, reason string) // nil: nothing to close, as when dispatch is called alone
	abort     func()                        // drops a connection whose stream a failed write has broken

	mu         sync.Mutex        // the connection's goroutine and the server's calls from others take turns
	token      uint32            // the last token of the server's own
	listeners  map[uint32]uint32 // listener service hash to the id the client gave it
	identified bool
	account    string
	patched    bool
	issued     *signin.Issued // of the connection's latest logon
	waiting    bool           // its logon waits in the queue
	ended      sync.Once

	told int         // under the queue's mu: how many were ahead when the client was last told
	wake *time.Timer // under the queue's mu: runs tell while the logon waits
}

// loggedOn reports whether the connection is signed in or waits in the queue.
func (c *conn) loggedOn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.issued != nil || c.waiting
}

func (s *Server) newConn(peer Peer, send func([]byte) error) *conn {
	name := "-"
	if peer.Conn != nil {
		name = peer.Conn.RemoteAddr().String()
	}
	return &conn{server: s, peer: peer, name: name, send: send, token: 0x40000000, listeners: map[uint32]uint32{}}
}

func (c *conn) logf(format string, args ...any) {
	c.server.cfg.Log.Infof("[bnet] ["+c.name+"] "+format, args...)
}

func (c *conn) warnf(format string, args ...any) {
	c.server.cfg.Log.Warnf("[bnet] ["+c.name+"] "+format, args...)
}

func (c *conn) sendFrame(frame []byte) {
	if err := c.send(frame); err != nil && !errors.Is(err, errSendClosed) {
		c.warnf("closing: a write failed: %v", err)
		if c.abort != nil {
			c.abort()
		}
	}
}

func (c *conn) sendResponse(request protocol.Header, body []byte) {
	c.sendFrame(protocol.ResponseFrame(request.Token, body))
}

func (c *conn) sendNotification(serviceHash, method uint32, body []byte) {
	c.token++
	c.sendFrame(protocol.NotificationFrame(c.listeners[serviceHash], serviceHash, method, c.token, body))
}

// end closes the connection once, with a code and the reason it is logged with. ForceDisconnect goes first, on
// service id 0, as the client lists no id for ConnectionService. The client ignores its payload fields and raises a
// generic disconnect error, so it carries the close's code and reason. Seen in the game: a game whose
// connection End closed showed nothing and signed in again within a second, as after a bare close, so the client
// does not act on it as sent here.
func (c *conn) end(code int, why string) {
	if c.closeConn == nil {
		return
	}
	c.ended.Do(func() {
		c.logf("closing: %s", why)
		c.sendNotification(protocol.ConnectionService, protocol.ForceDisconnect, protocol.DisconnectNotification(uint32(code), why))
		reason := "done"
		if code != closeNormal {
			reason = "refused"
		}
		c.closeConn(code, reason)
	})
}

// dispatch answers one binary message.
func (s *Server) dispatch(c *conn, data []byte) {
	header, body, err := protocol.DecodeFrame(data)
	if err != nil {
		c.logf("a frame of %d bytes that does not decode, ignored", len(data))
		return
	}
	service, method := header.ServiceHash, header.MethodID
	c.logf("<- %s.method%d (%d bytes)", protocol.ServiceName(service), method, len(body))
	switch service {
	case protocol.ConnectionService:
		switch method {
		case protocol.Connect:
			s.connect(c, header, body)
		case protocol.KeepAlive, protocol.Echo:
			c.sendResponse(header, nil)
		default:
			c.logf("   ConnectionService.method%d unhandled", method)
		}
	case protocol.AuthenticationServer:
		if method == protocol.GenerateWebCredentials {
			c.logf("   GenerateWebCredentials: empty answer")
			c.sendResponse(header, nil)
			return
		}
		if method != protocol.Logon {
			c.logf("   AuthenticationServer.method%d unhandled (empty answer)", method)
			c.sendResponse(header, nil)
			return
		}
		s.logon(c, header, body)
	case protocol.GameUtilities:
		if method != protocol.ProcessTask {
			c.logf("   GameUtilities.method%d unhandled (empty answer)", method)
			c.sendResponse(header, nil)
			return
		}
		s.processTask(c, header, body)
	case protocol.AccountService:
		// Empty answers are enough for the client to go on.
		c.sendResponse(header, nil)
	default:
		c.logf("   no handler for %s.method%d", protocol.ServiceName(service), method)
	}
}

func (s *Server) connect(c *conn, header protocol.Header, body []byte) {
	request, err := protocol.DecodeConnectRequest(body)
	if errors.Is(err, protocol.ErrTooManyServices) {
		c.warnf("%v", err)
		c.end(closePolicy, "a Connect that is not a client's")
		return
	}
	if err != nil {
		c.logf("   a ConnectRequest that does not decode, unanswered")
		return
	}
	clear(c.listeners) // a Connect replaces the connection's bindings
	// The services the client uses get ids 1, 2, 3... in the order it lists them.
	for _, e := range request.Exported {
		c.listeners[e.Hash] = e.ID
	}
	response := protocol.ConnectResponse{
		ServerEpoch:    s.cfg.Uptime(),
		ClientID:       request.ClientID,
		Imported:       request.Imported,
		ServerTime:     uint64(s.cfg.Now().UnixMicro()),
		UseBindlessRPC: request.UseBindlessRPC,
	}
	c.sendResponse(header, response.Marshal())
}

// refuse answers a logon with code alone, which the client shows on its login screen in place of a bare
// "Disconnected"; the log names the line the player sees, so that an operator can match what a player reports. The
// connection stays open until its sign-in time ends: the client was shown the code's screen so. header is nil after a
// wait in the login queue, whose logon was answered before the wait.
func (c *conn) refuse(header *protocol.Header, code uint32, why error) {
	c.warnf("sign-in refused (the client shows %q): %v", protocol.ShownLogonError(code), why)
	if header != nil {
		c.sendResponse(*header, nil)
	} else {
		c.sendNotification(protocol.AuthenticationClient, protocol.OnLogonQueueEnd, nil)
	}
	c.sendNotification(protocol.AuthenticationClient, protocol.OnLogonComplete, protocol.LogonRefusal(code))
	c.logf("   -> OnLogonComplete with error 0x%X", code)
}

func (s *Server) logon(c *conn, header protocol.Header, body []byte) {
	if protocol.CheckLogonRequest(body) != nil {
		c.logf("   a LogonRequest that does not decode, unanswered")
		return
	}
	if !c.identified {
		account, err := s.cfg.Identify(c.peer)
		var refusal *Refusal
		if errors.As(err, &refusal) {
			c.refuse(&header, refusal.Code, err)
			return
		}
		if err != nil || account == "" {
			c.warnf("sign-in refused: %v", errOr(err, "no account"))
			c.end(closePolicy, "the sign-in is refused")
			return
		}
		c.identified, c.account = true, account
		if s.cfg.Patched != nil {
			c.patched = s.cfg.Patched(c.peer)
		}
		if c.peer.Conn != nil {
			s.mu.Lock()
			if _, live := s.conns[c.peer.Conn]; live {
				s.accounts[c.peer.Conn] = c
			}
			s.mu.Unlock()
		}
	}
	if c.waiting {
		c.sendResponse(header, nil)
		return
	}
	if q := s.cfg.Queue; q != nil {
		if ahead, waits := q.wait(c); waits {
			c.waiting = true
			c.logf("   %s waits for a place", c.account)
			c.sendResponse(header, nil)
			q.sendPosition(c, ahead)
			return
		}
	}
	s.signIn(c, &header)
}

// refuseSignIn refuses a logon that had its place: the place goes back to the queue at once, as the connection stays
// open until its sign-in time ends and would hold it from a waiting game meanwhile. A connection signed in by an
// earlier logon keeps its place: that sign-in still stands.
func (s *Server) refuseSignIn(c *conn, header *protocol.Header, code uint32, why error) {
	if q := s.cfg.Queue; q != nil && c.issued == nil {
		q.leave(c)
	}
	c.refuse(header, code, why)
}

// signIn issues the sign-in of a connection that has a place, and answers the logon with it; header is the logon's,
// or nil when its answer went before the wait, which OnLogonQueueEnd then ends. OnLogonQueueEnd is a no-op on the
// client, sent before OnLogonComplete to match the protocol's order.
func (s *Server) signIn(c *conn, header *protocol.Header) {
	profile, err := s.cfg.Profile(c.account)
	if err != nil {
		s.refuseSignIn(c, header, protocol.ErrorNoProfile, fmt.Errorf("%s: %w", c.account, err))
		return
	}
	host := s.cfg.JoinHost(c.peer)
	if host == "" {
		host = "127.0.0.1"
	}
	issued, err := s.cfg.Store.IssueForHost(c.account, host, c.patched)
	if err != nil {
		code := uint32(protocol.ErrorNoProfile)
		if errors.Is(err, signin.ErrFull) {
			code = protocol.ErrorSignInFull
		}
		s.refuseSignIn(c, header, code, fmt.Errorf("%s: %w", c.account, err))
		return
	}
	c.issued = &issued
	if header != nil {
		c.sendResponse(*header, nil)
	} else {
		c.sendNotification(protocol.AuthenticationClient, protocol.OnLogonQueueEnd, nil)
		c.logf("   %s has its place after the wait -> OnLogonQueueEnd", c.account)
	}
	result := protocol.LogonResult{
		AccountID:     protocol.EntityID{High: accountHigh, Low: profile.AccountID},
		GameAccountID: protocol.EntityID{High: gameAccountHigh, Low: profile.GameAccountID},
		Email:         email,
		Region:        region,
		BattleTag:     profile.BattleTag,
		GeoipCountry:  geoipCountry,
		SessionKey:    issued.SessionKey[:],
	}
	c.sendNotification(protocol.AuthenticationClient, protocol.OnLogonComplete, result.Marshal())
	c.logf("   -> OnLogonComplete as %s", c.account)
}

func errOr(err error, text string) error {
	if err != nil {
		return err
	}
	return errors.New(text)
}

func (s *Server) processTask(c *conn, header protocol.Header, body []byte) {
	if protocol.CheckProcessTaskRequest(body) != nil {
		c.logf("   a ProcessTaskRequest that does not decode, unanswered")
		return
	}
	if c.issued == nil {
		c.warnf("a referral asked for before a logon, refused")
		c.end(closePolicy, "a referral asked for before a logon")
		return
	}
	hostv4 := net.JoinHostPort(c.issued.ReferralHost, strconv.Itoa(s.cfg.LobbyPort))
	c.sendResponse(header, protocol.Referral([4][64]byte(c.issued.Keys), c.issued.CID, hostv4))
	c.logf("   -> ProcessTaskResponse ReferralInfo to the lobby at %s", hostv4)
}
