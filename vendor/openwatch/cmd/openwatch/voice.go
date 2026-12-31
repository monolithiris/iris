// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"openwatch/internal/launcher"
	"openwatch/internal/logx"
	"openwatch/internal/signon"
	"openwatch/internal/voice"
	"openwatch/internal/voiceserver"
)

// minServerVoicePrefixBits caps the broadest CIDR range a remote server's Vivox welcome may request (/20 = 4096 IPs).
const minServerVoicePrefixBits = 20

// voiceLookupWait bounds the lookup of each voice host name at the launch.
const voiceLookupWait = 5 * time.Second

// voiceAddressesPerName is how many of a voice host's addresses the request takes, so that the names cannot fill the
// allow-list.
const voiceAddressesPerName = 8

// lookupHost resolves a voice host name on this PC (the tests replace it).
var lookupHost = func(ctx context.Context, name string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", name)
}

// voiceJoin is the server a game joins: the lobby address its welcome names (host:port), the address the sign-in's
// connection reached (signon.Session.Reached), and the voice part of the welcome (nil from a server without voice or
// older than it).
type voiceJoin struct {
	lobby   string
	reached netip.Addr
	welcome *signon.VoiceWelcome
}

// withVoice adds to the DLL's request what the game's voice component reaches, from the voice settings at path: their
// host names, the addresses those names have now (the game's own lookups may give others, which then need a range),
// their ranges, WinHTTP sessions and binds to every interface. No settings: the request as it was. A name that does not resolve is logged, not
// fatal.
//
// With the built-in server the game reaches one address (builtinVoiceAddr): every port of a remote one, the voice ports
// only on this PC's own (withBuiltinVoice). join is the server a game joins, nil for a game of this PC's own server (play), whose voice
// server is on loopback. When the built-in server's address cannot be taken, voice is off for the game and the request
// stays as it was.
//
// A game that joins and has no settings of its own takes the server's, from its welcome (join.welcome): what a server
// names is taken only where it may lead the game (builtinVoiceAddr, and only public addresses and ranges for the
// Vivox cloud).
func withVoice(r launcher.Request, path string, join *voiceJoin, log logx.Logger) (launcher.Request, error) {
	got, _, err := withVoicePolicy(r, path, join, log)
	return got, err
}

func withVoicePolicy(r launcher.Request, path string, join *voiceJoin, log logx.Logger) (launcher.Request, lobbyVoicePolicy, error) {
	cfg, err := voice.LoadNetwork(path)
	if err != nil {
		return r, lobbyVoicePolicy{}, err
	}
	fromServer := false
	if cfg == nil && join != nil && join.welcome != nil {
		if cfg, err = welcomeVoice(join.welcome); err != nil {
			log.Warnf("[voice] The server's voice settings do not read (%v): voice chat is off for this game", err)
			return r, lobbyVoicePolicy{}, nil
		}
		fromServer = true
	}
	if cfg == nil {
		return r, lobbyVoicePolicy{}, nil
	}
	orig := r
	beforeAllow, beforeNets := len(r.Allow), len(r.Nets)
	var builtinAddr netip.Addr
	var blockedLobby netip.AddrPort
	if fromServer && join != nil {
		if ap, apErr := netip.ParseAddrPort(join.lobby); apErr == nil {
			blockedLobby = netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
		}
	}
	if cfg.Builtin() {
		if fromServer && cfg.PublicHost != "" && blockedRemoteVoiceDomain(cfg.PublicHost) {
			log.Warnf("[voice] The server's voice host %s is a disallowed domain: voice chat is off for this game", cfg.PublicHost)
			return orig, lobbyVoicePolicy{}, nil
		}
		addr, ok := builtinVoiceAddr(cfg, join, fromServer, log)
		if !ok {
			return orig, lobbyVoicePolicy{}, nil
		}
		if r, ok = withBuiltinVoiceChecked(r, cfg, addr, blockedLobby, log); !ok {
			return orig, lobbyVoicePolicy{}, nil
		}
		builtinAddr = addr
	}
	nets, err := cfg.Networks()
	if err != nil {
		return r, lobbyVoicePolicy{}, err
	}
	for _, p := range nets {
		if fromServer {
			if !publicNetwork(p) {
				log.Warnf("[voice] The server's voice range %s holds addresses that are not public: left out", p)
				continue
			}
			if p.Bits() < minServerVoicePrefixBits {
				log.Warnf("[voice] The server's voice range %s is broader than /%d: left out", p, minServerVoicePrefixBits)
				continue
			}
			if prefixContainsThisPC(p) {
				log.Warnf("[voice] The server's voice range %s includes an address of this PC: left out", p)
				continue
			}
		}
		if len(r.Nets) >= launcher.MaxNets {
			log.Warnf("[voice] Voice range limit (%d) reached: leaving out %s", launcher.MaxNets, p)
			break
		}
		r.Nets = append(r.Nets, launcher.AllowNet{Prefix: p})
	}
	var approvedNames []string
	for _, name := range cfg.Names() {
		if fromServer && blockedRemoteVoiceDomain(name) {
			log.Warnf("[voice] The server's voice host %s is a disallowed domain: left out", name)
			continue
		}
		approvedNames = append(approvedNames, name)
		if !slices.Contains(r.Names, name) {
			if len(r.Names) >= launcher.MaxNames {
				log.Warnf("[voice] Voice host name limit (%d) reached: leaving out %s", launcher.MaxNames, name)
				continue
			}
			r.Names = append(r.Names, name)
		}
		if cfg.Builtin() && name == cfg.PublicHost {
			continue // its ports only (withBuiltinVoice), not every port of its addresses
		}
		ctx, cancel := context.WithTimeout(context.Background(), voiceLookupWait)
		addrs, err := lookupHost(ctx, name)
		cancel()
		if err != nil {
			log.Warnf("[voice] %s does not resolve now (%v): the game reaches it only through a range of the voice settings", name, err)
			continue
		}
		for _, addr := range addrs[:min(len(addrs), voiceAddressesPerName)] {
			u := addr.Unmap()
			if fromServer && (!publicIPv4(u) || thisPC(u)) { // a server's voice hosts: public non-local IPv4 addresses only
				log.Warnf("[voice] The server's voice host %s is at %s, which is not a permitted remote IPv4 address: left out", name, addr)
				continue
			}
			allow := launcher.Allow{Addr: u}
			if !slices.Contains(r.Allow, allow) {
				if len(r.Allow) >= launcher.MaxAllow {
					log.Warnf("[voice] Voice address allow-list limit (%d) reached: leaving out %s", launcher.MaxAllow, u)
					break
				}
				r.Allow = append(r.Allow, allow)
			}
		}
	}
	if fromServer && !cfg.Builtin() && len(r.Allow) == beforeAllow && len(r.Nets) == beforeNets {
		log.Warnf("[voice] No permitted voice addresses remained from the server's welcome: voice chat is off for this game")
		return orig, lobbyVoicePolicy{}, nil
	}
	r.HTTPSessions = true  // the Vivox SDK reaches its server over WinHTTP
	r.WildcardBinds = true // and binds its sockets to every interface: on loopback they reach no server
	log.Infof("[voice] The game may reach %d voice host names and %d ranges", len(r.Names)-len(orig.Names), len(r.Nets)-beforeNets)
	pol := lobbyVoicePolicy{Enabled: true, Builtin: cfg.Builtin()}
	if cfg.Builtin() {
		pol.BuiltinAddr = builtinAddr
		pol.PublicHost = cfg.PublicHost
		pol.HTTPPort = cfg.HTTPPort
		if pol.HTTPPort == 0 {
			pol.HTTPPort = voiceserver.DefaultHTTPPort
		}
	} else {
		pol.VivoxNames = approvedNames
		pol.VivoxPort = 443
		if u, uErr := url.Parse(cfg.Server); uErr == nil && u.Port() != "" {
			if p, pErr := strconv.Atoi(u.Port()); pErr == nil && p > 0 {
				pol.VivoxPort = p
			}
		}
	}
	return r, pol, nil
}

// builtinVoiceAddr is the address of the built-in voice server the game may reach: loopback for play; for join, the
// first IPv4 address of public_host when the player's own settings name one, else the address the server names (the
// host its welcome's voice part names, or its lobby address). A server can name any address, its lobby's too, so that
// one of this PC's own addresses (loopback too, public or not) is taken only when the player joined this PC itself; any other is taken when it is public, and one that is not (a private, shared or link-local one) only
// when it is the very address the player's sign-in reached (a name is never looked up again for it: it may resolve to
// another address the second time). A server cannot open this PC or another machine of the player's network to
// the game.
func builtinVoiceAddr(cfg *voice.Config, join *voiceJoin, fromServer bool, log logx.Logger) (netip.Addr, bool) {
	if join == nil {
		if cfg.PublicHost != "" {
			log.Warnf("[voice] public_host %s is for a game that joins; this game's server is on this PC", cfg.PublicHost)
		}
		return netip.MustParseAddr(signon.Loopback), true
	}
	if cfg.PublicHost != "" && !fromServer {
		addr, err := firstIPv4(cfg.PublicHost)
		if err != nil || addr.IsUnspecified() || addr.IsMulticast() || addr == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
			log.Warnf("[voice] The voice server %s has no usable IPv4 address now (%v): voice chat is off for this game", cfg.PublicHost, err)
			return netip.Addr{}, false
		}
		return addr, true
	}
	host := cfg.PublicHost
	if host == "" {
		host = joinedHost(join.lobby)
	}
	addr, err := firstIPv4(host)
	if err != nil {
		log.Warnf("[voice] The server's voice host %s has no IPv4 address now (%v): voice chat is off for this game", host, err)
		return netip.Addr{}, false
	}
	reached := join.reached.Unmap() // what the sign-in reached: a name the player typed vouches for nothing by itself
	if thisPC(addr) {               // public or not: only for a player who joined this PC itself
		if reached.IsValid() && thisPC(reached) {
			return addr, true
		}
	} else if publicIPv4(addr) || (reached.IsValid() && addr == reached) {
		return addr, true
	}
	log.Warnf("[voice] The server names %s for voice, which is not a public address nor the address this PC joined: voice chat is off for this game (public_host in local\\voice.json allows an address)", addr)
	return netip.Addr{}, false
}

// interfaceAddrs are this PC's own addresses (the tests replace it).
var interfaceAddrs = net.InterfaceAddrs

// thisPC reports whether a is this PC's: loopback, or an address of one of its interfaces.
func thisPC(a netip.Addr) bool {
	if a.IsLoopback() {
		return true
	}
	addrs, err := interfaceAddrs()
	if err != nil {
		return true // unknown: taken as this PC's, so a server cannot name it
	}
	for _, ia := range addrs {
		if p, err := netip.ParsePrefix(ia.String()); err == nil && p.Addr().Unmap() == a {
			return true
		}
	}
	return false
}

// prefixContainsThisPC reports whether p covers loopback or any local interface IPv4 address.
func prefixContainsThisPC(p netip.Prefix) bool {
	if p.Contains(netip.AddrFrom4([4]byte{127, 0, 0, 1})) {
		return true
	}
	addrs, err := interfaceAddrs()
	if err != nil {
		return true
	}
	for _, ia := range addrs {
		if lp, err := netip.ParsePrefix(ia.String()); err == nil {
			if a := lp.Addr().Unmap(); a.Is4() && p.Contains(a) {
				return true
			}
		}
	}
	return false
}

// blockedRemoteVoiceDomain refuses retail Battle.net / Blizzard domains in server-supplied voice welcomes
// so a remote server cannot ask the client DLL to allow traffic to retail services.
func blockedRemoteVoiceDomain(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	for _, denied := range []string{"battle.net", "blizzard.com", "blizzard.net", "blizzard.cn", "battlenet.com.cn"} {
		if h == denied || strings.HasSuffix(h, "."+denied) {
			return true
		}
	}
	return false
}

// welcomeVoice is the voice settings a joined server sent, checked as a file is (voice.Network). Its builtin host is
// checked where it is taken (builtinVoiceAddr); the Vivox names' first is the API server's host.
func welcomeVoice(w *signon.VoiceWelcome) (*voice.Config, error) {
	c := voice.Config{Provider: w.Provider}
	switch w.Provider {
	case voice.ProviderBuiltin:
		c.XMPPPort, c.HTTPPort, c.MediaPorts = w.XMPPPort, w.HTTPPort, w.MediaPorts
		if w.Host == "" {
			return nil, errors.New("no host")
		}
		if _, err := netip.ParseAddr(w.Host); err != nil {
			c.PublicHost = w.Host // a name: checked as public_host is
		}
	case voice.ProviderVivox:
		if len(w.Names) == 0 {
			return nil, errors.New("no host name")
		}
		c.Server, c.AllowNames, c.AllowNetworks = "https://"+w.Names[0]+"/api2", w.Names[1:], w.Networks
	}
	checked, err := voice.Network(c)
	if err != nil {
		return nil, err
	}
	if checked.Builtin() {
		checked.PublicHost = w.Host
	}
	return checked, nil
}

// publicNetwork reports whether every address of p is public.
func publicNetwork(p netip.Prefix) bool {
	if !p.Addr().Is4() {
		return false
	}
	for _, n := range notPublic {
		if n.Overlaps(p) {
			return false
		}
	}
	return true
}

// firstIPv4 is host's address, or the first IPv4 address of the name now.
func firstIPv4(host string) (netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		if a = a.Unmap(); a.Is4() {
			return a, nil
		}
		return netip.Addr{}, fmt.Errorf("%s is not IPv4", host)
	}
	ctx, cancel := context.WithTimeout(context.Background(), voiceLookupWait)
	defer cancel()
	addrs, err := lookupHost(ctx, host)
	for _, a := range addrs {
		if a = a.Unmap(); a.Is4() {
			return a, nil
		}
	}
	if err == nil {
		err = errors.New("no IPv4 address")
	}
	return netip.Addr{}, err
}

// notPublic are the IPv4 ranges that are no public address: this network, the private ones and the shared address
// space, loopback, link-local, the protocol assignments, the documentation and benchmarking ranges, multicast and the
// reserved block with the broadcast address.
var notPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/4"), netip.MustParsePrefix("240.0.0.0/4"),
}

// publicIPv4 reports whether a is a public IPv4 address.
func publicIPv4(a netip.Addr) bool {
	if !a.Is4() {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// withBuiltinVoice allows the built-in voice server at addr, the one address the checks took (builtinVoiceAddr).
// On a remote address, it allows ONLY the XMPP port, the HTTP port, and the bounded media port range (never wildcard
// port 0). On this PC's own addresses (loopback too), whose other ports are local services the game must not reach, it
// allows the XMPP and HTTP ports and the first media ports, as many as fit the request next to its other entries (a
// voice server on loopback uses voiceserver.LoopbackMediaPorts).
// ok is false, and r as it was, when the request has no room for them.
func withBuiltinVoice(r launcher.Request, cfg *voice.Config, addr netip.Addr, log logx.Logger) (launcher.Request, bool) {
	return withBuiltinVoiceChecked(r, cfg, addr, netip.AddrPort{}, log)
}

func withBuiltinVoiceChecked(r launcher.Request, cfg *voice.Config, addr netip.Addr, blockedLobby netip.AddrPort, log logx.Logger) (_ launcher.Request, ok bool) {
	xmppPort := voiceserver.DefaultXMPPPort
	httpPort := voiceserver.DefaultHTTPPort
	mediaFirst, mediaLast := voiceserver.DefaultMediaFirst, voiceserver.DefaultMediaLast
	if cfg != nil {
		if cfg.XMPPPort > 0 {
			xmppPort = cfg.XMPPPort
		}
		if cfg.HTTPPort > 0 {
			httpPort = cfg.HTTPPort
		}
		if cfg.MediaPorts[0] > 0 && cfg.MediaPorts[1] >= cfg.MediaPorts[0] {
			mediaFirst, mediaLast = cfg.MediaPorts[0], cfg.MediaPorts[1]
		}
	}
	if blockedLobby.IsValid() && addr.Unmap() == blockedLobby.Addr().Unmap() {
		lp := int(blockedLobby.Port())
		if xmppPort == lp || httpPort == lp || (lp >= mediaFirst && lp <= mediaLast) {
			log.Warnf("[voice] The server's voice ports overlap its lobby port %d on %s: voice chat is off for this game", lp, addr)
			return r, false
		}
	}
	if !thisPC(addr) {
		if slices.Contains(r.Allow, launcher.Allow{Addr: addr}) {
			log.Infof("[voice] The game may reach the built-in voice server at %s (already allowed)", addr)
			return r, true
		}
		want := []launcher.Allow{
			{Addr: addr, Port: xmppPort},
			{Addr: addr, Port: httpPort},
			{Addr: addr, Port: mediaFirst, PortEnd: mediaLast},
		}
		missing := 0
		for _, a := range want {
			if !slices.Contains(r.Allow, a) {
				missing++
			}
		}
		if len(r.Allow)+missing > launcher.MaxAllow {
			log.Warnf("[voice] No room for the remote voice ports. Voice chat is off for this game.")
			return r, false
		}
		for _, a := range want {
			if !slices.Contains(r.Allow, a) {
				r.Allow = append(r.Allow, a)
			}
		}
		log.Infof("[voice] The game may reach the built-in voice server at %s: TCP %d and %d, UDP %d-%d", addr,
			xmppPort, httpPort, mediaFirst, mediaLast)
		return r, true
	}
	add := func(port int) {
		if allow := (launcher.Allow{Addr: addr, Port: port}); !slices.Contains(r.Allow, allow) {
			r.Allow = append(r.Allow, allow)
		}
	}
	n := min(voiceserver.LoopbackMediaPorts, mediaLast-mediaFirst+1, launcher.MaxAllow-len(r.Allow)-2)
	if n < 1 {
		log.Warnf("[voice] The request has no room for the voice server's ports on this PC: voice chat is off for this game")
		return r, false
	}
	add(xmppPort)
	add(httpPort)
	for p := mediaFirst; p < mediaFirst+n; p++ {
		add(p)
	}
	log.Infof("[voice] The game may reach the built-in voice server on this PC at %s: TCP %d and %d, UDP %d-%d", addr,
		xmppPort, httpPort, mediaFirst, mediaFirst+n-1)
	return r, true
}

// joinedHost is the host of the joined server's lobby address (host:port); an address without a port is returned as
// it is, so that a game that joins never takes the loopback of play.
func joinedHost(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil && host != "" {
		return host
	}
	return addr
}
