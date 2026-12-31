// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"openwatch/internal/content"
	"openwatch/internal/services"
	"openwatch/internal/voice"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/jamcodec"
	"openwatch/internal/logx"
	"openwatch/internal/paths"
	"openwatch/internal/signon"
)

// A server for this PC with the built-in provider starts the voice server on loopback, hands the client its API base
// there, logs no key, and its server stops on Close; without the file there is no voice, and a file from before there
// was a choice uses the external voice provider.
func TestTheBuiltinVoiceServerStartsWithTheLobby(t *testing.T) {
	p := paths.New(t.TempDir())
	if err := os.MkdirAll(p.Local, 0o700); err != nil {
		t.Fatal(err)
	}
	signer, srv, welcome, err := startVoice(Config{Bind: Loopback}, p, logx.New(&bytes.Buffer{}))
	if signer != nil || srv != nil || welcome != nil || err != nil {
		t.Fatalf("no file: %v %v %v", signer, srv, err)
	}

	base := 20000 + int(time.Now().UnixNano()%20000)
	settings := `{"provider":"builtin","public_host":"198.51.100.40","xmpp_port":` + strconv.Itoa(base) + `,"http_port":` +
		strconv.Itoa(base+1) + `,"media_ports":[` + strconv.Itoa(base+2) + `,` + strconv.Itoa(base+101) + `]}`
	if err := os.WriteFile(p.Voice, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	signer, srv, welcome, err = startVoice(Config{Bind: Loopback}, p, logx.New(&out))
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	// on loopback the server uses the first LoopbackMediaPorts of its 100 ports, which the game reaches one by one
	if want := (signon.VoiceWelcome{Provider: "builtin", Host: "127.0.0.1", XMPPPort: base, HTTPPort: base + 1,
		MediaPorts: [2]int{base + 2, base + 41}}); !reflect.DeepEqual(*welcome, want) {
		t.Fatalf("welcome %+v", welcome)
	}
	if !strings.Contains(out.String(), "A voice server on loopback uses 40 ports of media_ports, UDP "+strconv.Itoa(base+2)+"-"+strconv.Itoa(base+41)) {
		t.Fatalf("log %q", out.String())
	}
	login := jamcodec.MessageAt(signer.LoginCredentials(1, 1, ""), "+0x90")
	if api := login["+0x50"]; api != "http://127.0.0.1:"+strconv.Itoa(base+1)+"/api2" {
		t.Fatalf("API base %v", api)
	}
	if got := srv.XMPPAddr().String(); got != "127.0.0.1:"+strconv.Itoa(base) {
		t.Fatalf("XMPP on %s", got)
	}
	key, err := os.ReadFile(filepath.Join(p.Local, "voice.key"))
	if err != nil {
		t.Fatal(err)
	}
	if k := strings.TrimSpace(string(key)); len(k) < 32 || strings.Contains(out.String(), k) {
		t.Fatalf("a key of %d characters, or the key in the log %q", len(k), out.String())
	}
	if !strings.Contains(out.String(), "the built-in server on 127.0.0.1, reached at 127.0.0.1") ||
		!strings.Contains(out.String(), "public_host 198.51.100.40 is for a hosted server") {
		t.Fatalf("log %q", out.String())
	}
	srv.Close()
	if c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(base), time.Second); err == nil {
		c.Close()
		t.Fatal("the voice server listens after Close")
	}

	if err := os.WriteFile(p.Voice, []byte(`{"server":"https://voice.example.org/api2","issuer":"iss","domain":"vx.example.org","key":"k"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	signer, srv, welcome, err = startVoice(Config{Bind: Loopback}, p, logx.New(&out))
	if err != nil || signer == nil || srv != nil || !strings.Contains(out.String(), "external voice provider issuer iss") {
		t.Fatalf("an external voice provider file: %v %v %v %q", signer, srv, err, out.String())
	}
	if raw, _ := json.Marshal(welcome); !reflect.DeepEqual(welcome.Names, []string{"voice.example.org"}) ||
		strings.Contains(string(raw), `"k"`) || strings.Contains(string(raw), "key") {
		t.Fatalf("the external voice welcome %s", raw)
	}
}

// A hosted server's built-in voice server without public_host sends each player to the host it dialed for sign-in, as
// the lobby and the game server are reached since --advertise went: a friend on another PC is not sent to its own
// loopback. A player who dialed none (the host's own game) is sent to loopback, and so is one who signed in through an
// SSH tunnel, on its own loopback, where the tunnel forwards the voice ports too; with public_host every player is sent
// there.
func TestAHostedVoiceServerSendsEachPlayerToTheHostItDialed(t *testing.T) {
	p := paths.New(t.TempDir())
	if err := os.MkdirAll(p.Local, 0o700); err != nil {
		t.Fatal(err)
	}
	base := 20000 + int(time.Now().UnixNano()%20000)
	ports := `"xmpp_port":` + strconv.Itoa(base) + `,"http_port":` + strconv.Itoa(base+1) + `,"media_ports":[` +
		strconv.Itoa(base+2) + `,` + strconv.Itoa(base+101) + `]`
	api := func(signer interface {
		LoginCredentials(uint64, uint32, string) jamcodec.Message
	}, dialed string) any {
		return jamcodec.MessageAt(signer.LoginCredentials(1, 1, dialed), "+0x90")["+0x50"]
	}
	if err := os.WriteFile(p.Voice, []byte(`{"provider":"builtin",`+ports+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	signer, srv, welcome, err := startVoice(Config{Bind: Loopback, Hosting: true}, p, logx.New(&out))
	if err != nil {
		t.Fatal(err)
	}
	joins := &Server{voiceWelcome: welcome, log: logx.New(&bytes.Buffer{})}
	for dialed, want := range map[string]string{"198.51.100.4": "198.51.100.4", "friend.example.org": "127.0.0.1", "": "127.0.0.1", "127.0.0.1": "127.0.0.1"} {
		if v := joins.joinWelcome(dialed, 13724, 13730).Voice; v == nil || v.Host != want || v.MediaPorts != [2]int{base + 2, base + 101} {
			t.Errorf("a game that dialed %q is welcomed to the voice server %+v", dialed, v)
		}
	}
	if welcome.Host != "" {
		t.Errorf("a welcome changed the server's own: %+v", welcome)
	}
	// only a host whose game-over-TCP relay takes the voice server's calls says so (signon.Welcome.VoiceTunnel)
	if joins.joinWelcome("127.0.0.1", 13724, 13730).VoiceTunnel {
		t.Error("a host without the voice relay says it takes voice in the tunnel")
	}
	joins.voiceTunnel = true
	if !joins.joinWelcome("127.0.0.1", 13724, 13730).VoiceTunnel {
		t.Error("a host with the voice relay does not say it takes voice in the tunnel")
	}
	if (&Server{voiceTunnel: true, log: joins.log}).joinWelcome("127.0.0.1", 13724, 13730).VoiceTunnel {
		t.Error("a host without voice says it takes voice in the tunnel")
	}
	if got := api(signer, "198.51.100.4"); got != "http://198.51.100.4:"+strconv.Itoa(base+1)+"/api2" {
		t.Errorf("a friend who dialed 198.51.100.4 is sent to %v", got)
	}
	if got := api(signer, ""); got != "http://127.0.0.1:"+strconv.Itoa(base+1)+"/api2" {
		t.Errorf("the host's own game is sent to %v", got)
	}
	if got := api(signer, "127.0.0.1"); got != "http://127.0.0.1:"+strconv.Itoa(base+1)+"/api2" {
		t.Errorf("a player in an SSH tunnel is sent to %v", got)
	}
	if !strings.Contains(out.String(), "reached at the host each player dialed") {
		t.Errorf("log %q", out.String())
	}
	srv.Close() // the second server takes the same ports

	if err := os.WriteFile(p.Voice, []byte(`{"provider":"builtin","public_host":"198.51.100.40",`+ports+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	signer, srv, _, err = startVoice(Config{Bind: Loopback, Hosting: true}, p, logx.New(&bytes.Buffer{}))
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if got := api(signer, "198.51.100.4"); got != "http://198.51.100.40:"+strconv.Itoa(base+1)+"/api2" {
		t.Errorf("with public_host a friend is sent to %v", got)
	}
}

// Catches (review of #696): a hosted server whose file names no media_ports sending calls to ports its host was not told to
// forward (CONNECT.md: UDP 3850-3889). With public_host it keeps the whole default range, as before.
func TestAHostedVoiceServerWithoutMediaPortsKeepsTheForwardedOnes(t *testing.T) {
	p := paths.New(t.TempDir())
	if err := os.MkdirAll(p.Local, 0o700); err != nil {
		t.Fatal(err)
	}
	base := 20000 + int(time.Now().UnixNano()%20000)
	ports := `"xmpp_port":` + strconv.Itoa(base) + `,"http_port":` + strconv.Itoa(base+1)
	for _, c := range []struct {
		file string
		want [2]int
		says bool
	}{
		{`{"provider":"builtin",` + ports + `}`, [2]int{3850, 3889}, true},
		{`{"provider":"builtin","public_host":"198.51.100.40",` + ports + `}`, [2]int{3850, 4105}, false},
		{`{"provider":"builtin","media_ports":[3850,4105],` + ports + `}`, [2]int{3850, 4105}, false},
	} {
		if err := os.WriteFile(p.Voice, []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		_, srv, welcome, err := startVoice(Config{Bind: Loopback, Hosting: true}, p, logx.New(&out))
		if err != nil {
			t.Fatal(err)
		}
		srv.Close() // the next server takes the same ports
		if welcome.MediaPorts != c.want {
			t.Errorf("%s: media ports %v, want %v", c.file, welcome.MediaPorts, c.want)
		}
		if says := strings.Contains(out.String(), "set media_ports in"); says != c.says {
			t.Errorf("%s: the log says how to take more calls: %t, want %t: %q", c.file, says, c.says, out.String())
		}
	}
}

// fakeLeaver records the built-in server's leaves.
type fakeLeaver struct {
	mu   sync.Mutex
	left [][2]string
}

func (f *fakeLeaver) Leave(user, channel string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.left = append(f.left, [2]string{user, channel})
	return 1
}

// The lobby's leaves reach the built-in server by the names its joins were signed with, in their order; after close
// none is taken.
func TestTheLobbysLeavesReachTheBuiltinServerByItsNames(t *testing.T) {
	srv := &fakeLeaver{}
	rooms := newVoiceRooms(srv, logx.New(io.Discard))
	team := services.TeamChannel([2]uint64{7, 1}, 1)
	party := content.Message{"+0x0": jamcodec.ID16Hi(9, 3), "+0x10": services.ChannelGroup, "+0x14": 0}
	rooms.Leave(0x2A, team)
	rooms.Leave(0x2B, party)
	rooms.close()
	rooms.Leave(0x2C, team)
	want := [][2]string{
		{voice.UserName(0x2A), voice.ChannelName(voice.ChatChannelName(team))},
		{voice.UserName(0x2B), voice.ChannelName(voice.ChatChannelName(party))},
	}
	if !reflect.DeepEqual(srv.left, want) {
		t.Fatalf("left %v, want %v", srv.left, want)
	}
}

// blockedLeaver holds its first leave until released, as a room's member whose connection waits.
type blockedLeaver struct {
	fakeLeaver
	release chan struct{}
	once    sync.Once
}

func (b *blockedLeaver) Leave(user, channel string) int {
	b.once.Do(func() { <-b.release })
	return b.fakeLeaver.Leave(user, channel)
}

// While a leave waits, the others wait too and none is dropped, however many: each account and room once, in the
// order they came.
func TestNoLeaveIsDroppedWhileOneWaits(t *testing.T) {
	srv := &blockedLeaver{release: make(chan struct{})}
	rooms := newVoiceRooms(srv, logx.New(io.Discard))
	team := services.TeamChannel([2]uint64{7, 1}, 1)
	rooms.Leave(1, team) // taken by the worker, which waits
	time.Sleep(50 * time.Millisecond)
	const n = 3000
	for i := 0; i < n; i++ {
		rooms.Leave(uint64(100+i), team)
		rooms.Leave(uint64(100+i), team) // twice: run once
	}
	close(srv.release)
	rooms.close()
	if len(srv.left) != n+1 {
		t.Fatalf("%d leaves run, want %d", len(srv.left), n+1)
	}
	if srv.left[1][0] != voice.UserName(100) || srv.left[n][0] != voice.UserName(100+n-1) {
		t.Fatalf("out of order: %v ... %v", srv.left[1], srv.left[n])
	}
}

// What the lobby does under its lock when an account leaves a party or team chat channel: hand the leave on.
func BenchmarkALeaveHandedOn(b *testing.B) {
	rooms := newVoiceRooms(&fakeLeaver{}, logx.New(io.Discard))
	defer rooms.close()
	team := services.TeamChannel([2]uint64{7, 1}, 1)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rooms.Leave(uint64(i), team)
	}
}

// failingLeaver panics at its first leave.
type failingLeaver struct {
	fakeLeaver
	once sync.Once
}

func (f *failingLeaver) Leave(user, channel string) int {
	f.once.Do(func() { panic("test") })
	return f.fakeLeaver.Leave(user, channel)
}

// A leave that panics ends neither the process nor the leaves after it.
func TestALeaveThatPanicsLeavesTheOthersRunning(t *testing.T) {
	srv := &failingLeaver{}
	rooms := newVoiceRooms(srv, logx.New(io.Discard))
	team := services.TeamChannel([2]uint64{7, 1}, 1)
	rooms.Leave(1, team)
	rooms.Leave(2, team)
	rooms.close()
	if want := [][2]string{{voice.UserName(2), voice.ChannelName(voice.ChatChannelName(team))}}; !reflect.DeepEqual(srv.left, want) {
		t.Fatalf("left %v, want %v", srv.left, want)
	}
}
