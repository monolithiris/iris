// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"openwatch/internal/lobby/handlers"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/addons"
	"openwatch/internal/admin"
	"openwatch/internal/bnet"
	"openwatch/internal/bnet/rpc"
	"openwatch/internal/bnet/stall"
	"openwatch/internal/cleanpolicy"
	"openwatch/internal/dgramtcp"
	"openwatch/internal/game/aimstat"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/correction"
	"openwatch/internal/game/match"
	"openwatch/internal/game/server"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/logx"
	"openwatch/internal/paths"
	"openwatch/internal/signin"
	"openwatch/internal/signon"
	"openwatch/internal/switches"
	"openwatch/internal/tasks"
	"openwatch/internal/telemetry"
	"openwatch/internal/voiceserver"
)

// buildGrace is how long a stop waits for a collision build from the install that is under way.
const buildGrace = 30 * time.Second

// Server is the running server: the login service, the lobby and the game server.
type Server struct {
	cfg     Config
	log     logx.Logger
	started time.Time
	logFile string // the log that log.tail reads

	store       *signin.Store
	games       Games
	lobby       *lobby.Server
	mm          *matchmaker.Matchmaker
	game        *server.Server
	switches    *switches.Set
	kept        *keeper // the operator's choices (kept.go)
	library     *collision.Library
	deps        *match.Deps // the match data, which the acts on maps read too
	cut         cutParts    // the map that map.collision was last asked for, kept for the pages that follow
	install     *install    // installReader makes it
	installOnce sync.Once
	// installRecords are the season cards whose records were read from the install (adminseason.go), under the lobby's
	// state lock.
	installRecords map[uint64]bool
	emulator       *bnet.Emulator

	stallAddr, rpcAddr, lobbyAddr, gameAddr, signOnAddr netip.AddrPort
	replayPort                                          int

	security            *security
	testBans            sync.Map                    // the ids of the accounts account.testban bans for their next sign-in
	levelling           atomic.Bool                 // the level.all act works in the background
	aim                 *aimstat.Book               // the players' summed aim statistics (suspects.go)
	reports             *telemetry.Log              // what the clients report about themselves
	ingestLog           *telemetry.Log              // optional daily telemetry ingest log (--ingest-save)
	integrityDir        string                      // private daily folder for sanitized integrity reports
	integrityDisclosure *signon.IntegrityDisclosure // active signon disclosure when integrity checks are enabled
	signon              *signon.Server              // the password sign-in of games that join
	signOnKept          string                      // signon.Server.Keep's file
	barredPath          string                      // signon.Config.BarredPath
	policy              *cleanpolicy.Source         // the clean-install policy signed-in launchers are sent
	joined              *rpc.Server                 // the login RPC of games that join, over the sign-in's channels
	logins              *rpc.Queue                  // the login queue of both login RPCs
	admin               *admin.Server
	addons              *addons.Launcher    // the optional add-ons, which run as programs of their own
	parts               []<-chan error      // the parts that stop with the server's context
	voice               *voiceserver.Server // the built-in voice server, nil without one; it stops with the lobby
	// voiceRooms takes the lobby's players out of the built-in server's rooms (lobby.VoiceRooms), nil without it.
	voiceRooms *voiceRooms
	// voiceWelcome is what the welcome tells a joining game of the voice settings, nil without them.
	voiceWelcome *signon.VoiceWelcome
	// voiceTunnel is set when the game-over-TCP port takes the built-in voice server's calls too (signon.Welcome.VoiceTunnel).
	voiceTunnel bool

	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

// Serve runs the server until ctx ends or a part of it fails, and returns once everything has stopped.
func Serve(ctx context.Context, cfg Config, p paths.Paths, log logx.Logger) error {
	s, err := Start(ctx, cfg, p, log)
	if err != nil {
		return err
	}
	return s.Wait()
}

// Start starts the server and returns once all of its ports listen. It runs until ctx ends or a part of it fails;
// Wait returns once everything has stopped.
func Start(ctx context.Context, cfg Config, p paths.Paths, log logx.Logger) (*Server, error) {
	cfg, err := Resolve(cfg, p)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	var undo []func()
	fail := func(err error) (*Server, error) {
		cancel()
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
		return nil, err
	}
	listen := func(name, host string, port int) (net.Listener, error) {
		l, err := net.Listen("tcp4", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			return nil, fmt.Errorf("the %s port TCP %d: %w", name, port, err)
		}
		undo = append(undo, func() { l.Close() })
		return l, nil
	}
	stallListener, err := listen("login", Loopback, cfg.StallPort)
	if err != nil {
		return fail(err)
	}
	rpcListener, err := listen("login RPC", Loopback, cfg.RPCPort)
	if err != nil {
		return fail(err)
	}
	lobbyListener, err := listen("lobby", cfg.Bind, cfg.LobbyPort)
	if err != nil {
		return fail(err)
	}
	signOnListener, err := listen("password sign-in", cfg.Bind, cfg.SignOnPort)
	if err != nil {
		return fail(err)
	}
	var tunnelListener net.Listener
	if cfg.Hosting && cfg.GameTCPPort != 0 {
		bind := gameTCPBind(cfg)
		if bind == "0.0.0.0" {
			log.Warnf("[app] Game-over-TCP port %d is bound to 0.0.0.0 for remote SSH fallback; firewall TCP %d to your SSH relay or set --game-tcp-bind", cfg.GameTCPPort, cfg.GameTCPPort)
		}
		if tunnelListener, err = listen("game over TCP", bind, cfg.GameTCPPort); err != nil {
			return fail(err)
		}
	}
	adminListener, err := listen("admin", Loopback, 0)
	if err != nil {
		return fail(err)
	}
	var replayListener net.Listener
	if !cfg.NoReplays {
		if replayListener, err = listen("replay", cfg.Bind, cfg.ReplayPort); err != nil {
			return fail(err)
		}
	}
	ingestListener, err := listen("telemetry", cfg.IngestBind, cfg.IngestPort)
	if err != nil {
		return fail(err)
	}
	sec, err := openSecurity(p, log)
	if err != nil {
		return fail(err)
	}
	undo = append(undo, sec.close)
	reports, err := telemetry.Open(filepath.Join(filepath.Dir(p.LogFile), "telemetry.jsonl"))
	if err != nil {
		return fail(fmt.Errorf("the telemetry file: %w", err))
	}
	undo = append(undo, reports.Close)
	ingestLog, err := openIngestLog(filepath.Dir(p.LogFile), cfg.IngestSave)
	if err != nil {
		return fail(fmt.Errorf("the telemetry ingest log: %w", err))
	}
	undo = append(undo, ingestLog.Close)
	var integrityLog *telemetry.Log
	if cfg.IntegrityMode != "" && cfg.IntegrityMode != lobby.IntegrityOff {
		integrityLog, err = openIntegrity(p, log)
		if err != nil {
			return fail(fmt.Errorf("the integrity reports: %w", err))
		}
		undo = append(undo, integrityLog.Close)
	}
	playerReports, err := telemetry.OpenKept(filepath.Join(filepath.Dir(p.LogFile), "moderation"), "player-reports",
		telemetry.Kept{MaxAge: 30 * 24 * time.Hour, MaxBytes: 16 << 20}, time.Now)
	if err != nil {
		return fail(fmt.Errorf("the player reports: %w", err))
	}
	undo = append(undo, playerReports.Close)
	aim := openAimBook(filepath.Join(filepath.Dir(p.LogFile), "moderation", "aim.json"), log)

	if cfg.Game != "" {
		if err := keepGame(p.GamePathFile, cfg.Game); err != nil {
			return fail(fmt.Errorf("keeping the game's path: %w", err))
		}
	}
	s := &Server{cfg: cfg, log: log, started: time.Now(), logFile: p.LogFile, store: signin.New(signin.Config{}), games: gamesOf(cfg), cancel: cancel,
		done: make(chan struct{}), security: sec, signOnKept: p.SignOnSessions, barredPath: p.BarredAddresses, reports: reports, ingestLog: ingestLog, integrityDir: integrityFolder(p)}
	undo = append(undo, s.waitStarted)
	s.switches = switches.New(append(match.SwitchNames(), handlers.RestartSwitch, handlers.WorkshopFetchSwitch, handlers.ChatBlockSwitch, handlers.ChatStarSwitch, lobby.CaptureSwitch, SignUpSwitch, RelaySwitch, GameRelaySwitch))
	// The settings are in force from here on; the kept map and number of players go to the matchmaker below.
	s.kept = &keeper{path: p.Operator, sw: s.switches}
	kept := readKept(p.Operator, log)
	kept.applySettings(s.switches, log)
	s.kept.loginLimit, s.logins = kept.LoginLimit, rpc.NewQueue(kept.loginLimit(cfg.MaxSignedIn))
	s.logins.Admin = sec.passwords.AdminAnySpelling
	if err := startCorrection(s.switches, cfg); err != nil {
		return fail(err)
	}
	if s.game, s.library, s.deps, err = newGame(cfg, p, s.switches.Lookup, reports, integrityLog, log); err != nil {
		return fail(err)
	}
	s.nameGraphs(s.deps.Graphs, log)
	operator := matchmaker.Settings{MinimumPlayers: kept.PlayersToStart, ForcedMap: kept.forcedMap(log), Persist: s.kept.save}
	signer, voiceServer, voiceWelcome, err := startVoice(cfg, p, log)
	if err != nil {
		return fail(err)
	}
	s.voiceWelcome = voiceWelcome
	var rooms lobby.VoiceRooms
	if voiceServer != nil {
		s.voice = voiceServer
		s.voiceRooms = newVoiceRooms(voiceServer, log)
		rooms = s.voiceRooms
		undo = append(undo, func() { s.voiceRooms.close(); voiceServer.Close() })
	}
	if s.lobby, s.mm, err = newLobby(ctx, cfg, p, s.store, s.games, s.game, s.deps.Maps, s.deps.Spawnable, operator, signer, rooms, log); err != nil {
		return fail(err)
	}
	if err := s.initRewards(p.Local, cfg.EconomyMode, cfg.XPMultiplier); err != nil {
		return fail(err)
	}
	undo = append(undo, s.closeRewards)
	s.kept.mm = s.mm
	s.lobby.PrepareWorkshop = s.deps.PrepareWorkshop
	s.aim, s.deps.AimReport = aim, s.reportAim
	s.lobby.ParseWorkshopSettings = s.deps.ParseWorkshopSettings
	if replayListener != nil {
		replaysDone, err := startReplays(ctx, cfg, p, replayListener, s.lobby, s.store, log)
		if err != nil {
			return fail(fmt.Errorf("the replays: %w", err))
		}
		s.replayPort = int(addrOf(replayListener).Port())
		s.parts = append(s.parts, replaysDone)
	}
	ingestDone, err := startIngest(ctx, ingestListener, cfg.IngestCert, cfg.IngestKey, s.games, ingestLog, log)
	if err != nil {
		return fail(err)
	}
	s.parts = append(s.parts, ingestDone)
	s.kept.arcade = s.lobby.Content.Arcade
	kept.applyArcade(s.kept.arcade, log)
	s.kept.ranked = s.lobby.Content.Ranked
	s.restoreSeason(kept.Season, log)
	s.lobby.RoomJoinDelay = roomJoinDelay
	s.lobby.Telemetry = reports
	s.lobby.Integrity = integrityLog
	s.lobby.PlayerReports = playerReports
	s.lobby.Switches = s.switches.Lookup
	s.lobby.ChatCommands = func(a *accounts.Account) bool { return sec.passwords.AdminAnySpelling(a.Name) }
	if err := s.game.Start(); err != nil {
		return fail(fmt.Errorf("the game port UDP %d: %w", cfg.GamePort, err))
	}
	undo = append(undo, s.game.Stop)
	s.stallAddr, s.rpcAddr = addrOf(stallListener), addrOf(rpcListener)
	s.lobbyAddr = addrOf(lobbyListener)
	s.gameAddr = netip.AddrPortFrom(netip.MustParseAddr(cfg.Bind), uint16(s.game.Port()))
	if tunnelListener != nil {
		game := s.gameAddr
		if game.Addr().IsUnspecified() {
			game = netip.AddrPortFrom(netip.MustParseAddr(Loopback), game.Port())
		}
		log.Infof("[host] Game datagrams over TCP %s, to the game server at %s, for players who join through an SSH tunnel",
			addrOf(tunnelListener), game)
		var voicePorts dgramtcp.Ports // the voice server's media too, on the same host: Bind is both servers'
		if s.voice != nil {
			voicePorts.First, voicePorts.Last = s.voice.MediaPorts()
			voicePorts.Vouch = s.voice.Vouch
			s.voiceTunnel = true
		}
		s.run("the game over TCP", func() error { return dgramtcp.RelayPorts(ctx, tunnelListener, game.String(), voicePorts, log) })
	}
	localLobby := s.lobbyAddr
	if localLobby.Addr().IsUnspecified() {
		localLobby = netip.AddrPortFrom(netip.MustParseAddr(Loopback), localLobby.Port())
	}
	stalls := stall.Config{Admit: admit(s.games), Log: log}
	adminFile, err := filepath.Abs(filepath.Join(p.AdminDir, admin.AddressFile))
	if err != nil {
		return fail(err)
	}
	// The launcher of the add-ons comes before the first sign-in, which asks it whether a game has their change.
	addonCfg := AddonConfig(cfg.Game, p, adminFile, log)
	addonCfg.PackAddons = packOf(cfg, p).AddonsDir() // where an add-on finds its data on a server without an install
	addonCfg.PackAlone = cfg.Pack != ""              // a named pack is the only source of data, the install is none
	s.addons = addons.New(addonCfg)
	local := rpcConfig(s.games, localLobby, s.store, s.lobby, s.localPatched, log)
	local.Identify = refuseBanned(s.refuseTestBanned(local.Identify), sec.passwords)
	local.Queue = s.logins
	s.emulator, err = bnet.Start(ctx, bnet.Config{Stall: stalls, RPC: local}, stallListener, rpcListener)
	if err != nil {
		return fail(err)
	}
	s.policy = newPolicySource(p.Local, cfg.Game)
	// Start preparing the clean-install policy at boot whenever one is available (play/serve and host),
	// so the first password join does not have to wait for install hashing to start.
	if cfg.Hosting || s.policy.Available() {
		startPolicy(log, s.policy)
	}
	if err := s.startJoining(ctx, signOnListener); err != nil {
		return fail(err)
	}
	if d := buildIntegrityDisclosure(cfg, s.policy.Available(), ""); d != nil {
		s.integrityDisclosure = d
		s.signon.SetIntegrity(d)
		s.lobby.IntegrityConsent = s.lookupIntegrityConsent(d.Digest)
		s.lobby.OnIntegrityEnforce = s.enforceIntegrity
		s.updateIntegrityPolicyHash()
	}
	s.admin = admin.NewServer(admin.Config{Dir: p.AdminDir, Log: log, Audit: sec.record})
	s.registerActs(s.admin)
	s.lobby.AdminAct = s.chatAct
	adminDone, err := s.admin.Start(ctx, adminListener)
	if err != nil {
		return fail(err)
	}
	s.parts = append(s.parts, adminDone)
	// After the admin server's start, which refuses a second server on the same folder: two packers would take each other's files.
	s.run("the packing of recordings", func() error { packRecordings(ctx, p.Logs, log); return nil })
	s.run("the reading of the players' names", func() error { s.lobby.Accounts.ReadShown(ctx); return nil })

	lobbyDone := make(chan error, 1)
	go func() {
		lobbyDone <- tasks.Run(log, "the lobby", func() error { return s.lobby.Serve(ctx, lobbyListener) })
	}()
	bnetDone := make(chan error, 1)
	go func() { bnetDone <- s.emulator.Wait() }()
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		WatchGame(ctx, s.lobby, s.mm, s.game.Events(), log)
	}()
	go s.supervise(ctx, lobbyDone, bnetDone, watched)
	// The add-ons come last: each is given the path of the admin address file, which is this run's only by now.
	s.addons.Start()
	s.banner(p)
	return s, nil
}

// waitStarted waits, once a failed start has ended the context, for the parts it had started.
func (s *Server) waitStarted() {
	if s.emulator != nil {
		s.emulator.Wait()
	}
	for _, done := range s.parts {
		<-done
	}
}

func addrOf(l net.Listener) netip.AddrPort {
	return l.Addr().(*net.TCPAddr).AddrPort()
}

// supervise waits for the end of ctx or the failure of a part, then stops every part and waits for each: the lobby
// (its sessions closed and saved), the login service (its connections closed), the game server (its matches
// dropped and its port closed), the events and the collision loads.
func (s *Server) supervise(ctx context.Context, lobbyDone, bnetDone <-chan error, watched <-chan struct{}) {
	defer close(s.done)
	var errs []error
	select {
	case <-ctx.Done():
	case err := <-lobbyDone:
		lobbyDone = nil
		errs = appendEnd(ctx, errs, "the lobby", err)
	case err := <-bnetDone:
		bnetDone = nil
		errs = appendEnd(ctx, errs, "the login service", err)
	}
	s.log.Infof("[serve] Stopping")
	s.addons.Stop() // they use the admin surface, so they end before it does
	s.closeRewards()
	s.cancel()
	if lobbyDone != nil {
		if err := <-lobbyDone; err != nil {
			errs = append(errs, fmt.Errorf("the lobby: %w", err))
		}
	}
	for _, sess := range s.lobby.Sessions() {
		sess.Disconnect()
	}
	if s.voice != nil {
		s.voiceRooms.close()
		s.voice.Close()
	}
	if bnetDone != nil {
		if err := <-bnetDone; err != nil {
			errs = append(errs, fmt.Errorf("the login service: %w", err))
		}
	}
	for _, done := range s.parts {
		if err := <-done; err != nil {
			errs = append(errs, err)
		}
	}
	s.security.close()
	s.game.Stop()
	s.reports.Close()
	if s.ingestLog != nil {
		s.ingestLog.Close()
	}
	if s.lobby.Integrity != nil {
		s.lobby.Integrity.Close()
		if n := s.lobby.Integrity.Dropped(); n > 0 {
			s.log.Warnf("[serve] %d integrity reports were not kept", n)
		}
	}
	s.lobby.PlayerReports.Close()
	if n := s.reports.Dropped(); n > 0 {
		s.log.Warnf("[serve] %d client reports were not kept", n)
	}
	<-watched
	built := make(chan struct{})
	go func() {
		s.library.Wait()
		close(built)
	}()
	select {
	case <-built:
	case <-time.After(buildGrace):
		s.log.Warnf("[serve] A collision build from the install still runs %d s after the stop", int(buildGrace.Seconds()))
	}
	s.err = errors.Join(errs...)
	s.log.Infof("[serve] Stopped")
}

// appendEnd adds the end of a part to errs. Before the end of ctx any end is a failure, one without an error too. After it only
// an error is: select may see the part's end first when both are ready, as when the stop follows the start at once.
func appendEnd(ctx context.Context, errs []error, part string, err error) []error {
	switch {
	case err != nil:
		return append(errs, fmt.Errorf("%s: %w", part, err))
	case ctx.Err() == nil:
		return append(errs, fmt.Errorf("%s returned before the server was stopped", part))
	}
	return errs
}

// Switches are the game server's test switches, all off at the start; only the local admin surface sets them.
func (s *Server) Switches() *switches.Set { return s.switches }

// Wait returns once the server has stopped, with what stopped it other than the end of its context.
func (s *Server) Wait() error {
	<-s.done
	return s.err
}

func (s *Server) banner(p paths.Paths) {
	s.log.Infof("[serve] OpenWatch - Copyright (C) 2026 OpenWatch Team | OpenWatch Snapshot License v1.0 (NO WARRANTY)")
	s.log.Infof("[serve] Independent community project; not affiliated with Blizzard Entertainment, Inc.")
	s.log.Infof("[serve] OpenWatch, for the game %q playing as %s", s.cfg.Game, s.cfg.Account)
	s.log.Infof("[serve] Login service %s, login RPC %s, the lobby %s, the game server UDP %s (login set %s)",
		s.stallAddr, s.rpcAddr, s.lobbyAddr, s.gameAddr, s.cfg.LoginSet)
	s.log.Infof("[serve] Password sign-in for games that join: %s; %d accounts have a password; the admin surface is on loopback",
		s.signOnAddr, len(s.security.passwords.Names()))
	if s.cfg.Hosting {
		s.log.Infof("[host] Lobby TCP %d, game UDP %d, password sign-in TCP %d; joiners reuse the host they dial; source %s",
			s.lobbyAddr.Port(), s.gameAddr.Port(), s.signOnAddr.Port(), s.cfg.SourceURL)
	}
	if s.integrityDisclosure != nil {
		s.log.Infof("[integrity] Built-in integrity checks active: mode=%s poll=%v digest=%s (consent required)",
			s.integrityDisclosure.Mode, s.cfg.IntegrityPoll, s.integrityDisclosure.Digest[:12])
	}
	s.log.Infof("[serve] Log file %s; Ctrl+C stops the server", p.LogFile)
}

// startCorrection sets the switch OW174_CORRECTION to the configuration's value (Config.Correction) as the server starts,
// over the one an earlier run kept; an empty value takes the environment variable OW174_CORRECTION, and with neither the
// kept one stays, or with none kept the server starts in always (serveCorrection).
func startCorrection(s *switches.Set, cfg Config) error {
	value := cfg.Correction
	if value == "" {
		value = os.Getenv(bodyscript.EnvCorrection) // the environment's, for runs started without the flag (tools/autotest.py)
	}
	if value == "" {
		if s.Lookup(bodyscript.EnvCorrection) != "" {
			return nil
		}
		value = serveCorrection
	}
	return s.Set(bodyscript.EnvCorrection, value)
}

// serveCorrection is the mode a server starts in when nothing names one: always, the owner's choice of 2026-11-05. Under
// server (correction.ModeServer) a body whose client and server stopped it in different places (D.Va walked into a standing hero
// bot: 0.5 to 1.3 m apart) was never corrected, and every shot of the client was tested from the server's place and missed;
// played under always the same session had none. The matches the tests make keep correction.ModeServer, the switch's own default.
const serveCorrection = string(correction.ModeAlways)

// roomJoinDelay is how long a player who joins a custom game room while its match is on sees the room's lobby first
// (main's value; HYPOTHESIS: no capture or client value cited).
const roomJoinDelay = time.Second
