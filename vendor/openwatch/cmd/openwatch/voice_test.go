// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/launcher"
	"openwatch/internal/logx"
	"openwatch/internal/signon"
	"openwatch/internal/voice"
	"openwatch/internal/voiceserver"
)

func replaceLookup(t *testing.T, f func(context.Context, string) ([]netip.Addr, error)) {
	t.Helper()
	old := lookupHost
	lookupHost = f
	t.Cleanup(func() { lookupHost = old })
}

func TestNoVoiceSettingsLeaveTheRequestAsItWas(t *testing.T) {
	replaceLookup(t, func(context.Context, string) ([]netip.Addr, error) { t.Fatal("a lookup"); return nil, nil })
	r := launcher.Request{Names: []string{"a.example"}}
	got, err := withVoice(r, filepath.Join(t.TempDir(), "voice.json"), nil, logx.New(&bytes.Buffer{}))
	if err != nil || !slices.Equal(got.Names, r.Names) || got.Allow != nil || got.Nets != nil || got.HTTPSessions || got.WildcardBinds {
		t.Fatalf("%+v, %v", got, err)
	}
}

// The voice settings add their names, the names' addresses as resolved now and their ranges; a game that joins needs
// no key in them.
func TestVoiceSettingsOpenTheirHostsAndRanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "voice.json")
	settings := `{"server":"https://api.voice.example/v1","allow_names":["media.voice.example","gone.voice.example"],
		"allow_networks":["203.0.113.0/24"]}`
	if err := os.WriteFile(path, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	replaceLookup(t, func(_ context.Context, name string) ([]netip.Addr, error) {
		switch name {
		case "api.voice.example":
			return []netip.Addr{netip.MustParseAddr("198.51.100.7"), netip.MustParseAddr("::ffff:198.51.100.8")}, nil
		case "media.voice.example":
			return []netip.Addr{netip.MustParseAddr("198.51.100.7")}, nil
		}
		return nil, errors.New("no such host")
	})
	var out bytes.Buffer
	got, err := withVoice(launcher.Request{}, path, nil, logx.New(&out))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"api.voice.example", "media.voice.example", "gone.voice.example"}; !slices.Equal(got.Names, want) {
		t.Fatalf("names %v", got.Names)
	}
	want := []launcher.Allow{{Addr: netip.MustParseAddr("198.51.100.7")}, {Addr: netip.MustParseAddr("198.51.100.8")}}
	if !slices.Equal(got.Allow, want) {
		t.Fatalf("allow %v", got.Allow)
	}
	if !got.HTTPSessions || !got.WildcardBinds {
		t.Fatal("no WinHTTP sessions or wildcard binds for the voice component")
	}
	if len(got.Nets) != 1 || got.Nets[0].Prefix != netip.MustParsePrefix("203.0.113.0/24") || got.Nets[0].Port != 0 {
		t.Fatalf("ranges %v", got.Nets)
	}
	if !strings.Contains(out.String(), "gone.voice.example does not resolve") {
		t.Fatalf("log %q", out.String())
	}
}

func TestBadVoiceSettingsStopTheLaunch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "voice.json")
	if err := os.WriteFile(path, []byte(`{"server":"https://api.voice.example","allow_networks":["0.0.0.0/0"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := withVoice(launcher.Request{}, path, nil, logx.New(&bytes.Buffer{})); err == nil {
		t.Fatal("a range of every address was taken")
	}
}

// replaceInterfaces makes addrs this PC's own addresses for the test.
func replaceInterfaces(t *testing.T, addrs ...string) {
	t.Helper()
	old := interfaceAddrs
	interfaceAddrs = func() ([]net.Addr, error) {
		var out []net.Addr
		for _, a := range addrs {
			out = append(out, &net.IPNet{IP: net.ParseIP(a), Mask: net.CIDRMask(24, 32)})
		}
		return out, nil
	}
	t.Cleanup(func() { interfaceAddrs = old })
}

// treatAsPublic temporarily exempts the given RFC 5737 TEST-NET prefixes from notPublic so tests can exercise
// public-IPv4 paths without embedding real routable third-party addresses.
func treatAsPublic(t *testing.T, prefixes ...string) {
	t.Helper()
	old := notPublic
	skip := make(map[netip.Prefix]bool, len(prefixes))
	for _, s := range prefixes {
		skip[netip.MustParsePrefix(s)] = true
	}
	filtered := make([]netip.Prefix, 0, len(old))
	for _, p := range old {
		if !skip[p] {
			filtered = append(filtered, p)
		}
	}
	notPublic = filtered
	t.Cleanup(func() { notPublic = old })
}

func TestNotPublicExcludesDocumentationRanges(t *testing.T) {
	for _, raw := range []string{"192.0.2.1", "198.51.100.1", "203.0.113.1"} {
		if publicIPv4(netip.MustParseAddr(raw)) {
			t.Errorf("publicIPv4(%s) = true, want false", raw)
		}
	}
}

// remoteVoicePorts are the bounded entries of a remote built-in voice server at a: XMPP, HTTP, and the media range.
func remoteVoicePorts(a string, xmpp, http, mediaFirst, mediaLast int) []launcher.Allow {
	addr := netip.MustParseAddr(a)
	return []launcher.Allow{
		{Addr: addr, Port: xmpp},
		{Addr: addr, Port: http},
		{Addr: addr, Port: mediaFirst, PortEnd: mediaLast},
	}
}

// defaultRemoteVoicePorts are the bounded entries of a remote built-in voice server at a with the default ports.
func defaultRemoteVoicePorts(a string) []launcher.Allow {
	return remoteVoicePorts(a, voiceserver.DefaultXMPPPort, voiceserver.DefaultHTTPPort, voiceserver.DefaultMediaFirst, voiceserver.DefaultMediaLast)
}

// voicePorts are the exact entries of a voice server on this PC at a: XMPP, HTTP and the first n media ports.
func voicePorts(a string, xmpp, http, media, n int) []launcher.Allow {
	addr := netip.MustParseAddr(a)
	out := []launcher.Allow{{Addr: addr, Port: xmpp}, {Addr: addr, Port: http}}
	for p := media; p < media+n; p++ {
		out = append(out, launcher.Allow{Addr: addr, Port: p})
	}
	return out
}

// allowOf is what the launcher allows a voice server at a with the default ports: bounded XMPP/HTTP/media-range
// entries on a remote address, or explicit port-by-port entries on this PC's own addresses (127.0.0.1 and, in these
// tests, 192.168.1.5 and 203.0.113.99).
func allowOf(a string) []launcher.Allow {
	if a == "127.0.0.1" || a == "192.168.1.5" || a == "203.0.113.99" {
		return voicePorts(a, voiceserver.DefaultXMPPPort, voiceserver.DefaultHTTPPort, voiceserver.DefaultMediaFirst, voiceserver.LoopbackMediaPorts)
	}
	return defaultRemoteVoicePorts(a)
}

// The built-in server's address is allowed, every port of it (the server gives each call a port of its range):
// loopback for play, the joined server's address for join, or the public host's when the player's settings name one;
// no range is opened and no key is needed.
func TestBuiltinVoiceOpensItsPortsAtItsAddress(t *testing.T) {
	treatAsPublic(t, "203.0.113.0/24")
	replaceInterfaces(t, "192.168.1.5")
	path := filepath.Join(t.TempDir(), "voice.json")
	if err := os.WriteFile(path, []byte(`{"provider":"builtin"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	replaceLookup(t, func(context.Context, string) ([]netip.Addr, error) { t.Fatal("a lookup"); return nil, nil })
	for _, c := range []struct {
		join *voiceJoin
		want string
	}{{nil, "127.0.0.1"}, {&voiceJoin{lobby: "203.0.113.20:13724", reached: netip.MustParseAddr("203.0.113.20")}, "203.0.113.20"}} {
		got, err := withVoice(launcher.Request{}, path, c.join, logx.New(&bytes.Buffer{}))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Allow, allowOf(c.want)) || len(got.Names) != 0 || len(got.Nets) != 0 ||
			!got.HTTPSessions || !got.WildcardBinds {
			t.Fatalf("joined %+v: %+v", c.join, got)
		}
		if _, err := (launcher.Request{Log: `C:\openwatch\dll.log`, Instance: 1, Allow: got.Allow}).Text(); err != nil {
			t.Fatalf("the DLL's request: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "voice.key")); err == nil {
		t.Fatal("the launcher made a key")
	}

	if err := os.WriteFile(path, []byte(`{"provider":"builtin","public_host":"voice.example.org","media_ports":[4000,4999]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	replaceLookup(t, func(_ context.Context, name string) ([]netip.Addr, error) {
		if name != "voice.example.org" {
			return nil, errors.New("no such host")
		}
		return []netip.Addr{netip.MustParseAddr("2001:db8::7"), netip.MustParseAddr("198.51.100.30")}, nil
	})
	got, err := withVoice(launcher.Request{}, path, &voiceJoin{lobby: "203.0.113.20:13724", reached: netip.MustParseAddr("203.0.113.20")}, logx.New(&bytes.Buffer{}))
	if err != nil || !slices.Equal(got.Allow, remoteVoicePorts("198.51.100.30", voiceserver.DefaultXMPPPort, voiceserver.DefaultHTTPPort, 4000, 4999)) ||
		!slices.Equal(got.Names, []string{"voice.example.org"}) {
		t.Fatalf("%+v, %v", got, err)
	}
	replaceLookup(t, func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") })
	var out bytes.Buffer
	if got, err := withVoice(launcher.Request{}, path, &voiceJoin{lobby: "203.0.113.20:13724", reached: netip.MustParseAddr("203.0.113.20")}, logx.New(&out)); err != nil || len(got.Allow) != 0 ||
		!strings.Contains(out.String(), "voice chat is off") {
		t.Fatalf("an unresolved voice server: %+v, %v, %q", got, err, out.String())
	}
}

// A server's welcome can name any address, its lobby's too. For the built-in voice server the launcher takes it when it
// is public; one that is not only when it is the address the player gave, and one of this PC's own addresses only when
// the player joined this PC itself. The player's own public_host is taken as it is.
// Refused, voice is off and the request is as it was: no port, no WinHTTP session, no wildcard bind.
func TestBuiltinVoiceTakesNoAddressAJoinedServerMayNotName(t *testing.T) {
	treatAsPublic(t, "203.0.113.0/24")
	replaceInterfaces(t, "192.168.1.5", "203.0.113.99")
	path := filepath.Join(t.TempDir(), "voice.json")
	replaceLookup(t, func(_ context.Context, name string) ([]netip.Addr, error) {
		switch name {
		case "own.example":
			return []netip.Addr{netip.MustParseAddr("10.1.2.3")}, nil
		}
		return nil, errors.New("no such host")
	})
	for _, c := range []struct {
		host, lobby, reached, want string // host: the welcome's voice host ("" none); reached: the sign-in's; want "" is refused
	}{
		{"", "203.0.113.20:13724", "203.0.113.20", "203.0.113.20"},
		{"203.0.113.30", "203.0.113.20:13724", "203.0.113.20", "203.0.113.30"},
		{"127.0.0.1", "203.0.113.20:13724", "203.0.113.20", ""},
		{"10.0.0.5", "203.0.113.20:13724", "203.0.113.20", ""},
		{"192.168.1.31", "192.168.1.30:13724", "192.168.1.30", ""}, // the same network, not the same address
		{"169.254.1.1", "203.0.113.20:13724", "203.0.113.20", ""},
		{"100.64.0.9", "100.64.0.8:13724", "100.64.0.8", ""},
		{"198.51.100.20", "203.0.113.20:13724", "203.0.113.20", ""},
		{"240.0.0.1", "203.0.113.20:13724", "203.0.113.20", ""},
		{"0.0.0.0", "203.0.113.20:13724", "203.0.113.20", ""},
		{"192.168.1.5", "203.0.113.20:13724", "203.0.113.20", ""},  // this PC's own address
		{"192.168.1.5", "192.168.1.5:13724", "203.0.113.20", ""},   // as the lobby too, but not joined here
		{"", "192.168.1.30:13724", "192.168.1.30", "192.168.1.30"}, // a LAN game

		{"", "10.0.0.5:13724", "203.0.113.20", ""},                     // the lobby a server names is the server's word
		{"10.0.0.5", "10.0.0.5:13724", "10.0.0.5", "10.0.0.5"},         // the address the sign-in reached
		{"100.64.0.9", "100.64.0.9:13724", "100.64.0.9", "100.64.0.9"}, // a VPN: the address joined
		{"127.0.0.1", "127.0.0.1:13724", "127.0.0.1", "127.0.0.1"},     // this PC's own server, joined on loopback
		{"192.168.1.5", "192.168.1.5:13724", "192.168.1.5", "192.168.1.5"},
		{"203.0.113.99", "203.0.113.20:13724", "203.0.113.20", ""},             // this PC's own public address
		{"203.0.113.99", "203.0.113.99:13724", "203.0.113.99", "203.0.113.99"}, // joined at it
		{"192.168.1.5", "127.0.0.1:13724", "127.0.0.1", "192.168.1.5"},         // this PC, joined on loopback
	} {
		var out bytes.Buffer
		j := &voiceJoin{lobby: c.lobby, reached: netip.MustParseAddr(c.reached)}
		if c.host != "" {
			j.welcome = &signon.VoiceWelcome{Provider: "builtin", Host: c.host}
		} else if err := os.WriteFile(path, []byte(`{"provider":"builtin"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := withVoice(launcher.Request{}, path, j, logx.New(&out))
		os.Remove(path)
		if err != nil {
			t.Fatal(err)
		}
		if c.want == "" {
			if len(got.Allow) != 0 || got.HTTPSessions || got.WildcardBinds || !strings.Contains(out.String(), "voice chat is off") {
				t.Errorf("voice host %q, welcome %s, reached %s: %+v %q", c.host, c.lobby, c.reached, got, out.String())
			}
			continue
		}
		if !slices.Equal(got.Allow, allowOf(c.want)) {
			t.Errorf("voice host %q, welcome %s, reached %s: allow %v", c.host, c.lobby, c.reached, got.Allow)
		}
	}
	if err := os.WriteFile(path, []byte(`{"provider":"builtin","public_host":"own.example"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := withVoice(launcher.Request{}, path, &voiceJoin{lobby: "203.0.113.20:13724", reached: netip.MustParseAddr("203.0.113.20")}, logx.New(&bytes.Buffer{}))
	if err != nil || !slices.Equal(got.Allow, defaultRemoteVoicePorts("10.1.2.3")) {
		t.Fatalf("own public_host: %+v, %v", got, err)
	}
}

// A joiner with no voice settings of its own takes the server's from its welcome: the built-in server's address and
// every port, or the Vivox cloud's public names and ranges, checked as the welcome's lobby address is; an old welcome
// without them is no voice, and the player's own file wins over the welcome.
func TestAJoinerTakesTheVoiceOfTheServersWelcome(t *testing.T) {
	treatAsPublic(t, "203.0.113.0/24")
	replaceInterfaces(t, "192.168.1.5")
	path := filepath.Join(t.TempDir(), "voice.json") // no file
	replaceLookup(t, func(_ context.Context, name string) ([]netip.Addr, error) {
		switch name {
		case "voice.example.org":
			return []netip.Addr{netip.MustParseAddr("203.0.113.40")}, nil
		case "inside.example.org":
			return []netip.Addr{netip.MustParseAddr("10.0.0.40"), netip.MustParseAddr("203.0.113.41")}, nil
		}
		return nil, errors.New("no such host")
	})
	public := func(w *signon.VoiceWelcome) *voiceJoin {
		return &voiceJoin{lobby: "203.0.113.20:13724", reached: netip.MustParseAddr("203.0.113.20"), welcome: w}
	}
	run := func(j *voiceJoin) (launcher.Request, string) {
		t.Helper()
		var out bytes.Buffer
		got, err := withVoice(launcher.Request{}, path, j, logx.New(&out))
		if err != nil {
			t.Fatal(err)
		}
		return got, out.String()
	}

	got, _ := run(public(nil)) // an old server: no voice
	if len(got.Allow) != 0 || got.HTTPSessions || got.WildcardBinds || len(got.Names) != 0 {
		t.Fatalf("an old welcome: %+v", got)
	}

	builtin := &signon.VoiceWelcome{Provider: "builtin", Host: "203.0.113.30"}
	got, _ = run(public(builtin))
	if !slices.Equal(got.Allow, defaultRemoteVoicePorts("203.0.113.30")) || !got.HTTPSessions || !got.WildcardBinds || len(got.Nets) != 0 {
		t.Fatalf("the welcome's built-in server: %+v", got)
	}
	named := *builtin
	named.Host = "voice.example.org"
	got, _ = run(public(&named))
	if !slices.Equal(got.Allow, defaultRemoteVoicePorts("203.0.113.40")) || !slices.Equal(got.Names, []string{"voice.example.org"}) {
		t.Fatalf("the welcome's named built-in server: %+v", got)
	}

	for _, host := range []string{"10.0.0.30", "127.0.0.1", "192.168.1.30", "inside.example.org"} {
		private := *builtin
		private.Host = host
		got, log := run(public(&private)) // inside.example.org: its first IPv4 address is private
		if len(got.Allow) != 0 || got.HTTPSessions || !strings.Contains(log, "voice chat is off") {
			t.Fatalf("a public server's welcome naming %s for voice: %+v %q", host, got, log)
		}
	}
	lan := *builtin
	lan.Host = "192.168.1.30"
	got, _ = run(&voiceJoin{lobby: "192.168.1.30:13724", reached: netip.MustParseAddr("192.168.1.30"), welcome: &lan})
	if !slices.Equal(got.Allow, defaultRemoteVoicePorts("192.168.1.30")) {
		t.Fatalf("a LAN server's welcome: %+v", got)
	}
	for _, bad := range []*signon.VoiceWelcome{
		{Provider: "builtin", Host: "a b"},
		{Provider: "builtin"},
		{Provider: "other", Host: "203.0.113.30"},
		{Provider: "vivox"},
	} {
		if got, log := run(public(bad)); len(got.Allow) != 0 || got.HTTPSessions || !strings.Contains(log, "voice chat is off") {
			t.Fatalf("a bad welcome %+v: %+v", bad, got)
		}
	}

	vivox := &signon.VoiceWelcome{Provider: "vivox", Names: []string{"voice.example.org", "inside.example.org"},
		Networks: []string{"203.0.113.0/24", "10.0.0.0/8", "192.168.0.0/16"}}
	got, log := run(public(vivox))
	if !slices.Equal(got.Names, []string{"voice.example.org", "inside.example.org"}) ||
		!slices.Equal(got.Allow, []launcher.Allow{{Addr: netip.MustParseAddr("203.0.113.40")}, {Addr: netip.MustParseAddr("203.0.113.41")}}) ||
		len(got.Nets) != 1 || got.Nets[0].Prefix != netip.MustParsePrefix("203.0.113.0/24") {
		t.Fatalf("the welcome's Vivox cloud: %+v %q", got, log)
	}

	if err := os.WriteFile(path, []byte(`{"provider":"builtin","public_host":"203.0.113.50"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _ := run(public(builtin)); !slices.Equal(got.Allow, defaultRemoteVoicePorts("203.0.113.50")) {
		t.Fatalf("the player's own file over the welcome: %+v", got)
	}
}

// A voice server on this PC (play, or a join of this PC) is reached port by port, never by an entry of every port of a
// local address: the XMPP and HTTP ports and the first media ports, as many as fit the request next to its other
// entries; with no room, voice is off.
func TestALocalVoiceServerIsReachedPortByPort(t *testing.T) {
	replaceInterfaces(t, "192.168.1.5")
	replaceLookup(t, func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") })
	path := filepath.Join(t.TempDir(), "voice.json")
	if err := os.WriteFile(path, []byte(`{"provider":"builtin","xmpp_port":5223,"http_port":5281,"media_ports":[5000,5999]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	base := launcher.Request{Allow: []launcher.Allow{{Addr: netip.MustParseAddr("127.0.0.1"), Port: 1119}, {Addr: netip.MustParseAddr("127.0.0.1"), Port: 21119}}}
	for _, j := range []*voiceJoin{nil, {lobby: "127.0.0.1:13724", reached: netip.MustParseAddr("127.0.0.1")}, {lobby: "192.168.1.5:13724", reached: netip.MustParseAddr("192.168.1.5")}} {
		want := "127.0.0.1"
		if j != nil {
			want = joinedHost(j.lobby)
		}
		got, err := withVoice(base, path, j, logx.New(&bytes.Buffer{}))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Allow[2:], voicePorts(want, 5223, 5281, 5000, 40)) {
			t.Fatalf("joined %+v: allow %v", j, got.Allow)
		}
		for _, a := range got.Allow {
			if a.Port == 0 {
				t.Fatalf("joined %+v: an entry of every port of %s", j, a.Addr)
			}
		}
		if _, err := got.Text(); err != nil && !strings.Contains(err.Error(), "log") {
			t.Fatalf("the DLL's request: %v", err)
		}
	}
	full := base
	for p := 1; len(full.Allow) < launcher.MaxAllow-12; p++ {
		full.Allow = append(full.Allow, launcher.Allow{Addr: netip.MustParseAddr("127.0.0.1"), Port: 30000 + p})
	}
	got, _ := withVoice(full, path, nil, logx.New(&bytes.Buffer{}))
	if len(got.Allow) != launcher.MaxAllow || !slices.Equal(got.Allow[len(full.Allow):], voicePorts("127.0.0.1", 5223, 5281, 5000, 10)) {
		t.Fatalf("a request with 12 entries left: %d entries, %v", len(got.Allow), got.Allow[len(full.Allow):])
	}
	for len(full.Allow) < launcher.MaxAllow-2 {
		full.Allow = append(full.Allow, launcher.Allow{Addr: netip.MustParseAddr("127.0.0.1"), Port: 40000 + len(full.Allow)})
	}
	var out bytes.Buffer
	if got, _ := withVoice(full, path, nil, logx.New(&out)); len(got.Allow) != len(full.Allow) || got.HTTPSessions ||
		!strings.Contains(out.String(), "voice chat is off") {
		t.Fatalf("a request with no room: %d entries %q", len(got.Allow), out.String())
	}
}

// A host name the player typed vouches for nothing by itself: only the address the sign-in reached does. A name that
// resolved to a public address for the sign-in and resolves to a private one now (a DNS rebinding) cannot have the
// game sent to that private address, whether the server names it for voice or as its lobby.
func TestOnlyTheAddressTheSignInReachedVouchesForAPrivateOne(t *testing.T) {
	treatAsPublic(t, "203.0.113.0/24")
	replaceInterfaces(t, "192.168.1.5")
	lookups := 0
	replaceLookup(t, func(_ context.Context, name string) ([]netip.Addr, error) {
		if name != "voice.example.org" {
			return nil, errors.New("no such host")
		}
		lookups++
		if lookups == 1 {
			return []netip.Addr{netip.MustParseAddr("203.0.113.20")}, nil // what the sign-in reached
		}
		return []netip.Addr{netip.MustParseAddr("10.0.0.7")}, nil // and later
	})
	path := filepath.Join(t.TempDir(), "voice.json") // no file of the player's own
	first, _ := firstIPv4("voice.example.org")       // the sign-in's lookup
	for _, j := range []*voiceJoin{
		{lobby: "203.0.113.20:13724", reached: first, welcome: &signon.VoiceWelcome{Provider: "builtin", Host: "10.0.0.7"}},
		{lobby: "10.0.0.7:13724", reached: first, welcome: &signon.VoiceWelcome{Provider: "builtin", Host: "voice.example.org"}},
	} {
		var out bytes.Buffer
		got, err := withVoice(launcher.Request{}, path, j, logx.New(&out))
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Allow) != 0 || got.HTTPSessions || !strings.Contains(out.String(), "voice chat is off") {
			t.Fatalf("welcome %+v, reached %s: %+v %q", j.welcome, j.reached, got, out.String())
		}
	}
	// the address it reached, named for voice, is taken
	got, _ := withVoice(launcher.Request{}, path, &voiceJoin{lobby: "203.0.113.20:13724", reached: first,
		welcome: &signon.VoiceWelcome{Provider: "builtin", Host: "203.0.113.20"}}, logx.New(&bytes.Buffer{}))
	if !slices.Equal(got.Allow, defaultRemoteVoicePorts("203.0.113.20")) {
		t.Fatalf("the reached address: %v", got.Allow)
	}
}

// Verifies hostile remote Vivox welcomes cannot allow Blizzard domains, wide /8 CIDRs, or this PC's public IP (R2-B3).
func TestRemoteVivoxWelcomeCannotBypassClientSandbox(t *testing.T) {
	treatAsPublic(t, "203.0.113.0/24")
	replaceInterfaces(t, "192.168.1.5", "203.0.113.99")
	replaceLookup(t, func(_ context.Context, name string) ([]netip.Addr, error) {
		switch name {
		case "self.evil.example":
			return []netip.Addr{netip.MustParseAddr("203.0.113.99")}, nil
		case "us.actual.battle.net":
			return []netip.Addr{netip.MustParseAddr("203.0.113.55")}, nil
		}
		return nil, errors.New("no such host")
	})
	path := filepath.Join(t.TempDir(), "voice.json")
	hostile := &signon.VoiceWelcome{
		Provider: "vivox",
		Names:    []string{"us.actual.battle.net", "api.blizzard.com", "self.evil.example"},
		Networks: []string{"1.0.0.0/8", "203.0.113.0/24"}, // /8 too broad; 203.0.113.0/24 contains this PC's 203.0.113.99
	}
	var out bytes.Buffer
	got, err := withVoice(launcher.Request{}, path, &voiceJoin{
		lobby:   "203.0.113.20:13724",
		reached: netip.MustParseAddr("203.0.113.20"),
		welcome: hostile,
	}, logx.New(&out))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Allow) != 0 || len(got.Nets) != 0 || len(got.Names) != 0 || got.HTTPSessions || got.WildcardBinds {
		t.Fatalf("hostile Vivox welcome bypassed client sandbox: %+v log=%q", got, out.String())
	}
}

func TestRemoteBuiltinVoiceRespectsFullAllowList(t *testing.T) {
	replaceInterfaces(t, "192.168.1.5")
	remote := netip.MustParseAddr("203.0.113.42")
	log := logx.New(&bytes.Buffer{})
	req := launcher.Request{Allow: make([]launcher.Allow, launcher.MaxAllow)}
	for i := range req.Allow {
		req.Allow[i] = launcher.Allow{Addr: netip.MustParseAddr("127.0.0.1"), Port: i + 1}
	}
	if got, ok := withBuiltinVoice(req, nil, remote, log); ok || !slices.Equal(got.Allow, req.Allow) {
		t.Fatal("expected a full request to keep its original allow-list and skip voice")
	}
	// A request with only 2 free slots cannot fit the 3 bounded remote voice entries and stays intact.
	almostFull := launcher.Request{Allow: append([]launcher.Allow(nil), req.Allow[:launcher.MaxAllow-2]...)}
	if got, ok := withBuiltinVoice(almostFull, nil, remote, log); ok || !slices.Equal(got.Allow, almostFull.Allow) {
		t.Fatal("expected a request with fewer than 3 free slots to stay intact")
	}
	// Existing wildcard entry for the remote address requires no extra slots.
	req.Allow[0] = launcher.Allow{Addr: remote}
	if got, ok := withBuiltinVoice(req, nil, remote, log); !ok || !slices.Equal(got.Allow, req.Allow) {
		t.Fatal("an existing address must not consume an extra slot")
	}
}

func TestWithBuiltinVoiceCheckedRejectsLobbyPortOverlap(t *testing.T) {
	replaceInterfaces(t, "192.168.1.5")
	remote := netip.MustParseAddr("203.0.113.42")
	blockedLobby := netip.AddrPortFrom(remote, 13724)
	log := logx.New(&bytes.Buffer{})
	base := launcher.Request{}

	// Server-supplied builtin voice whose XMPP, HTTP, or media range overlaps Welcome.Lobby MUST be refused.
	for name, cfg := range map[string]*voice.Config{
		"xmpp-overlap":  {Provider: "builtin", XMPPPort: 13724, HTTPPort: 13729, MediaPorts: [2]int{3850, 3890}},
		"http-overlap":  {Provider: "builtin", XMPPPort: 5222, HTTPPort: 13724, MediaPorts: [2]int{3850, 3890}},
		"media-overlap": {Provider: "builtin", XMPPPort: 5222, HTTPPort: 13729, MediaPorts: [2]int{13720, 13730}},
	} {
		got, ok := withBuiltinVoiceChecked(base, cfg, remote, blockedLobby, log)
		if ok || len(got.Allow) != 0 {
			t.Fatalf("%s: expected overlap with Welcome.Lobby to be rejected, got ok=%v allow=%v", name, ok, got.Allow)
		}
	}

	// Non-overlapping ports succeed normally.
	goodCfg := &voice.Config{Provider: "builtin", XMPPPort: 5222, HTTPPort: 13729, MediaPorts: [2]int{3850, 3890}}
	if got, ok := withBuiltinVoiceChecked(base, goodCfg, remote, blockedLobby, log); !ok || len(got.Allow) != 3 {
		t.Fatalf("non-overlapping builtin voice rejected: ok=%v allow=%v", ok, got.Allow)
	}
}
