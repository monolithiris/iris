// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"
	"fmt"
	"maps"
	"openwatch/internal/game/aimsheet"
	"openwatch/internal/game/breakables"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"openwatch/internal/catalog"
	"openwatch/internal/game/archives"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/comms"
	"openwatch/internal/game/correction"
	"openwatch/internal/game/heroptions"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/models"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/pools"
	"openwatch/internal/game/rayfilter"
	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/ids"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/server"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stats"
	"openwatch/internal/gamehost"
	"openwatch/internal/logx"
	"openwatch/internal/paths"
)

// SwitchNames are the names of every switch the game server reads, sorted: the match's and its parts' (bodyscript) and the
// session recording's (server.EnvSessionRecord), the tick catch-up (server.EnvTickCatchUp), the bad network (server.EnvNetSim), the
// collections between the ticks (server.EnvGCBetweenTicks), those by the clock (server.EnvGCClock), the matches' caches (server.EnvMatchCaches), the room for the host's own game (server.EnvHostPlays), the matches a core (server.EnvMatchesPerCore), the CPU priority (server.EnvPriority), the send queue
// (server.EnvSendQueue), the send rate (server.EnvSendEvery) and the launchers' route probes (server.EnvRouteProbes).
func SwitchNames() []string {
	names := []string{
		bodyscript.EnvNoDamage, bodyscript.EnvGodMode, bodyscript.EnvShotLog, bodyscript.EnvStateTrace, bodyscript.EnvFrameBits,
		bodyscript.EnvMoveTrace, bodyscript.EnvRemoteTrace, bodyscript.EnvVMTrace, bodyscript.EnvWithholdStates, bodyscript.EnvPopup, bodyscript.EnvCorrection,
		bodyscript.EnvNoMade, bodyscript.EnvNoPlayScript, bodyscript.EnvNoTargetSearch, bodyscript.EnvNoAuras,
		bodyscript.EnvNoCombatMods, bodyscript.EnvNoComms, bodyscript.EnvNoReplays, bodyscript.EnvWorkshop, bodyscript.EnvModePicks,
		bodyscript.EnvSeed, bodyscript.EnvLandingHold, bodyscript.EnvFrameBurst, bodyscript.EnvCommandLead, bodyscript.EnvHandover,
		bodyscript.EnvKeepCutPull, bodyscript.EnvFlightLostGround, bodyscript.EnvKillCamZlib, bodyscript.EnvKillCamFresh, bodyscript.EnvParallelSnapshot, bodyscript.EnvRewindCap, bodyscript.EnvShownDelay, bodyscript.EnvClickCheck, bodyscript.EnvFog, server.EnvSessionRecord, server.EnvTickCatchUp, server.EnvNetSim,
		server.EnvGCBetweenTicks, server.EnvGCClock, server.EnvMatchCaches, server.EnvHostPlays, server.EnvMatchesPerCore, server.EnvPriority, server.EnvSendQueue, server.EnvSendEvery, server.EnvRouteProbes,
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// SwitchHelp is what a test switch of SwitchNames does: bodyscript.Helps, and the session recording's.
func SwitchHelp(name string) (bodyscript.Help, bool) {
	if name == server.EnvSessionRecord {
		return bodyscript.Help{Group: bodyscript.GroupTraces, Choices: []string{"on"},
			Text: `Record every match that starts while this is on under logs\sessions, for the replay. The files hold the session keys.`}, true
	}
	if name == server.EnvTickCatchUp {
		return bodyscript.Help{Group: bodyscript.GroupExperiments, Choices: []string{"on"},
			Text: "Run the ticks a stall of the server left behind (up to 2 s) instead of skipping them, so the mode's timers keep real time (a replay's round start)."}, true
	}
	if name == server.EnvGCBetweenTicks {
		return bodyscript.Help{Group: bodyscript.GroupExperiments, Choices: []string{"off"},
			Text: "Leave the garbage collector to start its collections inside a tick where the heap reaches the runtime's trigger, instead of between the ticks."}, true
	}
	if name == server.EnvGCClock {
		return bodyscript.Help{Group: bodyscript.GroupExperiments, Choices: []string{"off"},
			Text: "Let the garbage collector take every idle processor thread again, instead of a quarter of the threads alone, so that matches wait for one. Read all the time, so it applies at once. A server built without tools/build.py always does this."}, true
	}
	if name == server.EnvMatchCaches {
		return bodyscript.Help{Group: bodyscript.GroupExperiments, Choices: []string{"off"},
			Text: "Let the matches run on every processor, instead of each on those behind one of the machine's last-level caches (a machine with one such cache does nothing either way). Read all the time, so it applies at once."}, true
	}
	if name == server.EnvHostPlays {
		return bodyscript.Help{Group: bodyscript.GroupExperiments, Choices: []string{"on", "off"},
			Text: "Leave half of the processor to a game the host plays on this machine (the half with the larger last-level cache, where there are two): the server keeps to the other half and takes on matches for its cores alone. Read every second."}, true
	}
	if name == server.EnvMatchesPerCore {
		return bodyscript.Help{Group: bodyscript.GroupExperiments, Choices: []string{"1", "1.25", "1.5", "1.75", "2"},
			Text: "How many full matches the server takes on for each processor core (not set: 1). More matches make skipped ticks likelier. Memory and the running matches' skipped ticks still refuse a new match. Read as each match is made; running matches go on."}, true
	}
	if name == server.EnvNetSim {
		return bodyscript.Help{Group: bodyscript.GroupExperiments,
			Text: "PING,JITTER,LOSS (e.g. 100,15,0.01; 0,0,0 is none): a bad network on the game socket, both ways (ms, ms, share lost); read on every datagram, so it applies at once."}, true
	}
	if name == server.EnvSendEvery {
		return bodyscript.Help{Group: bodyscript.GroupExperiments, Choices: []string{"1", "2", "3", "auto"},
			Text: "The ticks between the datagrams to each client, read every tick (not set: 1, every tick): 2 or 3 sends every second or third; auto every second only while a match's ticks cost more than 15 ms over a second, until they cost under 12 ms (each rate held 3 s at least). The clients' view delay grows by the gap."}, true
	}
	if name == server.EnvSendQueue {
		return bodyscript.Help{Group: bodyscript.GroupExperiments, Choices: []string{"on", "off"},
			Text: "Who writes the datagrams to the socket: on (or not set) one goroutine of the server, fed by the matches, so a slow send holds up no tick; off each match on its own tick, as before. Read on every datagram."}, true
	}
	if name == server.EnvPriority {
		return bodyscript.Help{Group: bodyscript.GroupExperiments, Choices: []string{"above", "high", "normal"},
			Text: "The server process's CPU priority class on Windows (above, high or normal; not set: as it started), read every second: above puts its threads before a game played on the same machine."}, true
	}
	if name == server.EnvRouteProbes {
		return bodyscript.Help{Group: bodyscript.GroupExperiments, Choices: []string{"on", "off"},
			Text: "The launchers' route probes: on (or not set) the server answers them, so a joining launcher picks the fastest of several routes to it and carries the game's datagrams; off every game comes straight to the server, as before. Read on every probe."}, true
	}
	help, ok := bodyscript.Helps[name]
	return help, ok
}

// LoadDeps loads the game data and makes what every match shares. The caller brings graphs, the statescript graphs of the
// install (internal/game/gamedata), which also give the health packs' pads (packs.Pads, mapObjects in objects.go), and
// library, the maps' collision. switches gives a switch by its name, empty for one that is not set; a nil function sets
// none. It is asked while matches run, and when a match is made for the ones a match keeps (atMatch).
func LoadDeps(p paths.Paths, graphs *graph.Store, library *collision.Library, switches func(string) string, log logx.Logger) (*Deps, error) {
	if library == nil {
		return nil, errors.New("match: no collision library")
	}
	heroTable, err := catalog.LoadGameHeroes(p.Data)
	if err != nil {
		return nil, fmt.Errorf("game heroes: %w", err)
	}
	if graphs == nil {
		return nil, errors.New("match: no graph data")
	}
	encounter, err := archives.LoadEncounter(p.Data)
	if err != nil {
		return nil, fmt.Errorf("encounter: %w", err)
	}
	constants, roleTable := clientconst.Default(), roles.Default() // the version's tables, chosen here once for every part
	movers := mover.NewMovers(graphs, mover.Config{Constants: constants, Roles: roleTable})
	// A player or a bot can be put in any of these bodies, so each needs its definition's mover.
	for _, body := range graphs.BodyGUIDs() {
		if _, err := movers.Data(body); err != nil && !graphs.Bodies()[body].NPC { // an NPC may be a body with no walking (Find)
			return nil, fmt.Errorf("movers: %w", err)
		}
	}
	table, err := codecs.Load(p.Data)
	if err != nil {
		return nil, fmt.Errorf("statescript codecs: %w", err)
	}
	spawners, err := bots.LoadTable(p.Data)
	if err != nil {
		return nil, fmt.Errorf("bots: %w", err)
	}
	names := expr.NewNames(ids.Default(), roleTable, constants)
	maps, err := catalog.LoadGameMaps(p.Data, NewInstallMaps(graphs, names))
	if err != nil {
		return nil, fmt.Errorf("game maps: %w", err)
	}
	objects, err := mapobjs.LoadTable(p.Data, graphs, names)
	if err != nil {
		return nil, fmt.Errorf("map objects: %w", err)
	}
	breakable := breakables.FromStore(graphs)
	boardStats, err := stats.Load(p.Data)
	if err != nil {
		return nil, fmt.Errorf("stats: %w", err)
	}
	commTables, err := comms.Parse(graphs.Comms())
	if err != nil {
		return nil, fmt.Errorf("communication: %w", err)
	}
	rayFilters, err := rayfilter.Parse(graphs.RayFilters())
	if err != nil {
		return nil, err
	}
	rayReceivers, err := rayfilter.ParseReceivers(graphs.RayReceivers())
	if err != nil {
		return nil, err
	}
	fire, err := onfire.Load(p.Data)
	if err != nil {
		return nil, fmt.Errorf("on fire: %w", err)
	}
	options, err := heroptions.Load(p.Data)
	if err != nil {
		return nil, fmt.Errorf("hero options: %w", err)
	}
	achievements, err := catalog.LoadAchievements(p.Data)
	if err != nil {
		return nil, err
	}
	items, err := catalog.LoadItems(p.Data)
	if err != nil {
		return nil, fmt.Errorf("lobby items: %w", err)
	}
	botSkins := map[uint64][]gamehost.Skin{}
	for _, u := range items.All() {
		if u.Type != "Skin" || u.SkinTheme == 0 || u.Hero == "" {
			continue
		}
		hero, ok := items.HeroByName(u.Hero)
		if !ok {
			continue
		}
		botSkins[hero] = append(botSkins[hero], gamehost.Skin{Theme: int(u.SkinTheme)})
	}
	if switches == nil {
		switches = func(string) string { return "" }
	}
	body := bodyscript.NewSettings(switches)
	corrector := correction.New(body)
	if log != nil {
		corrector.Warnf = log.Warnf
		log.Infof("correction mode: %s", corrector.Mode())
	}
	// The graph data holds the aim sheets the install would give (graphmap.AimSheets), posing every bone as the install's do, bit
	// for bit (aimsheet.TestPackedAimSheetsPoseAsTheInstall): read from it, the install is not opened for them, which kept about
	// 135 MB of its manifests and bundles live (heap profile, 2026-12-02).
	aimRoot := library.GameRoot
	if graphs.AimSheets() > 0 {
		aimRoot = nil
	}
	deps := &Deps{
		BotSkins: botSkins, Encounter: encounter, Heroes: heroTable, Spawnable: spawnableHeroes(heroTable, graphs), Maps: maps, Movers: movers, Collision: library, Graphs: graphs, Models: models.New(graphs), AimSheets: aimsheet.New(aimRoot, graphs),
		RayFilters: rayFilters, RayReceivers: rayReceivers, Casts: ReadCastNumbers(constants), Records: ReadRecordNumbers(constants),
		ClipBit: int(constants.Word("match.kill_floor.clip_bit")), MadeKind: constants.Word("entities.kind"), ClientLead: constants.Ticks("commands.client_lead"),
		Flights: ReadFlightNumbers(constants),
		Names:   names,
		Encoder: &statescript.Encoder{Codecs: table}, Bots: spawners, Objects: objects, Breakables: breakable, Stats: boardStats, Pools: pools.New(graphs, log),
		Comms: commTables, Fire: fire, HeroOptions: options, Achievements: achievements,
		Settings: Settings{
			Body: body, Corrector: corrector,
			Withheld: driver.ParseWithheld(body.Get(bodyscript.EnvWithholdStates, "none")),
		},
		Log: log, MoveTracePath: filepath.Join(p.Logs, "move_trace.csv"), InputsDir: inputsDir(p.Logs), CrashLogPath: filepath.Join(p.Logs, "crashes.jsonl"),
		ReplaysDir: p.ReplaysIncoming,
	}
	deps.AimSheets.Log = log
	deps.AimSheets.Warm() // an install to read opens in the background (about 2 s): a held entity's first aimed pose does not wait
	if log != nil {
		log.Infof("aim sheets: from the %s (graph data holds %d)", deps.AimSheets.From(), graphs.AimSheets())
	}
	return deps.atMatch(), nil
}

// atMatch is a copy of the deps for a match made now: the switches a match keeps for its life are read again, so one set
// since the last match takes effect in the next. A switch that is not set leaves the value the deps have; one that is set
// is read as it always was: OW174_WITHHOLD_STATES, and only the exact words of OW174_STATE_TRACE, OW174_FRAME_BITS
// and the parts turned off (offSwitches: `on` turns one off); OW174_SEED, a number other than 0, is the match's seed.
func (d *Deps) atMatch() *Deps {
	c := *d
	s := &c.Settings
	if s.Body == nil {
		return &c
	}
	if s.Body.Text(bodyscript.EnvWithholdStates) != "" {
		s.Withheld = driver.ParseWithheld(s.Body.Get(bodyscript.EnvWithholdStates, "none"))
	}
	if text := s.Body.Text(bodyscript.EnvStateTrace); text != "" {
		s.StateTrace = text == "on"
	}
	if text := s.Body.Text(bodyscript.EnvFrameBits); text != "" {
		s.FrameBits = text == "on"
	}
	for _, part := range s.offSwitches() {
		if text := s.Body.Text(part.name); text != "" {
			*part.off = text == "on"
		}
	}
	if text := strings.TrimSpace(s.Body.Text(bodyscript.EnvWorkshop)); text != "" {
		s.WorkshopFile = text
	}
	if text := strings.TrimSpace(s.Body.Text(bodyscript.EnvModePicks)); text != "" {
		s.ModePicks = ParseModePicks(text)
	}
	if seed, err := strconv.ParseUint(strings.TrimSpace(s.Body.Text(bodyscript.EnvSeed)), 0, 64); err == nil && seed != 0 {
		s.VoiceSeed = seed
	}
	return &c
}

// switchesOn are the switches of SwitchNames that are set, by name, as the lookup gives them (none: an empty map).
func (s *Settings) switchesOn() map[string]string {
	on := map[string]string{}
	if s.Body == nil {
		return on
	}
	for _, name := range SwitchNames() {
		if text := s.Body.Text(name); text != "" {
			on[name] = text
		}
	}
	return on
}

// switchesText is switches as NAME=value, sorted by name and separated by spaces; "none" when it is empty.
func switchesText(switches map[string]string) string {
	if len(switches) == 0 {
		return "none"
	}
	var parts []string
	for _, name := range slices.Sorted(maps.Keys(switches)) {
		parts = append(parts, name+"="+switches[name])
	}
	return strings.Join(parts, " ")
}

// offSwitch is a switch that turns a part of the match off, and the setting it sets.
type offSwitch struct {
	name string
	off  *bool
}

// offSwitches are the parts of the match a switch turns off.
func (s *Settings) offSwitches() []offSwitch {
	return []offSwitch{
		{bodyscript.EnvNoMade, &s.NoMadeEntities}, {bodyscript.EnvNoPlayScript, &s.NoPlayScript},
		{bodyscript.EnvNoTargetSearch, &s.NoTargetSearch}, {bodyscript.EnvNoAuras, &s.NoAuras},
		{bodyscript.EnvNoCombatMods, &s.NoCombatMods}, {bodyscript.EnvNoComms, &s.NoComms},
		{bodyscript.EnvNoReplays, &s.NoReplays},
	}
}
