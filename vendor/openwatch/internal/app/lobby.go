// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/logx"
	"openwatch/internal/paths"
	"openwatch/internal/services"
	"openwatch/internal/signin"
	"openwatch/internal/tasks"
	"openwatch/internal/workshopcodes"
)

// newLobby loads the lobby's data and builds the lobby, its services, handlers and matchmaker, over the sign-in store
// and the game host; maps are the game server's (match.Deps.Maps: the client's list as the install has it). Its calls to the game
// server and its matchmaker's timers end with ctx.
// signer signs the voice credentials (startVoice), nil for none; rooms takes players out of the built-in voice server's
// rooms, nil for none.
func newLobby(ctx context.Context, cfg Config, p paths.Paths, store *signin.Store, games Games, game gamehost.GameHost, maps *catalog.GameMaps, spawnable *catalog.GameHeroes, operator matchmaker.Settings, signer lobby.Voice, rooms lobby.VoiceRooms, log logx.Logger) (*lobby.Server, *matchmaker.Matchmaker, error) {
	raw, err := os.ReadFile(filepath.Join(p.Data, "schemas_174.json"))
	if err != nil {
		return nil, nil, fmt.Errorf("schemas: %w", err)
	}
	schemas, err := jamcodec.Load(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("schemas: %w", err)
	}
	items, err := catalog.LoadItems(p.Data)
	if err != nil {
		return nil, nil, fmt.Errorf("items: %w", err)
	}
	heroes := spawnable // the playable heroes and the NPCs a bot can be (match.Deps.Spawnable)
	rules, err := matchmaker.LoadRules(filepath.Join(p.Data, "game_queues_174.json"))
	if err != nil {
		return nil, nil, err
	}
	clock := func() float64 { return float64(time.Now().UnixNano()) / 1e9 }
	c, err := content.New(schemas, items, clock, nil, p.Data)
	if err != nil {
		return nil, nil, fmt.Errorf("content: %w", err)
	}
	if _, err := accounts.LoadOrCreate(p.Template, log); err != nil {
		return nil, nil, fmt.Errorf("template profile: %w", err)
	}
	registry, err := accounts.NewRegistry(p.Profiles, p.Template, log)
	if err != nil {
		return nil, nil, err
	}
	if _, err := registry.Get(cfg.Account); err != nil {
		return nil, nil, fmt.Errorf("the account %q: %w", cfg.Account, err)
	}
	social := services.NewSocial(registry, c, nil, time.Now)
	seed := uint64(time.Now().UnixNano())
	loot := services.NewLootBoxEngine(c.Collection, items, rand.New(rand.NewPCG(seed, seed^0x9E3779B97F4A7C15)), log.Infof)
	shop := services.NewShopService(c.Collection, items)
	settings := lobby.Settings{
		Host:                  cfg.Bind,
		Port:                  cfg.LobbyPort,
		LoginSet:              cfg.LoginSet,
		SourceURL:             cfg.SourceURL,
		IntegrityMode:         cfg.IntegrityMode,
		IntegrityPollInterval: cfg.IntegrityPoll,
		IntegrityHandles:      cfg.IntegrityHandles,
		IntegrityDenylist:     cfg.IntegrityDenylist,
		IntegrityWindowRules:  cfg.IntegrityWindowRules,
		IntegrityStrictDLL:    cfg.IntegrityStrictDLL,
	}
	if cfg.Game != "" {
		settings.IntegrityGameDir = filepath.Dir(cfg.Game)
	}
	dllPaths := append([]string(nil), cfg.DLL...)
	dllPaths = append(dllPaths, filepath.Join(p.Root, "build", "openwatch.dll"))
	knownModules := lobby.DefaultKnownModules(dllPaths, cfg.Game)
	for _, mod := range knownModules {
		log.Infof("[integrity] Known module: %s", mod.Summary())
		if mod.Role == lobby.RoleOwnDLL {
			settings.IntegrityModules = append(settings.IntegrityModules, mod.Name)
		}
	}
	if len(settings.IntegrityModules) == 0 {
		name := "openwatch.dll"
		if len(cfg.DLL) > 0 && cfg.DLL[0] != "" {
			name = filepath.Base(cfg.DLL[0])
		}
		settings.IntegrityModules = []string{name}
	}
	l := lobby.New(settings, lobby.Deps{
		Schemas: schemas, Items: items, GameHeroes: heroes, Content: c, Loot: loot, Shop: shop, Accounts: registry,
		Social: social, SignIns: store, Log: log, Context: ctx, Game: game, Admit: lobbyAdmitFor(cfg, games), Registered: registeredOf(games),
		Voice: signer, VoiceRooms: rooms, KnownModules: knownModules,
	})
	// operator has the choices of an earlier run and the function that keeps new ones; the rest is the same for every run.
	operator.ModesPath = p.Matchmaking
	operator.FoundSeconds = matchmaker.FoundSeconds
	operator.Context = ctx
	// The event variants the server's events can swap in are maps the game plays (matchmaker played.go).
	for _, kind := range catalog.EventKinds() {
		operator.MapSwaps = append(operator.MapSwaps, c.Celebrations.MapSwaps(kind)...)
	}
	// Import Code of a retail code: kept codes under local\workshop-codes, else workshop.codes unless the switch is off.
	l.WorkshopCodes = workshopcodes.New(filepath.Join(p.Local, "workshop-codes"))
	l.WorkshopCodes.Offline = func() bool { return l.Switches != nil && l.Switches(handlers.WorkshopFetchSwitch) == "off" }
	l.CaptureDir = filepath.Join(p.Logs, "workshop-capture")
	mm := matchmaker.New(l.MatchEnv(), maps, rules, operator)
	mm.Schedule = schedule(ctx, log)
	l.Matchmaker = mm
	handlers.Register(l, mm)
	return l, mm, nil
}

// lobbyAdmitFor returns the loopback process-image admission check for the lobby listener.
// When hosting (openwatch host), the lobby accepts password-authenticated players via cryptographic jamhandshake proofs
// and answers launcher status probes, so local process-image Admit is omitted to allow OpenWatchLauncher's status probe
// and local Lobby JAM filtering proxy to reach a hosted server on the same PC. Local passwordless login (stall/RPC) and
// telemetry ingest keep admit(games) unconditionally.
func lobbyAdmitFor(cfg Config, games Games) func(net.Conn) error {
	if cfg.Hosting {
		return nil
	}
	return admit(games)
}

// schedule is the matchmaker's timer: it runs f after d unless ctx has ended, and a panic in f is logged and ends only
// that timer's work.
func schedule(ctx context.Context, log logx.Logger) func(d time.Duration, f func()) {
	return func(d time.Duration, f func()) {
		time.AfterFunc(d, func() {
			if ctx.Err() == nil {
				tasks.Contain(log, "a matchmaker timer", f)
			}
		})
	}
}
