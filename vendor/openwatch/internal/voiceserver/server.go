// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package voiceserver is OpenWatch's own voice server, the built-in provider of voice chat (local/voice.json with
// "provider": "builtin"), in place of the Vivox cloud. The 1.74 client's voice library (vivoxsdk 5.18) is left as it is:
// the lobby's 51500 hands it an API base on this server instead of Vivox's, and the server answers what the library
// asks of a Vivox realm, in three parts:
//
// - HTTP (web.go): the library reads <API base>/viv_get_prelogin.php before it logs in, a VCConfiguration that names
// its XMPP server, and posts its telemetry to the hosts that answer names;
// - XMPP (xmpp.go): the login with the lobby's login token, the channels as MUC rooms joined with the lobby's join
// token, and the media offer of each call;
// - media (media.go): one UDP port per call, a relay of each sender's voice frames to the others of the room, the
// roster frames that tell each member who each voice sender is, and the keepalives.
//
// The tokens are the lobby's (internal/voice signs them with the key this server checks them with), so a player reaches
// only the account and the channels the lobby signed for. Anyone who reaches the ports is refused everything else: a
// login is bound to the user its token names and each token is taken once, media and chat reach only joined rooms, a
// call's audio is taken only from its player's own address and by its own frames, and connections, stanza sizes, rooms,
// and calls per account and per address are capped (xmpp.go, media.go).
package voiceserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	stdlog "log"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"openwatch/internal/logx"
	"openwatch/internal/tasks"
)

// The default ports, which the lobby's settings (internal/voice) may change.
const (
	DefaultXMPPPort   = 5222  // TCP, the standard XMPP client port, which the prelogin names
	DefaultHTTPPort   = 13729 // TCP, the API base's port, beside the lobby's 13724, the sign-in's 13726 and the game's 13730
	DefaultMediaFirst = 3850  // UDP, the first port of the media range, one port per call
	DefaultMediaLast  = 4105  // 256 calls
)

// MaxMediaPorts is the widest media range: one port per call.
const MaxMediaPorts = 4096

// LoopbackMediaPorts is how many ports of its media range a voice server on loopback uses: a game reaches this PC's own
// addresses only port by port, beside the request's other entries (the DLL holds 64). A hosted server uses its whole range and
// keeps these for the players who reach no others (mediaServer.open).
const LoopbackMediaPorts = 40

// Config is what the server is started with.
type Config struct {
	// Bind is the IPv4 address the ports listen on: 127.0.0.1 for a game of this PC, 0.0.0.0 (or an interface's
	// address) for players of other PCs, as the lobby's.
	Bind string
	// PublicHost is the address or host name players reach the server at: the prelogin names it as the XMPP server
	// and an SDP answer as the media address (a name is resolved for each answer, at most once a minute, IPv4 only).
	PublicHost string
	// Dialed is a hosted server with no public host of its own: each player reaches it at the host its launcher dialed
	// for sign-in, as the lobby and the game server are reached (signon JoinHost). The prelogin names the host the
	// request came to, and a call is answered with the host the login token names (claim h); PublicHost answers what
	// names none.
	Dialed bool
	// XMPPPort and HTTPPort are the TCP ports, MediaPorts the UDP range [first, last]; 0 takes the default, and a
	// negative TCP port one the system picks (the tests').
	XMPPPort, HTTPPort int
	MediaPorts         [2]int
	// Issuer and Domain are the tokens' issuer, checked at every login and join, and the realm the users' and
	// channels' SIP addresses end in.
	Issuer, Domain string
	// Key is the tokens' HS256 key, the lobby's; the server does not start without one.
	Key []byte
	// CallsPerAddress is how many calls one address holds at once; 0 takes DefaultCallsPerAddress.
	CallsPerAddress int
	// TokenSeconds is how long the lobby's tokens live (internal/voice Config.TokenSeconds): a Leave voids the join tokens
	// of the room that the lobby signed before it. 0 voids none.
	TokenSeconds int
	// Log takes the server's lines, "[voice] ..."; nil logs nothing.
	Log logx.Logger
}

// settings are what the XMPP and media parts run with.
type settings struct {
	domain, issuer string
	// mediaIP is the address the SDP answers name; with mediaHost, the fallback when the name does not resolve.
	mediaIP, mediaHost string
	mediaBind          string
	mediaPorts         [2]int // the UDP range, one port per call
	dialed             bool   // Config.Dialed
	callsPerIP         int    // calls of one address at once
	tokenSeconds       int    // how long the lobby's tokens live
	maxConns           int    // concurrent XMPP connections; more are closed at accept
	maxConnsPerIP      int    // concurrent XMPP connections of one remote IP
}

const (
	// defaultMaxConns is the least XMPP connections in all; a server with more media ports takes one for each.
	defaultMaxConns = 64
	// defaultMaxConnsPerIP is the XMPP connections of one address, a player each: as many as its calls allow players
	// (calls_per_address over callsPerAccount) when that is more.
	defaultMaxConnsPerIP = 8
	// idleTimeout closes a connection that sends nothing for this long; the library pings every 10 s (the prelogin's
	// XmppPingIntervalSeconds).
	idleTimeout = 300 * time.Second
)

// lookupIPv4 resolves a host name (the tests replace it).
var lookupIPv4 = func(ctx context.Context, host string) ([]net.IP, error) {
	return net.DefaultResolver.LookupIP(ctx, "ip4", host)
}

// port is p, def for 0, and 0 (the system picks) for a negative p.
func port(p, def int) int {
	switch {
	case p == 0:
		return def
	case p < 0:
		return 0
	}
	return p
}

// settings checks the config and gives the parts' settings. The public host's address is looked up once here when it
// is a name, so that an answer has an address to fall back on.
func (c Config) settings() (settings, error) {
	if len(c.Key) == 0 {
		return settings{}, errors.New("voice server: no key")
	}
	if c.Issuer == "" || c.Domain == "" {
		return settings{}, errors.New("voice server: no issuer or domain")
	}
	if ip, err := netip.ParseAddr(c.Bind); err != nil || !ip.Is4() {
		return settings{}, fmt.Errorf("voice server: bind %q is not an IPv4 address", c.Bind)
	}
	media := c.MediaPorts
	if media == [2]int{} {
		media = [2]int{DefaultMediaFirst, DefaultMediaLast}
	}
	if media[0] < 1 || media[1] > 65535 || media[1] < media[0] || media[1]-media[0]+1 > MaxMediaPorts {
		return settings{}, fmt.Errorf("voice server: media ports %d-%d are not a range of 1 to %d ports", media[0], media[1], MaxMediaPorts)
	}
	perIP := c.CallsPerAddress
	if perIP == 0 {
		perIP = DefaultCallsPerAddress
	}
	if perIP < 1 || perIP > MaxMediaPorts {
		return settings{}, fmt.Errorf("voice server: %d calls per address is not from 1 to %d", perIP, MaxMediaPorts)
	}
	s := settings{domain: c.Domain, issuer: c.Issuer, mediaBind: c.Bind, mediaPorts: media, dialed: c.Dialed, callsPerIP: perIP,
		tokenSeconds: c.TokenSeconds, maxConns: max(defaultMaxConns, media[1]-media[0]+1),
		maxConnsPerIP: min(max(defaultMaxConnsPerIP, (perIP+callsPerAccount-1)/callsPerAccount), defaultMaxConns/2)}
	if ip, err := netip.ParseAddr(c.PublicHost); err == nil {
		if !ip.Is4() {
			return settings{}, fmt.Errorf("voice server: public host %s is not an IPv4 address", c.PublicHost)
		}
		s.mediaIP = ip.String()
		return s, nil
	}
	if c.PublicHost == "" {
		return settings{}, errors.New("voice server: no public host")
	}
	ctx, cancel := context.WithTimeout(context.Background(), mediaHostTimeout)
	defer cancel()
	ips, err := lookupIPv4(ctx, c.PublicHost)
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			s.mediaIP, s.mediaHost = v4.String(), c.PublicHost
			return s, nil
		}
	}
	return settings{}, fmt.Errorf("voice server: public host %s has no IPv4 address: %v", c.PublicHost, err)
}

// quiet is the Logger of a server given none.
type quiet struct{}

func (quiet) Infof(string, ...any) {}
func (quiet) Warnf(string, ...any) {}

// Server is a running voice server.
type Server struct {
	log   logx.Logger
	media *mediaServer
	xmpp  *xmppServer
	web   *http.Server
	xln   net.Listener
	hln   net.Listener
	wg    sync.WaitGroup
	once  sync.Once
}

// Start starts the server and returns once its TCP ports listen (a call's media port listens from its invite on).
func Start(cfg Config) (*Server, error) {
	st, err := cfg.settings()
	if err != nil {
		return nil, err
	}
	log := cfg.Log
	if log == nil {
		log = quiet{}
	}
	xln, err := net.Listen("tcp4", net.JoinHostPort(cfg.Bind, strconv.Itoa(port(cfg.XMPPPort, DefaultXMPPPort))))
	if err != nil {
		return nil, fmt.Errorf("voice server: the XMPP port: %w", err)
	}
	hln, err := net.Listen("tcp4", net.JoinHostPort(cfg.Bind, strconv.Itoa(port(cfg.HTTPPort, DefaultHTTPPort))))
	if err != nil {
		xln.Close()
		return nil, fmt.Errorf("voice server: the HTTP port: %w", err)
	}
	s := &Server{log: log, xln: xln, hln: hln}
	s.media = newMediaServer(st, log)
	s.xmpp = newXMPPServer(st, cfg.Key, log, s.media)
	s.web = &http.Server{Handler: newWeb(cfg.PublicHost, addrPort(xln).Port(), addrPort(hln).Port(), cfg.Domain, cfg.Dialed),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second,
		IdleTimeout: 60 * time.Second, MaxHeaderBytes: 8 << 10, ErrorLog: stdlog.New(io.Discard, "", 0)}
	s.wg.Add(2)
	go func() {
		defer s.wg.Done()
		tasks.Contain(log, "the voice server", func() { s.xmpp.serve(xln) })
	}()
	go func() {
		defer s.wg.Done()
		tasks.Contain(log, "the voice server's pages", func() { s.web.Serve(hln) })
	}()
	return s, nil
}

func addrPort(l net.Listener) netip.AddrPort { return l.Addr().(*net.TCPAddr).AddrPort() }

// Dialable is an address a player may be sent to dial for voice: an IPv4 address that is neither unspecified nor
// multicast nor broadcast. A launcher signs in with the IPv4 address it dialed, a typed name too (signon), so the
// server never looks up a name a player gives it.
func Dialable(host string) bool {
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Is4() && !ip.IsUnspecified() && !ip.IsMulticast() && ip != netip.AddrFrom4([4]byte{255, 255, 255, 255})
}

// MediaPorts is the UDP range the calls' ports come from.
func (s *Server) MediaPorts() (first, last int) { return s.media.lo, s.media.hi }

// Vouch takes the datagrams from socket as from's until done is called: socket is a relay of this PC's that carries
// the media of a player whose XMPP connection came from from (dgramtcp.Ports, the streams of players in an SSH
// tunnel), whose datagrams a call takes only from that address.
func (s *Server) Vouch(socket netip.AddrPort, from netip.Addr) (done func()) {
	s.media.vouched.Store(socket, from)
	return func() { s.media.vouched.CompareAndDelete(socket, from) }
}

// XMPPAddr is the address the XMPP port listens on.
func (s *Server) XMPPAddr() netip.AddrPort { return addrPort(s.xln) }

// HTTPAddr is the address the HTTP port listens on.
func (s *Server) HTTPAddr() netip.AddrPort { return addrPort(s.hln) }

// Leave takes the account whose Vivox user name is user (internal/voice UserName) out of the channel named channel (the
// name its SIP address carries, internal/voice ChannelName): its connections leave the room as their own leave would,
// the others are told, and its calls in it end. It returns how many rooms it left. The lobby calls it when the account
// is no longer a member of the party or team of that channel, or may no longer talk there (a silence): a join of it
// again needs a join token signed after the leave, so one the account was given before it is refused.
func (s *Server) Leave(user, channel string) int {
	return s.xmpp.leaveRoom("."+s.xmpp.cfg.issuer+"."+user+".", "confctl-g-"+s.xmpp.cfg.issuer+"."+channel)
}

// Close stops the server: its ports, every connection and every call. It returns once all have stopped.
func (s *Server) Close() error {
	s.once.Do(func() {
		s.xln.Close()
		s.web.Close()
		s.xmpp.closeAll()
		s.wg.Wait()
		s.xmpp.wait()
		s.media.closeAll()
	})
	return nil
}
