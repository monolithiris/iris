// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package sshtunnel

import (
	"bytes"
	"context"
	"flag"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/dgramtcp"
	"openwatch/internal/logx"
	"openwatch/internal/signon"
)

func TestAnSSHServerAddressNamesTheSSHServerAndWhereItReachesTheServer(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"ssh://ow@198.51.100.34/192.0.2.10", "ssh://ow@198.51.100.34:22/192.0.2.10:13726"},
		{"ssh://OW_tunnel@VM.Example.org:2222/127.0.0.1:13800/", "ssh://OW_tunnel@vm.example.org:2222/127.0.0.1:13800"},
	} {
		s, ok, err := Parse(c.in)
		if !ok || err != nil || s.String() != c.want {
			t.Errorf("%q: %v %v %q; want %q", c.in, ok, err, s.String(), c.want)
		}
	}
	// a login, host or target the SSH client could read as an option is refused, as is any part left out
	for _, in := range []string{"ssh://-oProxyCommand=calc@vm/host", "ssh://ow@-oProxyCommand=calc/host", "ssh://ow@vm/-host",
		"ssh://vm/host", "ssh://ow@vm", "ssh://ow@vm/", "ssh://ow@vm:0/host", "ssh://ow@vm/host:99999", "ssh://o w@vm/host",
		"ssh://ow@vm/ho;st", "ssh://ow@[::1]/host"} {
		if _, ok, err := Parse(in); !ok || err == nil {
			t.Errorf("%q: ok %v, err %v; want it refused", in, ok, err)
		}
	}
	if _, ok, err := Parse("203.0.113.7:13726"); ok || err != nil {
		t.Errorf("a plain address: ok %v, err %v; want it left alone", ok, err)
	}
}

// The SSH client forwards each of the server's ports to the same port of this PC's loopback, isolates itself from
// user/system ssh_config, known_hosts, agent/X11/local-command forwarding, and ends when a forward cannot open; the
// destination comes after every option, and then the command that holds the session open, or none with -N.
func TestTheSSHClientForwardsTheServersPortsOnLoopback(t *testing.T) {
	s, _, err := Parse("ssh://ow@198.51.100.34/192.0.2.10")
	if err != nil {
		t.Fatal(err)
	}
	args := s.args(`C:\keys\ow.key`, "", false, false)
	for _, want := range [][]string{
		{"-N"},
		{"-F", "none"},
		{"-o", "ExitOnForwardFailure=yes"},
		{"-o", "UserKnownHostsFile=" + os.DevNull},
		{"-o", "IdentitiesOnly=yes"},
		{"-o", "ForwardAgent=no"},
		{"-o", "ForwardX11=no"},
		{"-o", "PermitLocalCommand=no"},
		{"-p", "22"},
		{"-i", `C:\keys\ow.key`},
		{"-L", "127.0.0.1:13726:192.0.2.10:13726"}, {"-L", "127.0.0.1:13724:192.0.2.10:13724"},
		{"-L", "127.0.0.1:13728:192.0.2.10:13728"}, {"-L", "127.0.0.1:13731:192.0.2.10:13731"},
		{"-L", "127.0.0.1:5222:192.0.2.10:5222"}, {"-L", "127.0.0.1:13729:192.0.2.10:13729"},
	} {
		if !slices.ContainsFunc(runsOf(args, len(want)), func(w []string) bool { return slices.Equal(w, want) }) {
			t.Errorf("args %q lack %q", args, want)
		}
	}
	if f := s.forwards(); f[len(f)-1] != s.GameTCP {
		t.Errorf("forwards %v: the game's datagrams are not last, which ready waits for", f)
	}
	if args[len(args)-1] != "ow@198.51.100.34" {
		t.Errorf("the destination is %q, not last", args[len(args)-1])
	}
	noKey := s.args("", `C:\keys\known_hosts`, false, false)
	if slices.Contains(noKey, "-i") {
		t.Error("no key given, the args still name one")
	}
	for _, want := range [][]string{
		{"-F", "none"},
		{"-o", "IdentitiesOnly=yes"},
		{"-o", "ForwardAgent=no"},
		{"-o", "ForwardX11=no"},
		{"-o", "PermitLocalCommand=no"},
		{"-o", `UserKnownHostsFile="C:\keys\known_hosts"`},
	} {
		if !slices.ContainsFunc(runsOf(noKey, len(want)), func(w []string) bool { return slices.Equal(w, want) }) {
			t.Errorf("no-key args %q lack %q", noKey, want)
		}
	}
	hold := s.args("", "", false, true)
	if slices.Contains(hold, "-N") || hold[len(hold)-2] != "ow@198.51.100.34" || hold[len(hold)-1] != holdCommand {
		t.Errorf("a held session's args %q: want no -N, then the destination and %q last", hold, holdCommand)
	}
}

func runsOf(a []string, n int) [][]string {
	var out [][]string
	for i := 0; i+n <= len(a); i++ {
		out = append(out, a[i:i+n])
	}
	return out
}

// A welcome whose lobby or game server is not on the ports the tunnel forwards is refused before the game starts: the
// game would dial a port of this PC that nothing carries.
func TestATunnelRefusesAWelcomeOnOtherPorts(t *testing.T) {
	s, _, _ := Parse("ssh://ow@vm/192.0.2.10")
	tun := &Tunnel{addr: s}
	if err := tun.Check(signon.Welcome{Lobby: "127.0.0.1:13724", Game: "127.0.0.1:13730"}); err != nil {
		t.Fatal(err)
	}
	for _, w := range []signon.Welcome{{Lobby: "127.0.0.1:13724", Game: "127.0.0.1:14000"}, {Lobby: "192.0.2.10:13724", Game: "127.0.0.1:13730"}} {
		if tun.Check(w) == nil {
			t.Errorf("%+v taken", w)
		}
	}
}

// helperSSHEnv makes the test binary the SSH client stand-in (TestHelperSSHClient), and helperArgsEnv names a file it
// writes its arguments to.
const (
	helperSSHEnv  = "OW_TEST_SSH_CLIENT"
	helperArgsEnv = "OW_TEST_SSH_ARGS"
	// helperNoCommandEnv makes the stand-in end at once when asked to run a command, as a login whose shell is nologin.
	helperNoCommandEnv = "OW_TEST_SSH_NO_COMMAND"
)

// On a login that runs no command the session ends at once: the tunnel starts the SSH client again with -N and is up.
func TestATunnelOnALoginThatRunsNoCommandStartsAgainWithForwardsAlone(t *testing.T) {
	standIn(t)
	t.Setenv(helperNoCommandEnv, "1")
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv(helperArgsEnv, argsFile)
	s := Address{User: "ow", Host: "vm", Port: 22, Target: "127.0.0.2", SignOn: freePort(t, "tcp4"), Lobby: freePort(t, "tcp4"),
		Replays: freePort(t, "tcp4"), GameTCP: freePort(t, "tcp4"), Game: freePort(t, "udp4")}
	tun, err := Start(s, Options{}, io.Discard, logx.New(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	defer tun.Close()
	raw, _ := os.ReadFile(argsFile)
	runs := strings.Split(strings.TrimPrefix(string(raw), "--run--\n"), "--run--\n")
	if len(runs) != 2 || strings.Contains(runs[0], "-N\n") || !strings.Contains(runs[0], holdCommand) ||
		!strings.HasPrefix(runs[1], "-N\n") || strings.Contains(runs[1], holdCommand) {
		t.Fatalf("the SSH client's runs: %q; want one holding the session, then one with -N", runs)
	}
	time.Sleep(500 * time.Millisecond)
	if !tun.Alive() {
		t.Fatal("the second SSH client ended too")
	}
}

// standIn makes the SSH client the stand-in for the test.
func standIn(t *testing.T) {
	t.Setenv(helperSSHEnv, "1")
	was := client
	t.Cleanup(func() { client = was })
	client = func() (string, []string, error) {
		return os.Args[0], []string{"-test.run=^TestHelperSSHClient$", "--"}, nil
	}
}

// A key the server sent is the client's only key, in a folder of its own, and the client asks for nothing; Close
// removes the key.
func TestAKeyTheServerSentIsTheClientsOnlyKeyAndGoesWithTheTunnel(t *testing.T) {
	standIn(t)
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv(helperArgsEnv, argsFile)
	s := Address{User: "ow", Host: "vm", Port: 22, Target: "127.0.0.2", SignOn: freePort(t, "tcp4"), Lobby: freePort(t, "tcp4"),
		Replays: freePort(t, "tcp4"), GameTCP: freePort(t, "tcp4"), Game: freePort(t, "udp4")}
	tun, err := Start(s, Options{Key: []byte("-----BEGIN OPENSSH PRIVATE KEY-----")}, io.Discard, logx.New(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		tun.Close()
		t.Fatal(err)
	}
	runs := strings.Split(string(raw), "--run--\n")
	args := strings.Split(strings.TrimSpace(runs[len(runs)-1]), "\n")
	i := slices.Index(args, "-i")
	if i < 0 || !slices.Contains(args, "BatchMode=yes") || !slices.Contains(args, "IdentitiesOnly=yes") ||
		!slices.Contains(args, "ForwardAgent=no") || !slices.Contains(args, "ForwardX11=no") ||
		!slices.Contains(args, "PermitLocalCommand=no") ||
		!slices.ContainsFunc(runsOf(args, 2), func(w []string) bool { return slices.Equal(w, []string{"-F", "none"}) }) {
		tun.Close()
		t.Fatalf("args %q: want -F none, -i, IdentitiesOnly=yes, ForwardAgent=no, ForwardX11=no, PermitLocalCommand=no, and BatchMode=yes", args)
	}
	var knownHosts string
	for _, a := range args {
		if kh, ok := strings.CutPrefix(a, "UserKnownHostsFile="); ok {
			if !strings.HasPrefix(kh, `"`) || !strings.HasSuffix(kh, `"`) {
				tun.Close()
				t.Fatalf("UserKnownHostsFile value %q is not quoted", kh)
			}
			knownHosts = strings.Trim(kh, `"`)
			break
		}
	}
	if knownHosts == "" || filepath.Dir(knownHosts) != filepath.Dir(args[i+1]) {
		tun.Close()
		t.Fatalf("UserKnownHostsFile=%q not isolated in key temp dir %q", knownHosts, filepath.Dir(args[i+1]))
	}
	key, err := os.ReadFile(args[i+1])
	if err != nil || string(key) != "-----BEGIN OPENSSH PRIVATE KEY-----\n" {
		tun.Close()
		t.Fatalf("the key file: %q, %v", key, err)
	}
	tun.Close()
	if _, err := os.Stat(args[i+1]); !os.IsNotExist(err) {
		t.Fatalf("the key is still there after Close: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(knownHosts)); !os.IsNotExist(err) {
		t.Fatalf("the isolated known_hosts temp dir is still there after Close: %v", err)
	}
}

func TestStartUsesExplicitKnownHostsFileWhenProvided(t *testing.T) {
	standIn(t)
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv(helperArgsEnv, argsFile)
	explicitKH := filepath.Join(t.TempDir(), "custom_known_hosts")
	if err := os.WriteFile(explicitKH, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	s := Address{User: "ow", Host: "vm", Port: 22, Target: "127.0.0.2", SignOn: freePort(t, "tcp4"), Lobby: freePort(t, "tcp4"),
		Replays: freePort(t, "tcp4"), GameTCP: freePort(t, "tcp4"), Game: freePort(t, "udp4")}
	tun, err := Start(s, Options{KnownHostsFile: explicitKH}, io.Discard, logx.New(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	tun.Close()
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `UserKnownHostsFile="`+explicitKH+"\"\n") {
		t.Fatalf("args %q do not use quoted explicit known_hosts %q", raw, explicitKH)
	}
	if _, err := os.Stat(explicitKH); err != nil {
		t.Fatalf("explicit known_hosts file was removed on Close: %v", err)
	}
}

// TestHelperSSHClient is the SSH client stand-in that TestAnSSHTunnelCarriesTheSignInAndTheGamesDatagrams runs: it
// opens each -L forward of its arguments and carries every connection to the forward's destination.
func TestHelperSSHClient(t *testing.T) {
	if os.Getenv(helperSSHEnv) != "1" {
		t.Skip("the SSH client stand-in of TestAnSSHTunnelCarriesTheSignInAndTheGamesDatagrams")
	}
	args := flag.Args()
	if path := os.Getenv(helperArgsEnv); path != "" {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = f.WriteString("--run--\n" + strings.Join(args, "\n") + "\n")
			f.Close()
		}
	}
	noCommand := os.Getenv(helperNoCommandEnv) == "1" && !slices.Contains(args, "-N")
	for i := 0; i+1 < len(args); i++ {
		if args[i] != "-L" {
			continue
		}
		p := strings.Split(args[i+1], ":")
		l, err := net.Listen("tcp4", p[0]+":"+p[1])
		if err != nil {
			os.Exit(255) // as ExitOnForwardFailure
		}
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go func() {
					defer c.Close()
					d, err := net.Dial("tcp4", p[2]+":"+p[3])
					if err != nil {
						return
					}
					defer d.Close()
					go func() { _, _ = io.Copy(d, c); d.Close() }()
					_, _ = io.Copy(c, d)
				}()
			}
		}()
	}
	if noCommand { // a login whose shell runs no command: the session ends at once
		time.Sleep(300 * time.Millisecond)
		os.Exit(1)
	}
	select {}
}

func freePort(t *testing.T, network string) int {
	t.Helper()
	if network == "udp4" {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.LocalAddr().(*net.UDPAddr).Port
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// Through the tunnel the sign-in's TCP reaches the server, the game's datagrams reach its game server and come back, and
// so do the voice's at a media port of this PC's loopback, at that port of the server; closing the tunnel frees this
// PC's ports. The SSH server's side is 127.0.0.2, a loopback address of its own.
func TestAnSSHTunnelCarriesTheSignInAndTheGamesDatagrams(t *testing.T) {
	log := logx.New(io.Discard)
	media := freePort(t, "udp4")
	s := Address{User: "ow", Host: "vm", Port: 22, Target: "127.0.0.2", SignOn: freePort(t, "tcp4"), Lobby: freePort(t, "tcp4"),
		Replays: freePort(t, "tcp4"), GameTCP: freePort(t, "tcp4"), Game: freePort(t, "udp4"),
		VoiceXMPP: freePort(t, "tcp4"), VoiceHTTP: freePort(t, "tcp4"), Media: [2]int{media, media}}
	remote := func(port int) net.Listener {
		l, err := net.Listen("tcp4", loopbackOf("127.0.0.2", port))
		if err != nil {
			t.Skipf("no second loopback address here: %v", err)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	signOn := remote(s.SignOn)
	go func() { // the sign-in stand-in: an echo
		for {
			c, err := signOn.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	answer := func(port int, name string) *net.UDPConn {
		pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2), Port: port})
		if err != nil {
			t.Skipf("no second loopback address here: %v", err)
		}
		t.Cleanup(func() { pc.Close() })
		go func() {
			buf := make([]byte, 2048)
			for {
				n, src, err := pc.ReadFromUDPAddrPort(buf)
				if err != nil {
					return
				}
				_, _ = pc.WriteToUDPAddrPort(append([]byte(name+":"), buf[:n]...), src)
			}
		}()
		return pc
	}
	gameServer := answer(0, "server")
	answer(media, "voice")
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	relay := remote(s.GameTCP)
	ports := dgramtcp.Ports{First: media, Last: media}
	wg.Go(func() { _ = dgramtcp.RelayPorts(ctx, relay, gameServer.LocalAddr().String(), ports, log) })

	standIn(t)
	tun, err := Start(s, Options{}, io.Discard, log)
	if err != nil {
		t.Fatal(err)
	}
	tun.Voice(signon.Welcome{}, log) // an older host's welcome: no voice streams, which its relay would take for the game's
	if u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: media}); err != nil {
		t.Fatalf("UDP %d taken for a host that takes no voice in the tunnel: %v", media, err)
	} else {
		u.Close()
	}
	tun.Voice(signon.Welcome{VoiceTunnel: true}, log)
	closed := false
	defer func() {
		if !closed {
			tun.Close()
		}
	}()

	c, err := net.DialTimeout("tcp4", tun.SignOn(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 5)
	if _, err := io.ReadFull(c, got); err != nil || string(got) != "hello" {
		t.Fatalf("the sign-in through the tunnel: %q, %v", got, err)
	}
	c.Close()

	game, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: s.Game})
	if err != nil {
		t.Fatal(err)
	}
	defer game.Close()
	if _, err := game.Write([]byte("move")); err != nil {
		t.Fatal(err)
	}
	_ = game.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 64)
	n, err := game.Read(buf)
	if err != nil || !bytes.Equal(buf[:n], []byte("server:move")) {
		t.Fatalf("the game's datagram through the tunnel: %q, %v", buf[:n], err)
	}
	call, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: media})
	if err != nil {
		t.Fatal(err)
	}
	defer call.Close()
	if _, err := call.Write([]byte("hi")); err != nil {
		t.Fatal(err)
	}
	_ = call.SetReadDeadline(time.Now().Add(5 * time.Second))
	if n, err = call.Read(buf); err != nil || !bytes.Equal(buf[:n], []byte("voice:hi")) {
		t.Fatalf("the voice's datagram through the tunnel: %q, %v", buf[:n], err)
	}

	tun.Close()
	closed = true
	for _, port := range s.forwards() {
		l, err := net.Listen("tcp4", loopback(port))
		if err != nil {
			t.Fatalf("TCP %d still taken after Close: %v", port, err)
		}
		l.Close()
	}
	for _, port := range []int{s.Game, media} {
		u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
		if err != nil {
			t.Fatalf("UDP %d still taken after Close: %v", port, err)
		}
		u.Close()
	}
}

func loopbackOf(host string, port int) string { return net.JoinHostPort(host, strconv.Itoa(port)) }

// A voice call goes over UDP to its port on the server's host outside the tunnel first, as the game does; a tunnel to a
// host whose direct welcome takes no voice in the tunnel (NoVoice) forwards no voice port.
func TestAVoiceCallGoesDirectFirstAndAnOlderHostGetsNoVoiceForwards(t *testing.T) {
	log := logx.New(io.Discard)
	media := freePort(t, "udp4")
	direct, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 3), Port: media})
	if err != nil {
		t.Skipf("no third loopback address here: %v", err)
	}
	defer direct.Close()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, src, err := direct.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			_, _ = direct.WriteToUDPAddrPort(append([]byte("direct:"), buf[:n]...), src)
		}
	}()
	standIn(t)
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv(helperArgsEnv, argsFile)
	s := Address{User: "ow", Host: "vm", Port: 22, Target: "127.0.0.2", SignOn: freePort(t, "tcp4"), Lobby: freePort(t, "tcp4"),
		Replays: freePort(t, "tcp4"), GameTCP: freePort(t, "tcp4"), Game: freePort(t, "udp4"),
		VoiceXMPP: freePort(t, "tcp4"), VoiceHTTP: freePort(t, "tcp4"), Media: [2]int{media, media}}
	tun, err := Start(s, Options{DirectGame: "127.0.0.3:13730"}, io.Discard, log)
	if err != nil {
		t.Fatal(err)
	}
	tun.Voice(signon.Welcome{VoiceTunnel: true}, log)
	call, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: media})
	if err != nil {
		t.Fatal(err)
	}
	defer call.Close()
	_, _ = call.Write([]byte("hi"))
	_ = call.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 64)
	if n, err := call.Read(buf); err != nil || string(buf[:n]) != "direct:hi" {
		t.Fatalf("the voice call's datagram: %q, %v; want it answered over UDP outside the tunnel", buf[:n], err)
	}
	tun.Close()
	raw, _ := os.ReadFile(argsFile)
	if !strings.Contains(string(raw), ":"+strconv.Itoa(s.VoiceXMPP)+"\n") {
		t.Fatalf("the SSH client's args %q lack the voice forward", raw)
	}

	_ = os.Remove(argsFile)
	old, err := Start(s, Options{NoVoice: true}, io.Discard, log)
	if err != nil {
		t.Fatal(err)
	}
	old.Close()
	raw, _ = os.ReadFile(argsFile)
	for _, port := range []int{s.VoiceXMPP, s.VoiceHTTP} {
		if strings.Contains(string(raw), ":"+strconv.Itoa(port)+"\n") {
			t.Errorf("a tunnel to a host that takes no voice forwards TCP %d: %q", port, raw)
		}
	}
}

func TestPersistentKnownHostsFileSurvivesTunnelClose(t *testing.T) {
	standIn(t)
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	knownHosts := filepath.Join(dir, "First Last 100%", "ssh_known_hosts")
	t.Setenv(helperArgsEnv, argsFile)
	s := Address{User: "ow", Host: "vm", Port: 22, Target: "127.0.0.2", SignOn: freePort(t, "tcp4"), Lobby: freePort(t, "tcp4"),
		Replays: freePort(t, "tcp4"), GameTCP: freePort(t, "tcp4"), Game: freePort(t, "udp4")}
	tun, err := Start(s, Options{KnownHostsFile: knownHosts, StrictHostKey: true}, io.Discard, logx.New(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(knownHosts, []byte("vm ssh-ed25519 AAAA\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tun.Close()
	raw, _ := os.ReadFile(argsFile)
	wantOpt := `UserKnownHostsFile="` + strings.ReplaceAll(knownHosts, "%", "%%") + `"`
	if !strings.Contains(string(raw), wantOpt) {
		t.Fatalf("SSH args missing quoted/escaped known_hosts %q: %q", wantOpt, raw)
	}
	if !strings.Contains(string(raw), "StrictHostKeyChecking=yes") {
		t.Fatalf("SSH args missing StrictHostKeyChecking=yes: %q", raw)
	}
	if _, err := os.Stat(knownHosts); err != nil {
		t.Fatalf("Close deleted persistent known_hosts file: %v", err)
	}
	if _, err := Start(s, Options{KnownHostsFile: `bad"path`}, io.Discard, logx.New(io.Discard)); err == nil {
		t.Fatal("Start accepted a known_hosts path containing a quote")
	}
	// Verify ConnectHost pins the validated IP via -o HostName + HostKeyAlias (R2-H4).
	_ = os.Remove(argsFile)
	tun2, err := Start(s, Options{KnownHostsFile: knownHosts, ConnectHost: "203.0.113.55"}, io.Discard, logx.New(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	tun2.Close()
	raw2, _ := os.ReadFile(argsFile)
	if !strings.Contains(string(raw2), "HostName=203.0.113.55\n") || !strings.Contains(string(raw2), "HostKeyAlias=vm\n") {
		t.Fatalf("SSH args missing HostName/HostKeyAlias pinning: %q", raw2)
	}
	if _, err := Start(s, Options{KnownHostsFile: knownHosts, ConnectHost: "not-an-ip"}, io.Discard, logx.New(io.Discard)); err == nil {
		t.Fatal("Start accepted non-IP ConnectHost")
	}
}
