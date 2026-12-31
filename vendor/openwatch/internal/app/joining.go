// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"hash/fnv"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"openwatch/internal/accounts"
	"openwatch/internal/bnet/protocol"
	"openwatch/internal/bnet/rpc"
	"openwatch/internal/casc"
	"openwatch/internal/cleanpolicy"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/logx"
	"openwatch/internal/passwords"
	"openwatch/internal/signon"
	"openwatch/internal/srp"
	"openwatch/internal/tasks"
	"openwatch/internal/voice"
	"openwatch/internal/voiceserver"
)

// banList is what refuseBanned needs of the password records.
type banList interface {
	SanctionAnySpelling(name string, now time.Time) (passwords.Sanction, bool)
}

// refuseBanned refuses the login of an account banned or suspended under any spelling of its name, whatever
// signed it in. The client is shown the login screen of a banned or a suspended account (rpc.Refusal).
func refuseBanned(identify func(rpc.Peer) (string, error), bans banList) func(rpc.Peer) (string, error) {
	return func(p rpc.Peer) (string, error) {
		account, err := identify(p)
		if err != nil {
			return account, err
		}
		if sanction, held := bans.SanctionAnySpelling(account, time.Now()); held {
			code := uint32(protocol.ErrorAccountSuspended)
			if sanction.Banned {
				code = protocol.ErrorAccountBanned
			}
			return "", &rpc.Refusal{Code: code, Reason: fmt.Sprintf("the account %q is %s", account, sanctionText(sanction))}
		}
		return account, nil
	}
}

// refuseTestBanned refuses the next sign-in of an account that account.testban named, as a ban does, and lets
// the ones after it in.
func (s *Server) refuseTestBanned(identify func(rpc.Peer) (string, error)) func(rpc.Peer) (string, error) {
	return func(p rpc.Peer) (string, error) {
		account, err := identify(p)
		if err != nil {
			return account, err
		}
		if _, held := s.testBans.LoadAndDelete(accounts.ID(account)); held {
			return "", &rpc.Refusal{Code: protocol.ErrorAccountBanned, Reason: fmt.Sprintf("the account %q is banned for this one sign-in, as a test", account)}
		}
		return account, nil
	}
}

// sanctionText says what keeps an account from playing: "banned" or "suspended until 2026-11-27 18:00 UTC".
func sanctionText(s passwords.Sanction) string {
	if s.Banned {
		return "banned"
	}
	return "suspended until " + s.Until.UTC().Format("2006-01-02 15:04 MST")
}

// SignUpSwitch is the sign-up code a joining launcher proves to make its own account (signon.SignUps). Unset, sign-ups
// are closed and only the host's account commands make accounts.
const SignUpSwitch = "OW174_SIGNUP_CODE"

// RelaySwitch names the relays the operator trusts (signon.Config.Relays): the IP addresses a tunnel brings remote players
// in from. Their sign-ins are limited per account, not per source.
const RelaySwitch = "OW174_SIGNON_RELAYS"

// GameRelaySwitch names the hosts the games of remote players are spread over: IPv4 addresses, separated by commas or
// spaces, and "dialed" for the host the player signed in at. A host named twice gets twice the players. Only the game's
// datagrams move there: one relay's internet limit then does not hold every match (#709).
const GameRelaySwitch = "OW174_GAME_RELAYS"

// sharedRange is RFC 6598's, which Tailscale gives its machines: a network of its own, as a private one is.
var sharedRange = netip.MustParsePrefix("100.64.0.0/10")

// gameHost is the host of account's game datagrams: one of relays (GameRelaySwitch) by the account's name, so that it
// stays the same at each sign-in, or dialed. A game that dialed this PC or its own network keeps the host it dialed: it
// is on no relay's route, or in an SSH tunnel that carries loopback only. An address in relays that no player can send to is left out.
func gameHost(relays, account, dialed string) string {
	if at, err := netip.ParseAddr(dialed); err != nil || at.IsLoopback() || at.IsPrivate() || sharedRange.Contains(at) {
		return dialed
	}
	var hosts []string
	for _, field := range strings.FieldsFunc(relays, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		if field == "dialed" {
			hosts = append(hosts, dialed)
		} else if at, err := netip.ParseAddr(field); err == nil && at.Is4() && at.IsGlobalUnicast() {
			hosts = append(hosts, field)
		}
	}
	if len(hosts) == 0 {
		return dialed
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(account)))
	return hosts[h.Sum32()%uint32(len(hosts))]
}

// signUps makes the accounts joining launchers sign up for, as account.set does with a verifier made on the player's PC.
type signUps struct {
	srv *Server
	mu  sync.Mutex // two sign-ups of one name take turns
}

func (u *signUps) Code() string { return u.srv.switches.Lookup(SignUpSwitch) }

func (u *signUps) Create(name string, v srp.Verifier) error {
	if err := accounts.ValidName(name); err != nil {
		return err
	}
	if strings.TrimSpace(name) != name {
		return errors.New("the name has spaces before or after it")
	}
	// Validate the SRP verifier (1 < V < N-1, salt length, and iteration bounds) before acquiring state,
	// writing an audit record, or creating a profile on disk.
	if _, _, err := srp.NewServer(rand.Reader, name, v); err != nil {
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	sec := u.srv.security
	if len(sec.passwords.Spellings(name)) > 0 {
		return signon.ErrNameTaken // a banned name too: its record keeps the ban
	}
	saved := slices.ContainsFunc(u.srv.lobby.Accounts.AllSaved(), func(old string) bool { return accounts.SameName(old, name) })
	if !saved && handlers.BadName(u.srv.lobby, name) { // a profile kept without its password can be given one again
		return signon.ErrNameNotAllowed
	}
	if err := u.srv.lobby.Accounts.NewAccountName(name); err != nil {
		return err
	}
	if err := sec.record("signup", "account.signup", map[string]string{"name": name}); err != nil {
		return err
	}
	err := func() error {
		u.srv.lobby.LockState()
		defer u.srv.lobby.UnlockState()
		_, err := u.srv.lobby.Accounts.Get(name)
		return err
	}()
	if err != nil {
		return err
	}
	return sec.passwords.SetVerifier(name, v)
}

// policyWaitTimeout is how long a single sign-on policy request waits for background hashing before replying
// signon.ErrPolicyPending so the connection stays well inside signon's channel deadline.
var policyWaitTimeout = 2 * time.Second

// policyOf is the signon policy of a source; nil, so the welcome offers none, when the source has neither an operator's
// file nor an install.
func policyOf(ctx context.Context, src *cleanpolicy.Source) func(string) ([]byte, error) {
	if !src.Available() {
		return nil
	}
	return func(string) ([]byte, error) {
		waitCtx, cancel := context.WithTimeout(ctx, policyWaitTimeout)
		defer cancel()
		raw, err := src.WaitBytes(waitCtx)
		if errors.Is(err, cleanpolicy.ErrPolicyPending) {
			return nil, signon.ErrPolicyPending
		}
		return raw, err
	}
}

// newPolicySource is the clean-install policy of the server's local folder's operator file, else of its game install.
func newPolicySource(localDir, game string) *cleanpolicy.Source {
	root := ""
	if game != "" {
		if r, err := casc.GameRoot(game); err == nil {
			root = r
		}
	}
	return cleanpolicy.NewSource(filepath.Join(localDir, cleanpolicy.FileName), root)
}

// startPolicy logs which clean-install policy is in force and starts making it in the background (hashing the install
// takes tens of seconds), so the first launcher to sign in does not wait; when it is ready its counts are logged, and
// an operator's file that fails to read or validate is a loud line, as launchers then get no policy.
func startPolicy(log logx.Logger, src *cleanpolicy.Source) {
	switch src.Origin() {
	case cleanpolicy.FromNone:
		log.Infof("[serve] Clean-install check: off: no operator's file and no game install, launchers skip the check")
		return
	case cleanpolicy.FromOperator:
		log.Infof("[serve] Clean-install check: the operator's file %s", src.OperatorFile())
	case cleanpolicy.FromInstall:
		build, err := casc.BuildVersion(src.Install())
		if err != nil {
			build = "unknown"
		}
		log.Infof("[serve] Clean-install check: made from the game install (build %s), hashing it in the background", build)
	}
	src.Start(func(p cleanpolicy.Policy, err error) {
		if err != nil {
			if src.Origin() == cleanpolicy.FromOperator {
				log.Warnf("[serve] Clean-install check: the operator's file %s cannot be used, launchers get NO policy (no check): %v", src.OperatorFile(), err)
			} else {
				log.Warnf("[serve] Clean-install check: the policy could not be made from the game install, launchers get NO policy (no check): %v", err)
			}
			return
		}
		hashed := 0
		if p.Data == cleanpolicy.DataHash {
			hashed = len(p.DataFiles)
		}
		log.Infof("[serve] Clean-install check ready: %d code, %d data by hash (%d by size only), %d optional, build %s",
			len(p.Code)+len(p.Files), hashed, len(p.DataFiles)-hashed, len(p.Optional), p.Build)
	})
}

// run starts a part of the server that ends with the server's context; supervise waits for it. A panic in the part is
// logged and ends the part, with the panic as its error, while the rest of the server goes on.
func (s *Server) run(name string, serve func() error) {
	done := make(chan error, 1)
	s.parts = append(s.parts, done)
	go func() { done <- tasks.Run(s.log, name, serve) }()
}

// joinedMaxConns bounds the login RPC of joined games: every channel the sign-in opens reaches the queue, a game
// holds one stream at a time (D32, D33), and the sign-in, at its defaults, holds at most this many channels open. The
// RPC's own default (rpc.DefaultMaxConns, 32) hung up on the 33rd game online.
const joinedMaxConns = signon.DefaultMaxSessions * signon.DefaultChannelsPerSession

// startJoining starts the password sign-in on l and the login RPC that serves the games that sign in through it:
// each of a joined game's login streams arrives as a sealed channel of its sign-in, and its account is the one
// the password proved.
func (s *Server) startJoining(ctx context.Context, l net.Listener) error {
	channels := newChannelListener(l.Addr())
	lobbyPort := int(s.lobbyAddr.Port())
	gamePort := int(s.gameAddr.Port())
	joined, err := rpc.New(rpc.Config{
		LobbyPort: lobbyPort,
		JoinHost: func(p rpc.Peer) string {
			if c, ok := p.Conn.(*handedChannel); ok {
				return c.JoinHost()
			}
			return Loopback
		},
		Store:    s.store,
		Identify: refuseBanned(s.refuseTestBanned(channelAccount), s.security.passwords),
		Patched:  s.channelPatched,
		Profile:  profile(s.lobby),
		Log:      s.log,
		Queue:    s.logins,
		MaxConns: joinedMaxConns,
	})
	if err != nil {
		return err
	}
	sign, err := signon.NewServer(signon.Config{
		Records: s.security.passwords,
		Welcome: func(account, joinHost string) signon.Welcome {
			return s.relayedWelcome(account, joinHost, lobbyPort, gamePort)
		},
		Channel:    func(_ string, ch *signon.Channel) { channels.hand(ch) },
		LobbyPort:  s.lobbyAddr.Port(),
		Fallback:   signon.Fallback{Address: s.cfg.SSHFallback, Key: s.cfg.sshFallbackKey},
		SignUps:    &signUps{srv: s},
		Policy:     policyOf(ctx, s.policy),
		Relays:     func() string { return s.switches.Lookup(RelaySwitch) },
		Banned:     s.security.passwords.Banned,
		BarredPath: s.barredPath,
		Log:        s.log,
	})
	if err != nil {
		return err
	}
	s.joined, s.signon, s.signOnAddr = joined, sign, addrOf(l)
	s.lobby.ReachHost = sign.JoinHost
	s.lobby.GameHost = sign.GameHost
	s.run("the login RPC of joined games", func() error { return joined.Serve(ctx, channels) })
	if s.signOnKept != "" {
		if n, err := sign.Restore(s.signOnKept); err != nil {
			s.log.Warnf("[signon] The sessions kept at the last stop could not be taken (%v): games that joined before sign in from their launchers again", err)
		} else if n > 0 {
			s.log.Infof("[signon] Took %d sign-in sessions kept at the last stop: their games sign in again from their login screens", n)
		}
	}
	s.run("the password sign-in", func() error {
		err := sign.Serve(ctx, l)
		if s.signOnKept != "" {
			if n, keepErr := sign.Keep(s.signOnKept); keepErr != nil {
				s.log.Warnf("[signon] The live sessions could not be kept for the next start: %v", keepErr)
			} else if n > 0 {
				s.log.Infof("[signon] Kept %d live sign-in sessions for the next start", n)
			}
		}
		return err
	})
	return nil
}

// barAddresses bars the addresses of a banned account's sign-ins and returns how many are new; without the password sign-in there
// are none.
func (s *Server) barAddresses(name string) (int, error) {
	if s.signon == nil {
		return 0, nil
	}
	return s.signon.Bar(name)
}

// unbarAddresses lifts what account.ban-ip and account.ban-address barred for the account.
func (s *Server) unbarAddresses(name string) error {
	if s.signon == nil {
		return nil
	}
	_, err := s.signon.Unbar(name)
	return err
}

// relayedWelcome is joinWelcome with the game server at the relay of account's games (gameHost).
func (s *Server) relayedWelcome(account, joinHost string, lobbyPort, gamePort int) signon.Welcome {
	w := s.joinWelcome(joinHost, lobbyPort, gamePort)
	if joinHost != "" {
		w.Game = net.JoinHostPort(gameHost(s.switches.Lookup(GameRelaySwitch), account, joinHost), strconv.Itoa(gamePort))
	}
	return w
}

// joinWelcome is the welcome of a game that joins through joinHost: the lobby and game server on that host, the source,
// the voice settings (a built-in voice server without public_host on that host too), and the replay root.
func (s *Server) joinWelcome(joinHost string, lobbyPort, gamePort int) signon.Welcome {
	host := joinHost
	if host == "" {
		host = Loopback
	}
	w := signon.Welcome{
		Lobby:  net.JoinHostPort(host, strconv.Itoa(lobbyPort)),
		Game:   net.JoinHostPort(host, strconv.Itoa(gamePort)),
		Source: s.cfg.SourceURL,
		Voice:  s.voiceWelcome,
	}
	if v := s.voiceWelcome; v != nil && v.Provider == voice.ProviderBuiltin && v.Host == "" {
		dialed := *v // a built-in server without public_host is reached at the host the game dialed, as the lobby
		dialed.Host = Loopback
		if voiceserver.Dialable(host) { // as the API base and the prelogin: an IPv4 address, else loopback
			dialed.Host = host
		}
		w.Voice = &dialed
	}
	if s.replayPort != 0 {
		w.Replay = replayRoot(s.cfg, host, s.replayPort)
	}
	w.VoiceTunnel = s.voiceTunnel && w.Voice != nil
	if _, err := w.Bytes(); err != nil && w.Voice != nil {
		s.log.Warnf("[voice] The voice settings do not fit the welcome (%v): games that join get no voice from it", err)
		w.Voice, w.VoiceTunnel = nil, false
	}
	return w
}
