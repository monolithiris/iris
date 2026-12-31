// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voiceserver

// Tests for the checks of a server others reach: login binding, token replay, join tokens, room checks, media source
// latching, resource limits, the public host's lookup, and what the log shows of a client's strings.

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// --- helpers ---

func bufioReader(r io.Reader) *bufio.Reader { return bufio.NewReader(r) }

// auth sends one SASL PLAIN auth on an opened stream and returns the answer.
func (tc *tclient) auth(authcid, token string) *elem {
	plain := base64.StdEncoding.EncodeToString([]byte("\x00" + authcid + "\x00" + token))
	tc.write("<auth xmlns='urn:ietf:params:xml:ns:xmpp-sasl' mechanism='PLAIN'>" + plain + "</auth>")
	return tc.next()
}

// ping sends a ping and reads up to its result: the first stanza that is not the result fails the test, so a
// ping proves nothing else was sent to this client before it.
func (tc *tclient) ping(id string) {
	tc.t.Helper()
	tc.write("<iq type='get' id='" + id + "'><ping xmlns='urn:xmpp:ping'/></iq>")
	if e := tc.next(); e.Local != "iq" || e.attr("id") != id || e.attr("type") != "result" {
		tc.t.Fatalf("before the ping result: %s", e)
	}
}

// join sends a MUC join (password "" sends none) and returns the presence for that room/nick.
func (tc *tclient) join(room, nick, password string) *elem {
	pw := ""
	if password != "" {
		pw = "<password>" + password + "</password>"
	}
	tc.write("<presence to='" + room + "/" + nick + "'><x xmlns='http://jabber.org/protocol/muc'>" + pw + "</x></presence>")
	p := tc.until(func(e *elem) bool { return e.Local == "presence" && e.attr("from") == room+"/"+nick })
	if p.attr("type") == "" { // a join that worked ends with the room subject (XEP-0045 7.2.15)
		s := tc.until(func(e *elem) bool { return e.Local == "message" })
		if s.attr("from") != room || s.attr("type") != "groupchat" || s.child("subject") == nil {
			tc.t.Fatalf("after the join of %s: %s, want the room subject", nick, s)
		}
	}
	return p
}

// player logs in player id and joins testRoom as nick.
func player(t *testing.T, ts *tserver, id, nick string) *tclient {
	now := time.Now()
	tc := dial(t, ts.addr)
	tc.login(node(id), mint(testKey, loginClaims(id, now)))
	if e := tc.join(testRoom, nick, mint(testKey, joinClaims(id, testChannel, now))); e.attr("type") != "" {
		t.Fatalf("%s join: %s", nick, e)
	}
	return tc
}

// invite asks for media in room and returns the answer.
func (tc *tclient) invite(to, callid string) *elem {
	toAttr := ""
	if to != "" {
		toAttr = " to='" + to + "'"
	}
	tc.write("<iq type='set' id='inv" + callid + "'" + toAttr + "><invite xmlns='urn:vivox:muc' callid='" + callid + "'>" +
		esc(testOffer) + "</invite></iq>")
	return tc.until(func(e *elem) bool { return e.Local == "iq" && e.attr("id") == "inv"+callid })
}

func answerPort(t *testing.T, e *elem) int {
	t.Helper()
	inv := e.childNS("invite", nsVivox)
	if e.attr("type") != "result" || inv == nil {
		t.Fatalf("invite answer %s", e)
	}
	m := portRE.FindStringSubmatch(inv.Text)
	if m == nil {
		t.Fatalf("answer SDP %q", inv.Text)
	}
	p, _ := strconv.Atoi(m[1])
	return p
}

func errorCondition(e *elem) string {
	if er := e.child("error"); er != nil && len(er.Kids) > 0 {
		return er.attr("type") + "/" + er.Kids[0].Local
	}
	return ""
}

// --- 1. login bound to the token ---

func TestLoginBoundToToken(t *testing.T) {
	ts := startServer(t, nil, nil)
	now := time.Now()
	join := joinClaims("1001", testChannel, now)
	bad := loginClaims("1001", now)
	bad.From = "ow1001"
	for _, c := range []struct {
		name, authcid, token, check string
	}{
		{"another user", node("999"), mint(testKey, loginClaims("1001", now)), "authcid is not the node of f"},
		{"join token", node("1001"), mint(testKey, join), `vxa "join", not login`},
		{"f unparsable", node("1001"), mint(testKey, bad), "f does not parse"},
	} {
		tc := dial(t, ts.addr)
		tc.open()
		if e := tc.auth(c.authcid, c.token); e.Local != "failure" || e.child("not-authorized") == nil {
			t.Fatalf("%s: answer %s", c.name, e)
		}
		ts.log.logged(t, "! [voice] 127.0.0.1: a login refused: "+c.check+", for \""+c.authcid)
		tc.c.Close()
	}

	// A good login binds the node of f, and a second auth on the logged-in stream is refused.
	tc := dial(t, ts.addr)
	tc.login(node("1001"), mint(testKey, loginClaims("1001", now)))
	if !strings.HasPrefix(tc.jid, node("1001")+"@") {
		t.Fatalf("bound %s", tc.jid)
	}
	if e := tc.auth(node("1002"), mint(testKey, loginClaims("1002", now))); e.Local != "failure" {
		t.Fatalf("second auth: %s", e)
	}
	ts.log.logged(t, "a login refused: already logged in as \""+node("1001"))
}

// --- 2. token replay ---

func TestTokenReplayRefused(t *testing.T) {
	ts := startServer(t, nil, nil)
	now := time.Now()
	tok := mint(testKey, loginClaims("1001", now))
	a := dial(t, ts.addr)
	a.login(node("1001"), tok)
	b := dial(t, ts.addr)
	b.open()
	if e := b.auth(node("1001"), tok); e.Local != "failure" {
		t.Fatalf("replayed login: %s", e)
	}
	ts.log.logged(t, "a login refused: vxi", "already used")

	// A join token works once: join, leave, the same token again is refused.
	jt := mint(testKey, joinClaims("1001", testChannel, now))
	if e := a.join(testRoom, "a", jt); e.attr("type") != "" {
		t.Fatalf("join %s", e)
	}
	a.write("<presence to='" + testRoom + "/a' type='unavailable'/>")
	a.until(func(e *elem) bool { return e.Local == "presence" && e.attr("type") == "unavailable" })
	if e := a.join(testRoom, "a", jt); e.attr("type") != "error" {
		t.Fatalf("replayed join token: %s", e)
	}
	ts.log.logged(t, "the join of \""+testRoom+"\" refused: vxi", "already used")
}

func TestReplaySet(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	r := newReplaySet(10, 10, 2)
	c := claims{Serial: 1, Expires: now.Add(60 * time.Second).Unix()}
	if err := r.use(c, "u", "ip", now); err != nil {
		t.Fatal(err)
	}
	if err := r.use(c, "u", "ip", now.Add(time.Second)); err == nil {
		t.Fatal("vxi taken twice")
	}
	if err := r.use(c, "u", "ip", now.Add(60*time.Second+tokenSkew)); err == nil {
		t.Fatal("vxi taken again at exp + skew")
	}
	if err := r.use(claims{Serial: 2, Expires: c.Expires}, "v", "ip2", now); err != nil {
		t.Fatal(err)
	}
	if err := r.use(claims{Serial: 3, Expires: c.Expires}, "w", "ip3", now); !errors.Is(err, errReplayFull) {
		t.Fatalf("a full set took a third token: %v", err)
	}
	later := now.Add(60*time.Second + tokenSkew + time.Second)
	if err := r.use(claims{Serial: 3, Expires: later.Add(time.Minute).Unix()}, "w", "ip3", later); err != nil {
		t.Fatalf("expired entries not swept: %v", err)
	}
	if len(r.until) != 1 || r.ofUser["u"] != 0 || r.ofIP["ip3"] != 1 {
		t.Fatalf("%d entries after the sweep, counts %v %v", len(r.until), r.ofUser, r.ofIP)
	}
}

// An account or an address at its cap of live tokens is refused, and only it: the others' tokens are still taken, so
// that one player or one address cannot fill the set and keep everyone else from logging in.
func TestReplayCapsArePerAccountAndAddress(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	r := newReplaySet(3, 5, 100)
	exp := now.Add(60 * time.Second).Unix()
	serial := uint64(0)
	take := func(user, ip string) error {
		serial++
		return r.use(claims{Serial: serial, Expires: exp}, user, ip, now)
	}
	for i := 0; i < 3; i++ {
		if err := take("u", "a"); err != nil {
			t.Fatal(err)
		}
	}
	if err := take("u", "b"); err == nil || !strings.Contains(err.Error(), "of this account") {
		t.Fatalf("a fourth live token of one account: %v", err)
	}
	if err := take("v", "a"); err != nil { // another account of the same address
		t.Fatal(err)
	}
	if err := take("w", "a"); err != nil {
		t.Fatal(err)
	}
	if err := take("x", "a"); err == nil || !strings.Contains(err.Error(), "of this address") {
		t.Fatalf("a sixth live token of one address: %v", err)
	}
	if err := take("x", "b"); err != nil { // the same account from another address
		t.Fatalf("another address refused: %v", err)
	}
	later := now.Add(60*time.Second + tokenSkew + time.Second)
	serial++
	if err := r.use(claims{Serial: serial, Expires: later.Add(time.Minute).Unix()}, "u", "a", later); err != nil {
		t.Fatalf("expired tokens still count: %v", err)
	}
}

func TestSipNode(t *testing.T) {
	for uri, want := range map[string]string{
		"sip:.openwatch.ow1.@voice.test.invalid":           ".openwatch.ow1.",
		"sip:confctl-g-openwatch.team1@voice.test.invalid": "confctl-g-openwatch.team1",
		"ow1":              "",
		"sip:@eu.voice":    "",
		"sip:.x.":          "",
		"sip:.x.@":         "",
		"SIP:.x.@eu.voice": "",
		"":                 "",
	} {
		got, ok := sipNode(uri)
		if got != want || ok != (want != "") {
			t.Errorf("sipNode(%q) = %q %v", uri, got, ok)
		}
	}
}

// --- 3. MUC joins need a join token ---

func TestJoinNeedsJoinToken(t *testing.T) {
	ts := startServer(t, nil, nil)
	now := time.Now()
	a := player(t, ts, "1001", "a")
	b := dial(t, ts.addr)
	b.login(node("1002"), mint(testKey, loginClaims("1002", now)))
	other := joinClaims("1002", "confctl-g-openwatch.team2", now)
	for _, c := range []struct{ name, password, why string }{
		{"no password", "", "no password"},
		{"login token", mint(testKey, loginClaims("1002", now)), `vxa "login", not join`},
		{"another user's token", mint(testKey, joinClaims("1001", testChannel, now)), "f names another user"},
		{"another room's token", mint(testKey, other), "t names another room"},
		{"not our key", mint([]byte("not our key"), joinClaims("1002", testChannel, now)), "bad signature"},
	} {
		e := b.join(testRoom, "b", c.password)
		if e.attr("type") != "error" || errorCondition(e) != "auth/not-authorized" || e.childNS("x", nsMUC) == nil {
			t.Fatalf("%s: answer %s", c.name, e)
		}
		if len(ts.log.with("the join of \""+testRoom+"\" refused: "+c.why)) == 0 {
			t.Errorf("%s: not logged:\n%s", c.name, ts.log.text())
		}
	}
	a.ping("p1") // nobody in the room was told of the refused joins

	muted := joinClaims("1002", testChannel, now)
	muted.Action = "join_muted"
	if e := b.join(testRoom, "b", mint(testKey, muted)); e.attr("type") != "" {
		t.Fatalf("join_muted: %s", e)
	}
	if e := a.until(func(e *elem) bool { return e.Local == "presence" }); e.attr("from") != testRoom+"/b" {
		t.Fatalf("a saw %s", e)
	}
	ts.log.logged(t, node("1002")+"\" joined \""+testRoom)
}

func TestNickHeldByAnotherUser(t *testing.T) {
	ts := startServer(t, nil, nil)
	a := player(t, ts, "1001", "a")
	b := dial(t, ts.addr)
	now := time.Now()
	b.login(node("1002"), mint(testKey, loginClaims("1002", now)))
	e := b.join(testRoom, "a", mint(testKey, joinClaims("1002", testChannel, now)))
	if e.attr("type") != "error" || errorCondition(e) != "cancel/conflict" {
		t.Fatalf("nick taken over: %s", e)
	}
	a.ping("p1")
	// a still gets the room's chat.
	a.write("<message type='groupchat' to='" + testRoom + "'><body>still here</body></message>")
	if e := a.until(func(e *elem) bool { return e.Local == "message" }); e.child("body").Text != "still here" {
		t.Fatalf("a's chat %s", e)
	}
}

// --- 4. room stanzas need a join ---

func TestRoomStanzasNeedJoin(t *testing.T) {
	ts := startServer(t, nil, nil)
	a := player(t, ts, "1001", "a")
	b := dial(t, ts.addr)
	b.login(node("1002"), mint(testKey, loginClaims("1002", time.Now())))

	if e := b.invite(testRoom, "c1"); e.attr("type") != "error" || errorCondition(e) != "auth/forbidden" {
		t.Fatalf("invite to a room not joined: %s", e)
	}
	ts.log.logged(t, "an invite refused: the room is not joined")
	if e := b.invite("", "c2"); e.attr("type") != "error" {
		t.Fatalf("invite naming no room: %s", e)
	}
	ts.log.logged(t, "an invite refused: it names no room")
	b.write("<iq type='set' id='ca1' to='" + testRoom + "'><chan_add xmlns='urn:vivox:muc' callid='c3'/></iq>")
	if e := b.until(func(e *elem) bool { return e.attr("id") == "ca1" }); e.attr("type") != "error" {
		t.Fatalf("chan_add to a room not joined: %s", e)
	}
	b.write("<message type='groupchat' to='" + testRoom + "'><body>let me in</body></message>")
	b.ping("p1")
	ts.log.logged(t, "a group message refused: the room is not joined")
	a.ping("p2") // the message never reached the room
	ts.media.mu.Lock()
	legs := len(ts.media.legs)
	ts.media.mu.Unlock()
	if legs != 0 {
		t.Fatalf("%d media legs opened", legs)
	}
	// A member's own invite and chan_add still work.
	answerPort(t, a.invite(testRoom, "ca"))
	a.write("<iq type='set' id='ca2' to='" + testRoom + "'><chan_add xmlns='urn:vivox:muc' callid='ca'/></iq>")
	if e := a.until(func(e *elem) bool { return e.attr("id") == "ca2" }); e.attr("type") != "result" {
		t.Fatalf("member chan_add: %s", e)
	}
}

// --- 5. media only from the player's IP (and see 10) ---

// Through the server: a stray packet to B's port does not take B's audio.
func TestStrayPacketCannotHijack(t *testing.T) {
	ts := startServer(t, nil, nil)
	a, b := player(t, ts, "1001", "a"), player(t, ts, "1002", "b")
	pa, pb := answerPort(t, a.invite(testRoom, "ca")), answerPort(t, b.invite(testRoom, "cb"))
	ts.media.mu.Lock()
	legB := ts.media.legs[pb]
	ts.media.mu.Unlock()
	if legB.want != netip.MustParseAddr("127.0.0.1") {
		t.Fatalf("leg wants %v, not the XMPP connection's IP", legB.want)
	}
	lo := net.IPv4(127, 0, 0, 1)
	ua, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
	ub, _ := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
	defer ua.Close()
	defer ub.Close()
	evil, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2)})
	if err != nil {
		t.Skipf("no second loopback address: %v", err)
	}
	defer evil.Close()
	pkt := gameFrame(0xa0a0a0a0, 0x7e57c4a7, true, 0x4000, 1)
	ub.WriteToUDP(gameFrame(0xb0b0b0b0, 0x7e57c4a7, false, 0x0120, 1), &net.UDPAddr{IP: lo, Port: pb})
	waitFor(t, "b latched", func() bool { return legB.peer.Load() != nil })
	evil.WriteToUDP(pkt, &net.UDPAddr{IP: lo, Port: pb})
	waitFor(t, "stray dropped", func() bool { return legB.dropped.Load() == 1 })
	ua.WriteToUDP(pkt, &net.UDPAddr{IP: lo, Port: pa})
	if voiceFrom(t, ub, 0, 2*time.Second) == nil {
		t.Fatal("a's audio did not arrive")
	}
	if voiceFrom(t, evil, 0, 200*time.Millisecond) != nil {
		t.Fatal("a's audio went to the stray address")
	}
}

// --- 6. resource limits ---

// closedSoon reports whether the server closes c within d without sending anything.
func closedSoon(c net.Conn, d time.Duration) bool {
	c.SetReadDeadline(time.Now().Add(d))
	_, err := c.Read(make([]byte, 1))
	return errors.Is(err, io.EOF) || (err != nil && !errors.Is(err, os.ErrDeadlineExceeded))
}

func TestConnLimits(t *testing.T) {
	ts := startServer(t, func(c *settings) { c.maxConns = 2 }, nil)
	c1, c2 := dial(t, ts.addr), dial(t, ts.addr)
	c1.open()
	c2.open()
	for i := 0; i < 3; i++ {
		c, err := net.Dial("tcp", ts.addr)
		if err != nil {
			t.Fatal(err)
		}
		if !closedSoon(c, 2*time.Second) {
			t.Fatal("a connection over the limit was not closed")
		}
		c.Close()
	}
	// three refusals, logged at the first and the second
	if lines := ts.log.with("127.0.0.1: a connection refused: 2 connections in all"); len(lines) != 2 {
		t.Fatalf("refusals logged %q (want the first and then at each power of two)", lines)
	}
	c1.c.Close()
	waitFor(t, "c1 released", func() bool {
		ts.srv.cmu.Lock()
		defer ts.srv.cmu.Unlock()
		return ts.srv.conns == 1
	})
	dial(t, ts.addr).open() // room again
}

func TestConnLimitPerIP(t *testing.T) {
	ts := startServer(t, func(c *settings) { c.maxConnsPerIP = 1 }, nil)
	dial(t, ts.addr).open()
	c, err := net.Dial("tcp", ts.addr)
	if err != nil {
		t.Fatal(err)
	}
	if !closedSoon(c, 2*time.Second) {
		t.Fatal("a second connection from one IP was not closed")
	}
	ts.log.logged(t, "a connection refused: 1 connections from this address")
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 2)}}
	other, err := d.Dial("tcp", ts.addr)
	if err != nil {
		t.Skipf("no second loopback address: %v", err)
	}
	other.SetDeadline(time.Now().Add(5 * time.Second))
	tc := &tclient{t: t, c: other}
	tc.r = bufioReader(other)
	tc.open() // another IP still gets in
}

func TestSASLDeadline(t *testing.T) {
	ts := startServer(t, nil, func(s *xmppServer) { s.authTimeout = 300 * time.Millisecond })
	slow := dial(t, ts.addr)
	slow.open()
	start := time.Now()
	if !closedSoon(slow.c, 5*time.Second) {
		t.Fatal("a connection without SASL stayed open")
	}
	if d := time.Since(start); d < 200*time.Millisecond {
		t.Fatalf("closed after %v, before the deadline", d)
	}
	ts.log.logged(t, "a connection closed before its login: no login within 300ms")
	ok := dial(t, ts.addr)
	ok.login(node("1001"), mint(testKey, loginClaims("1001", time.Now())))
	time.Sleep(500 * time.Millisecond)
	ok.ping("p1") // a logged-in connection keeps the idle timeout
}

func TestStanzaCaps(t *testing.T) {
	ts := startServer(t, nil, nil)

	// Before SASL: 8 KiB.
	pre := dial(t, ts.addr)
	pre.open()
	pre.c.Write([]byte("<auth xmlns='urn:ietf:params:xml:ns:xmpp-sasl' mechanism='PLAIN'>" + strings.Repeat("A", 9<<10) + "</auth>"))
	if !closedSoon(pre.c, 2*time.Second) {
		t.Fatal("a 9 KiB stanza before SASL was read")
	}
	ts.log.logged(t, "a connection closed before its login: stanza over 8192 bytes")

	// After SASL: 60 KiB is read, more than 64 KiB closes.
	tc := dial(t, ts.addr)
	tc.login(node("1001"), mint(testKey, loginClaims("1001", time.Now())))
	tc.write("<message type='chat' to='nobody@voice.test.invalid'><body>" + strings.Repeat("x", 60<<10) + "</body></message>")
	tc.ping("p1")
	tc.c.Write([]byte("<message type='chat' to='nobody'><body>" + strings.Repeat("x", 65<<10) + "</body></message>"))
	if !closedSoon(tc.c, 2*time.Second) {
		t.Fatal("a 65 KiB stanza was read")
	}
	ts.log.logged(t, node("1001")+"\" logged out (stanza over 65536 bytes)")

	// The tree is capped too: 300 elements in a few KiB.
	deep := dial(t, ts.addr)
	deep.login(node("1002"), mint(testKey, loginClaims("1002", time.Now())))
	deep.c.Write([]byte("<iq type='get' id='x'>" + strings.Repeat("<a/>", 300) + "</iq>"))
	if !closedSoon(deep.c, 2*time.Second) {
		t.Fatal("a 300 element stanza was read")
	}
	ts.log.logged(t, node("1002")+"\" logged out ("+errStanzaShape.Error()+")")
}

func TestStanzaReader(t *testing.T) {
	r := &stanzaReader{r: bufioReader(strings.NewReader(strings.Repeat("a", 100)))}
	r.reset(10)
	for i := 0; i < 10; i++ {
		if _, err := r.ReadByte(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.ReadByte(); !errors.As(err, new(errStanzaTooBig)) {
		t.Fatalf("byte 11: %v", err)
	}
	r.reset(10)
	if n, err := r.Read(make([]byte, 50)); n != 10 || err != nil {
		t.Fatalf("Read took %d %v", n, err)
	}
	if _, err := r.Read(make([]byte, 1)); err == nil {
		t.Fatal("Read past the cap")
	}
}

func TestRoomLimit(t *testing.T) {
	ts := startServer(t, nil, nil)
	a := player(t, ts, "1001", "a")
	now := time.Now()
	for i := 2; i <= maxRoomsPerConn+1; i++ {
		ch := "confctl-g-openwatch.room" + strconv.Itoa(i)
		e := a.join(ch+"@muc.voice.test.invalid", "a", mint(testKey, joinClaims("1001", ch, now)))
		if i <= maxRoomsPerConn && e.attr("type") != "" {
			t.Fatalf("room %d: %s", i, e)
		}
		if i > maxRoomsPerConn && errorCondition(e) != "wait/resource-constraint" {
			t.Fatalf("room %d over the limit: %s", i, e)
		}
	}
	ts.log.logged(t, "refused: 8 rooms already")
}

// --- 7. the public host ---

func TestMediaHostResolved(t *testing.T) {
	log := &recordLog{}
	m := newMediaServer(settings{mediaIP: "198.51.100.18", mediaHost: "voice.test.invalid"}, log)
	now := time.Unix(1_800_000_000, 0)
	m.now = func() time.Time { return now }
	calls, answer := 0, []net.IP{net.ParseIP("2001:db8::1"), net.IPv4(203, 0, 113, 7)}
	var fail error
	replaceLookup(t, func(ctx context.Context, host string) ([]net.IP, error) {
		calls++
		if host != "voice.test.invalid" {
			t.Errorf("looked up %q", host)
		}
		return answer, fail
	})
	if ip := m.answerIP(); ip != "203.0.113.7" || calls != 1 {
		t.Fatalf("answer %s after %d lookups", ip, calls)
	}
	now = now.Add(59 * time.Second)
	if ip := m.answerIP(); ip != "203.0.113.7" || calls != 1 {
		t.Fatalf("cache: %s after %d lookups", ip, calls)
	}
	now = now.Add(2 * time.Second)
	answer = []net.IP{net.IPv4(203, 0, 113, 8)}
	if ip := m.answerIP(); ip != "203.0.113.8" || calls != 2 {
		t.Fatalf("after 61 s: %s after %d lookups", ip, calls)
	}
	log.logged(t, "voice.test.invalid is at 203.0.113.8 now (was 203.0.113.7)")
	now = now.Add(61 * time.Second)
	answer, fail = nil, errors.New("no such host")
	if ip := m.answerIP(); ip != "198.51.100.18" {
		t.Fatalf("lookup failure answered %s", ip)
	}
	log.logged(t, "does not resolve (no such host): the calls are answered with 198.51.100.18")
	answer, fail = []net.IP{net.ParseIP("2001:db8::1")}, nil
	if ip := m.answerIP(); ip != "198.51.100.18" {
		t.Fatalf("an IPv6-only answer gave %s", ip)
	}
	if plain := newMediaServer(settings{mediaIP: "192.168.1.99"}, log); plain.answerIP() != "192.168.1.99" {
		t.Fatal("without a host name the answer is not the address")
	}
}

func replaceLookup(t *testing.T, f func(context.Context, string) ([]net.IP, error)) {
	old := lookupIPv4
	lookupIPv4 = f
	t.Cleanup(func() { lookupIPv4 = old })
}

func TestInviteAnswersMediaHost(t *testing.T) {
	replaceLookup(t, func(context.Context, string) ([]net.IP, error) { return []net.IP{net.IPv4(203, 0, 113, 9)}, nil })
	ts := startServer(t, func(c *settings) { c.mediaHost = "voice.test.invalid" }, nil)
	a := player(t, ts, "1001", "a")
	e := a.invite(testRoom, "c1")
	answerPort(t, e)
	if sdp := e.childNS("invite", nsVivox).Text; !strings.Contains(sdp, "c=IN IP4 203.0.113.9") {
		t.Fatalf("answer %q", sdp)
	}
}

// --- 8. what the log shows of a client's strings ---

// A client's string is shown quoted, cut and with a token hidden, however long or hostile it is.
func TestLogShowsClientStringsCut(t *testing.T) {
	ts := startServer(t, nil, nil)
	tok := mint(testKey, loginClaims("1001", time.Now()))
	tc := dial(t, ts.addr)
	tc.open()
	tc.auth(strings.Repeat("x", 1000)+"\n", tok)
	ts.log.logged(t, "a login refused: authcid is not the node of f", "...(1001 bytes)")
	tc2 := dial(t, ts.addr)
	tc2.open()
	tc2.auth("a"+tok, mint(testKey, loginClaims("1002", time.Now())))
	ts.log.logged(t, `for "a<token>"`)
	for _, line := range strings.Split(ts.log.text(), "\n") {
		if len(line) > 400 || strings.Contains(line, "\n") {
			t.Errorf("a line of %d bytes", len(line))
		}
	}
	if strings.Contains(ts.log.text(), tok) {
		t.Fatal("the log holds the token")
	}
	if got := shown("ééé" + strings.Repeat("é", shownMax)); !strings.HasSuffix(got, `...(198 bytes)"`) {
		t.Errorf("cut on a rune boundary: %s", got)
	}
}

// --- 9. calls per account and per address ---

// One account holds at most callsPerAccount calls, over all its connections, one address at most callsPerIP, and the
// server as many as its media range has ports, so that no account or address takes the ports the others' calls need.
func TestCallsPerAccountAndAddress(t *testing.T) {
	ts := startServer(t, func(c *settings) { c.callsPerIP = 5 }, nil)
	now := time.Now()
	a1 := player(t, ts, "1001", "a")
	a2 := dial(t, ts.addr) // the same account's second connection
	a2.login(node("1001"), mint(testKey, loginClaims("1001", now)))
	if e := a2.join(testRoom, "a", mint(testKey, joinClaims("1001", testChannel, now))); e.attr("type") != "" {
		t.Fatalf("second connection's join: %s", e)
	}
	answerPort(t, a1.invite(testRoom, "c1"))
	answerPort(t, a2.invite(testRoom, "c2"))
	answerPort(t, a1.invite(testRoom, "c3")) // party, team and match
	if e := a1.invite(testRoom, "c4"); errorCondition(e) != "wait/resource-constraint" {
		t.Fatalf("a fourth call of one account: %s", e)
	}
	if e := a2.invite(testRoom, "c5"); errorCondition(e) != "wait/resource-constraint" {
		t.Fatalf("a fourth call of one account on its other connection: %s", e)
	}
	answerPort(t, a1.invite(testRoom, "c1")) // a new invite of a call it has replaces it
	ts.log.logged(t, "a call refused: 3 calls of one account already")
	if n := len(ts.log.with("1001")); n == 0 {
		t.Fatal("no line of the account")
	}
	for _, line := range ts.log.with("a call refused") {
		if strings.Contains(line, "1001") {
			t.Fatalf("a refusal names the account: %s", line)
		}
	}

	// Other accounts from the same address: 5 calls in all, the sixth refused.
	calls := 3
	for id := 1002; calls < 5; id++ {
		p := player(t, ts, strconv.Itoa(id), "p"+strconv.Itoa(id))
		answerPort(t, p.invite(testRoom, "d"+strconv.Itoa(id)))
		calls++
	}
	p := player(t, ts, "1009", "p1009")
	if e := p.invite(testRoom, "d1009"); errorCondition(e) != "wait/resource-constraint" {
		t.Fatalf("call %d of one address: %s", calls+1, e)
	}
	ts.log.logged(t, "a call refused: 5 calls of one address already")

	one := startServer(t, func(c *settings) { c.mediaPorts[1] = c.mediaPorts[0] }, nil) // one port: one call
	answerPort(t, player(t, one, "2001", "a").invite(testRoom, "e1"))
	if e := player(t, one, "2002", "b").invite(testRoom, "e2"); errorCondition(e) != "wait/resource-constraint" {
		t.Fatalf("a call past the media range: %s", e)
	}
	one.log.logged(t, "an invite refused: no free media port")
}

// A relay's socket that the server vouches for as the player's address (Vouch: the stream of a player in an SSH tunnel,
// whose XMPP connection comes from the SSH server) latches the call; once the vouch ends its packets are dropped again,
// and a vouch for another address never takes a call.
func TestAVouchedSocketCarriesThePlayersCall(t *testing.T) {
	ts := startServer(t, nil, nil)
	srv := &Server{media: ts.media}
	b := player(t, ts, "1002", "b")
	pb := answerPort(t, b.invite(testRoom, "cb"))
	ts.media.mu.Lock()
	legB := ts.media.legs[pb]
	ts.media.mu.Unlock()
	relay, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2)})
	if err != nil {
		t.Skipf("no second loopback address: %v", err)
	}
	defer relay.Close()
	socket := relay.LocalAddr().(*net.UDPAddr).AddrPort()
	to := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: pb}
	frame := gameFrame(0xb0b0b0b0, 0x7e57c4a7, false, 0x0120, 1)

	other := srv.Vouch(socket, netip.MustParseAddr("10.0.0.9"))
	relay.WriteToUDP(frame, to)
	waitFor(t, "a vouch for another address dropped", func() bool { return legB.dropped.Load() == 1 })
	other()
	done := srv.Vouch(socket, legB.want)
	relay.WriteToUDP(frame, to)
	waitFor(t, "b latched to the relay", func() bool { return legB.peer.Load() != nil && *legB.peer.Load() == socket })
	done()
	relay.WriteToUDP(frame, to)
	waitFor(t, "dropped once the vouch ended", func() bool { return legB.dropped.Load() == 2 })
}

// A game tunnel brings a call's packets from an address of its own (tunnelled): the call is taken from it once the player's address
// has sent nothing for tunnelAfter, only with a frame the account may send, and from no other address after. A call whose player's
// address sent anything never is.
func TestATunnelCarriesACallItsPlayersAddressDoesNot(t *testing.T) {
	ts := startServer(t, nil, func(s *xmppServer) { s.media.rosterGap, s.media.tunnelAfter = time.Millisecond, 400*time.Millisecond })
	a, b := player(t, ts, "1001", "a"), player(t, ts, "1002", "b")
	udp := func(last byte) *net.UDPConn {
		u, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, last)})
		if err != nil {
			t.Skipf("no loopback address %d: %v", last, err)
		}
		t.Cleanup(func() { u.Close() })
		return u
	}
	ua, tunnel, evil := udp(1), udp(2), udp(3)
	pa, pb := answerPort(t, a.invite(testRoom, "ca")), answerPort(t, b.invite(testRoom, "cb"))
	ts.media.mu.Lock()
	legA, legB := ts.media.legs[pa], ts.media.legs[pb]
	ts.media.mu.Unlock()
	to := func(port int) *net.UDPAddr { return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port} }
	const room, idA, idB = 0x7e57c4a7, 0xa0a0a0a0, 0xb0b0b0b0
	ua.WriteToUDP([]byte("not a frame"), to(pa)) // a's own address is heard, though it has not latched yet
	tunnel.WriteToUDP(gameFrame(idB, room, false, 0x0120, 1), to(pb))
	waitFor(t, "too early for a tunnel", func() bool { return legA.dropped.Load() == 1 && legB.dropped.Load() == 1 })

	time.Sleep(ts.media.tunnelAfter)
	evil.WriteToUDP(gameFrame(idA, room, false, 0x0120, 1), to(pa))
	waitFor(t, "a's call kept to a's address", func() bool { return legA.dropped.Load() == 2 })
	ua.WriteToUDP(gameFrame(idA, room, false, 0x0120, 2), to(pa))
	waitFor(t, "a latched", func() bool { return legA.known.Load() })
	tunnel.WriteToUDP([]byte("not a frame"), to(pb))
	tunnel.WriteToUDP(gameFrame(idA, room, false, 0x0120, 1), to(pb)) // another account's id
	waitFor(t, "b's call takes no other's frame", func() bool { return legB.dropped.Load() == 2 && legB.refused.Load() == 1 })
	if legB.peer.Load() != nil {
		t.Fatalf("b's call latched to %v", legB.peer.Load())
	}
	tunnel.WriteToUDP(gameFrame(idB, room, false, 0x0120, 2), to(pb))
	waitFor(t, "b latched to the tunnel", func() bool { return legB.peer.Load() != nil })
	evil.WriteToUDP(gameFrame(idB, room, false, 0x0120, 3), to(pb)) // b's own ids, from a third address
	waitFor(t, "a third address dropped", func() bool { return legB.dropped.Load() == 3 })

	ua.WriteToUDP(gameFrame(idA, room, true, 0x4000, 3), to(pa))
	if voiceFrom(t, tunnel, idA, 2*time.Second) == nil {
		t.Fatal("b does not hear a through the tunnel")
	}
	tunnel.WriteToUDP(gameFrame(idB, room, true, 0x4000, 4), to(pb))
	if voiceFrom(t, ua, idB, 2*time.Second) == nil {
		t.Fatal("a does not hear b, who speaks through the tunnel")
	}
	if voiceFrom(t, evil, 0, 200*time.Millisecond) != nil {
		t.Fatal("a voice went to the third address")
	}
}

// Catches: a stranger that sends frames with made-up ids to a call's port taking it from the player, for the call's rest or, by the
// account's sender id, for the next one.
func TestAStrangerDoesNotKeepACall(t *testing.T) {
	const room, made, idA, idB, idC = 0x7e57c4a7, 0x666, 0xa0a0a0a0, 0xb0b0b0b0, 0xc0c0c0c0
	ts := startServer(t, nil, func(s *xmppServer) { s.media.rosterGap, s.media.tunnelAfter = time.Millisecond, 400*time.Millisecond })
	udp := func(last byte) *net.UDPConn {
		u, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, last)})
		if err != nil {
			t.Skipf("no loopback address %d: %v", last, err)
		}
		t.Cleanup(func() { u.Close() })
		return u
	}
	own, tunnel, evil := udp(1), udp(2), udp(3)
	to := func(port int) *net.UDPAddr { return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port} }
	legAt := func(port int) *leg {
		ts.media.mu.Lock()
		defer ts.media.mu.Unlock()
		return ts.media.legs[port]
	}

	// The stranger sends before and after the wait, and so does the tunnel: neither gets the call.
	pa := answerPort(t, player(t, ts, "1001", "a").invite(testRoom, "ca"))
	legA := legAt(pa)
	evil.WriteToUDP(gameFrame(made, made, false, 0x0120, 1), to(pa))
	tunnel.WriteToUDP(gameFrame(idA, room, false, 0x0120, 1), to(pa))
	waitFor(t, "both too early", func() bool { return legA.dropped.Load() == 2 })
	time.Sleep(ts.media.tunnelAfter)
	evil.WriteToUDP(gameFrame(made, made, false, 0x0120, 2), to(pa))
	tunnel.WriteToUDP(gameFrame(idA, room, false, 0x0120, 2), to(pa))
	waitFor(t, "both dropped after the wait", func() bool { return legA.dropped.Load() == 4 })
	own.WriteToUDP(gameFrame(idA, room, false, 0x0120, 3), to(pa))
	waitFor(t, "a latched to its own address", func() bool { return legA.known.Load() && legA.sender.Load() == idA })

	// A stranger alone with a call: not with another room id than the room's calls have.
	pb := answerPort(t, player(t, ts, "1002", "b").invite(testRoom, "cb"))
	legB := legAt(pb)
	time.Sleep(ts.media.tunnelAfter)
	evil.WriteToUDP(gameFrame(made, made, false, 0x0120, 1), to(pb))
	waitFor(t, "another room id dropped", func() bool { return legB.dropped.Load() == 1 })
	// With the room's id it gets the call, until the player's own address sends a frame.
	evil.WriteToUDP(gameFrame(made, room, false, 0x0120, 2), to(pb))
	waitFor(t, "the stranger has b's call", func() bool { return legB.known.Load() && legB.sender.Load() == made })
	own.WriteToUDP(gameFrame(idB, room, false, 0x0120, 3), to(pb))
	waitFor(t, "b has its call back", func() bool { return legB.known.Load() && legB.sender.Load() == idB })
	n := legB.dropped.Load()
	evil.WriteToUDP(gameFrame(made, room, false, 0x0120, 4), to(pb))
	waitFor(t, "the stranger dropped", func() bool { return legB.dropped.Load() == n+1 })
	if peer := legB.peer.Load(); peer == nil || peer.Port() != uint16(own.LocalAddr().(*net.UDPAddr).Port) {
		t.Fatalf("b's call is sent to %v, want its own address", peer)
	}

	// A call that ended in the stranger's hands does not keep the account's next one from its own address.
	pc := answerPort(t, player(t, ts, "1003", "c").invite(testRoom, "cc"))
	legC := legAt(pc)
	time.Sleep(ts.media.tunnelAfter)
	evil.WriteToUDP(gameFrame(made+1, room, false, 0x0120, 1), to(pc))
	waitFor(t, "the stranger has c's call", func() bool { return legC.known.Load() })
	legC.end("the test ends it")
	pc = answerPort(t, player(t, ts, "1003", "c2").invite(testRoom, "cc2"))
	legC = legAt(pc)
	own.WriteToUDP(gameFrame(idC, room, false, 0x0120, 1), to(pc))
	waitFor(t, "c's next call taken from its own address", func() bool { return legC.known.Load() && legC.sender.Load() == idC })
}

// --- 10. a call's peer is latched and moved only by the call's own frames ---

// A packet from the player's address latches the call only when it is a frame whose sender id is the account's; a
// packet from a new port of that address moves the call only when its frame carries the call's bound ids and its RTP
// stream. Anything else is dropped and counted.
func TestLatchAndMoveNeedTheCallsOwnFrame(t *testing.T) {
	ts := startServer(t, nil, func(s *xmppServer) { s.media.rosterGap = time.Millisecond })
	a, b := player(t, ts, "1001", "a"), player(t, ts, "1002", "b")
	pa, pb := answerPort(t, a.invite(testRoom, "ca")), answerPort(t, b.invite(testRoom, "cb"))
	lo := net.IPv4(127, 0, 0, 1)
	udp := func() *net.UDPConn {
		u, err := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { u.Close() })
		return u
	}
	ua, ub, uOther, uNew := udp(), udp(), udp(), udp()
	to := func(port int) *net.UDPAddr { return &net.UDPAddr{IP: lo, Port: port} }
	const room = 0x7e57c4a7
	ts.media.mu.Lock()
	legB := ts.media.legs[pb]
	ts.media.mu.Unlock()

	ts.media.mu.Lock()
	legA := ts.media.legs[pa]
	ts.media.mu.Unlock()
	ua.WriteToUDP(gameFrame(0xa0a0a0a0, room, false, 0x0120, 1), to(pa)) // a's id is bound to a
	waitFor(t, "a's id bound", func() bool { return legA.known.Load() })
	ping := append([]byte{0x80, 0x7e, 0, 9, 0, 0, 0, 0, 0xef, 0x68, 0xf2, 0xfd}, []byte("lmpp\x00\x00\x24\x33\x00\x05\x5b\xa3\x00\x00\x00\x01")...)
	uOther.WriteToUDP([]byte("not a frame"), to(pb))
	uOther.WriteToUDP(ping, to(pb))
	uOther.WriteToUDP(gameFrameIn(0xb0, 0xa0a0a0a0, room, false, 0x0120, 1), to(pb)) // another account's id
	waitFor(t, "two packets dropped, a frame refused", func() bool { return legB.dropped.Load() >= 2 && legB.refused.Load() >= 1 })
	if legB.peer.Load() != nil {
		t.Fatalf("b's call latched to %v by packets that are not its own frames", legB.peer.Load())
	}
	ub.WriteToUDP(gameFrame(0xb0b0b0b0, room, false, 0x0120, 1), to(pb))
	waitFor(t, "b latched", func() bool { return legB.peer.Load() != nil })
	if got := int(legB.peer.Load().Port()); got != ub.LocalAddr().(*net.UDPAddr).Port {
		t.Fatalf("latched to port %d", got)
	}

	before := legB.dropped.Load()
	uNew.WriteToUDP(ping, to(pb))
	uNew.WriteToUDP([]byte("not a frame"), to(pb))
	uNew.WriteToUDP(gameFrame(0xb0b0b0b0, room+1, false, 0x0120, 2), to(pb))         // b's id, another room
	uNew.WriteToUDP(gameFrame(0xb1b1b1b1, room, false, 0x0120, 3), to(pb))           // another id
	uNew.WriteToUDP(gameFrameIn(0x1234, 0xb0b0b0b0, room, false, 0x0120, 4), to(pb)) // b's ids, another stream
	waitFor(t, "five packets from the new port dropped", func() bool { return legB.dropped.Load() >= before+5 })
	if got := int(legB.peer.Load().Port()); got != ub.LocalAddr().(*net.UDPAddr).Port {
		t.Fatalf("moved to port %d by packets that are not the call's own frames", got)
	}
	ua.WriteToUDP(gameFrame(0xa0a0a0a0, room, true, 0x4000, 2), to(pa))
	if voiceFrom(t, ub, 0xa0a0a0a0, 2*time.Second) == nil {
		t.Fatal("b's latched port lost a's voice")
	}
	uNew.WriteToUDP(gameFrame(0xb0b0b0b0, room, false, 0x0120, 4), to(pb)) // the call's own frame: a rebinding
	waitFor(t, "b moved", func() bool { return int(legB.peer.Load().Port()) == uNew.LocalAddr().(*net.UDPAddr).Port })
	ts.log.logged(t, "moved from 127.0.0.1:")
}

// --- 11. one account in two rooms ---

// One account in two rooms (its party's and its team's) holds two calls, each on its own port, sent from one local
// port or from two; each room's voice reaches only that room.
func TestOneAccountInTwoRooms(t *testing.T) {
	const room2 = "confctl-g-openwatch.party1@muc.voice.test.invalid"
	const id1, id2 = 0x7e57c4a7, 0x0badcafe
	for _, locals := range []int{1, 2} {
		t.Run(strconv.Itoa(locals)+" local ports", func(t *testing.T) {
			ts := startServer(t, nil, func(s *xmppServer) { s.media.rosterGap = time.Millisecond })
			now := time.Now()
			lo := net.IPv4(127, 0, 0, 1)
			udp := func() *net.UDPConn {
				u, err := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { u.Close() })
				return u
			}
			to := func(port int) *net.UDPAddr { return &net.UDPAddr{IP: lo, Port: port} }
			p := player(t, ts, "1001", "p") // in both rooms
			if e := p.join(room2, "p", mint(testKey, joinClaims("1001", "confctl-g-openwatch.party1", now))); e.attr("type") != "" {
				t.Fatalf("p's second join: %s", e)
			}
			q := player(t, ts, "1002", "q") // the team's
			r := dial(t, ts.addr)           // the party's
			r.login(node("1003"), mint(testKey, loginClaims("1003", now)))
			r.join(room2, "r", mint(testKey, joinClaims("1003", "confctl-g-openwatch.party1", now)))
			pq, pr := answerPort(t, q.invite(testRoom, "q1")), answerPort(t, r.invite(room2, "r1"))
			p1, p2 := answerPort(t, p.invite(testRoom, "p1")), answerPort(t, p.invite(room2, "p2"))
			if p1 == p2 {
				t.Fatal("one port for p's two calls")
			}
			uq, ur, u1 := udp(), udp(), udp()
			u2 := u1
			if locals == 2 {
				u2 = udp()
			}
			uq.WriteToUDP(gameFrame(0xc0c0c0c0, id1, false, 0x0120, 1), to(pq))
			ur.WriteToUDP(gameFrame(0xd0d0d0d0, id2, false, 0x0120, 1), to(pr))
			u1.WriteToUDP(gameFrameIn(0x1111, 0xa0a0a0a0, id1, false, 0x0120, 1), to(p1))
			u2.WriteToUDP(gameFrameIn(0x2222, 0xa0a0a0a0, id2, false, 0x0120, 1), to(p2))
			ts.log.logged(t, node("1001")+`" speaks as a0a0a0a0 in "`+testRoom)
			ts.log.logged(t, node("1001")+`" speaks as a0a0a0a0 in "`+room2)
			packets(uq, 100*time.Millisecond)
			packets(ur, 100*time.Millisecond)
			u1.WriteToUDP(gameFrameIn(0x1111, 0xa0a0a0a0, id1, true, 0x4000, 2), to(p1)) // p talks in the team
			if voiceFrom(t, uq, 0xa0a0a0a0, time.Second) == nil {
				t.Fatal("q did not hear p in the team")
			}
			if voiceFrom(t, ur, 0, 200*time.Millisecond) != nil {
				t.Fatal("r heard p's team voice in the party")
			}
			u2.WriteToUDP(gameFrameIn(0x2222, 0xa0a0a0a0, id2, true, 0x4000, 2), to(p2)) // and in the party
			if voiceFrom(t, ur, 0xa0a0a0a0, time.Second) == nil {
				t.Fatal("r did not hear p in the party")
			}
			if voiceFrom(t, uq, 0, 200*time.Millisecond) != nil {
				t.Fatal("q heard p's party voice in the team")
			}
			if strings.Contains(ts.log.text(), "both send to") {
				t.Fatalf("one account's two calls from one port were taken for two games: %s", ts.log.text())
			}
		})
	}
}

// Each call's client address is in the log line of its first frame, and two calls of two accounts whose packets go to
// one client address and port (two games behind one address on one local port: the system gives one game the packets
// of both, and the other's library ends its call) are told in the log.
func TestTwoGamesOnOneClientPortAreTold(t *testing.T) {
	ts := startServer(t, nil, func(s *xmppServer) { s.media.rosterGap = time.Millisecond })
	a, b := player(t, ts, "1001", "a"), player(t, ts, "1002", "b")
	pa, pb := answerPort(t, a.invite(testRoom, "ca")), answerPort(t, b.invite(testRoom, "cb"))
	lo := net.IPv4(127, 0, 0, 1)
	u, err := net.ListenUDP("udp", &net.UDPAddr{IP: lo})
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	const room = 0x7e57c4a7
	u.WriteToUDP(gameFrameIn(0x1111, 0xa0a0a0a0, room, false, 0x0120, 1), &net.UDPAddr{IP: lo, Port: pa})
	from := u.LocalAddr().String()
	ts.log.logged(t, node("1001")+`" speaks as a0a0a0a0 in "`+testRoom, "from "+from)
	if strings.Contains(ts.log.text(), "both send to") {
		t.Fatal("one call told as shared")
	}
	u.WriteToUDP(gameFrameIn(0x2222, 0xb0b0b0b0, room, false, 0x0120, 1), &net.UDPAddr{IP: lo, Port: pb})
	ts.log.logged(t, "the calls on UDP "+strconv.Itoa(pb)+" and "+strconv.Itoa(pa)+" both send to "+from)
}

// --- 12. presence relayed, rooms left ---

// Of a client's presence only the library's own <m xmlns='urn:vivox:presence'> reaches the others: a forged occupant
// item (a moderator, another jid) or any other payload is dropped, and the server's item stays the only occupant data.
func TestPresenceRelaysOnlyTheLibrarysOwnPayload(t *testing.T) {
	ts := startServer(t, nil, nil)
	now := time.Now()
	a := player(t, ts, "1001", "a")
	b := dial(t, ts.addr)
	b.login(node("1002"), mint(testKey, loginClaims("1002", now)))
	forged := "<x xmlns='http://jabber.org/protocol/muc#user'><item affiliation='owner' jid='" + node("1001") +
		"@voice.test.invalid/V1' role='moderator'/></x><status xmlns='jabber:client'>hi</status><z xmlns='urn:other'/>"
	b.write("<presence to='" + testRoom + "/b'><m xmlns='urn:vivox:presence'><display_name>bo</display_name></m>" + forged +
		"<x xmlns='http://jabber.org/protocol/muc'><password>" + mint(testKey, joinClaims("1002", testChannel, now)) +
		"</password></x></presence>")
	check := func(what string, e *elem) {
		t.Helper()
		got := e.String()
		if strings.Contains(got, "moderator") || strings.Contains(got, "owner") || strings.Contains(got, "urn:other") ||
			strings.Contains(got, ">hi<") || !strings.Contains(got, "display_name>bo<") {
			t.Fatalf("%s: %s", what, got)
		}
		items := 0
		for _, k := range e.Kids {
			if k.Space == nsMUCUser {
				items++
				if it := k.child("item"); it == nil || it.attr("role") != "participant" || it.attr("jid") != b.jid {
					t.Fatalf("%s: the occupant item %s", what, k)
				}
			}
		}
		if items != 1 {
			t.Fatalf("%s: %d occupant items in %s", what, items, got)
		}
	}
	check("the join a saw", a.until(func(e *elem) bool { return e.Local == "presence" && e.attr("from") == testRoom+"/b" }))
	b.until(func(e *elem) bool { return e.Local == "message" })
	b.write("<presence id='u1' to='" + testRoom + "/b'><m xmlns='urn:vivox:presence'><audio/><display_name>bo</display_name></m>" +
		forged + "</presence>")
	check("the update a saw", a.until(func(e *elem) bool { return e.Local == "presence" && e.attr("from") == testRoom+"/b" }))
}

// leaveRoom (Server.Leave) takes an account out of a room as its own leave would: the others are told, its call there
// ends, and it is told itself; its other rooms stay.
func TestAnAccountIsTakenOutOfARoom(t *testing.T) {
	const room2 = "confctl-g-openwatch.party1@muc.voice.test.invalid"
	ts := startServer(t, nil, nil)
	now := time.Now()
	a, b := player(t, ts, "1001", "a"), player(t, ts, "1002", "b")
	if e := a.join(room2, "a", mint(testKey, joinClaims("1001", "confctl-g-openwatch.party1", now))); e.attr("type") != "" {
		t.Fatalf("a's second join: %s", e)
	}
	answerPort(t, a.invite(testRoom, "ca"))
	answerPort(t, a.invite(room2, "ca2"))
	if n := ts.srv.leaveRoom(node("1001"), "confctl-g-openwatch.team1"); n != 1 {
		t.Fatalf("left %d rooms", n)
	}
	if e := b.until(func(e *elem) bool { return e.Local == "presence" && e.attr("from") == testRoom+"/a" }); e.attr("type") != "unavailable" {
		t.Fatalf("b saw %s", e)
	}
	if e := a.until(func(e *elem) bool { return e.Local == "presence" && e.attr("from") == testRoom+"/a" }); e.attr("type") != "unavailable" ||
		!strings.Contains(e.String(), "code='110'") {
		t.Fatalf("a was told %s", e)
	}
	ts.log.logged(t, `call "ca" ended, its player left the room`)
	ts.media.mu.Lock()
	legs := 0
	for _, l := range ts.media.legs {
		if l.user == node("1001") {
			legs++
		}
	}
	ts.media.mu.Unlock()
	if legs != 1 {
		t.Fatalf("%d calls of a left, want its party's", legs)
	}
	a.ping("p1") // a's connection stays, in its other room
	if n := ts.srv.leaveRoom(node("1001"), "confctl-g-openwatch.team1"); n != 0 {
		t.Fatalf("left %d rooms again", n)
	}
}

// --- 13. a client that stops reading ---

// A member that stops reading holds nobody up: the others get the room's messages and the sender's own answers at once,
// while its outbox fills and it is dropped.
func TestASlowClientHoldsNobodyUp(t *testing.T) {
	ts := startServer(t, nil, noRelayBounds) // the outbox is what is tested
	a, b := player(t, ts, "1001", "a"), player(t, ts, "1002", "b")
	slow := player(t, ts, "1003", "s")
	slow.c.(*net.TCPConn).SetReadBuffer(4 << 10) // and reads nothing from now on
	b.until(func(e *elem) bool { return e.Local == "presence" && e.attr("from") == testRoom+"/s" })
	a.until(func(e *elem) bool { return e.Local == "presence" && e.attr("from") == testRoom+"/s" })
	const n = 1000 // 8 MB in all: past what the kernel takes for the slow client
	got := make(chan int, 1)
	b.c.SetDeadline(time.Now().Add(30 * time.Second))
	go func() { // b reads every message (off the test's goroutine: no t.Fatal here)
		count := 0
		for count < n {
			tok, err := b.dec.Token()
			if err != nil {
				break
			}
			if st, ok := tok.(xml.StartElement); ok && st.Name.Local == "message" {
				count++
			}
		}
		got <- count
	}()
	body := strings.Repeat("x", 8<<10)
	a.c.SetDeadline(time.Now().Add(30 * time.Second))
	start := time.Now()
	for i := 0; i < n; i++ {
		a.write("<message type='groupchat' to='" + testRoom + "'><body>" + body + "</body></message>")
		if i%30 == 29 { // the sender's own answer comes back at once, behind its copies of the room's messages
			id := "p" + strconv.Itoa(i)
			a.write("<iq type='get' id='" + id + "'><ping xmlns='urn:xmpp:ping'/></iq>")
			for e := a.next(); e.Local != "iq" || e.attr("id") != id; e = a.next() {
			}
		}
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("%d messages took %v: the sender waited on the slow client", n, d)
	}
	if c := <-got; c != n {
		t.Fatalf("b got %d messages, want %d", c, n)
	}
	ts.log.logged(t, "a connection dropped: it did not read 256 stanzas or 1048576 bytes")
}

// A client's outbox holds at most outboxBytes: a member that stops reading while fewer stanzas than outboxStanzas but
// more than a MiB of them wait for it is dropped, and the sender is not held up.
func TestAnOutboxHoldsAtMostAMiB(t *testing.T) {
	ts := startServer(t, nil, noRelayBounds) // the outbox is what is tested
	a := player(t, ts, "1001", "a")
	slow := player(t, ts, "1003", "s")
	slow.c.(*net.TCPConn).SetReadBuffer(4 << 10) // and reads nothing from now on
	a.until(func(e *elem) bool { return e.Local == "presence" && e.attr("from") == testRoom+"/s" })
	body := strings.Repeat("x", 60<<10)
	a.c.SetDeadline(time.Now().Add(30 * time.Second))
	const n = 200 // under outboxStanzas, 12 MB in all: past what the kernel takes, and then past outboxBytes
	start := time.Now()
	for i := 0; i < n; i++ {
		a.write("<message type='chat' to='" + slow.jid + "'><body>" + body + "</body></message>") // to it alone
	}
	id := "after"
	a.write("<iq type='get' id='" + id + "'><ping xmlns='urn:xmpp:ping'/></iq>")
	for e := a.next(); e.Local != "iq" || e.attr("id") != id; e = a.next() {
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("%d messages took %v", n, d)
	}
	ts.log.logged(t, "a connection dropped: it did not read 256 stanzas or 1048576 bytes")
}

// noRelayBounds lifts what one connection may have relayed, so that a test can fill another's outbox from one sender.
func noRelayBounds(s *xmppServer) { s.relayMax, s.relayRate, s.relayBurst = maxStanza, 1e9, 1e9 }

// --- 14. what one sender may have relayed ---

// A message whose body grows when it is written again (each '"' becomes 5 bytes) is bounded by its size as written: past
// relayMax it reaches nobody, and the others are not dropped; one under it goes out.
func TestARelayedStanzaIsBoundedAsWritten(t *testing.T) {
	ts := startServer(t, nil, nil)
	a, b := player(t, ts, "1001", "a"), player(t, ts, "1002", "b")
	big := strings.Repeat("&quot;", 2000) // 12 KB read, 2000 quotes, 10 KB written again
	a.write("<message type='groupchat' to='" + testRoom + "'><body>" + big + "</body></message>")
	a.write("<message type='groupchat' to='" + testRoom + "'><body>small</body></message>")
	if e := b.until(func(e *elem) bool { return e.Local == "message" }); e.child("body").Text != "small" {
		t.Fatalf("b got a message of %d characters first", len(e.child("body").Text))
	}
	ts.log.logged(t, "a message not relayed: 10", "bytes, more than 8192")
	if ts.srv.relayDropped.Load() != 1 {
		t.Fatalf("%d not relayed", ts.srv.relayDropped.Load())
	}
	b.ping("p1") // b is still connected
}

// One connection's presence updates are relayed relayRate a second with bursts of relayBurst; the rest is dropped, not
// queued, and the sender is answered every one, the dropped ones too: its library waits for each update's id.
func TestRelayedPresenceIsBoundedInRate(t *testing.T) {
	frozen := time.Now() // the bucket fills with time: none passes here
	ts := startServer(t, nil, func(s *xmppServer) { s.now = func() time.Time { return frozen } })
	a, b := player(t, ts, "1001", "a"), player(t, ts, "1002", "b")
	a.until(func(e *elem) bool { return e.Local == "presence" && e.attr("from") == testRoom+"/b" })
	const n = 50
	for i := 0; i < n; i++ {
		a.write("<presence id='u" + strconv.Itoa(i) + "' to='" + testRoom + "/a'><m xmlns='urn:vivox:presence'><audio/></m></presence>")
	}
	answered := 0 // its own answers: one per update
	a.write("<iq type='get' id='pa'><ping xmlns='urn:xmpp:ping'/></iq>")
	for e := a.next(); e.Local != "iq" || e.attr("id") != "pa"; e = a.next() {
		if e.Local == "presence" {
			answered++
		}
	}
	if answered != n {
		t.Fatalf("a was answered %d of its %d updates", answered, n)
	}
	got := 0
	b.write("<iq type='get' id='pb'><ping xmlns='urn:xmpp:ping'/></iq>")
	for e := b.next(); e.Local != "iq" || e.attr("id") != "pb"; e = b.next() {
		if e.Local == "presence" && e.attr("from") == testRoom+"/a" {
			got++
		}
	}
	if got != relayBurst {
		t.Fatalf("b got %d of %d updates in one instant, want the burst of %d", got, n, relayBurst)
	}
	ts.log.logged(t, "a presence update not relayed: more than 10 a second")
}

// A join's nick and room are bounded (maxNick, maxRoom) and its room must be on the server's MUC domain; what the others
// get of a presence is bounded as a whole, nick and room included, not its payload alone.
func TestAJoinsNickAndRoomAreBounded(t *testing.T) {
	ts := startServer(t, nil, nil)
	now := time.Now()
	a := player(t, ts, "1001", "a")
	b := dial(t, ts.addr)
	b.login(node("1002"), mint(testKey, loginClaims("1002", now)))
	token := func() string { return mint(testKey, joinClaims("1002", testChannel, now)) }
	long := strings.Repeat("n", 6<<10)
	if e := b.join(testRoom, long, token()); e.attr("type") != "error" || errorCondition(e) != "modify/not-acceptable" {
		t.Fatalf("a 6 KiB nick: %s", e)
	}
	ts.log.logged(t, "refused: a nick of 6144 bytes, more than 128")
	other := "confctl-g-openwatch.team1@muc.elsewhere.invalid"
	if e := b.join(other, "b", mint(testKey, joinClaims("1002", testChannel, now))); errorCondition(e) != "modify/not-acceptable" {
		t.Fatalf("a room on another domain: %s", e)
	}
	ts.log.logged(t, "refused: a room on another domain than muc.voice.test.invalid")
	longRoom := "confctl-g-openwatch." + strings.Repeat("r", 300) + "@muc.voice.test.invalid"
	if e := b.join(longRoom, "b", token()); errorCondition(e) != "modify/not-acceptable" {
		t.Fatalf("a long room: %s", e)
	}
	// a nick within the bound and a payload just under relayMax by itself: with the nick and the room the presence passes
	// relayMax, and the whole presence is what counts
	note := strings.Repeat("d", relayMax-80)
	b.write("<presence to='" + testRoom + "/" + strings.Repeat("n", 120) + "'><m xmlns='urn:vivox:presence'><note>" + note +
		"</note></m><x xmlns='http://jabber.org/protocol/muc'><password>" + token() + "</password></x></presence>")
	if e := b.until(func(e *elem) bool { return e.Local == "presence" }); errorCondition(e) != "modify/not-acceptable" {
		t.Fatalf("a presence past relayMax with its nick: %s", e)
	}
	a.ping("p1") // nobody in the room heard of any of them
	if e := b.join(testRoom, "b", token()); e.attr("type") != "" {
		t.Fatalf("a join within the bounds: %s", e)
	}
}

// Verifies nested <stream:stream> elements close the XMPP connection immediately (R2-M1)
// and arbitrary unrelated remote IPs cannot hijack idle voice calls via tunnelled() (R2-M2).
func TestNestedXMPPStreamAndRemoteTunnelHijackAreRejected(t *testing.T) {
	ts := startServer(t, nil, nil)
	c := dial(t, ts.addr)
	c.write("<?xml version='1.0'?><stream:stream to='voice.test.invalid' xmlns='jabber:client' xmlns:stream='http://etherx.jabber.org/streams' version='1.0'>")
	c.write("<stream:stream to='voice.test.invalid' xmlns='jabber:client' xmlns:stream='http://etherx.jabber.org/streams' version='1.0'>")
	buf := make([]byte, 4096)
	_ = c.c.SetReadDeadline(time.Now().Add(2 * time.Second))
	closed := false
	for i := 0; i < 8; i++ {
		if _, err := c.c.Read(buf); err != nil {
			closed = true
			break
		}
	}
	if !closed {
		t.Fatal("nested <stream:stream> did not close the XMPP connection")
	}

	// Verify tunnelled() rejects unrelated remote public IPs even after tunnelAfter.
	l := &leg{
		srv:    ts.media,
		want:   netip.MustParseAddr("203.0.113.20"),
		opened: time.Now().Add(-10 * time.Second),
		room:   testRoom,
	}
	pkt := gameFrame(0xa0a0a0a0, 0x7e57c4a7, false, 0x0120, 1)
	if l.tunnelled(netip.MustParseAddr("198.51.100.77"), pkt) {
		t.Fatal("tunnelled() accepted packet from unrelated remote IP 198.51.100.77")
	}
	if !l.tunnelled(netip.MustParseAddr("203.0.113.99"), pkt) {
		t.Fatal("tunnelled() rejected same-/24 NAT peer 203.0.113.99")
	}
}
