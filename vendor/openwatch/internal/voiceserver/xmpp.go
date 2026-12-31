// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voiceserver

// The XMPP side of the voice library (vivoxsdk 5.18 holds libstrophe, "Stro" in its strings), in cleartext: the
// prelogin says <tls>false</tls>. What the library's strings show it does, and what this server answers:
//
//	stream open, features -> SASL PLAIN only (no starttls offered)
//	<auth mechanism='PLAIN'> -> the password is the lobby's login token (51500 +0x90 +0x28). It must check with
//	                              the key (checkToken), be a login token (vxa "login"), name the SASL authcid in f
//	                              ("sip:<authcid>@<domain>", the authcid like ".openwatch.ow0123456789abcdef."), and
//	                              carry a vxi not taken before; the connection's user is then f's node, so a client
//	                              cannot pick its own name. Anything else is refused (not-authorized), and so is a
//	                              second auth.
//	stream restart -> bind (once) + session
//	<enable xmlns='urn:xmpp:sm:3'> -> <enabled/>, then <r/> after every stanza out and <a h/> for the client's <r/>,
//	                              as Unity's Vivox realm does (captured 2026-11-07); no resumption
//	iq bind / session / ping -> results
//	iq jabber:iq:roster get -> empty roster; iq urn:xmpp:blocking get -> empty blocklist (the library's
//	                              registration waits for both, "DispatchInitial*Fetched" in its strings)
//	presence to room@muc.<d>/n -> MUC join: occupants' presence to the joiner, the joiner's (status 110 for itself)
//	                              to all; type unavailable leaves. A join carries the lobby's join token in
//	                              <x xmlns='http://jabber.org/protocol/muc'><password>: checked, vxa "join" or
//	                              "join_muted", f's node the user, t's node the room's local part, vxi not taken
//	                              before; anything else gets a MUC not-authorized error, to the joiner alone. A nick
//	                              another user holds is refused (conflict); presence to a room already joined is an
//	                              update (same nick, no token)
//	message groupchat -> to every occupant (text chat), only for a room the sender joined
//	iq set invite (urn:vivox:muc, callid, SDP) -> a media port and the SDP answer (media.go), only for a room the
//	                              connection joined (the iq's to)
//	iq set chan_add -> result with a <chan_add>, only for a joined room
//	anything else -> an iq get or set gets an empty result, the rest is dropped
//
// Limits: maxConns connections in all and maxConnsPerIP per remote IP (more are closed at accept), SASL done within
// authTimeout, a stanza at most maxStanza bytes (preAuthStanza before SASL) and maxStanzaElems elements (xml.go),
// maxRoomsPerConn rooms per connection, and calls per account and per address (media.go, callsPerAccount). What a
// peer can repeat is logged through a logx.Limiter.

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"openwatch/internal/logx"
	"openwatch/internal/tasks"
)

const (
	nsStream  = "http://etherx.jabber.org/streams"
	nsSASL    = "urn:ietf:params:xml:ns:xmpp-sasl"
	nsBind    = "urn:ietf:params:xml:ns:xmpp-bind"
	nsSession = "urn:ietf:params:xml:ns:xmpp-session"
	nsSM      = "urn:xmpp:sm:3"
	nsPing    = "urn:xmpp:ping"
	nsRoster  = "jabber:iq:roster"
	nsBlock   = "urn:xmpp:blocking"
	nsMUC     = "http://jabber.org/protocol/muc"
	nsMUCUser = "http://jabber.org/protocol/muc#user"
	nsVivox   = "urn:vivox:muc"
	nsVxPres  = "urn:vivox:presence"
	nsStanzas = "urn:ietf:params:xml:ns:xmpp-stanzas"
)

const (
	// authTimeout is how long a connection has to finish SASL.
	authTimeout = 15 * time.Second
	// maxStanza is the most bytes one top-level element may take; a larger one closes the connection.
	maxStanza = 64 << 10
	// preAuthStanza is maxStanza before SASL succeeds: the library's auth stanza is about 400 bytes, so a client
	// without a token cannot make the server read or parse more than this per stanza.
	preAuthStanza = 8 << 10
	// maxRoomsPerConn caps the rooms one connection is in.
	maxRoomsPerConn = 8
)

type xmppServer struct {
	cfg         settings
	key         []byte
	log         logx.Logger
	refusals    logx.Limiter // the lines a peer can repeat, counted by peer and kind
	media       *mediaServer
	now         func() time.Time
	authTimeout time.Duration
	replay      *replaySet // login and join tokens taken
	// relayMax, relayRate and relayBurst bound what one connection has relayed to others (relay); tests change them.
	relayMax              int
	relayRate, relayBurst float64
	relayDropped          atomic.Uint64 // stanzas not relayed for their size or their sender's rate

	mu    sync.Mutex
	users map[string]*xconn            // full jid -> connection
	rooms map[string]map[string]*xconn // room bare jid -> nick -> connection

	// voided is, by user and room local part, the latest exp of the join tokens a leave voided (leaveRoom): the lobby
	// signed them before the leave. An entry goes once its tokens have expired.
	vmu    sync.Mutex
	voided map[[2]string]int64

	cmu     sync.Mutex
	conns   int             // open connections
	perIP   map[string]int  // remote ip -> open connections
	all     map[*xconn]bool // every open connection, which closeAll closes
	closed  bool            // closeAll was called: a connection accepted after it is closed at once
	handled sync.WaitGroup  // the connections' goroutines
}

func newXMPPServer(cfg settings, key []byte, log logx.Logger, media *mediaServer) *xmppServer {
	s := &xmppServer{cfg: cfg, key: key, log: log, media: media, now: time.Now, authTimeout: authTimeout,
		relayMax: relayMax, relayRate: relayRate, relayBurst: relayBurst,
		replay: newReplaySet(replayPerUser, replayPerCall*cfg.callsPerIP,
			max(replayMinTotal, replayPerCall*(cfg.mediaPorts[1]-cfg.mediaPorts[0]+1))), users: map[string]*xconn{}, rooms: map[string]map[string]*xconn{},
		voided: map[[2]string]int64{},
		perIP:  map[string]int{}, all: map[*xconn]bool{}}
	media.lost = s.lostCall
	return s
}

// warn logs a line a peer can repeat: the first and then at each power of two, counted by key.
func (s *xmppServer) warn(key, format string, args ...any) {
	if n := s.refusals.Hit(key); n != 0 {
		s.log.Warnf("[voice] "+format+" (%d so far)", append(args, n)...)
	}
}

func (s *xmppServer) serve(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		ip := remoteIP(c.RemoteAddr())
		if why := s.admit(ip); why != "" {
			c.Close()
			s.warn("limit "+ip.String(), "%s: a connection refused: %s", ip, why)
			continue
		}
		s.handled.Add(1)
		go func() {
			defer s.handled.Done()
			defer s.release(ip)
			tasks.Contain(s.log, "a voice connection", func() { s.handle(c, ip) })
		}()
	}
}

// leaveRoom takes the connections of user (the node ".<issuer>.<user>.") out of the rooms whose local part is local,
// as their own leave would: the others are told, the calls in them end. It returns how many rooms it left.
func (s *xmppServer) leaveRoom(user, local string) int {
	s.void(user, local)
	s.cmu.Lock()
	var conns []*xconn
	for x := range s.all {
		conns = append(conns, x)
	}
	s.cmu.Unlock()
	left := 0
	for _, x := range conns {
		left += x.leaveOf(user, local)
	}
	return left
}

// leaveOf is leaveRoom for one connection.
func (x *xconn) leaveOf(user, local string) (left int) {
	x.pmu.Lock()
	defer x.pmu.Unlock()
	if x.user != user {
		return 0
	}
	for room := range x.joined {
		if l, _, _ := strings.Cut(room, "@"); l == local {
			x.leave(room)
			left++
		}
	}
	return left
}

// lostCall takes the connection that holds call l out of l's room, as its own leave would: the others are told, so
// their games count it no more. Only when no other call of that connection is in the room: a game that called the room
// again (a new call id, the old call not yet ended) is still in it. The connection stays, and its game may join again.
func (s *xmppServer) lostCall(l *leg) {
	s.cmu.Lock()
	var conns []*xconn
	for x := range s.all {
		conns = append(conns, x)
	}
	s.cmu.Unlock()
	for _, x := range conns {
		x.lost(l)
	}
}

// lost is lostCall for one connection.
func (x *xconn) lost(l *leg) {
	x.pmu.Lock()
	defer x.pmu.Unlock()
	if x.legs[l.callid] != l {
		return
	}
	delete(x.legs, l.callid)
	if _, joined := x.joined[l.room]; joined && !x.inCall(l.room) {
		x.leave(l.room)
	}
}

// inCall reports whether a call of x is in room. The caller holds x.pmu.
func (x *xconn) inCall(room string) bool {
	for _, l := range x.legs {
		if l.room == room {
			return true
		}
	}
	return false
}

// void refuses from now on the join tokens of user for the room whose local part is local that the lobby signed until
// now: those whose exp is at most now plus the tokens' life (one signed later in the same second too).
func (s *xmppServer) void(user, local string) {
	if s.cfg.tokenSeconds <= 0 {
		return
	}
	now := s.now()
	s.vmu.Lock()
	defer s.vmu.Unlock()
	for key, exp := range s.voided {
		if now.After(time.Unix(exp, 0).Add(tokenSkew)) {
			delete(s.voided, key)
		}
	}
	s.voided[[2]string{user, local}] = now.Unix() + int64(s.cfg.tokenSeconds)
}

// isVoided reports whether a leave voided the join token c of user for the room whose local part is local.
func (s *xmppServer) isVoided(c claims, user, local string) bool {
	s.vmu.Lock()
	defer s.vmu.Unlock()
	exp, ok := s.voided[[2]string{user, local}]
	return ok && c.Expires <= exp
}

// closeAll closes every connection, and every one accepted from now on; each cleans up after itself (handle).
func (s *xmppServer) closeAll() {
	s.cmu.Lock()
	defer s.cmu.Unlock()
	s.closed = true
	for x := range s.all {
		x.c.Close()
	}
}

// wait returns once every connection's goroutine has ended.
func (s *xmppServer) wait() { s.handled.Wait() }

// remoteIP is a connection's remote address without its port, an IPv4-mapped address unmapped; the zero Addr when
// there is none.
func remoteIP(a net.Addr) netip.Addr {
	if t, ok := a.(*net.TCPAddr); ok {
		ip, _ := netip.AddrFromSlice(t.IP)
		return ip.Unmap()
	}
	return netip.Addr{}
}

// admit counts a new connection in, or says which limit it is over.
func (s *xmppServer) admit(ip netip.Addr) string {
	key := ip.String()
	s.cmu.Lock()
	defer s.cmu.Unlock()
	switch {
	case s.conns >= s.cfg.maxConns:
		return fmt.Sprintf("%d connections in all", s.cfg.maxConns)
	case s.perIP[key] >= s.cfg.maxConnsPerIP:
		return fmt.Sprintf("%d connections from this address", s.cfg.maxConnsPerIP)
	}
	s.conns++
	s.perIP[key]++
	return ""
}

func (s *xmppServer) release(ip netip.Addr) {
	key := ip.String()
	s.cmu.Lock()
	defer s.cmu.Unlock()
	s.conns--
	if s.perIP[key]--; s.perIP[key] <= 0 {
		delete(s.perIP, key)
	}
}

// track adds a connection to the ones closeAll closes, or says the server is closed.
func (s *xmppServer) track(x *xconn) bool {
	s.cmu.Lock()
	defer s.cmu.Unlock()
	if s.closed {
		return false
	}
	s.all[x] = true
	return true
}

func (s *xmppServer) untrack(x *xconn) {
	s.cmu.Lock()
	defer s.cmu.Unlock()
	delete(s.all, x)
}

type xconn struct {
	s      *xmppServer
	c      net.Conn
	ip     netip.Addr // remote IP: media is only taken from it
	in     *stanzaReader
	authBy time.Time   // SASL must succeed by then
	wmu    sync.Mutex  // guards out, outBytes and outClosed
	out    chan string // the stanzas to write, which the connection's writer takes (outboxStanzas at most)
	// outBytes are the bytes of the stanzas in out and the one being written (outboxBytes at most).
	outBytes int
	// outClosed is set once out is closed: by the end of the connection, or when it was full (a client that does not
	// read is dropped rather than wait on).
	outClosed bool
	domain    string
	user      string // the node the login token names
	reach     string // the IPv4 address the player dialed, from its login token (Config.Dialed); "" for the public host
	jid       string // full jid once bound
	authed    bool
	// pmu is held while a stanza is handled and while the server takes the connection out of a room (leaveRoom), so
	// that joined and legs change in one place at a time.
	pmu    sync.Mutex
	legs   map[string]*leg   // callid -> media
	joined map[string]string // room -> nick
	emu    sync.Mutex
	extra  map[string]string // room -> the payload of the last join presence
	names  map[string]string // room -> the display name of the last join presence
	smOn   atomic.Bool       // stream management (XEP-0198) enabled: every stanza out is followed by <r/>
	smIn   uint32            // stanzas received since <enable/> (the h of the server's <a/>)
	// relayTokens is the connection's bucket of stanzas it may have relayed (relay), filled at relayRate a second to
	// relayBurst, as of relayAt. Only the connection's own goroutine touches them (under pmu).
	relayTokens float64
	relayAt     time.Time
}

// What one connection may have relayed to the others (its presence updates, its messages): a stanza of at most
// relayMax bytes as written (escaped once, before it goes to anyone), relayRate a second with bursts of relayBurst; the
// rest is dropped, counted and logged at powers of two, never queued. The library's own presences are a few hundred
// bytes and the 1.74 client sends no text, so the bounds are far above it; they keep one sender from filling the
// others' outboxes (outboxBytes): a burst of relayBurst is relayBurst x relayMax = 160 KiB, and a client that reads
// relayRate x relayMax = 80 KiB a second keeps up with it. Joins and leaves are not counted: a leave must reach the
// others, and a join is bounded by maxRoomsPerConn and its token.
const (
	relayMax   = 8 << 10
	relayRate  = 10
	relayBurst = 20
)

// relay reports whether the connection may have a stanza of size bytes (as written to each recipient) relayed now, and
// takes its token; a refusal is counted and logged.
func (x *xconn) relay(what string, size int) bool {
	why := ""
	if size > x.s.relayMax {
		why = fmt.Sprintf("%d bytes, more than %d", size, x.s.relayMax)
	} else {
		now := x.s.now()
		if x.relayAt.IsZero() {
			x.relayTokens = x.s.relayBurst
		} else {
			x.relayTokens = min(x.s.relayBurst, x.relayTokens+now.Sub(x.relayAt).Seconds()*x.s.relayRate)
		}
		x.relayAt = now
		if x.relayTokens >= 1 {
			x.relayTokens--
			return true
		}
		why = fmt.Sprintf("more than %g a second", x.s.relayRate)
	}
	x.s.relayDropped.Add(1)
	x.s.warn("relay "+x.user+" "+what, "%s: %s not relayed: %s", shown(x.user), what, why)
	return false
}

func randID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *xmppServer) handle(c net.Conn, ip netip.Addr) {
	x := &xconn{s: s, c: c, ip: ip, authBy: time.Now().Add(s.authTimeout), legs: map[string]*leg{},
		joined: map[string]string{}, extra: map[string]string{}, names: map[string]string{}, out: make(chan string, outboxStanzas)}
	if !s.track(x) {
		c.Close()
		return
	}
	defer s.untrack(x)
	written := make(chan struct{})
	go tasks.Contain(s.log, "a voice connection's writer", func() { x.writer(written) })
	err := tasks.Run(s.log, "a voice connection", x.run)
	if err != nil && !x.authed && errors.Is(err, os.ErrDeadlineExceeded) {
		err = fmt.Errorf("no login within %v", s.authTimeout)
	}
	tasks.Contain(s.log, "a voice connection's end", x.cleanup)
	x.closeOut()
	<-written
	c.Close()
	switch {
	case x.authed:
		s.log.Infof("[voice] %s logged out (%s)", shown(x.user), endOf(err))
	case err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed):
		s.warn("closed "+ip.String(), "%s: a connection closed before its login: %v", ip, err)
	}
}

// endOf says how a connection ended.
func endOf(err error) string {
	if err == nil || errors.Is(err, io.EOF) {
		return "the client closed it"
	}
	if errors.Is(err, net.ErrClosed) {
		return "the server stopped"
	}
	return err.Error()
}

func (x *xconn) send(raw string) error {
	if x.smOn.Load() && (strings.HasPrefix(raw, "<iq") || strings.HasPrefix(raw, "<presence") ||
		strings.HasPrefix(raw, "<message")) {
		raw += "<r xmlns='" + nsSM + "'/>" // as Unity's realm does after every stanza once sm is on
	}
	x.wmu.Lock()
	defer x.wmu.Unlock()
	if x.outClosed {
		return net.ErrClosed
	}
	if x.outBytes+len(raw) <= outboxBytes {
		select {
		case x.out <- raw:
			x.outBytes += len(raw)
			return nil
		default:
		}
	}
	// the client has not read its last outboxStanzas, or outboxBytes: it is dropped, nobody waits on it
	x.outClosed = true
	close(x.out)
	x.c.Close()
	x.s.warn("slow "+x.ip.String(), "%s: a connection dropped: it did not read %d stanzas or %d bytes", x.ip, outboxStanzas,
		outboxBytes)
	return errSlowClient
}

// outboxStanzas and outboxBytes are how many stanzas, and how many bytes of them, wait for a client to read them before
// it is dropped: far above a burst of the room's presences and answers, so only a client that stopped reading reaches
// them, and a client's outbox holds at most 1 MiB (its stanzas are up to maxStanza each).
const (
	outboxStanzas = 256
	outboxBytes   = 1 << 20
)

// writeTimeout bounds one write to a client: one that takes longer is closed.
const writeTimeout = 10 * time.Second

var errSlowClient = errors.New("the client does not read")

// writer writes the connection's stanzas in order until out is closed; a failed write closes the connection, and what
// is left is dropped. done is closed at the end.
func (x *xconn) writer(done chan<- struct{}) {
	defer close(done)
	failed := false
	for raw := range x.out {
		if failed {
			continue
		}
		x.c.SetWriteDeadline(time.Now().Add(writeTimeout))
		if _, err := io.WriteString(x.c, raw); err != nil {
			failed = true
			x.c.Close()
		}
		x.wmu.Lock()
		x.outBytes -= len(raw)
		x.wmu.Unlock()
	}
}

// closeOut closes out once: the writer writes what waits, then ends.
func (x *xconn) closeOut() {
	x.wmu.Lock()
	defer x.wmu.Unlock()
	if !x.outClosed {
		x.outClosed = true
		close(x.out)
	}
}

func (x *xconn) run() error {
	x.in = &stanzaReader{r: bufio.NewReader(x.c), max: preAuthStanza}
	for { // one pass per stream (the first, and the restart after SASL)
		restart, err := x.stream(xml.NewDecoder(x.in))
		if err != nil || !restart {
			return err
		}
	}
}

// stream reads one XML stream; it returns true when SASL succeeded and the client must open a new one.
func (x *xconn) stream(dec *xml.Decoder) (bool, error) {
	opened := false
	for {
		deadline := time.Now().Add(idleTimeout)
		max := maxStanza
		if !x.authed {
			max = preAuthStanza
			if x.authBy.Before(deadline) {
				deadline = x.authBy
			}
		}
		x.c.SetReadDeadline(deadline)
		x.in.reset(max)
		tok, err := dec.Token()
		if err != nil {
			return false, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "stream" && t.Name.Space == nsStream {
				if opened {
					return false, errors.New("unexpected nested stream header")
				}
				opened = true
				if err := x.open(t); err != nil {
					return false, err
				}
				continue
			}
			e, err := readStanza(dec, t)
			if err != nil {
				return false, err
			}
			restart, err := x.take(e)
			if err != nil || restart {
				return restart, err
			}
		case xml.EndElement:
			if t.Name.Local == "stream" {
				x.send("</stream:stream>")
				return false, io.EOF
			}
		}
	}
}

func (x *xconn) take(e *elem) (restart bool, err error) {
	x.pmu.Lock()
	defer x.pmu.Unlock()
	return x.stanza(e)
}

func attrOf(t xml.StartElement, name string) string {
	for _, a := range t.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// open answers a stream header with the server's and the features for this stage.
func (x *xconn) open(t xml.StartElement) error {
	x.domain = attrOf(t, "to")
	if x.domain == "" {
		x.domain = x.s.cfg.domain
	}
	head := "<?xml version='1.0'?><stream:stream xmlns='jabber:client' xmlns:stream='" + nsStream +
		"' id='" + randID() + "' from='" + esc(x.domain) + "' version='1.0' xml:lang='en'>"
	// The features as Unity's realm sends them, captured 2026-11-07 (sm offered at both stages).
	features := "<stream:features><mechanisms xmlns='" + nsSASL + "'><mechanism>PLAIN</mechanism></mechanisms><sm xmlns='" +
		nsSM + "'/></stream:features>"
	if x.authed {
		features = "<stream:features><session xmlns='" + nsSession + "'/><bind xmlns='" + nsBind + "'/><sm xmlns='" +
			nsSM + "'/></stream:features>"
	}
	return x.send(head + features)
}

func (x *xconn) stanza(e *elem) (bool, error) {
	switch {
	case e.Local == "auth" && e.Space == nsSASL:
		return x.auth(e)
	case e.Space == nsSM:
		return false, x.streamManagement(e)
	case !x.authed:
		return false, x.send("<failure xmlns='" + nsSASL + "'><not-authorized/></failure>")
	}
	if x.smOn.Load() && (e.Local == "iq" || e.Local == "presence" || e.Local == "message") {
		x.smIn++
	}
	switch {
	case e.Local == "iq":
		return false, x.iq(e)
	case e.Local == "presence":
		return false, x.presence(e)
	case e.Local == "message":
		return false, x.message(e)
	}
	return false, nil
}

// streamManagement is XEP-0198 as Unity's realm answers it (2026-11-07 capture): <enable resume='true'/> gets
// <enabled id resume='true'/>, then the server asks <r/> after every stanza and answers the client's <r/> with
// <a h/>. Resumption is not kept: a <resume/> fails and the client binds anew.
func (x *xconn) streamManagement(e *elem) error {
	switch e.Local {
	case "enable":
		if !x.authed || x.jid == "" || x.smOn.Load() {
			return x.send("<failed xmlns='" + nsSM + "'><unexpected-request xmlns='" + nsStanzas + "'/></failed>")
		}
		resume := ""
		if r := e.attr("resume"); r == "true" || r == "1" {
			resume = " resume='true'"
		}
		err := x.send("<enabled xmlns='" + nsSM + "' id='" + randID() + randID() + "'" + resume + "/>")
		x.smOn.Store(true)
		return err
	case "r":
		if x.smOn.Load() {
			return x.send(fmt.Sprintf("<a xmlns='%s' h='%d'/>", nsSM, x.smIn))
		}
	case "resume":
		return x.send("<failed xmlns='" + nsSM + "'><item-not-found xmlns='" + nsStanzas + "'/></failed>")
	}
	return nil // <a/>: nothing is re-sent, so acks need no bookkeeping
}

// auth checks SASL PLAIN: base64(authzid NUL authcid NUL token). The authcid is the client's to choose; the login
// token's f is the lobby's, so the login is bound to f's node (header).
func (x *xconn) auth(e *elem) (bool, error) {
	// fail refuses the login for why; a line is logged the first time and at each power of two, counted by the
	// peer and the first word of why (the rest can carry a number or a string of the client's).
	fail := func(why, detail string) (bool, error) {
		x.s.warn("login "+x.ip.String()+" "+strings.Fields(why)[0], "%s: a login refused: %s%s", x.ip, why, detail)
		return false, x.send("<failure xmlns='" + nsSASL + "'><not-authorized/></failure>")
	}
	if x.authed {
		return fail("already logged in as "+shown(x.user), "")
	}
	if e.attr("mechanism") != "PLAIN" {
		return fail("not the mechanism PLAIN", "")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(e.Text))
	if err != nil {
		return fail("not base64", "")
	}
	parts := strings.SplitN(string(raw), "\x00", 3)
	if len(parts) != 3 {
		return fail("not PLAIN", "")
	}
	authcid, token := parts[1], parts[2]
	now := x.s.now()
	c, err := checkToken(token, x.s.key, x.s.cfg.issuer, now)
	if err == nil {
		err = x.loginBinds(c, authcid, now)
	}
	if err != nil {
		return fail(err.Error(), ", for "+shown(authcid))
	}
	x.user, x.authed = authcid, true
	if x.s.cfg.dialed && Dialable(c.Host) {
		x.reach = c.Host
	}
	x.s.log.Infof("[voice] %s logged in from %s", shown(x.user), x.ip)
	if err := x.send("<success xmlns='" + nsSASL + "'/>"); err != nil {
		return false, err
	}
	return true, nil
}

// loginBinds is why a login token whose signature checks does not log authcid in (nil when it does): it must be a
// login token, its f must parse and name authcid, and its vxi must be new (taken here, so a token logs in once).
func (x *xconn) loginBinds(c claims, authcid string, now time.Time) error {
	if c.Action != "login" {
		return fmt.Errorf("vxa %q, not login", c.Action)
	}
	node, ok := sipNode(c.From)
	if !ok {
		return errors.New("f does not parse")
	}
	if node != authcid {
		return errors.New("authcid is not the node of f")
	}
	return x.s.replay.use(c, node, x.ip.String(), now)
}

func (x *xconn) reply(e *elem, inner string) error {
	return x.replyFrom(e, firstNonEmpty(e.attr("to"), x.domain), inner)
}

func (x *xconn) replyFrom(e *elem, from, inner string) error {
	return x.send("<iq type='result' id='" + esc(e.attr("id")) + "' to='" + esc(x.jid) + "' from='" + esc(from) + "'>" +
		inner + "</iq>")
}

// iqError answers an iq with an error of this type and stanza condition.
func (x *xconn) iqError(e *elem, typ, cond string) error {
	return x.send("<iq type='error' id='" + esc(e.attr("id")) + "'><error type='" + typ + "'><" + cond +
		" xmlns='" + nsStanzas + "'/></error></iq>")
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if s != "" {
			return s
		}
	}
	return ""
}

func (x *xconn) iq(e *elem) error {
	typ := e.attr("type")
	if typ == "result" || typ == "error" {
		return nil
	}
	switch {
	case e.childNS("bind", nsBind) != nil:
		if x.jid != "" { // one resource per stream: a re-bind would leave the old jid in users
			return x.iqError(e, "cancel", "not-allowed")
		}
		resource := e.childNS("bind", nsBind).child("resource")
		res := "voice"
		if resource != nil && resource.Text != "" {
			res = resource.Text
		}
		x.jid = x.user + "@" + x.domain + "/" + res
		x.s.mu.Lock()
		x.s.users[x.jid] = x
		x.s.mu.Unlock()
		return x.send("<iq type='result' id='" + esc(e.attr("id")) + "'><bind xmlns='" + nsBind + "'><jid>" +
			esc(x.jid) + "</jid></bind></iq>")
	case e.childNS("session", nsSession) != nil:
		return x.reply(e, "<session xmlns='"+nsSession+"'/>")
	case e.childNS("ping", nsPing) != nil:
		return x.reply(e, "")
	case e.childNS("query", nsRoster) != nil && typ == "get":
		return x.replyFrom(e, bare(x.jid), "<query xmlns='"+nsRoster+"'/>")
	case e.childNS("blocklist", nsBlock) != nil && typ == "get":
		return x.replyFrom(e, bare(x.jid), "<blocklist xmlns='"+nsBlock+"'/>")
	case e.childNS("invite", nsVivox) != nil && typ == "set":
		return x.invite(e, e.childNS("invite", nsVivox))
	case e.childNS("chan_add", nsVivox) != nil && typ == "set":
		inv := e.childNS("chan_add", nsVivox)
		if x.roomRefused("chan_add", bare(e.attr("to"))) {
			return x.iqError(e, "auth", "forbidden")
		}
		return x.reply(e, "<chan_add xmlns='"+nsVivox+"' callid='"+esc(inv.attr("callid"))+"'/>")
	}
	return x.reply(e, "")
}

// roomRefused reports whether a stanza for room is turned away (and logs it): the connection must have joined it.
func (x *xconn) roomRefused(what, room string) bool {
	why := ""
	switch _, joined := x.joined[room]; {
	case room == "" || room == x.domain:
		why = "it names no room"
	case !joined:
		why = "the room is not joined"
	default:
		return false
	}
	x.s.warn("room "+x.user+" "+what+" "+why, "%s: %s refused: %s", shown(x.user), what, why)
	return true
}

// invite opens media for a call and answers with the server's SDP.
func (x *xconn) invite(e, inv *elem) error {
	callid := inv.attr("callid")
	room := bare(e.attr("to"))
	if x.roomRefused("an invite", room) {
		return x.iqError(e, "auth", "forbidden")
	}
	if old := x.legs[callid]; old != nil {
		old.close("a new invite of the call")
		delete(x.legs, callid)
	}
	l, err := x.s.media.open(callid, room, x.user, resourceOf(x.jid), x.reach, x.ip)
	var limit callLimit
	switch {
	case errors.As(err, &limit): // counted by the limit, whoever reaches it
		x.s.warn("call limit "+limit.of, "a call refused: %v", err)
		return x.iqError(e, "wait", "resource-constraint")
	case err != nil:
		x.s.log.Warnf("[voice] %s: an invite refused: %v", shown(x.user), err)
		return x.iqError(e, "wait", "resource-constraint")
	}
	x.legs[callid] = l
	var idb [4]byte
	rand.Read(idb[:])
	ip := x.reach
	if ip == "" {
		ip = x.s.media.answerIP()
	}
	answer, err := answerSDP(inv.Text, ip, l.port, uint32(idb[0])<<24|uint32(idb[1])<<16|uint32(idb[2])<<8|uint32(idb[3]))
	if err != nil {
		x.s.warn("offer "+x.user, "%s: an offer refused: %v", shown(x.user), err)
		l.close("a bad offer")
		delete(x.legs, callid)
		return x.iqError(e, "modify", "bad-request")
	}
	v := "" // Unity's realm echoes the offer's protocol version (v='2' from the 1.74 game)
	if inv.attr("v") != "" {
		v = " v='" + esc(inv.attr("v")) + "'"
	}
	return x.reply(e, "<invite xmlns='"+nsVivox+"' callid='"+esc(callid)+"'"+v+">"+esc(answer)+"</invite>")
}

// bare is a jid without its resource.
func bare(jid string) string {
	if i := strings.IndexByte(jid, '/'); i >= 0 {
		return jid[:i]
	}
	return jid
}

func resourceOf(jid string) string {
	if i := strings.IndexByte(jid, '/'); i >= 0 {
		return jid[i+1:]
	}
	return ""
}

// presence handles MUC joins and leaves; other presence is dropped.
func (x *xconn) presence(e *elem) error {
	to := e.attr("to")
	room, nick := bare(to), resourceOf(to)
	if to == "" || !strings.Contains(room, "@") {
		return nil
	}
	if e.attr("type") == "unavailable" {
		x.leave(room)
		return nil
	}
	joined, update := x.joined[room]
	if update {
		nick = joined // an update in a room already joined: same nick, no token
	} else {
		if nick == "" {
			nick = x.user
		}
		if len(x.joined) >= maxRoomsPerConn {
			return x.joinRefused(e, room, nick, "wait", "resource-constraint", fmt.Sprintf("%d rooms already", len(x.joined)))
		}
		if why := x.roomName(room, nick); why != "" {
			return x.joinRefused(e, room, nick, "modify", "not-acceptable", why)
		}
		if why := x.joinToken(e, room); why != "" {
			return x.joinRefused(e, room, nick, "auth", "not-authorized", why)
		}
	}
	// Of what the client put in its presence only the library's own <m xmlns='urn:vivox:presence'> (its display name,
	// <audio/> once its media is up; Unity's realm and the 1.74 game sent nothing else, 2026-11-07) goes to the others:
	// the occupant data they read is the server's <x xmlns='http://jabber.org/protocol/muc#user'> item alone.
	var extra strings.Builder
	for _, k := range e.Kids {
		if k.Space == nsVxPres && k.Local == "m" {
			extra.WriteString(k.String())
		}
	}
	name := ""
	if d := e.childNS("m", nsVxPres).child("display_name"); d != nil {
		name = strings.TrimSpace(d.Text)
	}
	// the others' copy, made once, their address apart: its whole length is what relay bounds
	head, tail := mucPresenceParts(room, nick, x.jid, "", extra.String(), name)
	size := len(head) + len(tail)
	if update { // answered always (the library waits for its id); only the copies to the others are bounded
		return x.presenceUpdate(e, room, nick, extra.String(), name, head, tail, x.relay("a presence update", size))
	}
	if size > x.s.relayMax {
		x.relay("a join's presence", size) // counted and logged
		return x.joinRefused(e, room, nick, "modify", "not-acceptable", fmt.Sprintf("its presence holds %d bytes", size))
	}
	x.s.mu.Lock()
	occupants := x.s.rooms[room]
	if o := occupants[nick]; o != nil && o != x && o.user != x.user {
		x.s.mu.Unlock()
		return x.joinRefused(e, room, nick, "cancel", "conflict", "the nick is another user's")
	}
	created := occupants == nil
	if created {
		occupants = map[string]*xconn{}
		x.s.rooms[room] = occupants
	}
	occupants[nick] = x // the same user's new connection takes its nick over (a reconnect)
	others := make(map[string]*xconn, len(occupants))
	for n, o := range occupants {
		others[n] = o
	}
	x.s.mu.Unlock()
	x.joined[room] = nick
	x.s.log.Infof("[voice] %s joined %s (%d in it)", shown(x.user), shown(room), len(others))
	for n, o := range others {
		if o == x {
			continue
		}
		oextra, oname := o.lastExtra(room)
		x.send(mucPresence(room, n, o.jid, x.jid, "", oextra, oname))
		o.send(head + esc(o.jid) + tail)
	}
	x.setExtra(room, extra.String(), name)
	// Self presence as Unity's realm sends it (2026-11-07 capture): 110 (this is you), 100 (real jids are shown) and
	// 201 when this join created the room; the item carries display_name.
	status := "<status code='110'/><status code='100'/>"
	if created {
		status += "<status code='201'/>"
	}
	if err := x.send(withID(mucPresence(room, nick, x.jid, x.jid, status, extra.String(), name), e.attr("id"))); err != nil {
		return err
	}
	// XEP-0045 7.2.15: after the occupants' presence the room sends its subject, which ends the join; Unity's realm
	// sends it with an empty body as well.
	return x.send("<message type='groupchat' from='" + esc(room) + "' to='" + esc(x.jid) + "'><subject/><body/></message>")
}

// presenceUpdate is a presence to a room already joined (the game sends <m><audio/>...</m> once its media is up):
// Unity's realm (2026-11-07 capture) answers the sender with its own presence carrying the stanza's id and status
// 110+100, and no subject; the 1.74 library tracks that id (its join "expired" after 10 s without it). The others get
// the new presence without status.
// head and tail are the others' copy, their address apart (mucPresenceParts); relayed is false when the sender is over
// what it may have relayed (relay): the others then get nothing, and the sender still gets its answer, which its library
// needs to keep the room (an update unanswered is a join that expires).
func (x *xconn) presenceUpdate(e *elem, room, nick, extra, name, head, tail string, relayed bool) error {
	x.setExtra(room, extra, name)
	if relayed {
		x.s.mu.Lock()
		var others []*xconn
		for _, o := range x.s.rooms[room] {
			if o != x {
				others = append(others, o)
			}
		}
		x.s.mu.Unlock()
		for _, o := range others {
			o.send(head + esc(o.jid) + tail)
		}
	}
	return x.send(withID(mucPresence(room, nick, x.jid, x.jid, "<status code='110'/><status code='100'/>", extra, name),
		e.attr("id")))
}

// withID puts the id of the stanza being answered on a presence (Unity's realm echoes it).
func withID(presence, id string) string {
	if id == "" {
		return presence
	}
	return strings.Replace(presence, "<presence ", "<presence id='"+esc(id)+"' ", 1)
}

// joinToken checks the join token of a MUC join (header) and says why it does not let this user in ("" when it does).
// A token that passes is taken (its vxi).
func (x *xconn) joinToken(e *elem, room string) string {
	token := ""
	if p := e.childNS("x", nsMUC).child("password"); p != nil {
		token = strings.TrimSpace(p.Text)
	}
	if token == "" {
		return "no password"
	}
	now := x.s.now()
	c, err := checkToken(token, x.s.key, x.s.cfg.issuer, now)
	if err == nil {
		err = x.joinBinds(c, room, now)
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// joinBinds is why a checked token does not let this user into room (nil when it does).
func (x *xconn) joinBinds(c claims, room string, now time.Time) error {
	if c.Action != "join" && c.Action != "join_muted" {
		return fmt.Errorf("vxa %q, not join", c.Action)
	}
	node, ok := sipNode(c.From)
	if !ok {
		return errors.New("f does not parse")
	}
	if node != x.user {
		return errors.New("f names another user")
	}
	channel, ok := sipNode(c.To)
	if !ok {
		return errors.New("t does not parse")
	}
	if local, _, _ := strings.Cut(room, "@"); channel != local {
		return errors.New("t names another room")
	}
	if x.s.isVoided(c, node, channel) {
		return errors.New("signed before the account left the room")
	}
	return x.s.replay.use(c, node, x.ip.String(), now)
}

// joinRefused answers a join with a MUC error presence (XEP-0045 7.2) to the joiner alone, and logs it.
func (x *xconn) joinRefused(e *elem, room, nick, errType, cond, why string) error {
	x.s.warn("join "+x.user+" "+strings.Fields(why)[0], "%s: the join of %s refused: %s", shown(x.user), shown(room), why)
	id := ""
	if v := e.attr("id"); v != "" {
		id = " id='" + esc(v) + "'"
	}
	return x.send("<presence from='" + esc(room+"/"+nick) + "' to='" + esc(x.jid) + "' type='error'" + id +
		"><x xmlns='" + nsMUC + "'/><error type='" + errType + "'><" + cond + " xmlns='" + nsStanzas +
		"'/></error></presence>")
}

// setExtra keeps a connection's last presence payload per room, so later joiners see it.
func (x *xconn) setExtra(room, v, name string) {
	x.emu.Lock()
	defer x.emu.Unlock()
	if v == "" && name == "" {
		delete(x.extra, room)
		delete(x.names, room)
		return
	}
	x.extra[room], x.names[room] = v, name
}

func (x *xconn) lastExtra(room string) (extra, name string) {
	x.emu.Lock()
	defer x.emu.Unlock()
	return x.extra[room], x.names[room]
}

// mucItem is the occupant item as Unity's realm writes it: display_name (when the joiner gave one) and the real jid.
func mucItem(role, realJID, name string) string {
	dn := ""
	if name != "" {
		dn = " display_name='" + esc(name) + "'"
	}
	return "<item affiliation='none'" + dn + " jid='" + esc(realJID) + "' role='" + role + "'/>"
}

func mucPresence(room, nick, realJID, to, status, extra, name string) string {
	head, tail := mucPresenceParts(room, nick, realJID, status, extra, name)
	return head + esc(to) + tail
}

// mucPresenceParts is an occupant's presence written once, all but the recipient's address, which goes between them.
func mucPresenceParts(room, nick, realJID, status, extra, name string) (head, tail string) {
	return "<presence from='" + esc(room+"/"+nick) + "' to='", "'>" + extra + "<x xmlns='" + nsMUCUser + "'>" +
		mucItem("participant", realJID, name) + status + "</x></presence>"
}

// The longest nick and room (its bare address) a join may name: the library's are its user (".<issuer>.<user>.", some
// 30 bytes) and its channel's room (some 80 bytes).
const (
	maxNick = 128
	maxRoom = 256
)

// roomName says why a join may not name room and nick ("" when it may): one longer than maxRoom or maxNick, or a room
// on another domain than the server's MUC one (muc.<domain>).
func (x *xconn) roomName(room, nick string) string {
	switch _, domain, _ := strings.Cut(room, "@"); {
	case len(room) > maxRoom:
		return fmt.Sprintf("a room of %d bytes, more than %d", len(room), maxRoom)
	case len(nick) > maxNick:
		return fmt.Sprintf("a nick of %d bytes, more than %d", len(nick), maxNick)
	case domain != "muc."+x.s.cfg.domain:
		return "a room on another domain than muc." + x.s.cfg.domain
	}
	return ""
}

func (x *xconn) leave(room string) {
	nick, ok := x.joined[room]
	if !ok {
		return
	}
	delete(x.joined, room)
	_, name := x.lastExtra(room)
	x.setExtra(room, "", "")
	x.s.mu.Lock()
	occupants := x.s.rooms[room]
	held := occupants[nick] == x // false when the same user's new connection took the nick over
	if held {
		delete(occupants, nick)
		if len(occupants) == 0 {
			delete(x.s.rooms, room)
		}
	}
	var others []*xconn
	for _, o := range occupants {
		others = append(others, o)
	}
	x.s.mu.Unlock()
	gone := func(to, status string) string {
		return "<presence from='" + esc(room+"/"+nick) + "' to='" + esc(to) + "' type='unavailable'><x xmlns='" +
			nsMUCUser + "'>" + mucItem("none", x.jid, name) + status + "</x></presence>"
	}
	if held {
		for _, o := range others {
			o.send(gone(o.jid, ""))
		}
	}
	x.send(gone(x.jid, "<status code='110'/><status code='100'/>"))
	for id, l := range x.legs {
		if l.room == room {
			l.close("its player left the room")
			delete(x.legs, id)
		}
	}
	x.s.log.Infof("[voice] %s left %s", shown(x.user), shown(room))
}

// message relays group chat to a room the sender joined and chat to a connected user.
func (x *xconn) message(e *elem) error {
	to := e.attr("to")
	body := e.child("body")
	if body == nil {
		return nil
	}
	room := bare(to)
	group := e.attr("type") == "groupchat"
	if group && x.roomRefused("a group message", room) {
		return nil
	}
	x.s.mu.Lock()
	var targets []*xconn
	if group {
		for _, o := range x.s.rooms[room] {
			targets = append(targets, o)
		}
	} else if u := x.s.users[to]; u != nil {
		targets = append(targets, u)
	}
	x.s.mu.Unlock()
	from := x.jid
	if nick, ok := x.joined[room]; ok && group {
		from = room + "/" + nick
	}
	// written once, the recipient's address apart: what each copy holds of the sender's is bounded as written
	head := "<message type='" + esc(firstNonEmpty(e.attr("type"), "chat")) + "' from='" + esc(from) + "' to='"
	tail := "'><body>" + esc(body.Text) + "</body></message>"
	if !x.relay("a message", len(head)+len(tail)) {
		return nil
	}
	for _, o := range targets {
		o.send(head + esc(o.jid) + tail)
	}
	return nil
}

func (x *xconn) cleanup() {
	x.pmu.Lock()
	defer x.pmu.Unlock()
	// each part on its own: one that fails leaves the player in no other room, call or list
	for room := range x.joined {
		tasks.Contain(x.s.log, "a voice connection's leave", func() { x.leave(room) })
	}
	for id, l := range x.legs {
		tasks.Contain(x.s.log, "a voice connection's call end", func() { l.close("its player disconnected") })
		delete(x.legs, id)
	}
	x.s.mu.Lock()
	if x.jid != "" && x.s.users[x.jid] == x {
		delete(x.s.users, x.jid)
	}
	x.s.mu.Unlock()
}

// shownMax is how much of a client's string a log line shows.
const shownMax = 96

// shown is a client's string as a log line shows it: quoted, a token in it hidden, cut to shownMax bytes.
func shown(s string) string {
	if i := strings.Index(s, "e30."); i >= 0 { // a Vivox token: base64url("{}") "." ...
		s = s[:i] + "<token>"
	}
	if len(s) > shownMax {
		cut := shownMax
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + fmt.Sprintf("...(%d bytes)", len(s))
	}
	return strconv.Quote(s)
}
