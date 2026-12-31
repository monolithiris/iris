// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package admin

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"openwatch/internal/fileutil"
	"openwatch/internal/logx"
	"openwatch/internal/tasks"
)

const (
	tokenBytes       = 32
	readTimeout      = 10 * time.Second // for a whole request
	writeTimeout     = 10 * time.Second
	drainTimeout     = time.Second
	drainLimit       = 1 << 20
	staleDialTimeout = time.Second
)

type handler struct {
	name        string
	act         Act
	audited     bool
	auditArgs   []string
	auditRedact func(map[string]string) map[string]string
	doc         *ActDoc // set by Describe
}

// Server carries requests to the acts registered on it.
type Server struct {
	cfg         Config
	log         logx.Logger
	readTimeout time.Duration

	mu   sync.RWMutex
	acts map[string]*handler

	run      sync.Mutex // held for an audit and its act, so that two acts never interleave
	refusals logx.Limiter
}

// NewServer returns a Server with no acts.
func NewServer(cfg Config) *Server {
	log := cfg.Log
	if log == nil {
		log = discard{}
	}
	return &Server{cfg: cfg, log: log, readTimeout: readTimeout, acts: map[string]*handler{}}
}

// Handle registers an act that changes nothing: it is not audited. It panics when the name is empty or taken, or the
// act is nil.
func (s *Server) Handle(name string, act Act) {
	s.register(&handler{name: name, act: act})
}

// HandleAudited registers an act that changes something. Before it runs, Config.Audit is called with the args
// named here that the request holds. It panics as Handle does.
func (s *Server) HandleAudited(name string, act Act, auditArgs ...string) {
	s.register(&handler{name: name, act: act, audited: true, auditArgs: slices.Clone(auditArgs)})
}

// HandleAuditedRedacted is HandleAudited with a redaction transform applied to the args before they are written
// to Config.Audit or the server log; the handler itself still receives the raw request args.
func (s *Server) HandleAuditedRedacted(name string, act Act, redact func(map[string]string) map[string]string, auditArgs ...string) {
	s.register(&handler{name: name, act: act, audited: true, auditArgs: slices.Clone(auditArgs), auditRedact: redact})
}

func (s *Server) register(h *handler) {
	if h.name == "" || h.act == nil {
		panic("admin: an act needs a name and a function")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, dup := s.acts[h.name]; dup {
		panic(fmt.Sprintf("admin: act %q is registered twice", h.name))
	}
	s.acts[h.name] = h
}

// Serve answers the connections of l until ctx ends, and returns nil then, or the listener's error. At its start it
// writes the address file (the listener's address and a new token) and it removes that file when it returns. It
// refuses a listener whose address is not a loopback address, and refuses to start while an address file exists whose
// address answers a dial (another server runs); a file whose address does not answer is replaced.
//
// Serve closes l when it returns, and returns only when every connection it took is finished: no act runs after it.
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	token, path, err := s.announce(l)
	if err != nil {
		l.Close()
		return err
	}
	return s.serve(ctx, l, token, path)
}

// Start does what Serve does, but returns once the address file is written, so that a Call made after it reaches
// this server, or with what refused the start. The channel receives what Serve would have returned.
func (s *Server) Start(ctx context.Context, l net.Listener) (<-chan error, error) {
	token, path, err := s.announce(l)
	if err != nil {
		l.Close()
		return nil, err
	}
	done := make(chan error, 1)
	go func() {
		done <- tasks.Run(s.log, "the admin server", func() error { return s.serve(ctx, l, token, path) })
	}()
	return done, nil
}

// announce checks l and writes the address file, and returns the token it holds and its path.
func (s *Server) announce(l net.Listener) (token, path string, err error) {
	if addr := l.Addr(); addr == nil || !loopbackAddress(addr.String()) {
		return "", "", fmt.Errorf("admin: the listener's address %v is not a loopback address", l.Addr())
	}
	if s.cfg.Dir == "" {
		return "", "", errors.New("admin: no folder for the address file")
	}
	here := l.Addr().String()
	// A file that names this listener's own address is a stale one: nothing else can hold that address.
	if old, err := readAddressFile(s.cfg.Dir); err == nil && old.Address != here && answers(old.Address) {
		return "", "", fmt.Errorf("admin: another server is running at %s", old.Address)
	}
	if token, err = s.newToken(); err != nil {
		return "", "", fmt.Errorf("admin: making the token: %w", err)
	}
	path = filepath.Join(s.cfg.Dir, AddressFile)
	data, err := json.Marshal(addressFile{Address: here, Token: token})
	if err == nil {
		err = fileutil.WriteAtomic(path, append(data, '\n'), 0o600)
	}
	if err != nil {
		return "", "", fmt.Errorf("admin: writing the address file: %w", err)
	}
	return token, path, nil
}

func (s *Server) serve(ctx context.Context, l net.Listener, token, path string) error {
	defer l.Close()
	defer s.removeFile(path, token)
	here := l.Addr().String()

	// serving ends with ctx, or when the listener fails; no act starts after it ends.
	serving, stop := context.WithCancel(ctx)
	defer stop()
	var (
		open conns
		wg   sync.WaitGroup
	)
	closeOnDone := context.AfterFunc(serving, func() {
		l.Close()
		open.stop()
	})
	defer closeOnDone()
	s.log.Infof("admin: listening on %s", here)
	for {
		conn, err := l.Accept()
		if err != nil {
			stop()
			l.Close()
			open.stop()
			wg.Wait()
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("admin: %w", err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if tasks.Contain(s.log, "an admin connection", func() { s.serveConn(serving, conn, token, &open) }) {
				open.remove(conn)
				conn.Close()
			}
		}()
	}
}

func (s *Server) newToken() (string, error) {
	source := s.cfg.Rand
	if source == nil {
		source = rand.Reader
	}
	var b [tokenBytes]byte
	if _, err := io.ReadFull(source, b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// removeFile removes the address file unless another server has replaced it since.
func (s *Server) removeFile(path, token string) {
	dir := filepath.Dir(path)
	if file, err := readAddressFile(dir); err != nil || file.Token != token {
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Warnf("admin: could not remove the address file: %v", err)
	}
}

// answers reports whether something accepts a connection at a loopback address.
func answers(address string) bool {
	if !loopbackAddress(address) {
		return false
	}
	conn, err := net.DialTimeout("tcp", address, staleDialTimeout)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func (s *Server) serveConn(ctx context.Context, conn net.Conn, token string, open *conns) {
	if !open.add(conn, time.Now().Add(s.readTimeout)) {
		conn.Close()
		return
	}
	defer open.remove(conn)
	reply, answer := s.respond(ctx, conn, token)
	if !answer {
		conn.Close()
		return
	}
	_ = conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	if err := json.NewEncoder(conn).Encode(reply); err != nil {
		conn.Close()
		return
	}
	finish(conn)
}

// respond reads one request from conn and returns the reply to it, or false when there is nothing to answer: the
// peer sent nothing, went away or stalled.
func (s *Server) respond(ctx context.Context, conn net.Conn, token string) (Reply, bool) {
	var req Request
	err := json.NewDecoder(&limited{r: conn, n: maxRequest}).Decode(&req)
	var syntax *json.SyntaxError
	var shape *json.UnmarshalTypeError
	switch {
	case err == nil:
	case errors.Is(err, errLimit):
		return Reply{Error: "the request is too long"}, true
	case errors.As(err, &syntax), errors.As(err, &shape):
		return Reply{Error: "the request is not valid"}, true
	default:
		return Reply{}, false
	}
	if subtle.ConstantTimeCompare([]byte(req.Token), []byte(token)) != 1 {
		if s.refusals.Hit("token") > 0 {
			s.log.Warnf("admin: a request with a wrong token from %s", conn.RemoteAddr())
		}
		return Reply{Error: "refused"}, true
	}
	return s.Do(ctx, "admin", req.Act, req.Args), true
}

// Do runs one act for actor, whom the audit log names, and gives its reply.
func (s *Server) Do(ctx context.Context, actor, act string, args map[string]string) Reply {
	s.mu.RLock()
	h := s.acts[act]
	s.mu.RUnlock()
	if h == nil {
		return Reply{Error: fmt.Sprintf("no such act: %q", act)}
	}
	if args == nil {
		args = map[string]string{}
	}
	return s.execute(ctx, actor, h, args)
}

// execute audits and runs one act. The result is encoded here, while no other act can run.
func (s *Server) execute(ctx context.Context, actor string, h *handler, args map[string]string) (reply Reply) {
	s.run.Lock()
	defer s.run.Unlock()
	if ctx.Err() != nil {
		return Reply{Error: "the server is stopping"}
	}
	defer func() {
		if v := recover(); v != nil {
			s.log.Warnf("admin: %s stopped: %v\n%s", h.name, &tasks.Panic{Value: v}, tasks.Stack())
			reply = Reply{Error: "the act failed"}
		}
	}()
	auditView := args
	if h.auditRedact != nil {
		auditView = h.auditRedact(args)
	}
	if h.audited && s.cfg.Audit != nil {
		if err := s.cfg.Audit(actor, h.name, pick(auditView, h.auditArgs)); err != nil {
			return s.failed(h, "the audit log refused the act: "+err.Error())
		}
	}
	result, err := h.act(args)
	if err != nil {
		return s.failed(h, err.Error())
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return s.failed(h, "the result could not be encoded: "+err.Error())
	}
	// A read that went well leaves no line: add-ons and the launcher ask every few seconds, which would fill the log. One that
	// failed does (failed).
	// The line holds the args the act audits, so a recording's log says what was set and a replay can set it again.
	if h.audited {
		s.log.Infof("admin: %s done%s", h.name, auditedArgs(auditView, h.auditArgs))
	}
	return Reply{OK: true, Result: raw}
}

func (s *Server) failed(h *handler, text string) Reply {
	s.log.Warnf("admin: %s failed: %s", h.name, text)
	return Reply{Error: text}
}

// auditedArgs is ` name="value"` for each of the named args that args holds, in the order named.
func auditedArgs(args map[string]string, names []string) string {
	var b strings.Builder
	for _, name := range names {
		if v, ok := args[name]; ok {
			fmt.Fprintf(&b, " %s=%q", name, v)
		}
	}
	return b.String()
}

// pick returns a new map of the named args that args holds.
func pick(args map[string]string, names []string) map[string]string {
	out := make(map[string]string, len(names))
	for _, name := range names {
		if v, ok := args[name]; ok {
			out[name] = v
		}
	}
	return out
}

// finish ends a connection after its reply. It sends the end of the reply, then discards what the peer still
// sends: closing with unread input would reset the connection, and a reset can destroy a reply not yet read.
func finish(conn net.Conn) {
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.CloseWrite()
	}
	_ = conn.SetReadDeadline(time.Now().Add(drainTimeout))
	_, _ = io.Copy(io.Discard, io.LimitReader(conn, drainLimit))
	conn.Close()
}

// conns are the connections being served. Stopping wakes the ones still waiting for their request.
type conns struct {
	mu      sync.Mutex
	open    map[net.Conn]struct{}
	stopped bool
}

// add takes conn and sets its read deadline, or returns false when the server is stopping.
func (c *conns) add(conn net.Conn, deadline time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped {
		return false
	}
	if c.open == nil {
		c.open = map[net.Conn]struct{}{}
	}
	c.open[conn] = struct{}{}
	_ = conn.SetReadDeadline(deadline)
	return true
}

func (c *conns) remove(conn net.Conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.open, conn)
}

func (c *conns) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopped = true
	for conn := range c.open {
		_ = conn.SetReadDeadline(time.Now())
	}
}

type discard struct{}

func (discard) Infof(string, ...any) {}
func (discard) Warnf(string, ...any) {}
