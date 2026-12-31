// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/bnet/stall"
	"openwatch/internal/casc"
	"openwatch/internal/cleanpolicy"
	"openwatch/internal/gameroute"
	"openwatch/internal/launcher"
	"openwatch/internal/logx"
	"openwatch/internal/netowner"
	"openwatch/internal/paths"
	"openwatch/internal/signon"
	"openwatch/internal/srp"
	"openwatch/internal/sshtunnel"
	"openwatch/internal/tasks"
	"openwatch/internal/version"
)

// The loopback ports a joining game's login dial and relay use: apart from a server's on the same PC.
const (
	DefaultJoinBnetPort  = 1120
	DefaultJoinRelayPort = 21120
)

func joinUsage() string {
	return fmt.Sprintf(`usage: openwatch join SERVER --account NAME [options]

Signs in to the server at SERVER (the address of its sign-in service, host:port, port %d when left out) with the
account's password, typed at the console and never shown, sent, kept or given to the game, then starts the game on
this PC as play does. The game's login streams reach the server only inside channels sealed under that sign-in.
When the sign-in fails at the console, join offers to make the account on the server: type the sign-up code its host
gave out and the password again.

SERVER may be ssh://USER@SSHHOST[:PORT]/TARGET[:PORT]: every port the game uses then goes through an SSH server,
TARGET being where that server reaches the game server (for a network that freezes connections to data centres
abroad; CONNECT.md, "Through an SSH server"). Windows' SSH client asks for the SSH password at the console. A server
that names an SSH fallback gets a 64 KB check after the sign-in, and join goes through that SSH server only when the
check stalls.

options:
  --account NAME      the account (required)
  --password-stdin    read the password from the first line of standard input instead of the console
  --password-file P   read the password from the first line of file P (for Proton/SteamRuntime, which drop stdin)
  --ssh-key FILE      the private key that signs in to an ssh:// SERVER's SSH server, in place of its password
  --ssh-known-hosts F persistent known_hosts file for SSH host-key verification (default: per-user OpenWatch cache)
  --ssh-strict-host-key  require the SSH host key to already exist in --ssh-known-hosts (StrictHostKeyChecking=yes)
  --game PATH         the compatible game client executable, or the folder that holds it (remembered for the next start)
  --dll PATH          the DLL (default: openwatch.dll beside this program)
  --second            this is a second game of this PC (starts in windowed mode)
  --instance N        which game of this PC this is, 1 to 9 (default 1, or 2 with --second)
  --locale L          auto (default), none, or a language code such as enUS
  --bnet-port N       the loopback port the game dials for the login service (default %d)
  --relay-port N      the loopback port the DLL's relay pipes to (default %d)
  --relay-wait-ms N   how long the relay's receive waits for data, 0 to 1000 (default 0)
  --game-arg ARG      one more argument for the game (repeatable)
  --log-dir DIR       where the logs go (default: logs in the repository folder)
  --timeout D         how long the DLL may take to load and start (default 20s)
  --accept-integrity V  consent to server integrity checks: exact disclosure digest (or >=12-hex prefix) for
                      non-interactive/scripted use, or "yes" only when running interactively
  --no-route          let the game go to the game server itself (default: the launcher times several routes to it,
                      carries the game's datagrams through the best and moves to a better one between matches)
`, signon.DefaultPort, DefaultJoinBnetPort, DefaultJoinRelayPort)
}

type joinOptions struct {
	server           string
	account          string
	passwordStdin    bool
	passwordFile     string
	game             string
	dll              string
	second           bool
	instance         int
	locale           string
	bnetPort         int
	relayPort        int
	relayWaitMS      int
	gameArgs         []string
	logDir           string
	timeout          time.Duration
	acceptIntegrity  string
	ssh              *sshtunnel.Address // the SSH server an ssh:// server is reached through; server is then its sign-in on loopback
	sshKey           string
	sshKnownHosts    string
	sshStrictHostKey bool
	noRoute          bool
}

func parseJoin(args []string, stderr io.Writer) (joinOptions, error) {
	var o joinOptions
	var gameArgs stringList
	fs := flag.NewFlagSet("join", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.account, "account", "", "")
	fs.BoolVar(&o.passwordStdin, "password-stdin", false, "")
	fs.StringVar(&o.passwordFile, "password-file", "", "")
	fs.StringVar(&o.sshKey, "ssh-key", "", "")
	fs.StringVar(&o.sshKnownHosts, "ssh-known-hosts", "", "")
	fs.BoolVar(&o.sshStrictHostKey, "ssh-strict-host-key", false, "")
	fs.StringVar(&o.game, "game", "", "")
	fs.StringVar(&o.dll, "dll", "", "")
	fs.BoolVar(&o.second, "second", false, "")
	fs.IntVar(&o.instance, "instance", 0, "")
	fs.StringVar(&o.locale, "locale", launcher.LocaleAuto, "")
	fs.IntVar(&o.bnetPort, "bnet-port", DefaultJoinBnetPort, "")
	fs.IntVar(&o.relayPort, "relay-port", DefaultJoinRelayPort, "")
	fs.IntVar(&o.relayWaitMS, "relay-wait-ms", 0, "")
	fs.Var(&gameArgs, "game-arg", "")
	fs.StringVar(&o.logDir, "log-dir", "", "")
	fs.DurationVar(&o.timeout, "timeout", launcher.DefaultTimeout, "")
	fs.StringVar(&o.acceptIntegrity, "accept-integrity", "", "")
	fs.BoolVar(&o.noRoute, "no-route", false, "")
	// The server comes first, as the usage shows it; flags may follow it.
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		o.server, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stderr, joinUsage())
		}
		return o, err
	}
	if fs.NArg() != 0 {
		return o, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	o.gameArgs = gameArgs
	if o.server == "" {
		return o, errors.New("no server: give the address of its sign-in service")
	}
	if s, ok, err := sshtunnel.Parse(o.server); ok {
		if err != nil {
			return o, err
		}
		o.ssh, o.server = &s, s.SignOnAddr()
	} else if _, _, err := net.SplitHostPort(o.server); err != nil {
		o.server = net.JoinHostPort(o.server, strconv.Itoa(signon.DefaultPort))
	}
	if o.sshKey != "" && o.ssh == nil {
		return o, errors.New("--ssh-key is for an ssh:// server")
	}
	if o.account == "" {
		return o, errors.New("--account is required")
	}
	if o.passwordStdin && o.passwordFile != "" {
		return o, errors.New("give only one of --password-stdin and --password-file")
	}
	if o.instance == 0 {
		o.instance = 1
		if o.second {
			o.instance = 2
		}
	}
	if o.instance < 1 || o.instance > 9 {
		return o, fmt.Errorf("--instance is %d, not from 1 to 9", o.instance)
	}
	for _, port := range []struct {
		name  string
		value int
	}{{"--bnet-port", o.bnetPort}, {"--relay-port", o.relayPort}} {
		if port.value < 1 || port.value > 65535 {
			return o, fmt.Errorf("%s is %d, not from 1 to 65535", port.name, port.value)
		}
	}
	if o.bnetPort == o.relayPort {
		return o, errors.New("--bnet-port and --relay-port must differ")
	}
	if o.relayWaitMS < 0 || o.relayWaitMS > 1000 {
		return o, fmt.Errorf("--relay-wait-ms is %d, not from 0 to 1000", o.relayWaitMS)
	}
	if o.timeout <= 0 {
		return o, errors.New("--timeout must be positive")
	}
	return o, nil
}

// readJoinPassword is the account password for join: console, stdin, or a one-line file (Proton/SteamRuntime).
func readJoinPassword(opts joinOptions, stdin io.Reader, stdout io.Writer) ([]byte, error) {
	if opts.passwordFile == "" {
		return readPassword(fmt.Sprintf("password of %q: ", opts.account), opts.passwordStdin, stdin, stdout)
	}
	f, err := os.Open(opts.passwordFile)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readSecretLine(f)
}

// joinConfig is the launcher's configuration: the game reaches its own loopback ports and the lobby and game server
// the welcome names, nothing else. A server's welcome cannot open this PC or another machine of the player's private
// network to the game unless the sign-in connection itself reached it (matching voice.go and join_replay.go).
func (o joinOptions) joinConfig(gameExe, dll, logPath, systemLocale string, welcome signon.Welcome, reached ...netip.Addr) (launcher.Config, error) {
	loopback := netip.MustParseAddr(signon.Loopback)
	allow := []launcher.Allow{{Addr: loopback, Port: o.bnetPort}, {Addr: loopback, Port: o.relayPort}}
	var reachedAddr netip.Addr
	if len(reached) > 0 {
		reachedAddr = reached[0].Unmap()
	} else if host, _, err := net.SplitHostPort(o.server); err == nil {
		if ip, err := netip.ParseAddr(host); err == nil {
			reachedAddr = ip.Unmap()
		}
	}
	for _, target := range []struct{ what, addr string }{{"lobby", welcome.Lobby}, {"game server", welcome.Game}} {
		ap, err := netip.ParseAddrPort(target.addr)
		if err != nil || ap.Port() == 0 || !ap.Addr().Is4() || ap.Addr().IsUnspecified() || ap.Addr().IsMulticast() || ap.Addr().IsLinkLocalUnicast() ||
			ap.Addr() == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
			return launcher.Config{}, fmt.Errorf("the server's welcome names the %s as %q, not an address and a port", target.what, target.addr)
		}
		addr := ap.Addr().Unmap()
		ip := addr.As4()
		if ip[0] == 0 || ip[0] >= 224 {
			return launcher.Config{}, fmt.Errorf("the server's welcome names the %s as unusable IPv4 %q", target.what, target.addr)
		}
		permitted := false
		if thisPC(addr) {
			permitted = reachedAddr.IsValid() && thisPC(reachedAddr)
		} else {
			permitted = publicIPv4(addr) || (reachedAddr.IsValid() && addr == reachedAddr)
		}
		if !permitted {
			return launcher.Config{}, fmt.Errorf("the server's welcome names the %s as %q, which is not a public address nor the address this PC joined", target.what, target.addr)
		}
		allow = append(allow, launcher.Allow{Addr: addr, Port: int(ap.Port())})
	}
	return launcher.Config{
		Game:         gameExe,
		DLL:          dll,
		Bnet:         net.JoinHostPort(signon.Loopback, strconv.Itoa(o.bnetPort)),
		Locale:       o.locale,
		SystemLocale: systemLocale,
		Second:       o.second,
		Request: launcher.Request{
			Log:         logPath,
			Instance:    o.instance,
			RelayPort:   o.relayPort,
			RelayWaitMS: o.relayWaitMS,
			BnetPort:    o.bnetPort,
			Allow:       allow,
		},
		Extra:   o.gameArgs,
		Timeout: o.timeout,
	}, nil
}

func removeAllow(allow *[]launcher.Allow, addr netip.Addr, port int) {
	u := addr.Unmap()
	out := (*allow)[:0]
	for _, a := range *allow {
		if a.Addr.Unmap() == u && a.Port == port && a.PortEnd == 0 {
			continue
		}
		out = append(out, a)
	}
	*allow = out
}

// signIn is the sign-in of the tests' seam.
var signIn = func(ctx context.Context, addr, account string, password []byte, opts ...signon.ClientOption) (*signon.Session, error) {
	if testing.Testing() {
		return nil, errors.New("a test must replace signIn: it never reaches a real server")
	}
	return signon.SignIn(ctx, addr, account, password, opts...)
}

// signUp is the sign-up of the tests' seam.
var signUp = func(ctx context.Context, addr, account string, v srp.Verifier, code string) error {
	if testing.Testing() {
		return errors.New("a test must replace signUp: it never reaches a real server")
	}
	return signon.SignUp(ctx, addr, account, v, code)
}

// signUpName is why no server makes an account of name, in a player's words, or nil. A server refuses a name
// accounts.ValidName refuses with the answer it gives a wrong sign-up code, so the launchers ask first. A name only an
// account made before the account-handle rule keeps goes on to the server, which knows whether its profile is saved (oldNameNote).
func signUpName(name string) error {
	if accounts.ValidName(name) != nil {
		return fmt.Errorf("%q cannot be a new account name: use 3 to 12 letters and digits starting with a letter, as an account handle, and not a reserved name such as Bot", name)
	}
	return nil
}

// oldNameNote is, for a name that an account made before the account-handle rule keeps but a new account cannot take, why a
// server likely refuses its sign-up, in a player's words; "" for a name any account can take.
func oldNameNote(name string) string {
	if accounts.ValidNewName(name) == nil {
		return ""
	}
	return fmt.Sprintf("%q is not 3 to 12 letters and digits starting with a letter, as an account handle, so only an account made before that rule, whose profile the host kept, signs up with it again", name)
}

// signUpAndIn offers a player whose sign-in failed to make the account on the server with the sign-up code its host gave
// out, the password typed again to confirm it, then signs in with it. No code given, it is the sign-in's refusal.
func signUpAndIn(ctx context.Context, opts joinOptions, password []byte, packageID signon.ClientOption, stdin io.Reader, stdout io.Writer, log logx.Logger) (*signon.Session, error) {
	if err := signUpName(opts.account); err != nil {
		fmt.Fprintf(stdout, "The sign-in failed: the password is wrong, or %q is not an account of this server, and %v.\n", opts.account, err)
		return nil, signon.ErrSignInFailed
	}
	fmt.Fprintf(stdout, "The sign-in failed: the password is wrong, or %q is not an account of this server yet.\n", opts.account)
	note := oldNameNote(opts.account)
	if note != "" {
		fmt.Fprintf(stdout, "Note: %s.\n", note)
	}
	code, err := readPassword("To make the account, type the sign-up code the host gave out (Enter to stop): ", false, stdin, stdout)
	if err != nil {
		return nil, signon.ErrSignInFailed
	}
	again, err := readPassword(fmt.Sprintf("the password of %q again: ", opts.account), false, stdin, stdout)
	if err != nil {
		clear(code)
		return nil, err
	}
	same := bytes.Equal(again, password)
	clear(again)
	if !same {
		clear(code)
		return nil, errors.New("the two passwords differ")
	}
	v, err := srp.NewVerifier(rand.Reader, opts.account, password, srp.DefaultIterations)
	if err != nil {
		clear(code)
		return nil, err
	}
	signCtx, signCancel := context.WithTimeout(ctx, signon.DefaultSignInTimeout)
	defer signCancel()
	err = signUp(signCtx, opts.server, opts.account, v, string(code))
	clear(code)
	switch {
	case errors.Is(err, signon.ErrNameTaken):
		log.Warnf("%q is an account of this server already: its password is another.", opts.account)
		return nil, signon.ErrSignInFailed
	case errors.Is(err, signon.ErrNameNotAllowed):
		log.Warnf("The server does not allow the name %q: it contains a slur or a curse word. Choose another name.", opts.account)
		return nil, signon.ErrSignInFailed
	case errors.Is(err, signon.ErrSignUpRefused) && note != "":
		log.Warnf("The server refused the sign-up: %s; or the code is wrong, or its host takes no sign-ups.", note)
		return nil, signon.ErrSignInFailed
	case errors.Is(err, signon.ErrSignUpRefused):
		log.Warnf("The server refused the sign-up: the code is wrong, or its host takes no sign-ups.")
		return nil, signon.ErrSignInFailed
	case err != nil:
		return nil, err
	}
	log.Infof("Made the account %q on %s.", opts.account, opts.server)
	return signIn(signCtx, opts.server, opts.account, password, packageID)
}

// channels is what the forwarder opens a sealed channel with (a *signon.Session).
type channels interface {
	Channel(ctx context.Context) (net.Conn, error)
}

type joinContentChannels struct {
	session   *signon.Session
	packageID [32]byte
}

func (c joinContentChannels) Channel(ctx context.Context) (net.Conn, error) {
	return c.session.ChannelWithPackageID(ctx, c.packageID)
}

// ownGame admits a loopback connection only from the game this program started, by its process id, once known.
type ownGame struct{ pid atomic.Int64 }

func (g *ownGame) admit(conn net.Conn) error {
	owner, err := netowner.Peer(conn)
	if err != nil {
		return fmt.Errorf("the program at the other end is not known: %w", err)
	}
	if want := g.pid.Load(); want == 0 || int64(owner.PID) != want {
		return fmt.Errorf("%q (process %d) is not the game this launcher started", filepath.Base(owner.Image), owner.PID)
	}
	return nil
}

const forwardMaxConns = 32

// forward carries each connection of l that admit lets through, the relay's pipe of one login stream, through the
// clean-room BNet RPC filtering proxy into a new sealed channel of the session, until ctx ends.
func forward(ctx context.Context, l net.Listener, admit func(net.Conn) error, session channels, referrals referralRegistrar, log logx.Logger, notice joinNotice) {
	var wg sync.WaitGroup
	defer wg.Wait()
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	sem := make(chan struct{}, forwardMaxConns)
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		select {
		case sem <- struct{}{}:
		default:
			log.Warnf("[join] %s refused: max %d concurrent login streams reached", conn.RemoteAddr(), forwardMaxConns)
			conn.Close()
			continue
		}
		wg.Add(1)
		go func() {
			defer func() {
				<-sem
				wg.Done()
			}()
			defer conn.Close()
			tasks.Contain(log, "a login stream of the game", func() {
				if err := admit(conn); err != nil {
					notice.note(dialRefused)
					log.Warnf("[join] %s refused: %v", conn.RemoteAddr(), err)
					return
				}
				notice.note(channelRequested)
				sealed, err := session.Channel(ctx)
				if err != nil {
					notice.note(channelFailed)
					log.Warnf("[join] a login service stream could not reach the server: %v", err)
					return
				}
				notice.note(channelOpened)
				defer notice.note(channelClosed)
				defer sealed.Close()
				log.Infof("[join] a login stream of the game is carried to the server (BNet RPC filter active)")
				proxyBNetConn(ctx, conn, sealed, referrals, log)
			})
		}()
	}
}

var isInteractiveInput = func(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && (info.Mode()&os.ModeCharDevice) != 0
}

func resolveJoinIntegrityConsent(server string, disc signon.IntegrityDisclosure, opts joinOptions, env joinEnvironment, storePath string, stdin io.Reader, stdout io.Writer, log logx.Logger) error {
	if err := disc.Validate(); err != nil {
		return fmt.Errorf("invalid server integrity disclosure: %w", err)
	}
	if env.integrityAcceptedDigest != "" {
		if strings.EqualFold(strings.TrimSpace(env.integrityAcceptedDigest), disc.Digest) {
			return nil
		}
		return errors.New("launcher integrity consent does not match the server's active disclosure digest")
	}
	interactive := !opts.passwordStdin && opts.passwordFile == "" && isInteractiveInput(stdin)
	store, err := loadIntegrityConsents(storePath)
	if err != nil {
		log.Warnf("[integrity] Ignoring unreadable consent store (%v); starting fresh.", err)
		store = newIntegrityConsentStore()
	}

	flagVal := strings.TrimSpace(opts.acceptIntegrity)
	if flagVal != "" {
		if strings.EqualFold(flagVal, "yes") {
			if !interactive {
				fmt.Fprint(stdout, formatIntegrityDisclosure(server, disc))
				return fmt.Errorf("--accept-integrity=yes is only allowed in an interactive terminal; in non-interactive mode pin the exact disclosure digest with --accept-integrity=%s", disc.Digest)
			}
			fmt.Fprint(stdout, formatIntegrityDisclosure(server, disc))
			store.accept(server, disc, time.Now().UTC())
			if err := store.save(storePath); err != nil {
				log.Warnf("[integrity] Could not save consent store: %v", err)
			}
			return nil
		}
		if !matchIntegrityDigestFlag(flagVal, disc.Digest) {
			fmt.Fprint(stdout, formatIntegrityDisclosure(server, disc))
			return fmt.Errorf("--accept-integrity %q does not match server disclosure digest %s", flagVal, disc.Digest)
		}
		store.accept(server, disc, time.Now().UTC())
		if err := store.save(storePath); err != nil {
			log.Warnf("[integrity] Could not save consent store: %v", err)
		}
		return nil
	}

	if store.hasConsent(server, disc.Digest) {
		log.Infof("[integrity] Using stored consent for %s (digest %s).", server, shortDigest(disc.Digest))
		return nil
	}

	fmt.Fprint(stdout, formatIntegrityDisclosure(server, disc))
	if !interactive {
		return fmt.Errorf("server requires explicit integrity consent; review the scope above and re-run with --accept-integrity=%s", disc.Digest)
	}
	fmt.Fprint(stdout, "\nType 'yes' to consent to these integrity checks and launch the game (anything else cancels): ")
	line, readErr := bufio.NewReader(stdin).ReadString('\n')
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return fmt.Errorf("could not read integrity consent response: %w", readErr)
	}
	if !strings.EqualFold(strings.TrimSpace(line), "yes") {
		return errors.New("integrity consent declined; game not started")
	}
	store.accept(server, disc, time.Now().UTC())
	if err := store.save(storePath); err != nil {
		log.Warnf("[integrity] Could not save consent store: %v", err)
	}
	return nil
}

func runJoin(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runJoinWithContent(args, stdin, stdout, stderr, joinEnvironment{})
}

type joinEnvironment struct {
	root                    string
	session                 *signon.Session
	tunnel                  *sshtunnel.Tunnel
	profilePrepared         bool
	consentPath             string
	integrityAcceptedDigest string
	notice                  joinNotice
	onGameLog               func(string)
}

// runJoinWithContent runs the join workflow; the player UI supplies its own workspace,
// pre-authenticated session, and already-confirmed integrity consent digest.
func runJoinWithContent(args []string, stdin io.Reader, stdout, stderr io.Writer, env joinEnvironment) int {
	opts, err := parseJoin(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "openwatch join: %v\n\n%s", err, joinUsage())
		return 2
	}
	root := env.root
	if root == "" {
		root, err = findRoot()
		if err != nil {
			fmt.Fprintf(stderr, "openwatch join: %v\n", err)
			return 1
		}
	}
	session := env.session
	p := paths.New(root)
	logDir := opts.logDir
	if logDir == "" {
		logDir = p.Logs
	}
	if logDir, err = logFolder(logDir, opts.game, p.GamePathFile); err != nil {
		fmt.Fprintf(stderr, "openwatch join: %v\n", err)
		return 1
	}
	log, err := logx.Open(stderr, filepath.Join(logDir, "openwatch-join.log"))
	if err != nil {
		fmt.Fprintf(stderr, "openwatch join: %v\n", err)
		return 1
	}
	defer log.Close()

	// Check the install before asking for the password.
	gameExe, err := launcher.FindExecutable(opts.game, p.GamePathFile)
	if err != nil {
		log.Warnf("%v", err)
		return 1
	}
	if !env.profilePrepared {
		if _, err := ensureClientProfile(gameExe, p); err != nil {
			log.Warnf("%v", err)
			return 1
		}
	}
	if err := launcher.CheckExecutable(gameExe, clientIdentity()); err != nil {
		log.Warnf("%v", err)
		return 1
	}
	env.notice.note(gameVerified)
	dll, err := clientDLLPath(opts.dll)
	if err != nil {
		log.Warnf("%v", err)
		return 1
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var contentID [32]byte
	packageID := signon.WithPackageID(contentID)
	consentServer := opts.server
	if opts.ssh != nil {
		consentServer = opts.ssh.String()
	}
	knownHosts := opts.sshKnownHosts
	if knownHosts == "" {
		var khErr error
		knownHosts, khErr = sshtunnel.DefaultKnownHostsFile()
		if khErr != nil && opts.ssh != nil {
			log.Warnf("[tunnel] Could not resolve persistent SSH known_hosts (%v); using temporary file for this run", khErr)
		}
	}
	tunnel := env.tunnel
	if opts.ssh != nil && session == nil { // before the password: the SSH client may ask for its own at the console
		if tunnel, err = sshtunnel.Start(*opts.ssh, sshtunnel.Options{KeyFile: opts.sshKey, KnownHostsFile: knownHosts, StrictHostKey: opts.sshStrictHostKey}, stderr, log); err != nil {
			log.Warnf("%v", err)
			return 1
		}
		defer tunnel.Close()
	}
	var password []byte
	if session == nil {
		password, err = readJoinPassword(opts, stdin, stdout)
		if err != nil {
			log.Warnf("%v", err)
			return 1
		}
		// Kept for the game's run: the forwarder signs in again with it (D45).
		defer clear(password)
		signCtx, signCancel := context.WithTimeout(ctx, signon.DefaultSignInTimeout)
		session, err = signIn(signCtx, opts.server, opts.account, password, packageID)
		signCancel()
		if errors.Is(err, signon.ErrSignInFailed) && !opts.passwordStdin && opts.passwordFile == "" {
			session, err = signUpAndIn(ctx, opts, password, packageID, stdin, stdout, log)
		}
	}
	if err != nil {
		if errors.Is(err, signon.ErrSignInFailed) {
			log.Warnf("The sign-in failed.")
		} else {
			log.Warnf("The server at %s could not be reached: %v", opts.server, err)
		}
		return 1
	}
	if tunnel == nil && password != nil { // the launcher's own sign-in, not a player app's: freeze check, SSH fallback
		var fell *sshtunnel.Tunnel
		session, fell, err = throughFallbackWithKnownHosts(ctx, session, knownHosts, func(addr string) (*signon.Session, error) {
			signCtx, signCancel := context.WithTimeout(ctx, signon.DefaultSignInTimeout)
			defer signCancel()
			return signIn(signCtx, addr, opts.account, password, packageID)
		}, stderr, log)
		if err != nil {
			log.Warnf("%v", err)
			return 1
		}
		if fell != nil {
			tunnel, opts.server = fell, fell.SignOn() // the resigning below signs in through it too
			defer tunnel.Close()
		}
	}
	log.Infof("Launcher account ready for %s. Waiting for the game connection.", opts.server)
	if tunnel != nil {
		if !tunnel.Alive() {
			log.Warnf("The SSH connection closed. Sign in again before starting the game.")
			return 1
		}
		if err := tunnel.Check(session.Welcome); err != nil {
			log.Warnf("%v", err)
			return 1
		}
		tunnel.Voice(session.Welcome, log)
	}
	if src := formatServerSource(session.Welcome.Source); src != "" {
		if src == officialOpenWatchSourceLabel {
			log.Infof("Server source: %s.", src)
		} else {
			log.Infof("This server offers its source at %q.", src)
		}
	}
	switch {
	case session.Welcome.ServerProtocol < signon.CurrentServerProtocol:
		log.Warnf("This server is running an older build (no version reported); some recent fixes may be unavailable.")
	case session.Welcome.ServerVersion != "" && version.Release != "":
		sv, okS := version.Parse(session.Welcome.ServerVersion)
		cv, okC := version.Parse(version.Release)
		if okS && okC && (sv[0] < cv[0] || (sv[0] == cv[0] && sv[1] < cv[1])) {
			log.Warnf("This server is running %s (older than launcher %s).", session.Welcome.ServerVersion, version.Release)
		} else {
			log.Infof("Connected server version: %s (%s).", session.Welcome.ServerVersion, session.Welcome.ServerCommit)
		}
	case session.Welcome.ServerVersion != "":
		log.Infof("Connected server version: %s (%s).", session.Welcome.ServerVersion, session.Welcome.ServerCommit)
	}

	if session.Welcome.RequiresIntegrityConsent() {
		consentPath := env.consentPath
		if consentPath == "" {
			consentPath = integrityConsentPath(p.Local)
		}
		if err := resolveJoinIntegrityConsent(consentServer, *session.Welcome.Integrity, opts, env, consentPath, stdin, stdout, log); err != nil {
			log.Warnf("[integrity] %v", err)
			return 1
		}
	} else {
		log.Warnf("[integrity] Warning: this server does not have integrity checks turned on; other players are not checked for cheats or modified game clients.")
	}

	var cleanPolicyHash string
	var cleanInstallOK bool
	if session.Welcome.Policy > 0 {
		log.Infof("[policy] Fetching server clean-install policy...")
		rawPolicy, err := fetchCleanPolicy(ctx, session.Policy, log)
		if err != nil {
			log.Warnf("[policy] Could not fetch clean-install policy: %v", err)
			return 1
		}
		cleanPolicyHash = cleanpolicy.PolicySHA256(rawPolicy)
		var pol cleanpolicy.Policy
		if err := json.Unmarshal(rawPolicy, &pol); err != nil {
			log.Warnf("[policy] Invalid clean-install policy: %v", err)
			return 1
		}
		if err := pol.Check(); err != nil {
			log.Warnf("[policy] Invalid clean-install policy: %v", err)
			return 1
		}
		gameRoot, err := casc.GameRoot(gameExe)
		if err != nil {
			log.Warnf("[policy] Could not determine game install root: %v", err)
			return 1
		}
		cachePath := filepath.Join(p.Local, "cleanpolicy_cache.json")
		cache, err := cleanpolicy.LoadCache(cachePath)
		if err != nil {
			log.Warnf("[policy] Ignoring unreadable cleanpolicy cache (%v); rebuilding.", err)
			cache = nil
		}
		log.Infof("[policy] Verifying local game install against server policy (build %s)...", pol.Build)
		verifyErr := cleanpolicy.VerifyCached(gameRoot, pol, cache)
		if cache != nil {
			if saveErr := cache.Save(cachePath); saveErr != nil {
				log.Warnf("[policy] Could not save cleanpolicy cache: %v", saveErr)
			}
		}
		if verifyErr != nil {
			if session.Welcome.Integrity != nil && strings.EqualFold(session.Welcome.Integrity.Mode, "log") {
				log.Warnf("[policy] Clean-install check reported differences (log mode): %v", verifyErr)
				cleanInstallOK = false
			} else {
				log.Warnf("[policy] Clean-install check failed: %v", verifyErr)
				return 1
			}
		} else {
			cleanInstallOK = true
			log.Infof("[policy] Local game installation verified clean.")
		}
	}

	var sentConsent *signon.IntegrityConsent
	if session.Welcome.RequiresIntegrityConsent() {
		ownDLLSHA256, err := ReadFileSHA256(dll)
		if err != nil {
			log.Warnf("[integrity] Could not compute SHA-256 of %s: %v", dll, err)
			return 1
		}
		consent := signon.IntegrityConsent{
			Digest:          session.Welcome.Integrity.Digest,
			CleanPolicyHash: cleanPolicyHash,
			CleanInstallOK:  cleanInstallOK,
			LauncherCommit:  version.Commit,
			OwnDLLSHA256:    ownDLLSHA256,
		}
		consentCtx, consentCancel := context.WithTimeout(ctx, signon.DefaultSignInTimeout)
		err = session.SendIntegrityConsent(consentCtx, consent)
		consentCancel()
		if err != nil {
			log.Warnf("[integrity] Server refused integrity consent: %v", err)
			return 1
		}
		sentConsent = &consent
		log.Infof("[integrity] Sent signed integrity consent (digest %s).", shortDigest(consent.Digest))
	}

	logPath := filepath.Join(logDir, dllLogName(opts.instance, time.Now()))
	cfg, err := opts.joinConfig(gameExe, dll, logPath, launcher.UserLocale(), session.Welcome, session.Reached())
	if err != nil {
		log.Warnf("%v", err)
		return 1
	}
	cfg.Request.UDPBind, err = joinRoute(session.Welcome.Game)
	if err != nil {
		log.Warnf("%v", err)
		return 1
	}
	var route *routePick
	if tunnel == nil && !opts.noRoute { // through SSH the game already goes to a bridge of its own
		if route = pickRoute(ctx, session, log, env.notice); route != nil {
			env.notice.note(routeSelected)
			cfg.Request.UDPBind = netip.Addr{} // the game sends to loopback
			if gameAP, err := netip.ParseAddrPort(session.Welcome.Game); err == nil {
				removeAllow(&cfg.Request.Allow, gameAP.Addr().Unmap(), int(gameAP.Port()))
				cfg.Request.Deny = append(cfg.Request.Deny, launcher.Deny{
					Addr:  gameAP.Addr().Unmap(),
					Port:  int(gameAP.Port()),
					Proto: launcher.ProtoUDP,
				})
			}
			cfg.Request.Allow = append(cfg.Request.Allow, launcher.Allow{Addr: netip.MustParseAddr(signon.LoopbackGameHost),
				Port: gameroute.LocalPort(route.local)})
			bridged := make(chan struct{})
			go func() {
				defer close(bridged)
				tasks.Contain(log, "the game's route", func() { gameroute.Bridge(ctx, route.local, route.routes, route.server, routeSockets, log) })
				if ctx.Err() == nil { // the session names loopback: with no bridge every match would wait on a dead route
					log.Warnf("[route] The game's route ended early: the launcher stops serving the game; close it and join again.")
					cancel()
					route.local.Close() // a bridge that panicked closed none of its sockets
					for _, c := range route.routes {
						c.Close()
					}
				}
			}()
			defer func() { cancel(); <-bridged }()
		} else {
			env.notice.note(routeDirect)
		}
	}
	var voicePol lobbyVoicePolicy
	if cfg.Request, voicePol, err = withVoicePolicy(cfg.Request, p.Voice, &voiceJoin{lobby: session.Welcome.Lobby, reached: session.Reached(), welcome: session.Welcome.Voice}, log); err != nil {
		log.Warnf("%v", err)
		return 1
	}
	var replayTunnelPort int
	if tunnel != nil {
		replayTunnelPort = tunnel.ReplayPort()
	}
	var approvedReplay string
	cfg.Request, approvedReplay = withReplayPolicy(cfg.Request, session.Welcome.Replay, session.Reached(), replayTunnelPort, log)
	var game ownGame
	cfg.BeforeRun = func(pid int) error {
		game.pid.Store(int64(pid))
		return nil
	}

	var allowedGameEndpoints []netip.AddrPort
	if route != nil {
		allowedGameEndpoints = append(allowedGameEndpoints, netip.AddrPortFrom(netip.MustParseAddr(signon.LoopbackGameHost), uint16(gameroute.LocalPort(route.local))))
	} else if gameAP, gErr := netip.ParseAddrPort(session.Welcome.Game); gErr == nil {
		allowedGameEndpoints = append(allowedGameEndpoints, netip.AddrPortFrom(gameAP.Addr().Unmap(), gameAP.Port()))
	}
	lobbyPol := lobbyProxyPolicy{
		UpstreamLobby:        session.Welcome.Lobby,
		AllowedGameEndpoints: allowedGameEndpoints,
		ReplayRoot:           approvedReplay,
		Voice:                voicePol,
	}
	if sentConsent != nil && session.Welcome.Integrity != nil {
		lobbyPol.IntegrityConsented = true
		lobbyPol.IntegrityScope = session.Welcome.Integrity.Scope
	}
	lp, err := startLobbyProxy(ctx, game.admit, lobbyPol, log)
	if err != nil {
		log.Warnf("%v", err)
		return 1
	}
	defer lp.Close()
	// Cut off direct game -> remote lobby TCP: Overwatch.exe may connect only to the local filtering proxy.
	// Always emit an explicit TCP deny rule in openwatch.dll so neither server-supplied voice ranges/CIDRs nor
	// shared-port UDP game traffic can reopen direct TCP access to Welcome.Lobby.
	if lobbyAP, lErr := netip.ParseAddrPort(session.Welcome.Lobby); lErr == nil {
		lobbyNorm := netip.AddrPortFrom(lobbyAP.Addr().Unmap(), lobbyAP.Port())
		sharedWithGame := false
		if route == nil {
			if gameAP, gErr := netip.ParseAddrPort(session.Welcome.Game); gErr == nil {
				sharedWithGame = netip.AddrPortFrom(gameAP.Addr().Unmap(), gameAP.Port()) == lobbyNorm
			}
		}
		if !sharedWithGame {
			removeAllow(&cfg.Request.Allow, lobbyNorm.Addr(), int(lobbyNorm.Port()))
		}
		cfg.Request.Deny = append(cfg.Request.Deny, launcher.Deny{
			Addr:  lobbyNorm.Addr(),
			Port:  int(lobbyNorm.Port()),
			Proto: launcher.ProtoTCP,
		})
	}
	cfg.Request.Allow = append(cfg.Request.Allow, launcher.Allow{Addr: netip.MustParseAddr(signon.Loopback), Port: lp.Port()})
	log.Infof("[lobby-filter] Local Lobby JAM filtering proxy listening on %s -> %s", lp.Addr(), session.Welcome.Lobby)

	listen := func(port int) (net.Listener, error) {
		return net.Listen("tcp4", net.JoinHostPort(signon.Loopback, strconv.Itoa(port)))
	}
	stallListener, err := listen(opts.bnetPort)
	if err != nil {
		log.Warnf("The login service port TCP %d: %v", opts.bnetPort, err)
		return 1
	}
	relayListener, err := listen(opts.relayPort)
	if err != nil {
		stallListener.Close()
		log.Warnf("The relay's port TCP %d: %v", opts.relayPort, err)
		return 1
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		tasks.Contain(log, "the login service stall", func() {
			_ = stall.Serve(ctx, stallListener, stall.Config{Admit: game.admit, OnHold: func(open bool) {
				if open {
					env.notice.note(localDial)
				} else {
					env.notice.note(localClosed)
				}
			}, Log: log})
		})
	}()
	go func() {
		defer wg.Done()
		tasks.Contain(log, "the relay's forwarder", func() {
			var ch channels = joinContentChannels{session, contentID}
			if password != nil {
				ch = newResigning(session, func(ctx context.Context) (*signon.Session, error) {
					signCtx, signCancel := context.WithTimeout(ctx, signon.DefaultSignInTimeout)
					defer signCancel()
					fresh, err := signIn(signCtx, opts.server, opts.account, password, packageID)
					if err == nil && fresh.Welcome.RequiresIntegrityConsent() {
						if vErr := fresh.Welcome.Integrity.Validate(); vErr != nil {
							return nil, fmt.Errorf("invalid server integrity disclosure: %w", vErr)
						}
						if sentConsent == nil || fresh.Welcome.Integrity.Digest != sentConsent.Digest {
							return nil, errors.New("server integrity policy changed; close the game and join again to review")
						}
						if err = fresh.SendIntegrityConsent(signCtx, *sentConsent); err != nil {
							return nil, fmt.Errorf("the new sign-in refused integrity consent: %w", err)
						}
					}
					if err == nil && route != nil { // the new session's matches name loopback too: the game's sockets are on loopback
						if err = loopbackGame(signCtx, func(ctx context.Context) error { return fresh.LoopbackGame(ctx, route.report) }); err != nil {
							if errors.Is(err, signon.ErrNoLoopbackGame) { // every sign-in after would be refused too
								log.Warnf("[route] The server refused the route to a new sign-in: the launcher stops serving the game; close it and join again.")
								cancel()
							}
							return nil, fmt.Errorf("the new sign-in's matches would not go through the route: %w", err)
						}
					}
					return fresh, err
				}, log)
			}
			forward(ctx, relayListener, game.admit, ch, lp, log, env.notice)
		})
	}()
	defer func() {
		cancel()
		wg.Wait()
	}()

	env.notice.note(startingGame)
	started, err := launchGame(cfg, log)
	if err != nil {
		log.Warnf("%v", err)
		return 1
	}
	if env.onGameLog != nil {
		env.onGameLog(logPath)
	}
	env.notice.note(gameStarted)
	if opts.game != "" {
		if err := launcher.Remember(p.GamePathFile, gameExe); err != nil {
			log.Warnf("The game's path could not be remembered: %v", err)
		}
	}
	fmt.Fprintf(stdout, "game %d: process %d, DLL log %s\n", opts.instance, started.PID, logPath)
	return waitForGame(started, log, env.notice)
}

var (
	cleanPolicyWaitTimeout   = 3 * time.Minute
	cleanPolicyRetryInterval = 2 * time.Second
	cleanPolicyProgressEvery = 15 * time.Second
)

// fetchCleanPolicy requests the server's clean-install policy, waiting and retrying while the server is still
// hashing its game installation at startup (signon.ErrPolicyPending, or a socket read timeout from an older server).
func fetchCleanPolicy(ctx context.Context, fetch func(context.Context) ([]byte, error), log logx.Logger) ([]byte, error) {
	waitCtx, cancel := context.WithTimeout(ctx, cleanPolicyWaitTimeout)
	defer cancel()

	waiting := false
	var lastLog time.Time
	for {
		raw, err := fetch(waitCtx)
		if err == nil {
			return raw, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		retryable := errors.Is(err, signon.ErrPolicyPending) || isPolicyTimeoutErr(waitCtx, err)
		if !retryable {
			if waitCtx.Err() != nil && waiting {
				return nil, fmt.Errorf("timed out waiting for server to prepare clean-install policy: %w", err)
			}
			return nil, err
		}
		if waitCtx.Err() != nil {
			return nil, fmt.Errorf("timed out waiting for server to prepare clean-install policy: %w", err)
		}
		now := time.Now()
		if !waiting {
			log.Infof("[policy] Server is still hashing the game installation for its clean-install policy; waiting...")
			waiting = true
			lastLog = now
		} else if now.Sub(lastLog) >= cleanPolicyProgressEvery {
			log.Infof("[policy] Still waiting for server clean-install policy...")
			lastLog = now
		}
		timer := time.NewTimer(cleanPolicyRetryInterval)
		select {
		case <-timer.C:
		case <-waitCtx.Done():
			timer.Stop()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("timed out waiting for server to prepare clean-install policy: %w", err)
		}
	}
}

const (
	officialOpenWatchSourceLabel = "Official OpenWatch"
	sourceLabelSalt              = "openwatch-source-label-v1:"
)

// internalSourceHostHashes holds salted SHA-256 prefixes of internal development repository hosts so the launcher
// displays them as "Official OpenWatch" without exposing private hostnames in source or binaries.
var internalSourceHostHashes = map[string]struct{}{
	"f43103f022160907e92f8ca2ec63fb7d": {},
	"d4aad412b38c9c63493a22553b501148": {},
}

func sourceHostHash(host string) string {
	sum := sha256.Sum256([]byte(sourceLabelSalt + strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))))
	return hex.EncodeToString(sum[:16])
}

func formatServerSource(raw string) string {
	return formatServerSourceWith(raw, internalSourceHostHashes)
}

func formatServerSourceWith(raw string, hidden map[string]struct{}) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return trimmed
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	for host != "" {
		if _, ok := hidden[sourceHostHash(host)]; ok {
			return officialOpenWatchSourceLabel
		}
		_, rest, ok := strings.Cut(host, ".")
		if !ok {
			break
		}
		host = rest
	}
	return trimmed
}

func isPolicyTimeoutErr(waitCtx context.Context, err error) bool {
	if err == nil || waitCtx.Err() != nil {
		return false
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
