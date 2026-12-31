// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voiceserver

import (
	"bufio"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var testKey = []byte("voice test key 0123456789abcdef")

// mint makes a token the way the lobby signs one (internal/voice Signer.Token).
func mint(key []byte, c claims) string {
	payload, _ := json.Marshal(c)
	signed := "e30." + base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(signed))
	return signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// testSerial numbers the test tokens (their vxi), as the lobby's signer does: every token taken once.
var testSerial atomic.Uint64

// node is the SASL authcid and f node of a test player.
func node(id string) string { return ".openwatch.ow" + id + "." }

func loginClaims(id string, now time.Time) claims {
	return claims{Issuer: "openwatch", Expires: now.Add(60 * time.Second).Unix(), Action: "login",
		Serial: testSerial.Add(1), From: "sip:" + node(id) + "@voice.test.invalid"}
}

// joinClaims is a join token's claims for player id and the room whose local part is channel, as the lobby signs
// them (t = "sip:confctl-g-<issuer>.<name>@<domain>").
func joinClaims(id, channel string, now time.Time) claims {
	c := loginClaims(id, now)
	c.Action, c.To = "join", "sip:"+channel+"@voice.test.invalid"
	return c
}

const testChannel = "confctl-g-openwatch.team1"

const testRoom = testChannel + "@muc.voice.test.invalid"

func TestCheckToken(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	want := loginClaims("1762610295", now)
	good := mint(testKey, want)
	if c, err := checkToken(good, testKey, "openwatch", now); err != nil || c.Action != "login" || c.Serial != want.Serial {
		t.Fatalf("good token: %v %+v", err, c)
	}
	if _, err := checkToken(good, []byte("other key"), "openwatch", now); err == nil {
		t.Fatal("wrong key accepted")
	}
	if _, err := checkToken(good, testKey, "another-issuer", now); err == nil {
		t.Fatal("wrong issuer accepted")
	}
	if _, err := checkToken(good, testKey, "openwatch", now.Add(2*time.Minute)); err == nil {
		t.Fatal("expired token accepted")
	}
	if _, err := checkToken("e30.x", testKey, "", now); err == nil {
		t.Fatal("two-part token accepted")
	}
}

const testOffer = "v=0\no=vivox 0 0 IN IP4 10.0.0.11\nc=IN IP4 10.0.0.11\nt=0 0\nm=audio 4000 RTP/AVP 120\n" +
	"a=rtpmap:120 opus/48000/2\na=fmtp:120 ver=3;mode=3;sub-types=1,7;codecs=0x20\na=vx_jc: ver=3;mode=3;sub-types=1,7;codecs=0x20\n" +
	"a=vx_rtcp:0\na=vx_rtpe:1\na=vx_ext:0x3\n"

// gameOffer is the 1.74 game's own offer (2026-11-07); unityAnswer is what Unity's Vivox realm answered to the same
// offer that day, which the server's answer must match line for line.
const gameOffer = "v=0\no=vivox 0 0 IN IP4 10.0.0.11\ns= \nc=IN IP4 10.0.0.11\nt=0 0\nm=audio 18334 RTP/AVP 127\n" +
	"a=rtpmap:127 VIVOXVANI/32000\na=fmtp:127 ver=3;mode=3;sub-types=1,7;codecs=0x26\na=vx_jc:60\na=vx_rtcp:0\na=vx_ext:0x4\n"

const unityAnswer = "v=0\no=- 4003080179 4003080179 IN IP4 198.51.100.38\ns=session\nc=IN IP4 198.51.100.38\nt=0 0\n" +
	"m=audio 27026 RTP/AVP 127\na=rtpmap:127 VIVOXVANI/32000\na=fmtp:127 ver=3;mode=3;sub-types=1,7;codecs=0x26\n" +
	"a=candidate 4003080179 1 pas4003080179 UDP 1.0 198.51.100.38 27026\na=vx_chan_type:static\na=vx_rtcp:0\n"

func TestAnswerSDP(t *testing.T) {
	a, err := answerSDP(gameOffer, "198.51.100.38", 27026, 4003080179)
	if err != nil {
		t.Fatal(err)
	}
	// Unity's candidate number differs from its session number (1468303884); both are opaque ids
	if a != unityAnswer {
		t.Errorf("answer to the game's offer:\n%s\nwant (Unity's realm):\n%s", a, unityAnswer)
	}
	b, err := answerSDP(testOffer, "192.168.1.99", 3851, 7)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"o=- 7 7 IN IP4 192.168.1.99\n", "c=IN IP4 192.168.1.99\n", "m=audio 3851 RTP/AVP 120\n",
		"a=rtpmap:120 opus/48000/2\n", "a=candidate 7 1 pas7 UDP 1.0 192.168.1.99 3851\n", "a=vx_rtpe:0\n"} {
		if !strings.Contains(b, want) {
			t.Errorf("answer lacks %q:\n%s", want, b)
		}
	}
	if strings.Contains(a+b, "10.0.0.11") || strings.Contains(a+b, "vx_jc") || strings.Contains(a+b, "vx_ext") {
		t.Errorf("answer keeps offer-only lines:\n%s%s", a, b)
	}
	if _, err := answerSDP("v=0\n", "198.51.100.1", 1, 1); err == nil {
		t.Error("offer without audio answered")
	}
}

// --- a libstrophe-like test client ---

// readElem reads the rest of an element whose start the decoder just returned, without limits: what the
// tests read back from the server.
func readElem(dec *xml.Decoder, start xml.StartElement) (*elem, error) {
	return readTree(dec, start, nil, 1)
}

type tclient struct {
	t    *testing.T
	c    net.Conn
	r    *bufio.Reader
	dec  *xml.Decoder
	jid  string
	acks int    // <r/> ack requests the server sent
	res  string // the resource it binds: "V1" when empty
}

func dial(t *testing.T, addr string) *tclient {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(time.Now().Add(10 * time.Second))
	t.Cleanup(func() { c.Close() })
	tc := &tclient{t: t, c: c, r: bufio.NewReader(c)}
	return tc
}

func (tc *tclient) write(s string) {
	if _, err := tc.c.Write([]byte(s)); err != nil {
		tc.t.Fatal(err)
	}
}

// open sends a stream header and reads the server's header and features.
func (tc *tclient) open() *elem {
	tc.write("<?xml version='1.0'?><stream:stream to='voice.test.invalid' xml:lang='en' version='1.0' " +
		"xmlns='jabber:client' xmlns:stream='http://etherx.jabber.org/streams'>")
	tc.dec = xml.NewDecoder(tc.r)
	for {
		tok, err := tc.dec.Token()
		if err != nil {
			tc.t.Fatal(err)
		}
		if st, ok := tok.(xml.StartElement); ok {
			if st.Name.Local == "stream" {
				continue
			}
			e, err := readElem(tc.dec, st)
			if err != nil {
				tc.t.Fatal(err)
			}
			return e
		}
	}
}

// next is the next stanza from the server.
func (tc *tclient) next() *elem {
	for {
		tok, err := tc.dec.Token()
		if err != nil {
			tc.t.Fatalf("read: %v", err)
		}
		if st, ok := tok.(xml.StartElement); ok {
			e, err := readElem(tc.dec, st)
			if err != nil {
				tc.t.Fatal(err)
			}
			if e.Local == "r" && e.Space == nsSM { // the server's ack request after a stanza (stream management)
				tc.acks++
				continue
			}
			return e
		}
	}
}

// until reads stanzas until one matches.
func (tc *tclient) until(match func(*elem) bool) *elem {
	for i := 0; i < 20; i++ {
		if e := tc.next(); match(e) {
			return e
		}
	}
	tc.t.Fatal("no matching stanza")
	return nil
}

func (tc *tclient) login(user, token string) {
	f := tc.open()
	if f.childNS("mechanisms", nsSASL) == nil {
		tc.t.Fatalf("features %s", f)
	}
	plain := base64.StdEncoding.EncodeToString([]byte("\x00" + user + "\x00" + token))
	tc.write("<auth xmlns='urn:ietf:params:xml:ns:xmpp-sasl' mechanism='PLAIN'>" + plain + "</auth>")
	if e := tc.next(); e.Local != "success" {
		tc.t.Fatalf("auth: %s", e)
	}
	f = tc.open()
	if f.childNS("bind", nsBind) == nil {
		tc.t.Fatalf("features after auth %s", f)
	}
	res := tc.res
	if res == "" {
		res = "V1"
	}
	tc.write("<iq type='set' id='_xmpp_bind1'><bind xmlns='urn:ietf:params:xml:ns:xmpp-bind'><resource>" + res + "</resource></bind></iq>")
	e := tc.next()
	tc.jid = e.childNS("bind", nsBind).child("jid").Text
	tc.write("<iq type='set' id='_xmpp_session1'><session xmlns='urn:ietf:params:xml:ns:xmpp-session'/></iq>")
	if e := tc.next(); e.attr("type") != "result" || e.attr("id") != "_xmpp_session1" {
		tc.t.Fatalf("session: %s", e)
	}
	tc.write("<enable xmlns='urn:xmpp:sm:3' resume='true'/>")
	if e := tc.next(); e.Local != "enabled" || e.attr("resume") != "true" || e.attr("id") == "" {
		tc.t.Fatalf("sm: %s", e)
	}
	tc.write("<iq type='get' id='r1'><query xmlns='jabber:iq:roster'/></iq><iq type='get' id='b1'><blocklist xmlns='urn:xmpp:blocking'/></iq>")
	if e := tc.next(); e.childNS("query", nsRoster) == nil {
		tc.t.Fatalf("roster: %s", e)
	}
	if e := tc.next(); e.childNS("blocklist", nsBlock) == nil {
		tc.t.Fatalf("blocklist: %s", e)
	}
}

type tserver struct {
	addr  string
	srv   *xmppServer
	media *mediaServer
	log   *recordLog
}

// recordLog keeps the lines the server logs; a warning starts with "! ".
type recordLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *recordLog) Infof(format string, args ...any) { l.add("", format, args) }
func (l *recordLog) Warnf(format string, args ...any) { l.add("! ", format, args) }

func (l *recordLog) add(marker, format string, args []any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, marker+fmt.Sprintf(format, args...))
}

// with are the lines that hold every part.
func (l *recordLog) with(parts ...string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
next:
	for _, line := range l.lines {
		for _, p := range parts {
			if !strings.Contains(line, p) {
				continue next
			}
		}
		out = append(out, line)
	}
	return out
}

// text is every line.
func (l *recordLog) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// logged waits for a line that holds every part.
func (l *recordLog) logged(t *testing.T, parts ...string) {
	t.Helper()
	waitFor(t, fmt.Sprintf("a line with %q", parts), func() bool { return len(l.with(parts...)) > 0 })
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// mediaRanges serializes the choice of each test server's block of loopback UDP ports, so parallel tests never pick
// one together. A block taken from the clock collided on Windows, whose clock is too coarse to tell tests started
// together apart.
var mediaRanges sync.Mutex

// freeMediaRange is the first port of n consecutive loopback UDP ports that are free now: the system names a free
// port, and the block from it is kept when each of its ports binds once.
func freeMediaRange(t *testing.T, n int) int {
	t.Helper()
	mediaRanges.Lock()
	defer mediaRanges.Unlock()
	var last error
	for try := 0; try < 200; try++ {
		probe, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			last = err
			continue
		}
		lo := probe.LocalAddr().(*net.UDPAddr).Port
		probe.Close()
		if lo+n > 65535 {
			continue
		}
		free := true
		for p := lo; p < lo+n && free; p++ {
			c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: p})
			if err != nil {
				free, last = false, err
				continue
			}
			c.Close()
		}
		if free {
			return lo
		}
	}
	t.Fatalf("no free block of loopback UDP ports: %v", last)
	return 0
}

// startServer runs the XMPP and media parts on loopback; cfg changes the settings, tweak the server, before it
// serves (either may be nil).
func startServer(t *testing.T, cfg func(*settings), tweak func(*xmppServer)) *tserver {
	log := &recordLog{}
	lo := freeMediaRange(t, 20)
	c := settings{domain: "voice.test.invalid", issuer: "openwatch", mediaIP: "127.0.0.1", mediaBind: "127.0.0.1",
		mediaPorts: [2]int{lo, lo + 19}, callsPerIP: DefaultCallsPerAddress, maxConns: defaultMaxConns,
		maxConnsPerIP: defaultMaxConnsPerIP}
	if cfg != nil {
		cfg(&c)
	}
	media := newMediaServer(c, log)
	media.hold = 1 // the next slot: tests read a forwarded frame within a few slots
	srv := newXMPPServer(c, testKey, log, media)
	if tweak != nil {
		tweak(srv)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.serve(ln)
	t.Cleanup(func() {
		ln.Close()
		srv.closeAll()
		srv.wait()
		media.closeAll()
	})
	return &tserver{addr: ln.Addr().String(), srv: srv, media: media, log: log}
}

func TestBadTokenRefused(t *testing.T) {
	ts := startServer(t, nil, nil)
	tc := dial(t, ts.addr)
	tc.open()
	bad := mint([]byte("not our key"), loginClaims("1", time.Now()))
	tc.write("<auth xmlns='urn:ietf:params:xml:ns:xmpp-sasl' mechanism='PLAIN'>" +
		base64.StdEncoding.EncodeToString([]byte("\x00u\x00"+bad)) + "</auth>")
	if e := tc.next(); e.Local != "failure" {
		t.Fatalf("bad token: %s", e)
	}
}

var portRE = regexp.MustCompile(`m=audio (\d+) `)

// Two players log in, join one room, see each other, invite media and hear each other through the relay; the log
// never holds a token.
func TestTwoPlayersTalk(t *testing.T) {
	ts := startServer(t, nil, nil)
	addr := ts.addr
	now := time.Now()
	tokA := mint(testKey, loginClaims("1001", now))
	tokB := mint(testKey, loginClaims("1002", now))
	joinA := mint(testKey, joinClaims("1001", testChannel, now))
	joinB := mint(testKey, joinClaims("1002", testChannel, now))
	a, b := dial(t, addr), dial(t, addr)
	a.login(node("1001"), tokA)
	b.login(node("1002"), tokB)
	if a.jid != node("1001")+"@voice.test.invalid/V1" {
		t.Fatalf("a bound as %s", a.jid)
	}

	room := testRoom
	a.write("<presence to='" + room + "/a'><x xmlns='http://jabber.org/protocol/muc'><password>" + joinA + "</password></x></presence>")
	self := a.until(func(e *elem) bool { return e.Local == "presence" })
	if !strings.Contains(self.String(), "code='110'") {
		t.Fatalf("self presence %s", self)
	}
	b.write("<presence to='" + room + "/b'><x xmlns='http://jabber.org/protocol/muc'><password>" + joinB + "</password></x></presence>")
	seen := b.until(func(e *elem) bool { return e.Local == "presence" && e.attr("from") == room+"/a" })
	if seen.attr("type") != "" {
		t.Fatalf("b saw %s", seen)
	}
	if e := a.until(func(e *elem) bool { return e.Local == "presence" }); e.attr("from") != room+"/b" {
		t.Fatalf("a saw %s", e)
	}
	b.until(func(e *elem) bool { return e.Local == "presence" && e.attr("from") == room+"/b" })

	port := func(tc *tclient, callid string) int {
		tc.write("<iq type='set' id='inv" + callid + "' to='" + room + "'><invite xmlns='urn:vivox:muc' callid='" + callid + "'>" +
			esc(testOffer) + "</invite></iq>")
		e := tc.until(func(e *elem) bool { return e.Local == "iq" && e.attr("id") == "inv"+callid })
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
	pa, pb := port(a, "ca"), port(b, "cb")
	if pa == pb {
		t.Fatal("one port for two calls")
	}
	ua, _ := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	ub, _ := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	defer ua.Close()
	defer ub.Close()
	// b sends first so the relay knows where b is, then a's voice frame must reach b as the server forwards it.
	ub.WriteToUDP(gameFrame(0xb0b0b0b0, 0x7e57c4a7, false, 0x0120, 1), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: pb})
	time.Sleep(100 * time.Millisecond)
	ua.WriteToUDP(gameFrame(0xa0a0a0a0, 0x7e57c4a7, true, 0x4000, 1), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: pa})
	got := voiceFrom(t, ub, 0, 2*time.Second)
	if got == nil {
		t.Fatal("b heard nothing from a")
	}

	// Group text chat goes to everyone in the room.
	a.write("<message type='groupchat' to='" + room + "'><body>hi team</body></message>")
	if e := b.until(func(e *elem) bool { return e.Local == "message" }); e.child("body").Text != "hi team" || e.attr("from") != room+"/a" {
		t.Fatalf("chat %s", e)
	}

	// a leaves: b is told, a's media port closes.
	a.write("<presence to='" + room + "/a' type='unavailable'/>")
	if e := b.until(func(e *elem) bool { return e.Local == "presence" }); e.attr("type") != "unavailable" {
		t.Fatalf("leave %s", e)
	}
	a.c.Close()
	b.c.Close()
	ts.log.logged(t, "logged out")
	ts.log.logged(t, "call \"ca\" ended")
	for _, want := range []string{node("1001") + `" logged in from 127.0.0.1`, node("1002") + `" joined "` + room} {
		if len(ts.log.with(want)) == 0 {
			t.Errorf("no line with %s in\n%s", want, ts.log.text())
		}
	}
	for _, secret := range []string{tokA, tokB, joinA, joinB, string(testKey)} {
		if strings.Contains(ts.log.text(), secret) {
			t.Fatal("the log holds a token or the key")
		}
	}
}

// The room join and stream management answer as Unity's Vivox realm did on 2026-11-07 (its capture): self presence 110+100 (+201 for the room's creator) with display_name on the
// item, the others' presence without status, the subject with an empty body, <r/> after every stanza once sm is
// on, and <a h/> counting the client's stanzas.
func TestJoinShapedAsUnity(t *testing.T) {
	ts := startServer(t, nil, nil)
	now := time.Now()
	a, b := dial(t, ts.addr), dial(t, ts.addr)
	a.login(node("1001"), mint(testKey, loginClaims("1001", now)))
	b.login(node("1002"), mint(testKey, loginClaims("1002", now)))
	join := func(tc *tclient, nick, who, name string) {
		tc.write("<presence to='" + testRoom + "/" + nick + "'><m xmlns='urn:vivox:presence'><display_name>" + name +
			"</display_name></m><x xmlns='http://jabber.org/protocol/muc'><password>" +
			mint(testKey, joinClaims(who, testChannel, now)) + "</password></x></presence>")
	}
	join(a, "a", "1001", "ana")
	self := a.until(func(e *elem) bool { return e.Local == "presence" })
	for _, want := range []string{"code='110'", "code='100'", "code='201'", "display_name='ana'", "role='participant'"} {
		if !strings.Contains(self.String(), want) {
			t.Errorf("creator's self presence lacks %s: %s", want, self)
		}
	}
	subj := a.next()
	if subj.Local != "message" || subj.child("subject") == nil || subj.child("body") == nil {
		t.Fatalf("subject %s", subj)
	}
	join(b, "b", "1002", "bo")
	seen := b.until(func(e *elem) bool { return e.Local == "presence" && e.attr("from") == testRoom+"/a" })
	if s := seen.String(); !strings.Contains(s, "display_name='ana'") || strings.Contains(s, "status") {
		t.Errorf("b saw a as %s", seen)
	}
	selfB := b.until(func(e *elem) bool { return e.Local == "presence" && e.attr("from") == testRoom+"/b" })
	if s := selfB.String(); !strings.Contains(s, "code='110'") || !strings.Contains(s, "code='100'") || strings.Contains(s, "201") {
		t.Errorf("second joiner's self presence %s", selfB)
	}
	if e := a.until(func(e *elem) bool { return e.Local == "presence" }); !strings.Contains(e.String(), "display_name='bo'") {
		t.Errorf("a saw b as %s", e)
	}
	b.write("<presence to='" + testRoom + "/b' type='unavailable'/>")
	if e := a.until(func(e *elem) bool { return e.Local == "presence" }); e.attr("type") != "unavailable" ||
		!strings.Contains(e.String(), "display_name='bo'") || !strings.Contains(e.String(), "role='none'") {
		t.Errorf("a saw b leave as %s", e)
	}
	if e := b.until(func(e *elem) bool { return e.Local == "presence" }); !strings.Contains(e.String(), "code='110'") {
		t.Errorf("b's own leave %s", e)
	}
	// b sent after <enable/>: roster get, blocklist get, join, leave = 4 stanzas
	b.write("<r xmlns='urn:xmpp:sm:3'/>")
	if e := b.next(); e.Local != "a" || e.attr("h") != "4" {
		t.Errorf("ack %s, want h=4", e)
	}
	if b.acks < 4 {
		t.Errorf("server asked for acks %d times, want one per stanza", b.acks)
	}
	// the game's presence update once its media is up: only the own presence back, with the update's id, no subject
	a.write("<presence id='u1' to='" + testRoom + "/a'><m xmlns='urn:vivox:presence'><audio/><display_name>ana</display_name></m></presence>")
	if e := a.next(); e.Local != "presence" || e.attr("id") != "u1" || !strings.Contains(e.String(), "code='110'") ||
		e.childNS("m", nsVxPres).child("audio") == nil {
		t.Errorf("answer to the presence update %s", e)
	}
	// the game's own invite (v='2'): the answer echoes v and carries the candidate line
	a.write("<iq type='set' id='g1' to='" + testRoom + "'><invite xmlns='urn:vivox:muc' callid='3908262083' v='2'>" +
		esc(gameOffer) + "</invite></iq>")
	e := a.next() // strict: a subject after the update answer would land here
	inv := e.childNS("invite", nsVivox)
	if e.attr("type") != "result" || inv == nil || inv.attr("v") != "2" || !strings.Contains(inv.Text, "a=candidate ") ||
		!strings.Contains(inv.Text, "s=session\n") {
		t.Errorf("answer to the game's invite %s", e)
	}
}
