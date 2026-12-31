// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voiceserver_test

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"openwatch/internal/jamcodec"
	"openwatch/internal/voice"
	"openwatch/internal/voiceserver"
)

// When the lobby takes a player out of a room (a silence, a team it left), a join token it signed for that room before
// the leave is refused, though unused and not expired, and the player's voice no longer reaches the room; a token signed
// after the leave lets it in again.
func TestALeaveVoidsTheJoinTokensSignedBeforeIt(t *testing.T) {
	dir := t.TempDir()
	lo := 44000 + int(time.Now().UnixNano()%2000)
	settings := `{"provider":"builtin","media_ports":[` + strconv.Itoa(lo) + `,` + strconv.Itoa(lo+9) + `]}`
	if err := os.WriteFile(filepath.Join(dir, "voice.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	vc, err := voice.Load(filepath.Join(dir, "voice.json"), func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	srv, err := voiceserver.Start(voiceserver.Config{Bind: "127.0.0.1", PublicHost: "127.0.0.1", XMPPPort: -1, HTTPPort: -1,
		MediaPorts: vc.MediaPorts, Issuer: vc.Issuer, Domain: vc.Domain, Key: []byte(vc.Key), TokenSeconds: vc.TokenSeconds})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	signer := voice.NewSigner(*vc, nil)
	const team = "dGVhbSBjaGFubmVsIG5hbWU=" // a channel name as the client derives it
	join := func(s *voice.Signer, account uint64) (token, room string) {
		creds := jamcodec.MessageAt(s.ChannelCredentials(account, 2, team, ""), "+0xA8")
		uri := creds["+0x50"].(string)
		return creds["+0x28"].(string), strings.TrimSuffix(strings.TrimPrefix(uri, "sip:"), "@"+vc.Domain) + "@muc." + vc.Domain
	}
	type player struct {
		xmpp voiceserver.TestClient
		udp  *net.UDPConn
		port int
	}
	in := func(account uint64, nick, callid, token, room string) player {
		login := jamcodec.MessageAt(signer.LoginCredentials(account, 1, ""), "+0x90")
		c := voiceserver.DialTest(t, srv.XMPPAddr().String())
		c.Login("."+vc.Issuer+"."+login["+0x0"].(string)+".", login["+0x28"].(string))
		if typ := c.Join(room, nick, token); typ != "" {
			t.Fatalf("%s's join: %s", nick, typ)
		}
		u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { u.Close(); c.Close() })
		return player{c, u, c.Invite(t, room, callid)}
	}
	send := func(p player, frame []byte) {
		if _, err := p.udp.WriteToUDP(frame, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: p.port}); err != nil {
			t.Fatal(err)
		}
	}
	first, room := join(signer, 0x1001)
	held, _ := join(signer, 0x1001) // asked for before the leave, kept unused
	bravo, _ := join(signer, 0x1002)
	a, b := in(0x1001, "a", "111", first, room), in(0x1002, "b", "222", bravo, room)
	const channel = 0x7e57c4a7
	send(b, voiceserver.GameFrame(0xb0b0b0b0, channel, false, 0x0120, 1))
	send(a, voiceserver.GameFrame(0xa0a0a0a0, channel, false, 0x0120, 1))
	time.Sleep(100 * time.Millisecond)
	send(a, voiceserver.GameFrame(0xa0a0a0a0, channel, true, 0x4000, 2))
	if _, _, ok := voiceserver.VoiceFrom(t, b.udp, 0xa0a0a0a0, 2*time.Second); !ok {
		t.Fatal("b did not hear a before the leave")
	}

	if n := srv.Leave(voice.UserName(0x1001), voice.ChannelName(team)); n != 1 {
		t.Fatalf("Leave took the account out of %d rooms", n)
	}
	a.xmpp.Left(room, "a")
	if typ := a.xmpp.Join(room, "a", held); typ == "" {
		t.Fatal("a join token signed before the leave let the player in again")
	}
	send(a, voiceserver.GameFrame(0xa0a0a0a0, channel, true, 0x4000, 3))
	if _, _, ok := voiceserver.VoiceFrom(t, b.udp, 0xa0a0a0a0, 500*time.Millisecond); ok {
		t.Fatal("b still hears a after the leave")
	}
	later := voice.NewSigner(*vc, func() time.Time { return time.Now().Add(2 * time.Second) })
	fresh, _ := join(later, 0x1001)
	if typ := a.xmpp.Join(room, "a", fresh); typ != "" {
		t.Fatalf("a join token signed after the leave was refused: %s", typ)
	}
}
