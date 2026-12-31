// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package sshtunnel reaches an OpenWatch server through an SSH server's local port forwards, for players whose network
// freezes connections to data centres abroad after about 16 KB, UDP too (Russia since 2025-06), and is reported to leave
// SSH alone. Every port the game uses then goes inside the one SSH connection: the server's TCP ports forwarded on this
// PC's loopback, each on the same port, as the server's welcome names the lobby and the game server at the host the
// launcher dialed, with the server's own ports; and the game's UDP in TCP streams (package dgramtcp) to the server's
// game-over-TCP port. The built-in voice server goes the same way: its XMPP and HTTP ports forwarded, and the media of each
// call in a stream of its own to the game-over-TCP port (dgramtcp.DialPort), as the server names this PC's loopback for
// voice to a player who signed in on it. The SSH client is the system's (Windows' own OpenSSH).
package sshtunnel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openwatch/internal/dgramtcp"
	"openwatch/internal/fileutil"
	"openwatch/internal/launcher"
	"openwatch/internal/logx"
	"openwatch/internal/signon"
	"openwatch/internal/tasks"
	"openwatch/internal/voiceserver"
)

// Scheme starts a server address reached through an SSH server (Parse).
const Scheme = "ssh://"

// The server's default ports, as package app has them (it imports this package to check its fallback address).
const (
	defaultSignOn  = 13726
	defaultLobby   = 13724
	defaultReplays = 13728
	defaultGameTCP = 13731
	defaultGame    = 13730
)

// Address is a server reached through an SSH server, written ssh://USER@SSHHOST[:SSHPORT]/TARGET[:SIGNONPORT]. TARGET
// is where the SSH server reaches the server's ports: the host's address on the SSH server's network, or 127.0.0.1
// when a program on the SSH server forwards those ports.
type Address struct {
	User, Host string // the SSH server's login and address
	Port       int    // the SSH server's port
	Target     string // where the SSH server reaches the server
	SignOn     int    // the server's password sign-in (TCP)
	Lobby      int    // its lobby (TCP)
	Replays    int    // its replay route (TCP)
	GameTCP    int    // its game datagrams in streams (TCP)
	Game       int    // its game server (UDP), which the bridge on this PC takes the game's datagrams at
	// The built-in voice server's XMPP and HTTP ports (TCP), forwarded when free on this PC, and its media range (UDP),
	// whose first voiceserver.LoopbackMediaPorts the bridge takes on this PC's loopback, as many as the game may reach
	// there (cmd/openwatch withBuiltinVoice); zero carries none.
	VoiceXMPP, VoiceHTTP int
	Media                [2]int
}

// Parse reads an ssh:// server address; ok is false for an address that is not one.
func Parse(value string) (a Address, ok bool, err error) {
	rest, ok := strings.CutPrefix(value, Scheme)
	if !ok {
		return Address{}, false, nil
	}
	bad := func(why string) (Address, bool, error) {
		return Address{}, true, fmt.Errorf("%q: %s; write ssh://USER@SSHHOST[:PORT]/TARGET[:PORT]", value, why)
	}
	login, dest, found := strings.Cut(rest, "/")
	if dest = strings.TrimSuffix(dest, "/"); !found || dest == "" {
		return bad("no TARGET after the /")
	}
	user, at, found := strings.Cut(login, "@")
	if !found || !name(user) {
		return bad("no USER@ (letters, digits, '.', '-' and '_') in front of the SSH server")
	}
	a = Address{User: user, Lobby: defaultLobby, Replays: defaultReplays, GameTCP: defaultGameTCP, Game: defaultGame,
		VoiceXMPP: voiceserver.DefaultXMPPPort, VoiceHTTP: voiceserver.DefaultHTTPPort,
		Media: [2]int{voiceserver.DefaultMediaFirst, voiceserver.DefaultMediaFirst + voiceserver.LoopbackMediaPorts - 1}}
	if a.Host, a.Port, err = hostPort(at, 22); err != nil {
		return bad("the SSH server " + err.Error())
	}
	if a.Target, a.SignOn, err = hostPort(dest, defaultSignOn); err != nil {
		return bad("the TARGET " + err.Error())
	}
	return a, true, nil
}

// hostPort reads HOST[:PORT], HOST an IPv4 address or a DNS name, port the default when left out.
func hostPort(v string, port int) (string, int, error) {
	host := v
	if h, p, err := net.SplitHostPort(v); err == nil {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", 0, fmt.Errorf("port %q is not a port", p)
		}
		host, port = h, n
	}
	if !name(host) {
		return "", 0, fmt.Errorf("%q is not an IPv4 address or a name", host)
	}
	return strings.ToLower(host), port, nil
}

// name is a login or a host the SSH client takes as one, never as an option: letters, digits, '.', '-' and '_', not
// starting with '-'.
func name(v string) bool {
	if v == "" || len(v) > 253 || v[0] == '-' {
		return false
	}
	for _, c := range v {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func (a Address) String() string {
	return Scheme + a.User + "@" + net.JoinHostPort(a.Host, strconv.Itoa(a.Port)) + "/" +
		net.JoinHostPort(a.Target, strconv.Itoa(a.SignOn))
}

// SignOnAddr is the server's sign-in through the tunnel, on this PC's loopback.
func (a Address) SignOnAddr() string { return loopback(a.SignOn) }

// forwards are the server's TCP ports the tunnel forwards, the game's datagrams last (ready).
func (a Address) forwards() []int {
	return slices.DeleteFunc([]int{a.SignOn, a.Lobby, a.Replays, a.VoiceXMPP, a.VoiceHTTP, a.GameTCP}, func(p int) bool { return p == 0 })
}

// holdCommand is what the tunnel's session runs on the SSH server, which only holds the session open. A session that
// runs a command makes an sshd before OpenSSH 10.1 set TCP_NODELAY on the connection, which one of forwards alone (-N)
// never gets: the server then holds the game's small datagrams back to send them together, about 100 ms more for each
// on a link of 140 ms (measured). A login of forwards alone forces its own command (CONNECT.md); one whose shell runs
// none (nologin) ends the session at once, and the tunnel starts again with -N (Start).
const holdCommand = "sleep 2147483647"

// holdCheck is how long a tunnel whose session runs holdCommand must stay up before it is taken for one that does.
const holdCheck = 2 * time.Second

// args are the SSH client's: never reads user/system ssh_config, no tty, no agent/X11/local-command forwarding,
// identities restricted to explicit -i files, isolated known_hosts (never ~/.ssh/known_hosts), its forwards only on
// this PC's loopback, and the end when a forward cannot open or the server stops answering; hold runs holdCommand,
// else no command (-N). batch asks for nothing: a key that is refused ends the client.
func (a Address) args(key, knownHosts string, batch, hold bool) []string {
	return a.argsStrict(key, knownHosts, batch, hold, false)
}

func (a Address) argsStrict(key, knownHosts string, batch, hold, strictHostKey bool) []string {
	return a.argsOptions(key, knownHosts, "", batch, hold, strictHostKey)
}

func (a Address) argsOptions(key, knownHosts, connectHost string, batch, hold, strictHostKey bool) []string {
	knownOpt := os.DevNull
	if knownHosts != "" {
		knownOpt = `"` + strings.ReplaceAll(knownHosts, "%", "%%") + `"`
	}
	hostKeyPolicy := "accept-new"
	if strictHostKey {
		hostKeyPolicy = "yes"
	}
	args := []string{
		"-F", "none",
		"-T",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=4",
		"-o", "StrictHostKeyChecking=" + hostKeyPolicy,
		"-o", "UserKnownHostsFile=" + knownOpt,
		"-o", "IdentitiesOnly=yes",
		"-o", "ForwardAgent=no",
		"-o", "ForwardX11=no",
		"-o", "PermitLocalCommand=no",
		"-o", "ConnectTimeout=20",
		"-p", strconv.Itoa(a.Port),
	}
	if connectHost != "" {
		args = append(args, "-o", "HostName="+connectHost, "-o", "HostKeyAlias="+a.Host)
	}
	if !hold {
		args = append([]string{"-N"}, args...)
	}
	if key != "" {
		args = append(args, "-i", key)
	}
	if batch {
		args = append(args, "-o", "BatchMode=yes")
	}
	for _, port := range a.forwards() {
		args = append(args, "-L", fmt.Sprintf("127.0.0.1:%d:%s:%d", port, a.Target, port))
	}
	args = append(args, a.User+"@"+a.Host)
	if hold {
		args = append(args, holdCommand)
	}
	return args
}

// loopback is a port of this PC's loopback.
func loopback(port int) string { return net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) }

// client is the SSH client to run, and the arguments in front of the tunnel's (the tests' seam): Windows' own
// (System32\OpenSSH) when there is one, else the first on the path.
var client = func() (string, []string, error) {
	if root := os.Getenv("SystemRoot"); root != "" {
		if p := filepath.Join(root, "System32", "OpenSSH", "ssh.exe"); fileExists(p) {
			return p, nil, nil
		}
	}
	p, err := exec.LookPath("ssh")
	if err != nil {
		return "", nil, errors.New("no SSH client on this PC: add Windows' own (Settings, System, Optional features, OpenSSH Client)")
	}
	return p, nil, nil
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// ReadyWait is how long the SSH client may take to sign in and open its forwards: the player may be typing the SSH
// server's password.
const ReadyWait = 3 * time.Minute

// Options are how the SSH client signs in. With neither key it asks for the password (never offering agent or default keys).
type Options struct {
	KeyFile        string // a private key file of the player's
	Key            []byte // a private key the server sent (signon's fallback probe): kept in a private folder while the tunnel runs; the client then asks nothing
	KnownHostsFile string // persistent per-user known_hosts file (empty falls back to a private temp dir for isolated tests; callers should pass DefaultKnownHostsFile())
	StrictHostKey  bool   // require the SSH host key to already exist in KnownHostsFile (StrictHostKeyChecking=yes)
	ConnectHost    string // optional validated IP literal passed as -o HostName=<ip> (with HostKeyAlias=a.Host) to prevent DNS rebinding TOCTOU
	// DirectGame is the game server's address outside the tunnel (the direct sign-in's welcome): the bridge sends the
	// game's datagrams there over UDP first, and into the tunnel when they go unanswered (dgramtcp.Direct). Empty puts
	// them in the tunnel from the first. A voice call's datagrams go to its port on the same host first too (Voice).
	DirectGame string
	// NoVoice leaves the voice ports out: the server's direct welcome says it takes no voice in the tunnel
	// (signon.Welcome.VoiceTunnel, an older host).
	NoVoice bool
}

// Tunnel is a running SSH client with a server's forwards, and the bridge of the game's datagrams into them.
type Tunnel struct {
	addr    Address
	cmd     *exec.Cmd
	job     io.Closer
	exited  chan struct{}
	closing atomic.Bool
	up      atomic.Bool // Start returned it: an end of the client is then news
	cancel  context.CancelFunc
	bridge  sync.WaitGroup
	keyDir  string

	ctx    context.Context                         // the bridges', until Close
	dial   func(context.Context) (net.Conn, error) // a stream to the server's game-over-TCP port
	direct netip.Addr                              // the server's host outside the tunnel, none for none
	voice  sync.Once                               // Voice's bridges started
}

// Start starts the SSH client with the server's forwards and, once they are up, the bridge of the game's datagrams
// into them. The client's messages go to stderr; it asks for a password, or to accept a new key, on its console (the
// caller's, or one of its own).
func Start(a Address, o Options, stderr io.Writer, log logx.Logger) (*Tunnel, error) {
	if o.NoVoice {
		a.VoiceXMPP, a.VoiceHTTP = 0, 0
	}
	for _, port := range []int{a.VoiceXMPP, a.VoiceHTTP} { // voice is no reason to refuse the game
		if port == 0 {
			continue
		}
		l, err := net.Listen("tcp4", loopback(port))
		if err != nil {
			log.Warnf("[tunnel] TCP %d of this PC is taken (%v): voice chat does not go through the SSH tunnel", port, err)
			a.VoiceXMPP, a.VoiceHTTP = 0, 0
			break
		}
		l.Close()
	}
	for _, port := range a.forwards() {
		l, err := net.Listen("tcp4", loopback(port))
		if err != nil {
			return nil, fmt.Errorf("TCP %d of this PC is taken, by the SSH client of an earlier join or by a server: %w", port, err)
		}
		l.Close()
	}
	udp, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(a.Game))))
	if err != nil {
		return nil, fmt.Errorf("UDP %d of this PC, which the game sends to: %w", a.Game, err)
	}
	t := &Tunnel{addr: a, exited: make(chan struct{})}
	fail := func(err error) (*Tunnel, error) {
		udp.Close()
		t.removeKey()
		return nil, err
	}
	key, batch := o.KeyFile, false
	if len(o.Key) > 0 {
		if key, err = t.keepKey(o.Key); err != nil {
			return fail(err)
		}
		batch = true
	}
	knownHosts := o.KnownHostsFile
	if knownHosts == "" {
		dir, err := t.ensureTempDir()
		if err != nil {
			return fail(err)
		}
		knownHosts = filepath.Join(dir, "known_hosts")
	} else {
		if strings.ContainsAny(knownHosts, "\"\r\n\x00") {
			return fail(fmt.Errorf("the SSH known_hosts path %q contains invalid characters", knownHosts))
		}
		dir := filepath.Dir(knownHosts)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fail(fmt.Errorf("the SSH known_hosts folder: %w", err))
		}
		if err := fileutil.MakePrivate(dir); err != nil {
			return fail(fmt.Errorf("the SSH known_hosts folder permissions: %w", err))
		}
	}
	connectHost := strings.TrimSpace(o.ConnectHost)
	if connectHost != "" {
		ip, perr := netip.ParseAddr(connectHost)
		if perr != nil {
			return fail(fmt.Errorf("the pinned SSH ConnectHost %q is not an IP address", connectHost))
		}
		connectHost = ip.Unmap().String()
	}
	exe, prefix, err := client()
	if err != nil {
		return fail(err)
	}
	how := "type its password if it asks"
	if batch {
		how = "with the key the server sent"
	}
	log.Infof("[tunnel] Signing in to the SSH server %s as %q, %s", net.JoinHostPort(a.Host, strconv.Itoa(a.Port)), a.User, how)
	if err := t.launch(exe, append(prefix, a.argsOptions(key, knownHosts, connectHost, batch, true, o.StrictHostKey)...), stderr, batch, log); err != nil {
		return fail(err)
	}
	err = t.ready()
	if err == nil {
		select {
		case <-t.exited:
			err = errors.New("the session ended")
		case <-time.After(holdCheck):
		}
	}
	if err != nil && !t.Alive() {
		// A login that runs no command, or a sign-in that failed: once more with forwards alone.
		log.Infof("[tunnel] The SSH server's session ended at once (a login that runs no command?): starting the SSH client again with forwards alone, whose datagrams an sshd before 10.1 holds back")
		if err = t.launch(exe, append(prefix, a.argsOptions(key, knownHosts, connectHost, batch, false, o.StrictHostKey)...), stderr, batch, log); err != nil {
			return fail(err)
		}
		err = t.ready()
	}
	if err != nil {
		t.stop()
		return fail(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	dial := func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp4", loopback(a.GameTCP))
	}
	var direct dgramtcp.Direct
	if o.DirectGame != "" {
		if direct.Addr, err = net.ResolveUDPAddr("udp4", o.DirectGame); err != nil {
			log.Warnf("[tunnel] The game server %q outside the tunnel cannot be found (%v): the game goes through the SSH tunnel", o.DirectGame, err)
		} else {
			t.direct = direct.Addr.AddrPort().Addr().Unmap()
		}
	}
	t.ctx, t.dial = ctx, dial
	t.bridge.Go(func() {
		tasks.Contain(log, "the game's datagrams into the SSH tunnel", func() { dgramtcp.BridgeDirect(ctx, udp, direct, dial, log) })
	})
	log.Infof("[tunnel] The SSH tunnel is up: the server %s is reached at %s", net.JoinHostPort(a.Target, strconv.Itoa(a.SignOn)), a.SignOnAddr())
	t.up.Store(true)
	return t, nil
}

// voiceQuiet is how long a voice call's answers over UDP may stop before it goes into the tunnel: the voice server
// pings each call every 5 s, more often when the call hears voice.
const voiceQuiet = 12 * time.Second

// Voice carries the voice server's media ports of this PC's loopback, where the welcome w of a sign-in through the
// tunnel sends the game's voice, when w says the server takes voice streams (signon.Welcome.VoiceTunnel; an older
// host's relay would take them for game datagrams). Each call goes to its port on the server's host over UDP first, as
// the game does (dgramtcp.Direct), and into the tunnel in a stream that names the port when unanswered; the log says
// which. The voice server takes a call's audio only from the address of its XMPP connection, which comes through the
// tunnel: direct audio is taken where it arrives from that address too (behind frp, where both come from the frpc
// side), and goes unanswered elsewhere. A tunnel's later sign-ins (the player app's next join) find it done.
func (t *Tunnel) Voice(w signon.Welcome, log logx.Logger) {
	if !w.VoiceTunnel {
		if t.addr.VoiceXMPP != 0 {
			log.Infof("[tunnel] The server takes no voice through the SSH tunnel (an older host): voice chat stays off")
		}
		return
	}
	if t.addr.VoiceXMPP != 0 && t.ctx != nil {
		t.voice.Do(func() { t.bridgeMedia(log) })
	}
}

func (t *Tunnel) bridgeMedia(log logx.Logger) {
	m := t.addr.Media
	var taken []int
	for port := m[0]; m[0] != 0 && port <= min(m[1], m[0]+voiceserver.LoopbackMediaPorts-1); port++ {
		pc, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(port))))
		if err != nil {
			taken = append(taken, port)
			continue
		}
		direct := dgramtcp.Direct{Quiet: voiceQuiet, What: "The voice call on UDP " + strconv.Itoa(port), Latest: dgramtcp.VoiceLatest}
		if t.direct.IsValid() {
			direct.Addr = net.UDPAddrFromAddrPort(netip.AddrPortFrom(t.direct, uint16(port)))
		}
		t.bridge.Go(func() {
			tasks.Contain(log, "the voice's datagrams into the SSH tunnel", func() {
				dgramtcp.BridgeDirect(t.ctx, pc, direct, dgramtcp.DialPort(t.dial, port), log)
			})
		})
	}
	if len(taken) > 0 {
		log.Warnf("[tunnel] UDP %v of this PC are taken: the voice calls on them do not go through the SSH tunnel", taken)
	}
}

// launch starts the SSH client with args; t.cmd and t.exited are then its.
func (t *Tunnel) launch(exe string, args []string, stderr io.Writer, batch bool, log logx.Logger) error {
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = stderr, stderr
	if batch {
		noConsole(cmd)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting the SSH client %s: %w", exe, err)
	}
	if job, err := launcher.EndWithThisProcessHandle(cmd.Process.Pid); err != nil {
		log.Warnf("[tunnel] The SSH client is not tied to this program (%v): if this program fails, end ssh.exe by hand", err)
	} else {
		t.job = job
	}
	exited := make(chan struct{})
	t.cmd, t.exited = cmd, exited
	go func() {
		_ = cmd.Wait()
		if t.up.Load() && !t.closing.Load() {
			log.Warnf("[tunnel] The SSH client ended (%v): the server is out of reach until the next sign-in", cmd.ProcessState)
		}
		close(exited)
	}()
	return nil
}

// DefaultKnownHostsFile returns the persistent per-user known_hosts path for OpenWatch SSH tunnels
// (inside the user's cache directory, never ~/.ssh/known_hosts) and ensures its folder is private.
func DefaultKnownHostsFile() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "OpenWatch")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := fileutil.MakePrivate(dir); err != nil {
		return "", err
	}
	return filepath.Join(dir, "ssh_known_hosts"), nil
}

// ensureTempDir creates a folder only this account can read for the tunnel's temporary key and known_hosts files.
func (t *Tunnel) ensureTempDir() (string, error) {
	if t.keyDir != "" {
		return t.keyDir, nil
	}
	dir, err := os.MkdirTemp("", "openwatch-ssh-")
	if err != nil {
		return "", err
	}
	t.keyDir = dir
	if err := fileutil.MakePrivate(dir); err != nil {
		return "", fmt.Errorf("the SSH key's folder: %w", err)
	}
	return dir, nil
}

// keepKey writes a key the server sent to a folder only this account can read, where the SSH client accepts it.
func (t *Tunnel) keepKey(key []byte) (string, error) {
	dir, err := t.ensureTempDir()
	if err != nil {
		return "", err
	}
	if !strings.HasSuffix(string(key), "\n") {
		key = append(append([]byte(nil), key...), '\n') // the SSH client refuses a key with no last newline
	}
	path := filepath.Join(dir, "fallback.key")
	if err := os.WriteFile(path, key, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func (t *Tunnel) removeKey() {
	if t.keyDir != "" {
		_ = os.RemoveAll(t.keyDir)
	}
}

// ready waits for the client's forwards: the last one, the game's datagrams, answers once they all do (the client opens
// them in order, and every one of them was free).
func (t *Tunnel) ready() error {
	deadline := time.Now().Add(ReadyWait)
	for {
		if conn, err := net.DialTimeout("tcp4", loopback(t.addr.GameTCP), time.Second); err == nil {
			conn.Close()
			return nil
		}
		select {
		case <-t.exited:
			return fmt.Errorf("the SSH client ended (%v) before its forwards were up", t.cmd.ProcessState)
		case <-time.After(250 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the SSH client opened no forwards in %v", ReadyWait)
		}
	}
}

// Address is the server the tunnel reaches.
func (t *Tunnel) Address() Address { return t.addr }

// SignOn is the server's sign-in through the tunnel.
func (t *Tunnel) SignOn() string { return t.addr.SignOnAddr() }

// ReplayPort is the replay route's port through the tunnel.
func (t *Tunnel) ReplayPort() int { return t.addr.Replays }

// Alive reports whether the SSH client still runs.
func (t *Tunnel) Alive() bool {
	select {
	case <-t.exited:
		return false
	default:
		return true
	}
}

// Check refuses a welcome whose lobby or game server the tunnel does not carry: the server runs other ports than the
// defaults the tunnel forwards.
func (t *Tunnel) Check(w signon.Welcome) error {
	for _, c := range []struct {
		what, addr string
		port       int
	}{{"lobby", w.Lobby, t.addr.Lobby}, {"game server", w.Game, t.addr.Game}} {
		ap, err := netip.ParseAddrPort(c.addr)
		if err != nil || !ap.Addr().IsLoopback() || int(ap.Port()) != c.port {
			return fmt.Errorf("the server names its %s %q, and the SSH tunnel carries %s only", c.what, c.addr, loopback(c.port))
		}
	}
	return nil
}

// Close ends the bridge and the SSH client, and removes a key the server sent.
func (t *Tunnel) Close() {
	if t.cancel != nil {
		t.cancel()
	}
	t.stop()
	t.bridge.Wait()
	t.removeKey()
}

func (t *Tunnel) stop() {
	t.closing.Store(true)
	_ = t.cmd.Process.Kill()
	<-t.exited
	if t.job != nil {
		_ = t.job.Close()
		t.job = nil
	}
}
