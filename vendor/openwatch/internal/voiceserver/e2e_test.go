// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voiceserver_test

import (
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/jamcodec"
	"openwatch/internal/voice"
	"openwatch/internal/voiceserver"
)

// Two players of the lobby log in with the lobby's own credentials, signed with the key internal/voice made for the
// built-in server, join one channel and talk: the listener gets the talker's frame marked speaking, the talker gets
// none of its own back. The prelogin names the XMPP server, and the log holds neither the key nor a token.
func TestTwoPlayersOfTheLobbyTalkThroughTheBuiltinServer(t *testing.T) {
	dir := t.TempDir()
	lo := 42000 + int(time.Now().UnixNano()%2000)
	settings := `{"provider":"builtin","media_ports":[` + strconv.Itoa(lo) + `,` + strconv.Itoa(lo+9) + `]}`
	if err := os.WriteFile(filepath.Join(dir, "voice.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	vc, err := voice.Load(filepath.Join(dir, "voice.json"), func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	log := &lines{}
	srv, err := voiceserver.Start(voiceserver.Config{Bind: "127.0.0.1", PublicHost: "127.0.0.1", XMPPPort: -1, HTTPPort: -1,
		MediaPorts: vc.MediaPorts, Issuer: vc.Issuer, Domain: vc.Domain, Key: []byte(vc.Key),
		Log: log})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	// The prelogin, as the client's library fetches it from the API base the lobby hands it.
	vc.HTTPPort = int(srv.HTTPAddr().Port())
	vc.UseHost("127.0.0.1")
	resp, err := http.Get(vc.Server + "/viv_get_prelogin.php")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var pre struct {
		Realm string `xml:"DefaultRealm"`
		XMPP  struct {
			Host string `xml:"host"`
			Port int    `xml:"port"`
			TLS  bool   `xml:"tls"`
		} `xml:"XMPPServer"`
		Never int `xml:"NeverRTPTimeout"`
		Lost  int `xml:"LostRTPTimeout"`
	}
	if err := xml.Unmarshal(raw, &pre); err != nil {
		t.Fatalf("prelogin %q: %v", raw, err)
	}
	if pre.XMPP.Host != "127.0.0.1" || pre.XMPP.Port != int(srv.XMPPAddr().Port()) || pre.XMPP.TLS || pre.Never != 15 ||
		pre.Lost != 30 || pre.Realm != vc.Domain {
		t.Fatalf("prelogin %+v", pre)
	}

	signer := voice.NewSigner(*vc, nil)
	const party = "iR91ZbcRCXPLOUmEIo3m+Q==" // a channel name as the client derives it
	type player struct {
		xmpp voiceserver.TestClient
		udp  *net.UDPConn
		port int
	}
	var tokens []string
	in := func(account uint64, nick, callid string) player {
		login := jamcodec.MessageAt(signer.LoginCredentials(account, 1, ""), "+0x90")
		user, token := login["+0x0"].(string), login["+0x28"].(string)
		join := jamcodec.MessageAt(signer.ChannelCredentials(account, 2, party, ""), "+0xA8")
		jtoken, uri := join["+0x28"].(string), join["+0x50"].(string)
		tokens = append(tokens, token, jtoken)
		node := strings.TrimSuffix(strings.TrimPrefix(uri, "sip:"), "@"+vc.Domain)
		room := node + "@muc." + vc.Domain
		c := voiceserver.DialTest(t, srv.XMPPAddr().String())
		// the client's library logs in as ".issuer.name." (51500's first string is the bare name)
		c.Login("."+vc.Issuer+"."+user+".", token)
		if typ := c.Join(room, nick, jtoken); typ != "" {
			t.Fatalf("%s's join: %s", nick, typ)
		}
		u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { u.Close(); c.Close() })
		return player{c, u, c.Invite(t, room, callid)}
	}
	a, b := in(0x1001, "a", "111"), in(0x1002, "b", "222")
	send := func(p player, frame []byte) {
		if _, err := p.udp.WriteToUDP(frame, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: p.port}); err != nil {
			t.Fatal(err)
		}
	}
	const room = 0x7e57c4a7
	send(b, voiceserver.GameFrame(0xb0b0b0b0, room, false, 0x0120, 1)) // b's first frame: its id and its place
	send(a, voiceserver.GameFrame(0xa0a0a0a0, room, false, 0x0120, 1))
	time.Sleep(100 * time.Millisecond)
	send(a, voiceserver.GameFrame(0xa0a0a0a0, room, true, 0x4000, 2)) // a talks, push to talk held
	id, flags, ok := voiceserver.VoiceFrom(t, b.udp, 0xa0a0a0a0, 2*time.Second)
	if !ok || id != 0xa0a0a0a0 || flags != voiceserver.FlagSpeaking {
		t.Fatalf("b heard %08x with flags %04x (%v), want a speaking", id, flags, ok)
	}
	if _, _, echoed := voiceserver.VoiceFrom(t, a.udp, 0, 300*time.Millisecond); echoed {
		t.Fatal("a got its own voice back")
	}

	if n := srv.Leave(voice.UserName(0x1001), voice.ChannelName(party)); n != 1 { // the lobby's names for them
		t.Fatalf("Leave took the account out of %d rooms", n)
	}
	srv.Close()
	if c, err := net.DialTimeout("tcp", srv.XMPPAddr().String(), time.Second); err == nil {
		c.Close()
		t.Fatal("the XMPP port still listens after Close")
	}
	logged := log.text()
	if !strings.Contains(logged, "speaks as a0a0a0a0") {
		t.Fatalf("log %q", logged)
	}
	for _, secret := range append(tokens, vc.Key) {
		if strings.Contains(logged, secret) {
			t.Fatal("the log holds a token or the key")
		}
	}
}

// lines keeps what the server logs.
type lines struct {
	mu  sync.Mutex
	all []string
}

func (l *lines) Infof(format string, args ...any) { l.add(fmt.Sprintf(format, args...)) }
func (l *lines) Warnf(format string, args ...any) { l.add("! " + fmt.Sprintf(format, args...)) }

func (l *lines) add(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.all = append(l.all, line)
}

func (l *lines) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.all, "\n")
}
