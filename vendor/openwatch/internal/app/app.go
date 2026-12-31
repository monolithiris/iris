// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package app puts the login service, lobby and game server together.
// Local services stay on loopback; host mode exposes the password, lobby and game listeners.
package app

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/bnet"
	"openwatch/internal/casc"
	"openwatch/internal/content"
	"openwatch/internal/game/correction"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/server"
	"openwatch/internal/lobby"
	"openwatch/internal/paths"
	"openwatch/internal/replays"
	"openwatch/internal/signon"
)

// Loopback is the address of local login and admin services.
const Loopback = signon.Loopback

// The default ports of the lobby (TCP), the game server (UDP) and the password sign-in (TCP), clear of 3724 and 3725.
const (
	DefaultLobbyPort  = signon.DefaultLobbyPort
	DefaultGamePort   = 13730
	DefaultSignOnPort = signon.DefaultPort
	// DefaultGameTCPPort carries the game's datagrams in TCP streams (dgramtcp) for players whose game reaches a hosted
	// server through an SSH tunnel, which forwards TCP alone (CONNECT.md, "Through an SSH server").
	DefaultGameTCPPort = 13731
)

// Config is what the server runs with. A zero port takes a free one, as the tests do; DefaultConfig has the ports
// the game and its relay use.
type Config struct {
	Hosting   bool
	Bind      string // IPv4 address of the lobby, game and password sign-in listeners
	Advertise string // ignored; kept for old --advertise / ADVERTISE
	SourceURL string // source offered to players by a hosted server
	StallPort int    // TCP: the login address the game dials
	RPCPort   int    // TCP: the login RPC, where the relay in the game pipes that connection
	LobbyPort int    // TCP
	GamePort  int    // UDP
	// GameTCPPort is the game's datagrams in TCP streams (dgramtcp.Relay), for the players of a hosted server whose game
	// reaches it through an SSH tunnel (TCP); 0 opens none. Only a hosted server opens it. GameTCPBind optionally pins
	// the IPv4 address it listens on (empty defaults to loopback unless SSHFallback targets a non-loopback host).
	GameTCPPort int
	GameTCPBind string
	// SSHFallback is the ssh:// address (package sshtunnel) of the SSH server that a joining launcher whose connection to
	// this hosted server freezes goes through (signon's probe), empty for none; SSHFallbackKey is the file of that
	// login's private key, which signed-in launchers are sent sealed, empty for a login that asks for its password.
	SSHFallback, SSHFallbackKey string
	// sshFallbackKey is SSHFallbackKey's key, read by Resolve.
	sshFallbackKey []byte
	// SignOnPort is the password sign-in of games that join (TCP).
	SignOnPort int
	// Game is the player's game client executable. Only a process of it is signed in, and its install is read for the maps'
	// collision and the health packs. Empty: the one kept from an earlier start; with none kept, no game: the server
	// then reads the game's data from the data pack alone (Pack), and no game of this PC is signed in.
	Game string
	// Pack is the folder of a data pack made by openwatch data build (internal/game/datapack), the only source of the
	// game's data when it is named: the install is not read for it, even with Game set (Game then only says which program
	// signs in). Empty: the server's own, local/cache and local/collision, which the install fills.
	Pack string
	// Account is the account the game on this PC plays. Empty: the name in the default-account file.
	Account string
	// Games names the account of each game's connections, as a launcher of several games knows them. Nil: any
	// process of Game plays Account.
	Games Games
	// LoginSet is the messages a lobby login sends. Empty: the full login.
	LoginSet content.LoginSet
	// Correction is the switch OW174_CORRECTION's value at start (correction.Mode: server, always or off), over the one an
	// earlier run kept. Empty: not given, the kept one or the default server mode.
	Correction string
	// MaxMatches is the most matches this server runs at once; 0: as many as the machine holds (server.Capacity).
	MaxMatches int
	// MaxRAM is the most memory this server may use, in GB; 0: half of the machine's (memoryLimit).
	MaxRAM int
	// MaxSignedIn is the most accounts signed in at once through either login RPC; past it a logon waits in the
	// login queue (rpc.Queue). 0: no limit. The operator's limit kept from a run before (login.set) goes over it.
	MaxSignedIn int
	// ReplayPort is the View route's TCP port (the Replays tab's streams), on Bind like the lobby; NoReplays keeps no replays
	// and opens no route. ReplayScheme is the scheme of the root URL the client is given (empty: http), ReplayMB the replay
	// folder's cap (0: DefaultReplayMB). ReplayURL, when set, is the root URL itself: a route behind a reverse proxy is reached
	// at the proxy's name and port, not at the advertised address and ReplayPort.
	ReplayPort   int
	NoReplays    bool
	ReplayScheme string
	ReplayMB     int
	ReplayURL    string
	// IngestBind and IngestPort are the telemetry route's bind IPv4 and TCP port (defaults: Loopback, DefaultIngestPort).
	IngestBind string
	IngestPort int
	// IngestCert and IngestKey are an optional TLS certificate and private key for HTTPS telemetry ingest.
	IngestCert string
	IngestKey  string
	// IngestSave enables persisting received telemetry ingest payloads when set.
	IngestSave bool
	// IntegrityMode controls built-in client integrity checks: "off" (default), "log", or "enforce" (docs/INTEGRITY.md).
	IntegrityMode string
	// IntegrityPoll is how often consented sessions are probed with 38300 commands when IntegrityMode is "log" or "enforce" (default 60s, min 5s).
	IntegrityPoll time.Duration
	// IntegrityHandles enables 38300 command 1 (external handle scan); requires IntegrityDenylist.
	IntegrityHandles bool
	// IntegrityDenylist lists base file names flagged as detections by handle and module scans.
	IntegrityDenylist []string
	// IntegrityWindowRules lists window class/title rules armed via 38300 command 3 (always in hash-only mode).
	IntegrityWindowRules []lobby.WindowRule
	// IntegrityStrictDLL flags sessions whose launcher-reported client DLL SHA-256 does not match any known own-dll stamp.
	IntegrityStrictDLL bool
	// DLL lists optional paths to known release builds of the client DLL used to verify module reports and own-DLL hashes.
	DLL []string
	// EconomyMode selects the profile progression mode ("sandbox" or "progression"; empty uses the default).
	EconomyMode string
	// XPMultiplier scales match XP awards (0 uses the default).
	XPMultiplier float64

	// graphs and matches are for tests. graphs is graph data to use as it is, for a test binary that stands in the game's
	// place: it is made from an install that is not Game's. matches wraps the function that makes the matches.
	graphs  *graph.Store
	matches func(server.NewMatchFunc) server.NewMatchFunc
}

// DefaultConfig has the ports the game, its relay and the lobby's players use.
func DefaultConfig() Config {
	return Config{StallPort: bnet.StallPort, RPCPort: bnet.RPCPort, LobbyPort: DefaultLobbyPort, GamePort: DefaultGamePort,
		SignOnPort: DefaultSignOnPort, ReplayPort: DefaultReplayPort, IngestPort: DefaultIngestPort}
}

// checkReplays refuses replay settings the route cannot serve: an unknown scheme, a root URL that is no http(s) URL of a
// folder, a negative cap.
func checkReplays(cfg Config) error {
	if cfg.ReplayScheme != "" && cfg.ReplayScheme != "http" && cfg.ReplayScheme != "https" {
		return fmt.Errorf("replay scheme %q: use http or https", cfg.ReplayScheme)
	}
	if cfg.ReplayURL != "" {
		if _, _, err := replays.ParseRoot(cfg.ReplayURL); err != nil {
			return fmt.Errorf("replay URL: %w", err)
		}
	}
	if cfg.ReplayMB < 0 {
		return fmt.Errorf("replay cap %d MB: use 0 (the default) or more", cfg.ReplayMB)
	}
	return nil
}

// Resolve completes a configuration from the files of earlier starts and checks it: the game kept in the local
// folder, the account of the default-account file, the ports, the login set, and that nothing the server writes lies
// in the game's folder. It writes nothing.
func Resolve(cfg Config, p paths.Paths) (Config, error) {
	var err error
	if cfg, err = resolveNetwork(cfg); err != nil {
		return cfg, err
	}
	if cfg.LoginSet == "" {
		cfg.LoginSet = content.FullLogin
	}
	if !slices.Contains(content.LoginSets, cfg.LoginSet) {
		return cfg, fmt.Errorf("login set %q: use one of %s", cfg.LoginSet, loginSets())
	}
	if _, ok := correction.ParseMode(cfg.Correction); !ok {
		return cfg, fmt.Errorf("correction %q: use server, always or off", cfg.Correction)
	}
	if (cfg.IngestCert == "") != (cfg.IngestKey == "") {
		return cfg, errors.New("give both --ingest-cert and --ingest-key, or neither")
	}
	if cfg.IngestCert != "" {
		if _, err := tls.LoadX509KeyPair(cfg.IngestCert, cfg.IngestKey); err != nil {
			return cfg, fmt.Errorf("telemetry TLS keypair: %w", err)
		}
	}
	if err := checkPorts(cfg); err != nil {
		return cfg, err
	}
	if err := checkReplays(cfg); err != nil {
		return cfg, err
	}
	if cfg, err = resolveIntegrity(cfg); err != nil {
		return cfg, err
	}
	if cfg.EconomyMode != "" && cfg.EconomyMode != "sandbox" && cfg.EconomyMode != "progression" {
		return cfg, fmt.Errorf("economy mode %q: use sandbox or progression", cfg.EconomyMode)
	}
	if cfg.XPMultiplier < 0 {
		return cfg, fmt.Errorf("xp multiplier %g: must be 0 or greater", cfg.XPMultiplier)
	}
	if cfg, err = resolveFallback(cfg); err != nil {
		return cfg, err
	}
	if cfg.Game == "" {
		kept, err := keptText(p.GamePathFile)
		if err != nil {
			return cfg, err
		}
		cfg.Game = kept
	}
	if cfg.Pack != "" {
		pack, err := filepath.Abs(cfg.Pack)
		if err != nil {
			return cfg, err
		}
		cfg.Pack = pack
	}
	if cfg.Game == "" {
		// No game: the server runs from the data made from an install earlier, when there is some.
		if _, err := gamedata.Find(packOf(cfg, p).Dir, p.Data); err != nil {
			return cfg, fmt.Errorf("no game and no data pack: give --game with the path of your game client executable (it is kept for the next starts), or --pack with a folder openwatch data build made (%v)", err)
		}
	} else {
		game, err := filepath.Abs(cfg.Game)
		if err != nil {
			return cfg, err
		}
		cfg.Game = game
		if info, err := os.Stat(game); err != nil || !info.Mode().IsRegular() {
			return cfg, fmt.Errorf("the game %q is not a file: give --game with the path of your game client executable", game)
		}
	}
	if cfg.Account == "" {
		kept, err := keptText(p.DefaultAccount)
		if err != nil {
			return cfg, err
		}
		cfg.Account = kept
	}
	cfg.Account = strings.TrimSpace(cfg.Account)
	if cfg.Account == "" {
		return cfg, fmt.Errorf("no account: give --account with its name, or write the name in %s", p.DefaultAccount)
	}
	if err := accounts.ValidName(cfg.Account); err != nil {
		return cfg, fmt.Errorf("the account: %w", err)
	}
	if install, ok := installRoot(cfg.Game); ok {
		for _, dir := range written(p) {
			if within(install, dir) {
				return cfg, fmt.Errorf("%s is inside the game's folder %s: the server writes there, and nothing may be written in the game's folder", dir, install)
			}
		}
	}
	return cfg, nil
}

func loginSets() string {
	names := make([]string, len(content.LoginSets))
	for i, s := range content.LoginSets {
		names[i] = string(s)
	}
	return strings.Join(names, ", ")
}

func checkPorts(cfg Config) error {
	type port struct {
		name string
		port int
	}
	ports := []port{{"login", cfg.StallPort}, {"login RPC", cfg.RPCPort}, {"lobby", cfg.LobbyPort},
		{"password sign-in", cfg.SignOnPort}}
	if !cfg.NoReplays {
		ports = append(ports, port{"replay", cfg.ReplayPort})
	}
	if cfg.Hosting && cfg.GameTCPPort != 0 {
		ports = append(ports, port{"game over TCP", cfg.GameTCPPort})
	}
	ports = append(ports, port{"telemetry", cfg.IngestPort}, port{"game", cfg.GamePort})
	tcp := map[int]string{}
	for i, p := range ports {
		if p.port < 0 || p.port > 65535 {
			return fmt.Errorf("the %s port %d is not a port", p.name, p.port)
		}
		if i == len(ports)-1 || p.port == 0 { // the game's port is UDP
			continue
		}
		if other, taken := tcp[p.port]; taken {
			return fmt.Errorf("the %s and %s ports are both %d", other, p.name, p.port)
		}
		tcp[p.port] = p.name
	}
	return nil
}

// keptText is the trimmed text of a one-line file, "" when there is no such file.
func keptText(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(strings.TrimPrefix(string(raw), "\uFEFF")), nil
}

// written are the folders the server writes in.
func written(p paths.Paths) []string {
	return []string{
		p.Root, p.Local, filepath.Dir(p.GamePathFile), collisionCache(p), p.Logs,
		filepath.Dir(p.LogFile), p.Profiles, filepath.Dir(p.Template), filepath.Dir(p.Matchmaking), p.Replays,
	}
}

// InGameFolder is the game's folder that dir lies in, "" when it lies outside it.
func InGameFolder(game, dir string) string {
	return casc.InGameFolder(game, dir)
}

// within reports whether path is dir or lies under it; a path that cannot be resolved counts as inside.
func within(dir, path string) bool {
	dir, err1 := filepath.Abs(dir)
	path, err2 := filepath.Abs(path)
	if err1 != nil || err2 != nil {
		return true
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
