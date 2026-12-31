// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"openwatch/internal/app"
	"openwatch/internal/content"
	"openwatch/internal/game/correction"
	"openwatch/internal/launcher"
	"openwatch/internal/lobby"
	"openwatch/internal/logx"
	"openwatch/internal/paths"
	"openwatch/internal/rewards"
)

// defaultLogMB is what the log may take without --log-mb, in MB: the file and its rotated ones.
const defaultLogMB = (logx.FileBackups + 1) * logx.FileBytes / 1_000_000

// defaultHostLogMB is host's: a hosted evening of 9 players logged 5.5 MB in 4 hours, and defaultLogMB's 6 MB rotated
// away the start of an afternoon's session before it was read (2026-11-27).
const defaultHostLogMB = 50

const serveUsage = `usage: openwatch serve [options]

Runs the server for the game on this PC, on 127.0.0.1: the login service on TCP 1119 and 21119, the lobby and the game
server. Only a process of the game's executable is signed in. Ctrl+C stops it.

The server reads the game's data from a data pack (openwatch data build). By default that is its own local/cache and
local/collision, which it fills from the game's install as it needs; with --pack it reads that pack alone and never
the install, and --game then only says which program may sign in.

options:
`

// serve runs the server until ctx ends.
func serve(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return runServer(ctx, args, stdout, stderr, false)
}

func runServer(ctx context.Context, args []string, stdout, stderr io.Writer, hosting bool) int {
	command, usage := "serve", serveUsage
	if hosting {
		command, usage = "host", hostUsage
	}
	fs := flag.NewFlagSet("openwatch "+command, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), usage)
		fs.PrintDefaults()
	}
	cfg := app.DefaultConfig()
	cfg.Hosting = hosting
	supervised := false
	if hosting {
		fs.StringVar(&cfg.Bind, "bind", "0.0.0.0", "local IPv4 address for public services")
		fs.StringVar(&cfg.Advertise, "advertise", "", "ignored; kept for compatibility")
		fs.StringVar(&cfg.SourceURL, "source-url", "", "required http or https URL of this server's source")
		fs.BoolVar(&supervised, "supervised", false, "be the server process openwatch host starts and watches: stop when standard input closes")
		fs.IntVar(&cfg.GameTCPPort, "game-tcp-port", app.DefaultGameTCPPort, "the TCP port that carries the game's datagrams of players who join through an SSH tunnel (0: none)")
		fs.StringVar(&cfg.GameTCPBind, "game-tcp-bind", "", "local IPv4 address for --game-tcp-port (default: 127.0.0.1 unless --ssh-fallback targets a non-loopback host; restrict to the SSH relay VM)")
		fs.StringVar(&cfg.SSHFallback, "ssh-fallback", "", "ssh://USER@SSHHOST[:PORT]/TARGET: the SSH server a joining player goes through when the connection to this server freezes after 16 KB (CONNECT.md)")
		fs.StringVar(&cfg.SSHFallbackKey, "ssh-fallback-key", "", "the private key file of the --ssh-fallback login, sent sealed to signed-in players so that their SSH client asks nothing")
	}
	fs.StringVar(&cfg.Game, "game", "", "the path of your compatible game client executable; kept for the next starts (none: the data pack alone)")
	fs.StringVar(&cfg.Pack, "pack", "", "a data pack folder made by openwatch data build, read alone: the install is not read for the game's data (default: local/cache and local/collision, filled from the install)")
	fs.StringVar(&cfg.Account, "account", "", "the account that plays (default: the name in default_account.txt in the OpenWatch folder, when that file is there)")
	fs.IntVar(&cfg.LobbyPort, "lobby-port", app.DefaultLobbyPort, "the lobby's TCP port")
	fs.IntVar(&cfg.GamePort, "game-port", app.DefaultGamePort, "the game server's UDP port")
	fs.IntVar(&cfg.SignOnPort, "signon-port", app.DefaultSignOnPort, "the password sign-in's TCP port, for games that join")
	if hosting {
		fs.StringVar(&cfg.IngestBind, "ingest-bind", app.Loopback, "local IPv4 address for the telemetry HTTP(S) receiver")
	}
	fs.IntVar(&cfg.IngestPort, "ingest-port", app.DefaultIngestPort, "the telemetry HTTP(S) receiver's TCP port")
	fs.StringVar(&cfg.IngestCert, "ingest-cert", "", "optional TLS certificate PEM path for HTTPS telemetry ingest")
	fs.StringVar(&cfg.IngestKey, "ingest-key", "", "optional TLS private key PEM path for HTTPS telemetry ingest")
	fs.BoolVar(&cfg.IngestSave, "ingest-save", false, "persist received telemetry envelopes to local/logs/ingest (default false: privacy-safe discard mode)")
	fs.IntVar(&cfg.ReplayPort, "replays-port", app.DefaultReplayPort, "the replay route's TCP port, which the game fetches a replay of the Replays tab from")
	fs.BoolVar(&cfg.NoReplays, "no-replays", false, "keep no replays of the matches and open no replay route")
	fs.StringVar(&cfg.ReplayScheme, "replays-scheme", "http", "the scheme of the replay root URL the game is given: http, or https behind a proxy that ends TLS")
	fs.StringVar(&cfg.ReplayURL, "replays-url", "", "the replay root URL the game is given, when the replay route is reached through a reverse proxy (https://NAME/); empty: the route's own address and port")
	fs.IntVar(&cfg.ReplayMB, "replays-mb", app.DefaultReplayMB, "how many MB the kept replays may take in all; past it the oldest that nobody pinned go first")
	logDefault := defaultLogMB
	if hosting {
		logDefault = defaultHostLogMB
	}
	logMB := fs.Int("log-mb", logDefault, "how many MB the server log may take in all, 2 to 1000; it rotates at 2 MB")
	loginSet := fs.String("login-set", string(content.FullLogin), "what a login sends: full, core or core-without-keys")
	fs.StringVar(&cfg.Correction, "correction", "", "when a player gets its own body's state: server (default: only while a movement its game cannot predict moves it), always (every frame: a server played over a network) or off")
	fs.IntVar(&cfg.MaxMatches, "max-matches", 0, "the most matches this server runs at once (default 0: as many as the machine holds)")
	fs.IntVar(&cfg.MaxSignedIn, "max-signed-in", 0, "the most accounts signed in at once; past it a game waits in the login queue (default 0: no limit; an operator's login-set goes over it)")
	fs.IntVar(&cfg.MaxRAM, "max-ram", 0, "the most memory this server may use, in GB, 2 or more; fewer matches fit in less (default 0: half of this machine's)")
	fs.StringVar(&cfg.EconomyMode, "economy", rewards.ModeSandbox, "non-commercial server economy mode: sandbox (auto-refill low box stock) or progression")
	fs.Float64Var(&cfg.XPMultiplier, "xp-multiplier", rewards.DefaultXPMultiplier, "match XP multiplier from 0.5 to 10.0 (>1.0 enables Happy Hour XP)")
	integrityDone := integrityFlags(fs, &cfg)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "openwatch %s: unexpected argument %q\n", command, fs.Arg(0))
		return 2
	}
	if err := integrityDone(); err != nil {
		fmt.Fprintf(stderr, "openwatch %s: %v\n", command, err)
		return 2
	}
	cfg.LoginSet = content.LoginSet(*loginSet)
	if err := checkFlags(cfg); err != nil {
		fmt.Fprintf(stderr, "openwatch %s: %v\n", command, err)
		return 2
	}
	if hosting && !supervised {
		return supervise(ctx, func(ctx context.Context) int { return runServerProcess(ctx, args, stdout, stderr) }, stderr)
	}
	if supervised {
		ctx = stopsWithInput(ctx, os.Stdin)
	}
	root, err := paths.FindRoot()
	if err != nil {
		fmt.Fprintf(stderr, "openwatch %s: %v\n", command, err)
		return 1
	}
	p := paths.New(root)
	if cfg.Game != "" {
		if info, statErr := os.Stat(cfg.Game); statErr == nil && info.IsDir() {
			resolved, findErr := launcher.FindExecutable(cfg.Game, "")
			if findErr != nil {
				fmt.Fprintf(stderr, "openwatch %s: %v\n", command, findErr)
				return 1
			}
			cfg.Game = resolved
		}
	}
	if cfg, err = app.Resolve(cfg, p); err != nil {
		fmt.Fprintf(stderr, "openwatch %s: %v\n", command, err)
		return 1
	}
	if _, err := ensureClientProfile(cfg.Game, p); err != nil {
		fmt.Fprintf(stderr, "openwatch %s: %v\n", command, err)
		return 1
	}
	if err := os.MkdirAll(p.Logs, 0o755); err != nil {
		fmt.Fprintf(stderr, "openwatch %s: %v\n", command, err)
		return 1
	}
	log, err := logx.OpenBudget(stdout, p.LogFile, *logMB)
	if err != nil {
		fmt.Fprintf(stderr, "openwatch %s: %v\n", command, err)
		return 1
	}
	defer log.Close()
	app.TuneGC(os.Getenv, cfg.MaxRAM, log)
	app.KeepCrashes(p.LogFile, log)
	if err := app.Serve(ctx, cfg, p, log); err != nil {
		log.Warnf("openwatch %s: %v", command, err)
		return 1
	}
	return 0
}

// integrityFlags registers built-in client integrity check flags on fs and
// returns a post-parse validator that populates cfg. Window matching is
// unconditionally hash-only; no plaintext window title option exists.
func integrityFlags(fs *flag.FlagSet, cfg *app.Config) func() error {
	mode := fs.String("integrity", lobby.IntegrityEnforce, "built-in client integrity check mode: enforce (default), log, or off (requires explicit player consent when active)")
	poll := fs.Duration("integrity-poll", lobby.DefaultIntegrityPollInterval, "with --integrity=log|enforce: approximate polling cadence (minimum 5s)")
	fs.BoolVar(&cfg.IntegrityHandles, "integrity-handles", false, "with --integrity=log|enforce: enable handle scan for external programs listed in --integrity-denylist")
	var denylist, windowSpecs, dllPaths stringList
	fs.Var(&denylist, "integrity-denylist", "with --integrity-handles: executable file name to match (repeatable, no path separators)")
	fs.Var(&windowSpecs, "integrity-window", "with --integrity=log|enforce: hash-only window match rule Class|Title or Title (repeatable, max 10; titles are hashed locally on the client)")
	fs.BoolVar(&cfg.IntegrityStrictDLL, "integrity-strict-dll", false, "with --integrity=log|enforce: require openwatch.dll SHA-256 attestation to match a --dll build")
	fs.Var(&dllPaths, "dll", "path to a trusted release build of openwatch.dll for integrity attestation (repeatable)")
	return func() error {
		given := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { given[f.Name] = true })

		m := strings.ToLower(strings.TrimSpace(*mode))
		if m == "" {
			m = lobby.IntegrityEnforce
		}
		switch m {
		case lobby.IntegrityOff, lobby.IntegrityLog, lobby.IntegrityEnforce:
		default:
			return fmt.Errorf("--integrity %q: use off, log or enforce", *mode)
		}
		cfg.IntegrityMode = m

		for _, p := range dllPaths {
			p = strings.TrimSpace(p)
			if p == "" {
				return errors.New("--dll path cannot be empty")
			}
			cfg.DLL = append(cfg.DLL, p)
		}

		if m == lobby.IntegrityOff {
			for _, name := range []string{"integrity-poll", "integrity-handles", "integrity-denylist", "integrity-window", "integrity-strict-dll"} {
				if given[name] {
					return fmt.Errorf("--%s requires --integrity=log or --integrity=enforce", name)
				}
			}
			return nil
		}

		if *poll < lobby.MinIntegrityPollInterval {
			return fmt.Errorf("--integrity-poll %v must be at least %v", *poll, lobby.MinIntegrityPollInterval)
		}
		cfg.IntegrityPoll = *poll

		for _, name := range denylist {
			name = strings.ToLower(strings.TrimSpace(name))
			if name == "" || strings.ContainsAny(name, `/\`) {
				return fmt.Errorf("--integrity-denylist %q: give a file name, not a path", name)
			}
			cfg.IntegrityDenylist = append(cfg.IntegrityDenylist, name)
		}
		if cfg.IntegrityHandles && len(cfg.IntegrityDenylist) == 0 {
			return errors.New("--integrity-handles requires --integrity-denylist")
		}
		if !cfg.IntegrityHandles && len(cfg.IntegrityDenylist) > 0 {
			return errors.New("--integrity-denylist requires --integrity-handles")
		}
		if len(windowSpecs) > 10 {
			return fmt.Errorf("%d --integrity-window rules: maximum is 10", len(windowSpecs))
		}
		for _, spec := range windowSpecs {
			cls, title, hasSep := strings.Cut(spec, "|")
			if !hasSep {
				cls, title = "", spec
			}
			if cls == "" && title == "" {
				return fmt.Errorf("empty --integrity-window rule %q", spec)
			}
			cfg.IntegrityWindowRules = append(cfg.IntegrityWindowRules, lobby.WindowRule{Class: cls, Title: title})
		}
		if cfg.IntegrityStrictDLL && len(cfg.DLL) == 0 {
			return errors.New("--integrity-strict-dll requires at least one --dll path")
		}
		return nil
	}
}

// checkFlags refuses what the flags cannot mean, before anything is read or written.
func checkFlags(cfg app.Config) error {
	ports := map[string]int{"--lobby-port": cfg.LobbyPort, "--game-port": cfg.GamePort, "--signon-port": cfg.SignOnPort, "--ingest-port": cfg.IngestPort}
	if !cfg.NoReplays {
		ports["--replays-port"] = cfg.ReplayPort
	}
	if cfg.GameTCPPort != 0 {
		ports["--game-tcp-port"] = cfg.GameTCPPort
	}
	for name, port := range ports {
		if port < 1 || port > 65535 {
			return fmt.Errorf("%s %d is not a port", name, port)
		}
	}
	if (cfg.IngestCert == "") != (cfg.IngestKey == "") {
		return errors.New("give both --ingest-cert and --ingest-key, or neither")
	}
	if cfg.LobbyPort == cfg.StallPort || cfg.LobbyPort == cfg.RPCPort {
		return fmt.Errorf("--lobby-port %d is a login service port", cfg.LobbyPort)
	}
	if cfg.MaxRAM != 0 && cfg.MaxRAM < app.MinMaxRAM {
		return fmt.Errorf("--max-ram %d: use %d GB or more", cfg.MaxRAM, app.MinMaxRAM)
	}
	if _, ok := correction.ParseMode(cfg.Correction); !ok {
		return fmt.Errorf("--correction %q: use server, always or off", cfg.Correction)
	}
	switch strings.ToLower(strings.TrimSpace(cfg.IntegrityMode)) {
	case "", lobby.IntegrityOff, lobby.IntegrityLog, lobby.IntegrityEnforce:
	default:
		return fmt.Errorf("--integrity %q: use off, log or enforce", cfg.IntegrityMode)
	}
	if _, err := rewards.NormalizeMode(cfg.EconomyMode); err != nil {
		return fmt.Errorf("--economy %q: %w", cfg.EconomyMode, err)
	}
	if cfg.XPMultiplier != 0 {
		if err := rewards.ValidateXPMultiplier(cfg.XPMultiplier); err != nil {
			return fmt.Errorf("--xp-multiplier: %w", err)
		}
	}
	for _, set := range content.LoginSets {
		if cfg.LoginSet == set {
			return nil
		}
	}
	return fmt.Errorf("--login-set %q: use full, core or core-without-keys", cfg.LoginSet)
}
