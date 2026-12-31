// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"openwatch/internal/casc"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/datapack"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/match"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/server"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/workshop"
	"openwatch/internal/gamehost"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/logx"
	"openwatch/internal/paths"
	"openwatch/internal/tasks"
	"openwatch/internal/telemetry"
)

// newGame builds the game server of this process over the matches of the game's data, whose switches the lookup gives
// (Start gives its switch registry's, which only the local admin surface sets). The match's other settings stay as
// LoadDeps makes them: 30 s to assemble, the mode's own rules, each hero's own health, and each script's own random
// source. The server it returns is not started. The match data comes back with it, because the acts on maps read it.
func newGame(cfg Config, p paths.Paths, switches func(string) string, reports, integrityLog *telemetry.Log, log logx.Logger) (*server.Server, *collision.Library, *match.Deps, error) {
	codec, err := messages.Load(p.Data)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("game messages: %w", err)
	}
	pack := packOf(cfg, p)
	// The install the game's data is made from: the game's, unless a pack is named, which is then the only source (the
	// game's path still says which program signs in).
	install, gamePathFile := cfg.Game, p.GamePathFile
	if cfg.Pack != "" {
		install, gamePathFile = "", ""
	}
	graphs := cfg.graphs
	made := gamedata.Made{}
	if graphs == nil {
		// the graphs the matches run are made from the player's install once and kept in the pack's folder; with no
		// install, the pack's are read as they are
		if graphs, made, err = gamedata.Open(install, pack.Dir, p.Data); err != nil {
			return nil, nil, nil, fmt.Errorf("statescript graphs: %w", err)
		}
		from := "made from the game's install"
		if !made.FromInstall {
			from = "from the data pack alone, the install not read"
		}
		log.Infof("[game] graph data of build %d %s: %s", made.Build, from, made.File)
	}
	library, err := collision.NewLibrary(p.Data, pack.Collision, gamePathFile, graphs, log) // the objects' models are the graph data's
	if err != nil {
		return nil, nil, nil, fmt.Errorf("collision: %w", err)
	}
	if made.Build != 0 {
		// the map objects' physics, made from the install with the pack; without them a model is read from the install
		switch rigs, err := pack.Rigs(made.Build); {
		case err != nil:
			log.Warnf("[game] the data pack's models: %v", err)
		case rigs != nil:
			library.UseRigs(rigs)
		case made.FromInstall:
			// made once from the install and kept in the pack's folder, as the graph data: a placed entity then reads no
			// model from the install (which would stay open, ~230 MB, and starve the collector: pf1's turret ticks)
			if rigs, err := datapack.MakeRigs(install, pack, made.Build, graphs, p.Data, log); err != nil {
				log.Warnf("[game] the models' physics: %v", err)
			} else {
				library.UseRigs(rigs)
			}
		default:
			log.Warnf("[game] the data pack holds no models' physics for build %d: map objects stand without collision (openwatch data build makes them)", made.Build)
		}
	}
	deps, err := match.LoadDeps(p, graphs, library, switches, log)
	if err != nil {
		return nil, nil, nil, err
	}
	deps.Messages = codec
	deps.Workshop = workshopSource(cfg.Game)
	if cfg.Game != "" {
		deps.Workshop.Warm(deps.Graphs, log) // the first custom game with a rule set does not open the install on the tick's path
	}
	newMatch := match.NewFactory(deps).NewMatch
	if cfg.matches != nil {
		newMatch = cfg.matches(newMatch)
	}
	srv := server.New(server.Config{
		Capacity: server.Capacity{MaxMatches: cfg.MaxMatches},
		Host:     cfg.Bind, Port: cfg.GamePort, NewMatch: newMatch, Messages: codec, Log: log, ClockSteering: true,
		WarmUp: func() {
			deps.Graphs.DecodeAll()
			statescript.PrepareSites(deps.Graphs)
			driver.PrepareGraphs(deps.Graphs, deps.Encoder)
		},
		Record:         func() string { return sessionFolder(p, switches) },
		Switches:       func() map[string]string { return setSwitches(switches) },
		Latency:        server.LatencyFromEnv(os.Getenv),
		Traces:         filepath.Join(filepath.Dir(p.LogFile), "traces"),
		CatchUp:        func() bool { return switches != nil && switches(server.EnvTickCatchUp) == "on" },
		GCBetweenTicks: func() bool { return switches == nil || switches(server.EnvGCBetweenTicks) != "off" },
		GCClock:        func() bool { return switches == nil || switches(server.EnvGCClock) != "off" },
		MatchCaches:    func() bool { return switches == nil || switches(server.EnvMatchCaches) != "off" },
		HostPlays:      func() bool { return switches != nil && switches(server.EnvHostPlays) == "on" },
		MatchesPerCore: func() string {
			if switches == nil {
				return ""
			}
			return switches(server.EnvMatchesPerCore)
		},
		Pace: func() string {
			if switches == nil {
				return ""
			}
			return switches(server.EnvSendEvery)
		},
		NetSim: netSim(switches), Priority: priority(switches), SendQueue: sendQueue(switches), Telemetry: reports,
		RouteProbes: routeProbes(switches),
		OnSecurityEvent: func(ev server.SecurityEvent) {
			log.Warnf("[security] %s (%s): %s", ev.Kind, ev.Account, ev.Detail)
			if integrityLog != nil {
				integrityLog.Add(telemetry.Report{
					Time:      time.Now().UTC(),
					Source:    "game",
					Account:   ev.Account,
					Name:      "security." + ev.Kind,
					Detection: true,
					Value:     map[string]any{"kind": ev.Kind, "detail": ev.Detail},
				})
			}
		},
	})
	if floor := server.LatencyFromEnv(os.Getenv); floor > 0 {
		log.Warnf("[game] %s: every game's round trip is held to at least %v", server.EnvLatency, floor)
	}
	return srv, library, deps, nil
}

// netSim is the bad network the switch server.EnvNetSim asks for, read on every datagram; nil without switches.
func netSim(switches func(string) string) func() string {
	if switches == nil {
		return nil
	}
	return func() string { return switches(server.EnvNetSim) }
}

// sendQueue is the switch server.EnvSendQueue, read on every datagram; nil without switches (the send goroutine writes).
func sendQueue(switches func(string) string) func() string {
	if switches == nil {
		return nil
	}
	return func() string { return switches(server.EnvSendQueue) }
}

// routeProbes is the switch server.EnvRouteProbes, read on every probe; nil without switches.
func routeProbes(switches func(string) string) func() string {
	if switches == nil {
		return nil
	}
	return func() string { return switches(server.EnvRouteProbes) }
}

// priority is the CPU priority class the switch server.EnvPriority asks for, read every second; nil without switches.
func priority(switches func(string) string) func() string {
	if switches == nil {
		return nil
	}
	return func() string { return switches(server.EnvPriority) }
}

// workshopSource reads the Workshop's display names from the install of the game the server signs in (cfg.Game, also in
// pack mode: a pack holds no string assets), opened at the first match that runs a text export (OW174_WORKSHOP).
func workshopSource(game string) *match.WorkshopSource {
	return &match.WorkshopSource{Open: func() (workshop.Opener, error) {
		if game == "" {
			return nil, errors.New("no game install is known (--game) to read the Workshop's names from")
		}
		root, err := casc.GameRoot(game)
		if err != nil {
			return nil, err
		}
		return gamedata.OpenSource(root)
	}}
}

// sessionFolder is where a match made now is recorded, "" while the switch server.EnvSessionRecord is not on. It lies with the
// other logs, so the batch file of a test session copies the recordings away together with them.
func sessionFolder(p paths.Paths, switches func(string) string) string {
	if switches == nil || switches(server.EnvSessionRecord) != "on" {
		return ""
	}
	return filepath.Join(p.Logs, "sessions")
}

// setSwitches are the match switches that have a value, with it.
func setSwitches(switches func(string) string) map[string]string {
	set := map[string]string{}
	if switches == nil {
		return set
	}
	for _, name := range match.SwitchNames() {
		if value := switches(name); value != "" {
			set[name] = value
		}
	}
	return set
}

// WatchGame tells the lobby what the game server reports, until the events end or ctx does: a player whose game
// connected gets its match lobby; one that left gets the menu back and may free a place for a party that waits.
func WatchGame(ctx context.Context, l *lobby.Server, mm *matchmaker.Matchmaker, events <-chan gamehost.Event, log logx.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			applyEvent(l, mm, ev, log)
		}
	}
}

// applyEvent applies one event under the lobby's state lock. A panic in it is logged, with its stack, and ends only
// that event.
func applyEvent(l *lobby.Server, mm *matchmaker.Matchmaker, ev gamehost.Event, log logx.Logger) {
	l.LockState()
	defer l.UnlockState()
	defer func() {
		if r := recover(); r != nil {
			log.Warnf("[serve] An event of the game server failed: %v\n%s", &tasks.Panic{Value: r}, tasks.Stack())
		}
	}()
	switch e := ev.(type) {
	case gamehost.Joined:
		handlers.GameJoined(l, e)
	case gamehost.Left:
		handlers.GameLeft(l, e)
		if e.Card != 0 {
			mm.Retry(e.Card)
		}
	case gamehost.Cancelled:
		handlers.GameCancelled(l, e)
	case gamehost.TeamChanged:
		handlers.GameTeamChanged(l, e)
	case gamehost.Finished:
		handlers.GameFinished(l, e)
	case gamehost.Result:
		handlers.GameResult(l, e, time.Now())
	case gamehost.Progress:
		handlers.GameProgress(l, e)
	case gamehost.ReplaySaved:
		handlers.GameReplaySaved(l, mm, e)
	case gamehost.CameraSaved:
		handlers.GameCameraSaved(l, e)
	}
}
