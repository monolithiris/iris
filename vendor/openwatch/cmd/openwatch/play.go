// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"openwatch/internal/admin"
	"openwatch/internal/app"
	"openwatch/internal/bnet"
	"openwatch/internal/content"
	"openwatch/internal/launcher"
	"openwatch/internal/logx"
	"openwatch/internal/paths"
	"openwatch/internal/rewards"
)

func playUsage() string {
	return fmt.Sprintf(`usage: openwatch play [options]

Starts the server and the game on this PC: checks the game's executable against the local client profile, starts the
server on 127.0.0.1, starts the game, loads the DLL, isolates its settings files, and lets the game run only when the
DLL reports the network policy in force and the server has registered it to play its account. The server stops when the
game ends.

options:
  --game PATH         the compatible game client executable, or the folder that holds it (remembered for the next start)
  --account NAME      the account that plays (default: the name in default_account.txt in the OpenWatch folder, when that
                      file is there; with --no-server the running server's account)
  --login-set S       what the lobby sends at login: full (default), core or core-without-keys
  --dll PATH          the DLL (default: openwatch.dll beside this program)
  --check-only        do everything up to the DLL's answer, then end the game before it runs (no server is started)
  --no-server         do not start the server: openwatch serve or another play runs it already, on the same ports;
                      the game is registered through its admin surface
  --second            this is a second game of this PC; it needs --no-server (starts in windowed mode)
  --instance N        which game of this PC this is, 1 to 9 (default 1, or 2 with --second)
  --locale L          auto (default), none, or a language code such as enUS
  --bnet-port N       the port the game dials for the login service (default %d)
  --signon-port N     the server's password sign-in port (default %d)
  --relay-port N      the loopback port the DLL's relay pipes to (default %d)
  --relay-wait-ms N   how long the relay's receive waits for data, 0 to 1000 (default 0)
  --lobby-port N      the lobby's port (default %d)
  --game-port N       the game server's port (default %d)
  --replays-port N    the port of the server's replay route, which the game fetches a replay from (default %d)
  --no-replays        keep no replays: the server opens no replay route and the game may not reach one
  --ingest-port N     the loopback port of the telemetry receiver (default %d)
  --ingest-save       persist received telemetry envelopes locally (default false: privacy-safe discard mode)
  --economy MODE      non-commercial server economy mode: sandbox (default) or progression
  --xp-multiplier F   match XP multiplier from 0.5 to 10.0 (default 1.0; >1.0 enables Happy Hour XP)
  --replays-winhttp   let the game open WinHTTP sessions too, in case it fetches a replay through WinHTTP (unproven)
  --allow IP:PORT     one more address the game may reach (repeatable)
  --game-arg ARG      one more argument for the game (repeatable)
  --log-dir DIR       where the DLL's log goes (default: logs in the repository folder)
  --max-ram N         the most memory the server may use, in GB, 2 or more (default: half of this machine's)
  --log-mb N          how many MB the server log may take in all, 2 to 1000 (default %d). It rotates at 2 MB: for a session
                      with every trace on whose start must be kept, give it room, 200 for example
  --timeout D         how long the DLL may take to load and start (default 20s)
`, bnet.StallPort, app.DefaultSignOnPort, bnet.RPCPort, app.DefaultLobbyPort, app.DefaultGamePort, app.DefaultReplayPort, app.DefaultIngestPort, defaultLogMB)
}

// playOptions are the options of openwatch play.
type playOptions struct {
	game        string
	account     string
	loginSet    string
	dll         string
	checkOnly   bool
	noServer    bool
	second      bool
	instance    int
	locale      string
	bnetPort    int
	signonPort  int
	relayPort   int
	relayWaitMS int
	// replayPort is the server's replay route (the Replays tab's View); noReplays turns replays off; replayWinHTTP lets the game
	// open WinHTTP sessions for it.
	replayPort    int
	noReplays     bool
	replayWinHTTP bool
	ingestPort    int
	ingestSave    bool
	economy       string
	xpMultiplier  float64
	lobbyPort     int
	gamePort      int
	allow         []string
	gameArgs      []string
	logDir        string
	logMB         int
	maxRAM        int
	timeout       time.Duration
}

func parsePlay(args []string, stderr io.Writer) (playOptions, error) {
	var o playOptions
	var allow, gameArgs stringList
	fs := flag.NewFlagSet("play", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.game, "game", "", "")
	fs.StringVar(&o.account, "account", "", "")
	fs.StringVar(&o.loginSet, "login-set", "", "")
	fs.StringVar(&o.dll, "dll", "", "")
	fs.BoolVar(&o.checkOnly, "check-only", false, "")
	fs.BoolVar(&o.noServer, "no-server", false, "")
	fs.BoolVar(&o.second, "second", false, "")
	fs.IntVar(&o.instance, "instance", 0, "")
	fs.StringVar(&o.locale, "locale", launcher.LocaleAuto, "")
	fs.IntVar(&o.bnetPort, "bnet-port", bnet.StallPort, "")
	fs.IntVar(&o.signonPort, "signon-port", app.DefaultSignOnPort, "")
	fs.IntVar(&o.relayPort, "relay-port", bnet.RPCPort, "")
	fs.IntVar(&o.relayWaitMS, "relay-wait-ms", 0, "")
	fs.IntVar(&o.lobbyPort, "lobby-port", app.DefaultLobbyPort, "")
	fs.IntVar(&o.gamePort, "game-port", app.DefaultGamePort, "")
	fs.IntVar(&o.replayPort, "replays-port", app.DefaultReplayPort, "")
	fs.BoolVar(&o.noReplays, "no-replays", false, "")
	fs.BoolVar(&o.replayWinHTTP, "replays-winhttp", false, "")
	fs.IntVar(&o.ingestPort, "ingest-port", app.DefaultIngestPort, "")
	fs.BoolVar(&o.ingestSave, "ingest-save", false, "")
	fs.StringVar(&o.economy, "economy", rewards.ModeSandbox, "")
	fs.Float64Var(&o.xpMultiplier, "xp-multiplier", rewards.DefaultXPMultiplier, "")
	fs.Var(&allow, "allow", "")
	fs.Var(&gameArgs, "game-arg", "")
	fs.StringVar(&o.logDir, "log-dir", "", "")
	fs.IntVar(&o.logMB, "log-mb", defaultLogMB, "")
	fs.IntVar(&o.maxRAM, "max-ram", 0, "")
	fs.DurationVar(&o.timeout, "timeout", launcher.DefaultTimeout, "")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stderr, playUsage())
		}
		return o, err
	}
	if fs.NArg() != 0 {
		return o, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	o.allow, o.gameArgs = allow, gameArgs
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
	}{{"--bnet-port", o.bnetPort}, {"--signon-port", o.signonPort}, {"--relay-port", o.relayPort}, {"--lobby-port", o.lobbyPort}, {"--game-port", o.gamePort},
		{"--replays-port", o.replayPort}, {"--ingest-port", o.ingestPort}} {
		if port.value < 1 || port.value > 65535 {
			return o, fmt.Errorf("%s is %d, not from 1 to 65535", port.name, port.value)
		}
	}
	if o.maxRAM != 0 && o.maxRAM < app.MinMaxRAM {
		return o, fmt.Errorf("--max-ram is %d, use %d GB or more", o.maxRAM, app.MinMaxRAM)
	}
	if o.relayWaitMS < 0 || o.relayWaitMS > 1000 {
		return o, fmt.Errorf("--relay-wait-ms is %d, not from 0 to 1000", o.relayWaitMS)
	}
	if o.timeout <= 0 {
		return o, errors.New("--timeout must be positive")
	}
	if o.second && !o.noServer && !o.checkOnly {
		return o, errors.New("--second needs --no-server: the first game's server is the one it plays on")
	}
	if o.loginSet != "" && (o.noServer || o.checkOnly) {
		return o, errors.New("--login-set belongs to the server: give it to the command that starts the server")
	}
	if o.account != "" && o.checkOnly {
		return o, errors.New("--account names the account a game plays, and --check-only lets no game play")
	}
	if o.loginSet != "" && !slices.Contains(content.LoginSets, content.LoginSet(o.loginSet)) {
		return o, fmt.Errorf("--login-set %q: use full, core or core-without-keys", o.loginSet)
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if o.noServer || o.checkOnly {
		for _, name := range []string{"economy", "xp-multiplier", "ingest-save"} {
			if given[name] {
				return o, fmt.Errorf("--%s belongs to the server: give it to the command that starts the server", name)
			}
		}
	}
	normEconomy, err := rewards.NormalizeMode(o.economy)
	if err != nil {
		return o, fmt.Errorf("--economy %q: %w", o.economy, err)
	}
	o.economy = normEconomy
	if err := rewards.ValidateXPMultiplier(o.xpMultiplier); err != nil {
		return o, fmt.Errorf("--xp-multiplier: %w", err)
	}
	return o, nil
}

// config is the launcher's configuration for these options. The game and the DLL are the files found, logPath the
// DLL's log, and systemLocale the Windows user's language as a game code.
func (o playOptions) config(gameExe, dll, logPath, systemLocale string) (launcher.Config, error) {
	loopback := netip.MustParseAddr(app.Loopback)
	allow := []launcher.Allow{
		{Addr: loopback, Port: o.bnetPort},
		{Addr: loopback, Port: o.relayPort},
		{Addr: loopback, Port: o.lobbyPort},
		{Addr: loopback, Port: o.gamePort},
	}
	if !o.noReplays {
		// the Replays tab's View: the game fetches the stream from the server's replay route (the 51804 roots name it)
		allow = append(allow, launcher.Allow{Addr: loopback, Port: o.replayPort})
	}
	for _, text := range o.allow {
		target, err := netip.ParseAddrPort(text)
		if err != nil || target.Port() == 0 {
			return launcher.Config{}, fmt.Errorf("--allow %q: not an address and a port", text)
		}
		allow = append(allow, launcher.Allow{Addr: target.Addr(), Port: int(target.Port())})
	}
	return launcher.Config{
		Game:         gameExe,
		DLL:          dll,
		Bnet:         net.JoinHostPort(app.Loopback, strconv.Itoa(o.bnetPort)),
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
			// HYPOTHESIS that the replay viewer's download is not WinHTTP (gap-replays-view-http); the switch tries the other case
			HTTPSessions: o.replayWinHTTP && !o.noReplays,
		},
		Extra:     o.gameArgs,
		Timeout:   o.timeout,
		CheckOnly: o.checkOnly,
	}, nil
}

// serverConfig is the configuration of the server that play starts: the ports the game is allowed to reach, the game's
// executable, and its account.
func (o playOptions) serverConfig(gameExe string) app.Config {
	cfg := app.DefaultConfig()
	cfg.StallPort, cfg.RPCPort, cfg.LobbyPort, cfg.GamePort = o.bnetPort, o.relayPort, o.lobbyPort, o.gamePort
	cfg.SignOnPort = o.signonPort
	cfg.ReplayPort, cfg.NoReplays = o.replayPort, o.noReplays
	cfg.IngestPort, cfg.IngestSave = o.ingestPort, o.ingestSave
	cfg.EconomyMode, cfg.XPMultiplier = o.economy, o.xpMultiplier
	cfg.Game, cfg.Account = gameExe, o.account
	cfg.LoginSet = content.LoginSet(o.loginSet) // empty: the server's default
	return cfg
}

// serverHandle is a server that was started.
type serverHandle interface {
	// Wait returns once the server has stopped, which the end of the context it was started with brings about.
	Wait() error
	gameRegistry
}

// gameRegistry is the server a game is registered with, by its process, before it runs (D40).
type gameRegistry interface {
	AddGame(pid int64, account string) (app.GameRegistration, error)
	RemoveGame(pid, started int64) bool
}

// adminGames is the registry of a server that runs already, reached through its admin surface.
type adminGames struct{ dir string }

func (a adminGames) AddGame(pid int64, account string) (app.GameRegistration, error) {
	raw, err := callAdmin(a.dir, "game.add", map[string]string{"pid": strconv.FormatInt(pid, 10), "account": account})
	if errors.Is(err, admin.ErrNoServer) {
		return app.GameRegistration{}, fmt.Errorf("no server answers on this PC: start openwatch serve, or play without --no-server")
	}
	if err != nil {
		return app.GameRegistration{}, err
	}
	var r app.GameRegistration
	if err := json.Unmarshal(raw, &r); err != nil || r.PID != uint32(pid) || r.Account == "" {
		return app.GameRegistration{}, fmt.Errorf("the server's answer %q is not a registration of process %d", raw, pid)
	}
	return r, nil
}

func (a adminGames) RemoveGame(pid, started int64) bool {
	raw, err := callAdmin(a.dir, "game.remove", map[string]string{"pid": strconv.FormatInt(pid, 10),
		"started": strconv.FormatInt(started, 10)})
	var reply struct {
		Removed bool `json:"removed"`
	}
	return err == nil && json.Unmarshal(raw, &reply) == nil && reply.Removed
}

// Server-side test seam.
var (
	// startServer starts the server on 127.0.0.1 and returns once its ports listen.
	startServer = func(ctx context.Context, cfg app.Config, p paths.Paths, log logx.Logger) (serverHandle, error) {
		if testing.Testing() {
			return nil, errors.New("a test must replace startServer: it never starts the real server")
		}
		return app.Start(ctx, cfg, p, log)
	}
)

func runPlay(args []string, stdout, stderr io.Writer) int {
	opts, err := parsePlay(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "openwatch play: %v\n\n%s", err, playUsage())
		return 2
	}
	root, err := findRoot()
	if err != nil {
		fmt.Fprintf(stderr, "openwatch play: %v\n", err)
		return 1
	}
	p := paths.New(root)
	logDir := opts.logDir
	if logDir == "" {
		logDir = p.Logs
	}
	logDir, err = logFolder(logDir, opts.game, p.GamePathFile)
	if err != nil {
		fmt.Fprintf(stderr, "openwatch play: %v\n", err)
		return 1
	}
	log, err := logx.OpenBudget(stderr, filepath.Join(logDir, "openwatch.log"), opts.logMB)
	if err != nil {
		fmt.Fprintf(stderr, "openwatch play: %v\n", err)
		return 1
	}
	defer log.Close()

	gameExe, err := launcher.FindExecutable(opts.game, p.GamePathFile)
	if err != nil {
		log.Warnf("%v", err)
		return 1
	}
	if _, err := ensureClientProfile(gameExe, p); err != nil {
		log.Warnf("%v", err)
		return 1
	}
	dll, err := clientDLLPath(opts.dll)
	if err != nil {
		log.Warnf("%v", err)
		return 1
	}
	logPath := filepath.Join(logDir, dllLogName(opts.instance, time.Now()))
	cfg, err := opts.config(gameExe, dll, logPath, launcher.UserLocale())
	if err != nil {
		log.Warnf("%v", err)
		return 2
	}
	if cfg.Request.HTTPSessions {
		log.Infof("[replays] The game may open WinHTTP sessions (--replays-winhttp), in case its replay viewer fetches through them")
	}
	if cfg.Request, err = withVoice(cfg.Request, p.Voice, nil, log); err != nil {
		log.Warnf("%v", err)
		return 1
	}

	var games gameRegistry
	switch {
	case opts.checkOnly:
	case opts.noServer:
		games = adminGames{dir: p.AdminDir}
	default:
		// A file that is not the client starts nothing, not even the server.
		if err := launcher.CheckExecutable(gameExe, clientIdentity()); err != nil {
			log.Warnf("%v", err)
			return 1
		}
		ctx, cancel := context.WithCancel(context.Background())
		app.TuneGC(os.Getenv, opts.maxRAM, log)
		app.KeepCrashes(p.LogFile, log)
		server, err := startServer(ctx, opts.serverConfig(gameExe), p, log)
		if err != nil {
			cancel()
			log.Warnf("The server could not be started: %v", err)
			return 1
		}
		defer func() {
			cancel()
			if err := server.Wait(); err != nil {
				log.Warnf("The server stopped with: %v", err)
			}
		}()
		games = server
	}
	var registered app.GameRegistration
	if games != nil {
		cfg.BeforeRun = func(pid int) error {
			r, err := games.AddGame(int64(pid), opts.account)
			if err != nil {
				return fmt.Errorf("the server did not register the game: %w", err)
			}
			registered = r
			log.Infof("The server registered the game (process %d) to play as %s.", r.PID, r.Account)
			return nil
		}
		defer func() {
			if registered.PID != 0 && !games.RemoveGame(int64(registered.PID), registered.Started) {
				log.Warnf("The server did not take the game's registration off (process %d).", registered.PID)
			}
		}()
	}

	game, err := launchGame(cfg, log)
	if err != nil {
		log.Warnf("%v", err)
		return 1
	}
	if opts.game != "" {
		if err := launcher.Remember(p.GamePathFile, gameExe); err != nil {
			log.Warnf("The game's path could not be remembered: %v", err)
		}
	}
	fmt.Fprintf(stdout, "game %d: process %d, DLL log %s\n", opts.instance, game.PID, logPath)
	if game.Ended {
		fmt.Fprintln(stdout, "check only: the game was ended before it ran")
		return 0
	}
	return waitForGame(game, log, nil)
}
