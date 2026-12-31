// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package match is a match: its players, their entities, and what each player's client is told.
//
// How a player gets into the world:
//
// - When the map is loaded the client sends 21601 (and later 21602). 0.3 s later the server sends 20302 {the player
// entity}: "this is your entity". It has to come before the player's create,
// or the client does not add its command components (59, 63).
// - 0.6 s after loading, one frame creates the map's server-owned placeables (the loading screen only ends once
// they all exist), the player entity (000E.003, flags 0x3C) and the game mode entity (16B2.003).
// - Then the player's entity gets its controller's statescript (package heroselect): the HUD and the hero select
// screen. That frame puts the entity's statescript in owner mode, so small owner frames keep telling the client
// which of its commands the server has (CmFD), else it replays old key presses.
// - The hero's body comes with the pick, as in retail (OW2 traffic): the body with its movement state and an update
// of the player entity whose component 44 possesses it. A switch replaces the body under a new id in the same
// frame (the client ignores a destroyed id for 30 s).
// - The client then moves the body itself; it never tells the server where it is. The server moves a copy from the
// commands, and that copy is what the other players see.
// - In the PvP modes the first spawn starts "assemble your team": 30 s shown on the hero select screen, which stays
// open after a pick and closes when the time is up.
// - Every client also gets the other players' entities, as in retail (their team lists): each one's card (20308:
// name, icon, level), their entity with their id, and a plain frame with the team list entry 288D and their pick.
// 288D leaves enemies out of the list on the client. The entity also names their portrait frame (component 74),
// which makes the client load it: the list draws a frame only when it is loaded. On a competitive card the match
// is a ranked one (20300) and the entity carries their rank (component 29), which the list shows in place of
// level and frame.
//
// The match owns all of its state and runs on the game server's goroutine: nothing here takes a lock. Combat, the
// notices, the corrections and the hero logic see it through the small interfaces they define (arena.go).
package match

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"math/big"
	"openwatch/internal/game/archives"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/stats"
	"openwatch/internal/game/world"
	"os"
	"strconv"
	"time"

	"openwatch/internal/catalog"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/comms"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/notices"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/rulesets"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/logx"
	"openwatch/internal/version"
)

// Identifiers and flags of the entities a match makes.
const (
	// GameModeEntity is the game mode entity's id.
	GameModeEntity uint32 = 0xD0000010
)

// Timing and sizes.
const (
	retailQuanta     = world.TickMicroseconds // microseconds per command frame; 20300 must name the client's own value
	tournamentQuanta = 7000                   // tank_TournamentModeTickRate, which tournament mode turns on
	// Seconds after the client reports its map loaded.
	sendOwnEntity  = 0.3
	sendGame       = 0.4
	sendWorld      = 0.6
	sendController = 0.7 // a frame after the entity exists
	ownerAckEvery  = world.TickSeconds

	// assembleSeconds is "assemble your team" in the PvP modes: their mode graphs (0F4A, 0EC2) set the game mode
	// entity's v1303 to 30 and count it down; 288B shows it on the hero select screen as long as it is open.
	assembleSeconds = 30.0
	setupSeconds    = 45.0
	countdownVar    = 1303
	countdownEvery  = 1.0  // the screen shows whole seconds
	statsEvery      = 0.5  // seconds between updates of a player's own board numbers (component 64)
	fireEvery       = 0.04 // seconds between updates of a player's own fire meter that falls or creeps up (sendFire): every third tick
	fireStep        = 1.0  // points of a rise of the fire meter that are sent at once (sendFire)

	// botRecordDelay: the bots' creates do not fit one datagram (about 94 bytes each), so the server spreads them over
	// a few frames; their movement records start this many ticks after the creates were queued, so that none comes
	// before its create (retail never sent ch3 in an entity's create frame).
	botRecordDelay = 8

	newPlayersPerTick = 3                     // a card is about 90 bytes, and a datagram's payload at most 1230
	cardAgainTicks    = 2 / world.TickSeconds // 2 s of ticks (125)
)

// Instance types of 20300 +0x78: with 9 the team list shows each player's rank (component 29) in place of their level
// and frame.
const (
	unranked = 1
	ranked   = 9
)

// Match is one match on the game server. Its related fields sit in embedded groups, so m.bots and m.popupLast read as
// they did.
type Match struct {
	// precut cuts the list of path cuts off the tick when it changed (precutPaths).
	precut pathPrecut
	// criteriaSent are the achievement criteria told to the lobby, by account: each once per match (noteCriterion).
	criteriaSent map[[2]uint64]bool
	// presses are the press-button states on the players' bodies, by body entity and state key (wirePresses, pressedBits).
	presses map[uint32]map[[3]int]aiPress
	// statSaid is the tick each object stat event was last logged at (objectHost.AddStatEvent: the payload's pusher events
	// most one line a second each), so a test run can read how many pushed from the server log.
	statSaid map[int]int
	// crashes counts the match's recovered script panics (noteCrash); crashSink, when set, takes their records instead of the
	// crash log (tests).
	crashes   int
	crashSink func(crashRecord)
	// seekingShore leaves the mission vehicles out of the ground rays (offVehicle).
	seekingShore bool
	// heroNames are the hero records' name texts by hero, read once from the data's bodies (heroName).
	heroNames map[uint64]string
	// attachedSeen is the Attach states each held mover's statescript had on at the last frames holdAttached took it.
	attachedSeen attachMemos
	missionCrew
	bodySpawns
	senses      [2]teamSense                // what each team knows (botdecide.go)
	fogs        fogCount                    // what the fog of war hid since its last line in the log (fog.go)
	sight       sightCache                  // the fillers' sight rays, shared (botsight.go)
	events      eventRing                   // what the fillers heard and saw happen (botevents.go)
	grounds     groundCache                 // the ground round the last objectives, both teams' plans read (botpost.go)
	waySearches chan struct{}               // holds the fillers' way searches running now (botdrive.go, maxWaySearches)
	onComeBack  func(target, sender uint32) // a test's eye on the mode's orders back (0x5D1)
	deps        *Deps
	id          gamehost.MatchID
	card        uint64 // the queue card it was made for; 0 = none (the Practice Range)
	maps        catalogMap
	// seenAt is the view a shooter's volley fields are evaluated in (Player.EvaluateAsSeen), nil else.
	seenAt *seenView
	// searchNotes collects the candidates' verdicts of the search the search log runs now (logSearch), nil else.
	searchNotes *searchNotes
	// heroAIDef is the AI definition most hero bodies name (heroAI), found once; nil until asked
	heroAIDef *uint64
	// mapEntity is the map's own entity (the map asset's +0xF0, startMapEntity) once made; 0 for none.
	mapEntity uint32
	traces
	popupMemory
	assembly
	botCrew
	heroBotCrew
	objectCrew
	modeEnd
	// postGame is the end of the match: the cards and the votes for them (cards.go).
	postGame postGame
	results  []gamehost.Result // the players' results at the game over, until the server takes them (Results)
	// progress are the achievements' criteria the players met, until the server takes them (TakeProgress, achievements.go).
	progress []gamehost.Progress
	// cameraSaves are the cameras the spectators saved, until the server takes them for the lobby (TakeCameraSaves).
	cameraSaves []gamehost.CameraSaved
	// controllerReplica builds the frame of a player's controller instance for the spectators' clients (showController).
	controllerReplica *observers.Replica
	// statTable is what each stat event adds to on the players' records, read from the install's stat assets (stats.NewTable).
	statTable *stats.Table
	madeCrew
	modePlay

	// respawn is the seconds a player waits dead when its controller's graph does not bring it back (respawnSecondsOf).
	respawn float64

	controller heroselect.Controller
	tick       int
	// capRead is the rewind cap (rewindCap) and the tick it was read for: a tick's hit tests, searches and rays read it once.
	capRead capRead
	// every is the ticks between the datagrams to each client, as the runner sends them (Update; server.EnvSendEvery): retail
	// sent one every third tick, 48 ms (OW2 traffic). The statescript frames that go in them are built on those ticks only
	// (sends); bodies and scripts still run every tick.
	every int
	// gridTick is the tick the server's grid had reached when the latest datagram came (GridTick).
	gridTick int
	// bodyVolumes are the bodies' hit volumes asked for in the tick bodyVolumesTick (arena.BodyVolumes).
	bodyVolumes     map[uint32][]combat.Volume
	botVolumes      map[[2]uint64][]combat.Volume // a bot's volumes in a pose, by body and animation (arena.BotVolumes)
	bodyVolumesTick int
	posedVolumes    map[posedKey][]combat.Volume // the volumes of a model under its layers (BodyVolumes)
	crouchedVolumes map[uint64][]combat.Volume   // the volumes of a crouched body by its definition (CrouchedVolumes)
	now             float64
	reels           *reel.Views // per player slot: the records and messages of the last reelKeep ticks (reels.go)
	replay          replayState // the whole match's recording, for the Replays tab (replay.go)
	killCams        int32       // kill cam replay ids sent (killCamReel)
	cuts            []keptCut   // the kill cams written this tick (keptCut)
	goalReplay      goalReel
	potg            potgState      // the Play of the Game (potg.go)
	top             highlightState // every player's own best play and his captures (highlight.go)
	players         []*Player
	slots           int // the players' slots given out (the bots have their own, herobot.go)
	started         float64
	onLeave         func(server.Player)
	onTeam          func(server.Player)         // ReportTeams: told each player's team as it is set
	onBoot          func(server.Player, string) // ReportBoots: sends booted players home (20304 LeaveGameID)
	ended           bool
	notices         *notices.Notices
	combat          *combat.Combat
	aimWritten      bool                      // the aim statistics went out (aimstats.go)
	agreement       stats.Agreement           // what the combat does not count (TakeAgreement)
	workshop        *workshopRun              // the Workshop rule set the match drives (workshop.go), nil when none
	setup           jamcodec.Message          // the GameSetup's Workshop fields 20300 carries (ShowWorkshop), nil when none
	fire            *onfire.Rules             // the On Fire rule table
	rules           map[int]expr.Value        // the ruleset values the match plays its mode with (playedRules)
	rulesTable      *rulesets.Table           // the table that answers them in every graph of the match
	ultGraphs       map[int]bool              // which graphs have an ability on the ultimate's button (boosts.go)
	teamRules       map[int]rulesets.TeamRule // the card's premade ruleset's own rules of each team (rulesFor, CanUse)
	ruleset         uint64                    // the card's premade ruleset for the mode (STUGameRuleset), 0 for none: the GameSetup's +0xA8
	// pause is the custom game's pause (Pause, pause.go).
	pause           pauseClock
	custom          Custom                   // a custom game room's match (applyCustom); zero for any other
	customAIDue     bool                     // the room's AI players (custom.AI) differ from the match's bots (syncCustomAI)
	gameModeStarted bool                     // the owner started the custom game's mode (StartGameMode)
	worldSent       bool                     // the mode graph got the world-sent message (modeWorldSent)
	graphSwaps      graphSwaps               // the graph tables the mode's graph holds on (overrides.go)
	reviveHold      runtime.State            // the key of the combat's invincible hold of a resurrected body (holdRevived)
	criteria        heldCriteria             // the identifiers the graphs hold for entities (criteria.go)
	orders          engineOrders             // the server-only actions' orders the graphs gave (orders.go)
	voice           *comms.Voice             // the voice lines its players' heroes say (comms.go); nil: none
	seed            uint64                   // the configured or randomly chosen match seed (seedOf)
	switches        map[string]string        // the switches set when the match was made
	random          expr.Rand                // the one random stream every script of the match draws from (scriptRand)
	wheel           bound                    // the wheel choices taken and the lines logged of them (comms.go)
	usage           bound                    // the usage notices taken (comms.go)
	worn            map[uint32]int           // the voice-ring slot of each player's last press delivered (comms.go)
	communicated    map[uint32]communication // each player's last wheel choice, for the Workshop's Is Communicating
	announcer       map[uint64]float64       // stimulus ID -> last time announced (comms.go)
	selects         bound                    // the hero select's messages taken and the lines logged of the game messages (select.go)
	hovers          bound                    // the hero select pointer's messages taken (select.go hoverBurst)
	heroPicks       map[uint64]heroPick      // each hero's last pick (select.go holdPick)
	heldPicks       []heldPick               // the picks that wait for a pick of their hero to settle (select.go holdPick)
	scriptRuns      int                      // the runs of all players' controller scripts (select.go noteScriptRun)
	optionLog       logx.Limiter             // the lines logged of the hero options the clients sent (herooptions.go)
	paced           logx.Limiter             // the lines logged of commands past their pace (movement.go)
	late            logx.Limiter             // limits the log lines about velocity entries that came too late for the mover (kitmoves.go)
	afk             matchAFK                 // AFK settings, script pauses, and last tick (afk.go)
}

// traces are the files a match writes for debugging.
type traces struct {
	moveTrace   *os.File      // OW174_MOVE_TRACE
	remoteTrace *os.File      // OW174_REMOTE_TRACE
	inputs      inputRecorder // the input recording (inputrec.go)
	history     inputHistory  // the recorder's lines of the last reelKeep ticks, beside reels (history.go)
	// historyWritten closes when the last dumpHistory's file is written (off the tick); nil before the first.
	historyWritten chan struct{}
}

// popupMemory is the popup bench's memory (popup.go).
type popupMemory struct {
	popupLast string // OW174_POPUP as last looked at
	popupSeen bool
}

// assembly is "assemble your team" and setup phase in the PvP modes.
type assembly struct {
	// assembleEnds is when it ends; unset before it starts.
	assembleEnds optional[float64]
	// setupEnds is when setup phase ends; unset before setup starts.
	setupEnds optional[float64]
	phase     combat.RoundPhase
	// setupReminded has a bit for each call of the hand-written setup countdown that was voiced (stepSetupReminders).
	setupReminded uint32
	assembled     bool
	// begunAt is when the match began (its first control release, or the end of the hand-written setup), unset before; the stats
	// counted before it were dropped then (beginMatchStats).
	begunAt optional[float64]
	// gated are the statescripts the match wired, which hold the mode's message of the moment (ultimate.go).
	gated []*driver.BodyScript
	// frameRound counts the rounds of the clients' frames: Update begins one, and so does a leave or a viewer asked for its records
	// twice (RemoteMovements). What every viewer's records share (shownObject, shownMade, shownTags) holds for one round.
	frameRound int
}

// botCrew is the match's bots and what the clients have been told of them.
type botCrew struct {
	bots        []*bots.Bot
	botsGone    []*bots.Bot                    // the summoned bots their graphs took away this tick, gone after the bots' tick (sweepBots; from main)
	destroying  []uint32                       // the entities the players' body graphs destroyed this frame, taken away at its end (destroys.go)
	nextNotice  uint32                         // the next AI-spawned bot's controller id (spawnAI): never one a gone bot had
	guns        map[*bots.Bot]*botGun          // the bots' statescripts (botfire.go)
	botsShown   map[int]int                    // player slot -> the tick the bots' creates went to its queue
	plates      map[*graph.Graph][]*graph.Node // a graph's message states on guidname.MessagePlateForced (botfire.go)
	madePlated  map[plateKey]bool              // the made bodies' message states on guidname.MessagePlateForced told it (madebodies.go)
	botFlights  map[*bots.Bot]*botFlight       // the bots a push flies, with a mover each (botknock.go)
	botPriority map[*bots.Bot]int16            // the character priority a Set a priority order gave a bot (orders.go)
	botsOnMade  map[*bots.Bot]bool             // the bots standing on a made piece that carries bodies (botOnMadePiece)
	brains      map[uint32]*botBrain           // the bots' AI controllers, by controller entity (botai.go)
	botWays     map[*bots.Bot]botWayWait       // the bots that wait for their leg's way search (spareWay)
	botWayFirst *bots.Bot                      // the one that has waited longest, whose search this tick's is; nil: the first to ask
	botWaySpent bool                           // this tick's way search went
	botWay      *botWay                        // the training bot's way search that goes on a part a tick (wayPart)
}

// heroBotCrew is what the match keeps of its hero bots besides the bots themselves (herobot.go).
type heroBotCrew struct {
	botsMade        int             // for their names
	botSlotsFree    map[int]float64 // a bot slot that was held: when it may be taken again
	botBodies       map[int]uint32  // a bot slot that was held: the last body its bot had
	filled, aiSides bool            // the seats the card or the operator fills are filled (fill.go); Play vs AI's sides drawn (teams.go)
}

type catalogMap = catalog.GameMap

var _ server.Match = (*Match)(nil)

func randomID() gamehost.MatchID {
	limit := new(big.Int).Lsh(big.NewInt(1), 63)
	a, _ := rand.Int(rand.Reader, limit)
	b, _ := rand.Int(rand.Reader, limit)
	return gamehost.MatchID{a.Int64(), b.Int64()}
}

// seedOf is the match's seed: the one the settings give (Settings.VoiceSeed, OW174_SEED), else newSeed's.
func seedOf(s *Settings) uint64 {
	if s.VoiceSeed != 0 {
		return s.VoiceSeed
	}
	return newSeed()
}

// newSeed is a seed from the system's random source. The match's id goes to the clients (the lobby's messages name the match by
// it), so a seed made from it would be one a client knows.
func newSeed() uint64 {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 63))
	return n.Uint64()
}

// New makes a match on a map, for the queue card (0: none). onLeave is called with each player who leaves. The match
// keeps the switches of deps.atMatch as they are now.
func New(deps *Deps, m catalog.GameMap, card uint64, onLeave func(server.Player)) *Match {
	return NewCustom(deps, m, card, Custom{}, onLeave)
}

// NewCustom is New for a custom game room's match (Custom); the zero Custom makes the match New makes.
func NewCustom(deps *Deps, m catalog.GameMap, card uint64, custom Custom, onLeave func(server.Player)) *Match {
	return newCustom(deps, m, card, custom, nil, onLeave)
}

func newCustom(deps *Deps, m catalog.GameMap, card uint64, custom Custom, rules *preparedWorkshop, onLeave func(server.Player)) *Match {
	deps = deps.atMatch()
	ctl := heroselect.ControllerOf(m.ModeGUID)
	phase := combat.PhaseAssemble
	if ctl.IsPractice() {
		phase = combat.PhasePlaying
	}
	if _, mission := archives.HostOf(m.ModeGUID); mission && !ctl.Mission {
		ctl = heroselect.Mission() // the mode record's own controller 0xF44 over 0C90 (heroselect.Mission)
	}
	x := &Match{
		deps: deps, id: randomID(), seed: seedOf(&deps.Settings), card: card, maps: m, controller: ctl,
		started: float64(time.Now().UnixNano()) / 1e9, onLeave: onLeave, botCrew: botCrew{botsShown: map[int]int{}}, heroPicks: map[uint64]heroPick{},
		fire:     deps.Fire,
		assembly: assembly{phase: phase}, every: 1,
	}
	x.random = x.scriptRand()
	x.switches = deps.Settings.switchesOn()
	x.logf("seed %d (%s=%d replays it), build %s, switches %s", x.seed, bodyscript.EnvSeed, x.seed, version.Commit,
		switchesText(x.switches))
	if deps.Graphs != nil {
		x.statTable = stats.NewTable(deps.Graphs)
	}
	x.viewLag = deps.Records.Interpolation
	if eventlog.On && deps.Log != nil {
		eventlog.SetSink(func(line string) { x.logf("%s", line) }) // the newest match's log (the matrix runs one)
	}
	if x.fire == nil {
		x.fire = onfire.Default()
	}
	rulesCard := card
	if rulesCard == 0 {
		rulesCard = m.RulesCard
	}
	var preset rulesets.Premade
	x.rules, x.rulesTable, preset = playedRules(deps, m, rulesCard)
	x.teamRules, x.ruleset = preset.TeamRules, preset.GUID
	if team, ok := preset.TeamRules[freeForAllTeam]; m.FreeForAll && ok {
		x.teamRules = map[int]rulesets.TeamRule{0: team}
	} else if team, ok := preset.TeamRules[0]; ok && x.hasTeamParticipantSlots() &&
		m.TeamSizes[1] > 0 && len(preset.Teams) == 1 && preset.Teams[0] > 0 && len(preset.TeamRules) == 1 {
		// A duel's single asset team gives both sides the same hero pool.
		x.teamRules = map[int]rulesets.TeamRule{0: team, 1: team}
	}
	x.applyCustom(custom)
	x.criteria = heldCriteria{}
	x.respawn = respawnSecondsOf(deps.Graphs, deps.Names, m.ModeGUID)
	x.bots = deps.Bots.Make(m.MapGUID, deps.speedsOf)
	if x.rules[spawnTrainingBots] == false {
		x.bots = nil
	}
	x.startWaves()
	x.startObjects()
	x.notices = notices.New(noticeMatch{x})
	x.reels = reel.NewViews(reelKeep)
	x.startReplay()
	x.combat = combat.New(combat.Config{
		Arena: arena{x}, Movers: deps.Movers, Graphs: deps.Graphs, Encoder: deps.Encoder, Log: deps.Log,
		Mode: m.ModeGUID, Fire: x.combatFire(), RewindCap: x.rewindCap, ShownLag: x.shownLag,
		NoDamage:   func() bool { return deps.Settings.Body.Get(bodyscript.EnvNoDamage, "off") == "on" },
		Spared:     x.godMode,
		ShotLog:    func() bool { return deps.Settings.Body.Get(bodyscript.EnvShotLog, "off") == "on" },
		StateTrace: deps.Settings.StateTrace, SilentViewers: deps.Settings.NoViewerFrames, Landing: x.landing,
		Sheltered:   x.inServedRoom, // a body in its own spawn room takes no damage or push (combat.sheltered)
		Projectile:  projectileEntities{x},
		KillCamReel: x.killCamReel(deps.Messages),
		NoMods:      deps.Settings.NoCombatMods, NoAuras: deps.Settings.NoAuras,
		Damaged: x.combatDamaged, Scale: x.combatScale, Healed: x.workshopHealed, Knocked: x.workshopKnocked,
		BlastSight: deps.castCategory(deps.Names.BlastFilter()), BlastFilter: deps.Names.BlastFilter(), Names: deps.Names, WholeShare: deps.Records.Whole,
		ProjectileTravel: x.hearProjectile,
	})
	x.makePlacedBodies(x.statics.bodies)
	x.startMode()
	x.startMapEntity()
	x.loadWorkshop(rules)
	if deps.Comms != nil && !deps.Settings.NoComms {
		x.voice = comms.NewVoice(deps.Comms, expr.NewRand(x.seed))
	}
	return x
}

// ID implements server.Match.
func (m *Match) ID() gamehost.MatchID { return m.id }

// Label is the short name used in logs.
func (m *Match) Label() string { return m.id.Label() }

// Phase reports the current round phase.
func (m *Match) Phase() combat.RoundPhase { return m.phase }

// settingUp reports whether the PvP setup countdown runs.
func (m *Match) settingUp() bool { return m.phase == combat.PhaseSetup }

// playing reports whether the match is playing (setup finished or Practice Range).
func (m *Match) playing() bool { return m.phase == combat.PhasePlaying || m.controller.IsPractice() }

// MapName implements server.Match.
func (m *Match) MapName() string { return m.maps.Name }

// Card implements server.Match.
func (m *Match) Card() uint64 { return m.card }

// Started implements server.Match: when the match was made, in Unix seconds.
func (m *Match) Started() float64 { return m.started }

var _ server.FrameLogger = (*Match)(nil)

// LogFrameBits implements server.FrameLogger: OW174_FRAME_BITS was on when the match was made.
func (m *Match) LogFrameBits() bool { return m.deps.Settings.FrameBits }

// Ended implements server.Match.
func (m *Match) Ended() bool { return m.ended }

// TakeAgreement is the match's counts since the last call (server.tickTiming logs them with its window).
func (m *Match) TakeAgreement() stats.Agreement {
	counts := m.agreement
	m.agreement = stats.Agreement{}
	if m.combat != nil {
		counts.Add(m.combat.Agreement)
		m.combat.Agreement = stats.Agreement{}
	}
	return counts
}

// Ranked reports whether the match is played on a competitive card: the lobby gave its players a rank.
func (m *Match) Ranked() bool {
	for _, p := range m.players {
		if p.rank != nil {
			return true
		}
	}
	return false
}

// WaitingForPlayers implements server.Match: before hero select counts down, the players are still joining.
func (m *Match) WaitingForPlayers() bool { return !m.assembleEnds.IsSet() }

// assembling reports whether the countdown runs.
func (m *Match) assembling() bool { return m.assembleEnds.IsSet() && !m.assembled }

// Players implements server.Match: the players, not the hero bots.
func (m *Match) Players() []server.Player {
	out := make([]server.Player, 0, len(m.players))
	for _, p := range m.players {
		if p.bot == nil {
			out = append(out, p)
		}
	}
	return out
}

// AddPlayer implements server.Match. Every hand-off takes the next slot, from 0, and a slot is never given twice: the
// slots from botSlotFirst on are the hero bots', so the hand-off past the last of the players' is refused.
func (m *Match) AddPlayer(spec gamehost.PlayerSpec) (server.Player, error) {
	if m.slots >= botSlotFirst {
		return nil, gamehost.ErrMatchFull
	}
	hero, ok := m.deps.Heroes.Get(spec.Hero)
	if !ok {
		hero = m.deps.Heroes.Fallback() // a hand-off that names no hero of the roster (none picked yet)
	}
	// A custom room's hero roster (Settings > Heroes) that leaves the hero out: the body until the pick is the first hero
	// the roster gives. Before, a room of Bastion alone spawned its players as Soldier: 76 (a hosted server, 2026-11-24).
	if !m.rosterAllows(spec.Team, hero.GUID) {
		for _, h := range m.deps.Heroes.All() {
			if !h.NPC && m.rosterAllows(spec.Team, h.GUID) {
				hero = h
				break
			}
		}
	}
	quanta := int(retailQuanta)
	if spec.Tournament {
		quanta = tournamentQuanta
	}
	p := newPlayer(m, m.slots, spec, hero, quanta)
	m.slots++
	m.keepStats(p)
	m.players = append(m.players, p)
	m.modePlayersChanged()
	m.makeRoom(p)
	m.teamSet(p)
	m.record(map[string]any{"t": "join", "p": p.name, "k": m.tick, "account": strconv.FormatUint(spec.Account, 10), "team": spec.Team, "hero": "0x" + hex(spec.Hero)})
	return p, nil
}

func (m *Match) modePlayersChanged() {
	// Owner End Match does not send the results signal that closes the FFA roster watcher.
	if m.over() && m.IsCustom() && m.maps.FreeForAll {
		return
	}
	if r := m.modePlay.mode; r != nil {
		r.PlayersChanged()
	}
}

// ReportTeams implements server.TeamReporter: f is told each player's team as the match sets it, at its seat (AddPlayer)
// and at every change (changeTeam), the only two places a player's team is set. It runs on the match's goroutine and must
// not wait.
func (m *Match) ReportTeams(f func(server.Player)) { m.onTeam = f }

var (
	_ server.BootReporter  = (*Match)(nil)
	_ server.AFKPauseTaker = (*Match)(nil)
)

// ReportBoots implements server.BootReporter: f sends a booted player back to the menu (20304 LeaveGameID).
func (m *Match) ReportBoots(f func(server.Player, string)) { m.onBoot = f }

// teamSet tells ReportTeams' function the player's team as it is now.
func (m *Match) teamSet(p *Player) {
	if m.onTeam != nil && p.bot == nil {
		m.onTeam(p)
	}
}

// keepStats moves the board stats from the player's old seat. A competitive rejoin moves them when the game connects.
func (m *Match) keepStats(p *Player) {
	if p.spectator() {
		return
	}
	for i := len(m.players) - 1; i >= 0; i-- {
		old := m.players[i]
		if old.bot != nil || !old.gone || old.account != p.account || old.spectator() || old.stats == nil || old.rejoinFrom != nil {
			continue
		}
		if old.dropped && !old.filed && m.Ranked() {
			p.rejoinFrom = old
			return
		}
		p.stats, old.stats = old.stats, p.stats
		p.filed = old.filed
		return
	}
}

// Connected implements server.Connector.
func (m *Match) Connected(sp server.Player) {
	p := m.playerOf(sp)
	if p == nil || p.rejoinFrom == nil {
		return
	}
	old := p.rejoinFrom
	p.rejoinFrom = nil
	p.stats, old.stats = old.stats, p.stats
	p.afk.noXP, p.afk.noXPCanReset = old.afk.noXP, old.afk.noXPCanReset
	p.heroSince = m.now
	if old.loadedAt.IsSet() || old.playedBefore.IsSet() {
		p.playedBefore.Set(old.playedFor(m.now))
	}
}

// FreePlaces implements server.Match: places left per team, the mode's team sizes less the players still in the
// match (one entry for free for all), and none past the hand-offs the match has slots left for. A hero bot takes no
// place. A match its mode graph has declared over has none: its players are about to be sent home (modeend.go).
func (m *Match) FreePlaces() []int {
	if m.over() {
		return make([]int, len(m.teamPlaces()))
	}
	return m.teamPlaces()
}

func (m *Match) teamPlaces() []int {
	playing := 0
	perTeam := [2]int{}
	for _, p := range m.players {
		if p.gone || p.bot != nil {
			continue
		}
		playing++
		if p.team >= 0 && p.team < 2 {
			perTeam[p.team]++
		}
	}
	sizes := m.maps.TeamSizes
	room := botSlotFirst - m.slots
	if m.maps.FreeForAll {
		return []int{min(sizes[0]-playing, room)}
	}
	places := []int{min(sizes[0]-perTeam[0], room), min(sizes[1]-perTeam[1], room)}
	for team := range places {
		if m.isAITeam(team) {
			places[team] = 0 // the card gave the team to the AI: no player takes a seat there
		}
	}
	return places
}

// RolesTaken implements server.Match: per team, how many players still in the match play each role queue role.
func (m *Match) RolesTaken() []map[int]int {
	taken := []map[int]int{{}, {}}
	for _, p := range m.players {
		if !p.gone && p.role != 0 && p.team >= 0 && p.team < 2 {
			taken[p.team][p.role]++
		}
	}
	return taken
}

// Snapshot implements server.Match.
func (m *Match) Snapshot() gamehost.MatchSnapshot {
	s := gamehost.MatchSnapshot{Label: m.Label(), Match: m.id, Card: m.card, Map: m.maps.Name, Mode: m.maps.ModeName,
		Ended: m.ended, Over: m.over(), Started: m.started, Players: []gamehost.SnapshotPlayer{}, Bots: []gamehost.SnapshotBot{},
		MapGUID: m.maps.MapGUID, ModeGUID: m.maps.ModeGUID, Tick: m.tick, Bodies: m.placedBodies()}
	for _, p := range m.players {
		if p.bot != nil {
			var owner uint64
			if p.bot.owner != nil {
				owner = p.bot.owner.account
			}
			s.Bots = append(s.Bots, gamehost.SnapshotBot{Owner: owner, Name: p.name, Hero: p.hero.Name, Team: p.team + 1, Entity: p.body})
			continue
		}
		if p.gone { // a player who left keeps its entry for a rejoin: it is not in the match any more
			continue
		}
		state := "waiting"
		switch {
		case p.spawned:
			state = "playing"
		case p.out != nil:
			state = "loading"
		}
		s.Players = append(s.Players, gamehost.SnapshotPlayer{Account: p.account, Name: p.name, Hero: p.hero.Name, Team: p.team + 1, State: state})
	}
	return s
}

// Leave implements server.Match: the player's game left the match, or never came: the lobby takes the player back
// (the match chat goes), the hero bots the player asked for go, and the match ends with its last player.
func (m *Match) Leave(sp server.Player, reason string) {
	m.frameRound++ // a drop between two clients' frames changes the world the rest of them share
	p, ok := sp.(*Player)
	if !ok || p.gone {
		return
	}
	if p.bot != nil {
		m.removeBot(p)
		return
	}
	m.record(map[string]any{"t": "leave", "p": p.name, "k": m.tick, "reason": reason})
	m.finishPlayerTimedStats(p)
	m.finishMadeTimedStats(p)
	m.leaveReel(p, reason)
	m.notices.Left(noticePlayer{p})
	p.gone = true
	m.modePlayersChanged()
	p.Attach(nil)
	m.leaveReplay(p)
	m.reels.Forget(p.reelKey())
	p.spawned = false
	m.retireBodyPets(p)
	m.stopBodyScript(p)
	m.stopController(p)
	m.stopCameraScript(p)
	m.letGo(p)
	m.combat.Left(p)
	if p.hasBody {
		m.destroyForOthers(p, p.body)
	}
	m.deps.Log.Infof("[game] %s: %s %s", m.Label(), p.name, reason)
	if p.dropped {
		m.heroTime(p) // the stretch up to the drop: a rejoin goes on from its own pick (newPlayer)
	}
	if m.emptySince.IsSet() && !m.over() && !p.spectator() {
		p.spared = true // the other team has left for good: there is no one to leave behind (endWithoutTeam)
	}
	m.leaverResult(p)
	if m.onLeave != nil {
		m.onLeave(p)
	}
	m.removeBotsOf(p)
	if m.teamEmptied(p) {
		m.Cancel(false)
	}
	for _, other := range m.players {
		if !other.gone && other.bot == nil {
			return
		}
	}
	if !m.over() {
		m.finalDrops() // no one is left to rejoin: the drops are final (the game over noted them already)
	}
	m.ended = true
	m.logf("the match ends with its last player: %d script failures", m.crashes)
	m.inputs.close() // the last human left: the recording is complete
	m.closeTraces()
	m.writeAimStats()
}

// letGo drops what the entry of a player who left (or a bot taken away) holds that nothing reads again: its hero filter states,
// whose keys hold its retired controller's component (canUse asks no gone player: playerOf), its Workshop component (stepWorkshop
// runs no gone player) and its highlight's reel (highlightSendTo sends a gone player none). Its board stats stay (keepStats).
func (m *Match) letGo(p *Player) {
	p.heroFilters = heroselect.Filters{}
	if m.workshop != nil {
		delete(m.workshop.comps, p)
	}
	for _, pl := range m.top.plays {
		if pl.player == p {
			pl.reel, pl.heroes = nil, nil
		}
	}
}

var _ server.Retirer = (*Match)(nil)

// Retire implements server.Retirer: a restart put a new match in this one's place and moved its players on without their
// leaving it, so the last leave never comes. Its files close as at that leave (the input recording, which the new match goes on
// in under the same id, gets its last lines before the new one's; the traces) and its aim statistics are written; it reads as
// ended, so the server's session recording of it ends and nothing keeps the match. No result is noted: its players play on.
func (m *Match) Retire() {
	m.ended = true
	m.inputs.close()
	m.closeTraces()
	m.writeAimStats()
}

func (m *Match) logf(format string, args ...any) {
	m.deps.Log.Infof("[game] %s: %s", m.Label(), fmt.Sprintf(format, args...))
}

func (m *Match) warnf(format string, args ...any) {
	m.deps.Log.Warnf("[game] %s: %s", m.Label(), fmt.Sprintf(format, args...))
}

var _ = binary.LittleEndian
