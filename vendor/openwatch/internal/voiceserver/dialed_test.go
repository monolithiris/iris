// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voiceserver

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"
)

// dialedPlayer logs in player id with a login token that names host as the host it dialed ("" for none) and joins
// testRoom as nick.
func dialedPlayer(t *testing.T, ts *tserver, id, nick, host string) *tclient {
	t.Helper()
	now := time.Now()
	login := loginClaims(id, now)
	login.Host = host
	tc := dial(t, ts.addr)
	tc.login(node(id), mint(testKey, login))
	if e := tc.join(testRoom, nick, mint(testKey, joinClaims(id, testChannel, now))); e.attr("type") != "" {
		t.Fatalf("%s join: %s", nick, e)
	}
	return tc
}

// answerAddr is the address an invite's SDP answer names (its c= line).
func answerAddr(t *testing.T, e *elem) string {
	t.Helper()
	inv := e.childNS("invite", nsVivox)
	if e.attr("type") != "result" || inv == nil {
		t.Fatalf("invite answer %s", e)
	}
	for _, line := range strings.Split(inv.Text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if addr, ok := strings.CutPrefix(line, "c=IN IP4 "); ok {
			return addr
		}
	}
	t.Fatalf("no c= line in %q", inv.Text)
	return ""
}

// A hosted server without a public host answers each player's call with the host that player dialed for sign-in, as
// its login token names it, so that a friend on another PC is not sent to its own loopback; a login that names none,
// or one whose host is not an address a player may be sent to, gets the server's own address.
func TestADialedCallIsAnsweredWithTheHostThePlayerDialed(t *testing.T) {
	ts := startServer(t, func(c *settings) { c.dialed = true }, nil)
	friend := dialedPlayer(t, ts, "2001", "friend", "198.51.100.4")
	if got := answerAddr(t, friend.invite(testRoom, "cf")); got != "198.51.100.4" {
		t.Fatalf("the friend's call is answered with %s, not the host it dialed", got)
	}
	host := dialedPlayer(t, ts, "2002", "host", "")
	if got := answerAddr(t, host.invite(testRoom, "ch")); got != "127.0.0.1" {
		t.Fatalf("a call of a login without a dialed host is answered with %s", got)
	}
	odd := dialedPlayer(t, ts, "2003", "odd", "0.0.0.0")
	if got := answerAddr(t, odd.invite(testRoom, "co")); got != "127.0.0.1" {
		t.Fatalf("a dialed host that is no address to send a player to is answered with %s", got)
	}
}

// Catches (issue 695): a hosted server's players from the internet taking the only ports that the host's own game and the SSH
// tunnel's players reach (the first LoopbackMediaPorts), and a range past those left unused.
func TestPlayersFromTheInternetTakeTheFirstPortsLast(t *testing.T) {
	var lo int
	ts := startServer(t, func(c *settings) {
		lo = freeMediaRange(t, LoopbackMediaPorts+2)
		c.dialed, c.mediaPorts = true, [2]int{lo, lo + LoopbackMediaPorts + 1}
	}, nil)
	for i, c := range []struct {
		host string
		want int
	}{
		{"198.51.100.4", LoopbackMediaPorts}, {"127.0.0.1", 0}, {"192.168.1.20", 1}, {"198.51.100.4", LoopbackMediaPorts + 1},
		{"198.51.100.4", 2}, // the later ones are all taken
	} {
		n := strconv.Itoa(i)
		p := dialedPlayer(t, ts, "220"+n, "p"+n, c.host)
		if got := answerPort(t, p.invite(testRoom, "c"+n)) - lo; got != c.want {
			t.Errorf("call %d, which dialed %s, got port %d of the range, want %d", i, c.host, got, c.want)
		}
	}
}

// A player on the server's own PC who joins by one of its public addresses comes from the address it dialed, and reaches only the
// first LoopbackMediaPorts.
func TestAPlayerOnTheServersOwnAddressGetsAFirstPort(t *testing.T) {
	var lo int
	ts := startServer(t, func(c *settings) {
		lo = freeMediaRange(t, LoopbackMediaPorts+2)
		c.dialed, c.mediaPorts = true, [2]int{lo, lo + LoopbackMediaPorts + 1}
	}, nil)
	for i, c := range []struct {
		from string
		want int
	}{{"198.51.100.4", 0}, {"198.51.100.9", LoopbackMediaPorts}} {
		n := strconv.Itoa(i)
		l, err := ts.media.open("c"+n, testRoom, "u"+n, "r"+n, "198.51.100.4", netip.MustParseAddr(c.from))
		if err != nil {
			t.Fatal(err)
		}
		if got := l.port - lo; got != c.want {
			t.Errorf("a player from %s who dialed 198.51.100.4 got port %d of the range, want %d", c.from, got, c.want)
		}
	}
}

// Catches (issue 695): 64 voice connections in all on a server with ports for more calls.
func TestAServerTakesAConnectionForEachMediaPort(t *testing.T) {
	for _, c := range []struct{ last, want int }{{3889, defaultMaxConns}, {4105, 256}} {
		s, err := Config{Bind: "127.0.0.1", PublicHost: "127.0.0.1", Issuer: "i", Domain: "d", Key: []byte("k"), MediaPorts: [2]int{3850, c.last}}.settings()
		if err != nil || s.maxConns != c.want {
			t.Errorf("media ports 3850-%d: %d connections, %v; want %d", c.last, s.maxConns, err, c.want)
		}
	}
}

// A server with a public host of its own keeps answering every call with it, whatever a login names.
func TestAPublicHostAnswersEveryCall(t *testing.T) {
	ts := startServer(t, nil, nil)
	p := dialedPlayer(t, ts, "2101", "p", "198.51.100.4")
	if got := answerAddr(t, p.invite(testRoom, "cp")); got != "127.0.0.1" {
		t.Fatalf("a server with a public host answered %s", got)
	}
}

// The prelogin of a dialed server names the host the request came to as the XMPP server; one with a public host, or a
// request whose host is not an IPv4 address to send a player to, names the public host.
func TestADialedPreloginNamesTheHostTheRequestCameTo(t *testing.T) {
	xmppHost := func(w *web, host string) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api2/viv_get_prelogin.php", nil)
		r.Host = host
		rec := httptest.NewRecorder()
		w.ServeHTTP(rec, r)
		body, _ := io.ReadAll(rec.Body)
		_, rest, _ := strings.Cut(string(body), "<XMPPServer><host>")
		got, _, _ := strings.Cut(rest, "</host>")
		return got
	}
	dialed := newWeb("127.0.0.1", 5222, 13729, "voice.test.invalid", true)
	if got := xmppHost(dialed, "198.51.100.4:13729"); got != "198.51.100.4" {
		t.Fatalf("a dialed prelogin named %q", got)
	}
	for _, odd := range []string{"friend.example.org:13729", "a<b>:13729", "[2001:db8::1]:13729"} {
		if got := xmppHost(dialed, odd); got != "127.0.0.1" {
			t.Fatalf("a dialed prelogin to %s named %q", odd, got)
		}
	}
	public := newWeb("203.0.113.7", 5222, 13729, "voice.test.invalid", false)
	if got := xmppHost(public, "198.51.100.4:13729"); got != "203.0.113.7" {
		t.Fatalf("a prelogin with a public host named %q", got)
	}
}

func TestDialable(t *testing.T) {
	for host, want := range map[string]bool{
		"198.51.100.4": true, "127.0.0.1": true, "": false, "0.0.0.0": false, "224.0.0.1": false,
		"255.255.255.255": false, "2001:db8::1": false, "friend.example.org": false, "a<b>": false,
	} {
		if got := Dialable(host); got != want {
			t.Errorf("Dialable(%q) = %v", host, got)
		}
	}
}
