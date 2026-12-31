// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package server is the game server: one UDP port for every match, one goroutine that owns all of their state.
//
// The lobby sends each player of a match 20600 with this server's address, a connection id of their own and two
// keys. The client then sends SYN datagrams with that id in the header until it gets SYN|ACK, and the session is
// open with its first ACK. From then on the server sends one world frame per tick; the first reliable message is
// 20300 (load the map).
//
// Datagrams go to their game by that connection id, as in the client: it routes every datagram by the id in its
// header and opens it with that connection's keys, whatever the address. All links of one game
// share one socket, so a game that goes from one match to the next sends the old connection's FIN
// and the new one's SYN from the same address; the address of a client follows its newest datagram.
//
// Everything that touches a match or a link runs on the server's own goroutine: datagrams, ticks and the calls of
// the lobby's host interface (host.go) all take turns there, so none of that state has a lock. A panic in any of them
// is logged, with where it was raised, and ends only that step or call. A panic in the goroutine that reads the socket
// ends only the reading of that datagram.
package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net"
	"net/netip"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/link"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/outbox"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/gameroute"
	"openwatch/internal/jamcodec"
	"openwatch/internal/logx"
	"openwatch/internal/tasks"
	"openwatch/internal/telemetry"
)

// DefaultHost is the address the UDP port listens on when Config.Host is empty.
const DefaultHost = "127.0.0.1"

// Timing, in the server's own units.
const (
	// TickSeconds is the length of a tick.
	TickSeconds = world.TickSeconds
	// FirstTick is the number of the first tick.
	FirstTick = 1000
	// DroppedLogSeconds: the datagrams the server drops in this time, and the reliable messages it drops from the
	// ones it takes, get one line for the whole server, with a count per reason.
	DroppedLogSeconds = 5.0
	eventBuffer       = 4096
	socketBuffer      = 4 << 20
	// receiveBuffer holds any UDP datagram whole, so a large one is counted and dropped rather than a read error.
	receiveBuffer = 64 << 10
	// tickInterval is the length of a tick in time, the default of Config.TickInterval.
	tickInterval = time.Duration(TickSeconds * float64(time.Second))
)

// Player is a player of a match as the server sees them.
type Player interface {
	Account() uint64
	Name() string
	// Describe is "Alpha (a hero's name, team 1)" for the log.
	Describe() string
	Team() int
	Role() int
	Card() json.RawMessage
	// Gone: left the match, or its game never connected.
	Gone() bool
	Spawned() bool
	// HasClient: the player's game is connected.
	HasClient() bool
	// Attach gives the player the outbox of its connected game.
	Attach(outbox.Outbox)
	// TakeCommands moves the server's copy of the body. The caller reuses the input array after the call.
	TakeCommands([]commands.Command)
}

// Match is a match as the server sees it.
type Match interface {
	ID() gamehost.MatchID
	Label() string
	MapName() string
	Card() uint64
	Ranked() bool
	Ended() bool
	Started() float64
	// AddPlayer hands a seat of the match to a player, or fails with gamehost.ErrMatchFull when there is none.
	AddPlayer(spec gamehost.PlayerSpec) (Player, error)
	Players() []Player
	// Update runs the match for one tick. every is the ticks between the datagrams to its clients from this tick on (sendPace):
	// this tick sends one when tick%every == 0, and the match builds its frames for those ticks.
	Update(now float64, tick, every int)
	// Leave takes the player out of the match; the match calls its onLeave with them.
	Leave(p Player, reason string)
	FreePlaces() []int
	RolesTaken() []map[int]int
	WaitingForPlayers() bool
	// InstanceMessage is 20300 for a player: load this map with this mode.
	InstanceMessage(p Player) jamcodec.Message
	// RemoteMovements are the movement records of the other bodies, for the player's next frame.
	RemoteMovements(p Player) []*world.EntityUpdate
	// BreakableField is the map's field of breakable props, one bit each (1 intact), as the clients are told: nil when the map has none.
	BreakableField() []byte
	// TimeDilation steers the player's command clock: none until we have its commands.
	TimeDilation(p Player, tick int) world.Dilation
	// CommandAck is the newest command frame we have from the player, for the frame's ack.
	CommandAck(p Player, tick int) uint32
	MapLoaded(p Player, now float64)
	GameMessage(p Player, value jamcodec.Message, now float64)
	SwitchHero(p Player, hero uint64, difficulty ...gamehost.Difficulty)
	// SkinChanged reports whether the player plays that hero and got a new body with the skin.
	SkinChanged(p Player, hero uint64, skin gamehost.Skin) bool
	Snapshot() gamehost.MatchSnapshot
}

// TeamReporter is a match that tells the server each player's team as it sets it: when the player is seated and at every
// change after. The server passes each on to the lobby as gamehost.TeamChanged (runner.teamSet), so the lobby never asks
// for a team.
type TeamReporter interface {
	// ReportTeams sets the function the match tells, on its own goroutine; it must not wait.
	ReportTeams(f func(p Player))
}

// BootReporter is a match that asks the server to send a booted player back to the menu (20304 LeaveGameID).
type BootReporter interface {
	ReportBoots(f func(p Player, reason string))
}

// AFKPauseTaker is a match that accepts client inactivity pause heartbeats (21627 PauseAFKID).
type AFKPauseTaker interface {
	PauseAFK(p Player, seconds float64)
}

// PaceReporter is an optional Player interface reporting how many commands were rejected
// by command-frame pacing since the last call.
type PaceReporter interface {
	TakePaceRejects() int
}

// Tester is a match that takes the test commands of gamehost.GameHost (FillUltimate, SetRemainingTime, SpawnBot, RemoveBots) for one of
// its players. A match that is not one answers them with gamehost.ErrNoTests.
type Tester interface {
	FillUltimate(p Player, share float64) (gamehost.Ultimate, error)
	SetRemainingTime(p Player, seconds float64, options ...gamehost.PhaseOptions) (gamehost.PhaseTime, error)
	SpawnBot(p Player, hero uint64, options ...gamehost.BotOptions) (gamehost.Bot, error)
	// RemoveBots takes away the bots the player spawned and returns how many.
	RemoveBots(p Player) int
}

// SelfKiller is the optional test command of a Tester match that kills the player's hero where it stands, the way a kill
// volume does (no killer: their own death). The hero sweep dies by it on a map with no drop to walk off.
type SelfKiller interface {
	KillSelf(p Player) error
}

// Teleporter is the optional test command of a Tester match that puts the player's living hero at a place, at rest
// (tools/autotest.py's teleport line).
type Teleporter interface {
	Teleport(p Player, position [3]float64) error
}

// Facer is the optional test command of a Tester match that turns the view of the player's living hero to a facing
// (gamehost.FaceAim): the message the client turns its view by when a body is placed (25009), and the mover's angles at once.
type Facer interface {
	Face(p Player, aim gamehost.FaceAim) (gamehost.Facing, error)
}

// HeroRestorer is the optional test command of a Tester match that gives the player's living hero back what a fight took: its
// pools up to share of their maximum by a health pack's heal (HealPlayer), and its abilities' running cooldowns set to 0 as
// the Workshop's Set Ability Cooldown sets them (ClearCooldowns: every ability with button 0, else the one on that logical
// button).
type HeroRestorer interface {
	HealPlayer(p Player, share float64) (gamehost.Health, error)
	ClearCooldowns(p Player, button int) (gamehost.Cooldowns, error)
}

// Booster is the optional test command of a Tester match that keeps a boost on a player's hero until it is used again.
type Booster interface {
	ToggleBoost(p Player, boost gamehost.Boost, name string) (gamehost.Boosted, error)
}

// GameEnder is the optional test command of a Tester match that ends the match for the player's team by its mode's graph.
type GameEnder interface {
	EndGame(p Player, end gamehost.GameEnd) error
}

// BotKiller is the optional test command of a Tester match that makes a kill between the player's hero and an enemy hero bot
// the player spawned, through the real damage path (the bot kills the player when playerDies, else the player kills the bot).
// The hero sweep uses it so the kill-feed, elimination and "killed by an enemy hero" graphs run.
type BotKiller interface {
	KillWithEnemyBot(p Player, playerDies bool) error
}

// BotPresser is the optional test command of a Tester match that makes the player's ally hero bot hold buttons for a number of
// ticks, facing the player's hero. The hero sweep's resurrect step has an allied Mercy bot raise the dead hero by it.
type BotPresser interface {
	PressWithAllyBot(p Player, buttons, ticks int) error
	// PressWithBot: the bot the player spawned that press.Which picks holds press.Buttons (gamehost.BotTester's PressBot).
	PressWithBot(p Player, press gamehost.BotPress) (gamehost.Bot, error)
	// FillBotUltimate: the ultimate of the bot the player spawned that which picks is filled to share of its cost.
	FillBotUltimate(p Player, which gamehost.BotWhich, share float64) (gamehost.Ultimate, error)
	// HurtBots: the bots the player spawned that which picks (all of them without an entity) go down to share of their pools.
	HurtBots(p Player, which gamehost.BotWhich, share float64) ([]gamehost.Bot, error)
	// HealBots: the bots the player spawned that which picks go up to share of their pools by a health pack's heal.
	HealBots(p Player, which gamehost.BotWhich, share float64) ([]gamehost.Bot, error)
	// TeleportBots: the bots the player spawned that which picks are put at position, at rest (gamehost.BotTester's TeleportBots).
	TeleportBots(p Player, which gamehost.BotWhich, position [3]float64) ([]gamehost.Bot, error)
}

// ModeVarSetter is the optional test command of a Tester match that writes a variable of its game mode entity, as the mode's own
// graphs write it (a test run jumps the Tutorial to a step by its step variable 0x1721, TutorialCurrentPhase).
type ModeVarSetter interface {
	SetModeVar(p Player, id int, value float64) (gamehost.ModeVar, error)
}

// ModeStateJumper is the optional test command of a Tester match that jumps a graph its game mode entity runs to one of its
// states, as the graph would reach it (a test run puts the Tutorial into a lesson of a step, 0xB58's Visor phase).
type ModeStateJumper interface {
	JumpModeState(p Player, graph, node int) (gamehost.ModeState, error)
	// PassModeVar plays the mode's graph that writes the variable's next value on to that write (a test run passes the
	// Tutorial's steps one by one, each handing on what its lessons send).
	PassModeVar(p Player, id int) (gamehost.ModeState, error)
}

// BotController is the optional surface of a match that lets a player steer a hero bot (gamehost.GameHost's Puppet) and take
// away the one it steers or aims at (RemoveBot). A match that is not one answers them with gamehost.ErrNoTests.
type BotController interface {
	Puppet(p Player) (gamehost.Puppeting, error)
	RemoveBot(p Player) (gamehost.Bot, error)
}

// SideChooser is a match whose mode may have attackers and defenders, between which a player may choose. A match that is not one answers
// with gamehost.ErrNoSides.
type SideChooser interface {
	ChooseSide(p Player, side gamehost.Side) (gamehost.SideChoice, error)
}

// TeamChanger is a match that moves a player to team 0 or 1 (gamehost.GameHost's ChangeTeam). A match that is not one has no
// such team (gamehost.ErrNoTeam).
type TeamChanger interface {
	ChangeTeam(p Player, team int) error
}

// Pauser is a match that its players may pause (21619, the in-match menu's Pause Match): a custom game's, by its owner. A
// match that is not one ignores the request.
type Pauser interface {
	// Pause pauses the match (on) or resumes it.
	Pause(p Player, on bool)
	// Paused reports whether the match is paused.
	Paused() bool
}

// Connector is a match that is told when a player's game link opens.
type Connector interface {
	Connected(p Player)
}

// Disconnecter is a match that is told when a player's game drops (its link closed or went silent) without the server
// having sent it home: a custom game pauses on it (Pause Game on Player Disconnect). It is told before Leave.
type Disconnecter interface {
	Disconnected(p Player)
}

// FrameLoser is a match that keeps what each client has of the others' movement records, and is told of a frame that did not reach it.
type FrameLoser interface {
	FrameLost(p Player, tick uint32)
}

// MovementsReuser is a match that makes a player's next records in the room of the last ones, once it is told that no one reads those
// any more: the frame of what RemoteMovements gave for the player is sent, or is not sent at all.
type MovementsReuser interface {
	MovementsSent(p Player)
}

// FrameArriver is a match told, before the commands of each datagram, the newest frame that datagram's acknowledgement newly shows
// reached the client: the client predicted those commands with that frame's movement records and no later frame's.
type FrameArriver interface {
	FrameArrived(p Player, tick uint32)
}

// WheelTaker is a match that takes the choices of the communication wheel (21608). A match that is not one ignores them.
type WheelTaker interface {
	WheelChoice(p Player, value jamcodec.Message)
}

// HeroOptionsTaker is a match that takes the player's hero options (21604). A match that is not one ignores them.
type HeroOptionsTaker interface {
	HeroOptions(p Player, value jamcodec.Message)
}

// SettingTaker is a match that takes the persisted settings a player changes in the match (21623). A match that is not
// one ignores them.
type SettingTaker interface {
	ChangeSetting(p Player, value jamcodec.Message)
}

// CameraSaver is a match that takes a spectator's camera saves (21620, SaveCameraBookmark). A match that is not one ignores
// them.
type CameraSaver interface {
	SaveCamera(p Player, value jamcodec.Message)
}

// SpectateOptionsTaker is a match that takes a spectator's options (42700, SetLocalPlayerSpectateOptions). A match that is
// not one ignores them.
type SpectateOptionsTaker interface {
	SpectateOptions(p Player, value jamcodec.Message)
}

// HighlightRequester is a match that takes the players' capture requests (21622, the capture key). A match that is not one
// leaves them unanswered.
type HighlightRequester interface {
	RequestHighlight(p Player, value jamcodec.Message)
}

// MovieCompletionTaker receives the owner's report that its movie presentation ended.
type MovieCompletionTaker interface {
	MovieComplete(p Player, owner uint32, movie uint64)
}

// CardVoter is a match that counts votes on the post-game cards (25700); any other match drops them.
type CardVoter interface {
	CardVote(p Player, value jamcodec.Message)
}

// FrameLogger is a match whose games have the bits after each datagram's commands logged (OW174_FRAME_BITS): the match
// says so once for its life, and the game server asks once when a game connects.
type FrameLogger interface {
	LogFrameBits() bool
}

// NewMatchFunc makes a match. onLeave is called with each player who leaves it.
type NewMatchFunc func(spec gamehost.MapSpec, card uint64, onLeave func(Player)) (Match, error)

// Config is how a Server is made.
type Config struct {
	Host     string // the address the UDP port listens on (DefaultHost)
	Port     int    // 0: any free port
	NewMatch NewMatchFunc
	// Messages reads and writes the game link's messages.
	Messages *messages.Codec
	Log      logx.Logger
	// Timeouts; zero means the default.
	Silence      time.Duration // the client sends at least every 250 ms; after this long it is gone
	HandoffWait  time.Duration // a game that has not connected this long after its 20600 is not coming
	LeaveGrace   time.Duration // a game sent to the menu closes its link in ~30 ms; one that does not is dropped
	SendEvery    int           // ticks between the datagrams to each client when Pace says none; 0: 1
	WarmUp       func()        // runs before the port opens (the statescript data takes a moment to load)
	TickInterval time.Duration // 0: TickSeconds
	// ClockSteering sends each game the time dilation that keeps its newest command a frame ahead of the packet frame
	// (Match.TimeDilation); false sends none.
	ClockSteering bool
	// Record is the folder in which each new match gets a folder for its recording (record.go); nil or "": none is recorded.
	Record func() string
	// Switches are the switches that are set, for a recording's first line; nil: none.
	Switches func() map[string]string
	// CatchUp, when it says true (EnvTickCatchUp on), runs the ticks that fell behind back to back instead of skipping them, up to
	// maxCatchUp at a time (nil: never). A skipped tick is a step the mode graph's timers do not take, so a stall of the server
	// moved a replay's round start against the client's command frames (s58: a 0.9 s stall made the setup 31.07 s, 61 ticks
	// skipped).
	CatchUp func() bool
	// GCBetweenTicks, when it says true, starts the garbage collector's collections between the ticks (gcpace.go; nil: the runtime
	// starts them where it will).
	GCBetweenTicks func() bool
	// GCClock, when it says true (nil: always), has the collections GCBetweenTicks starts leave the idle threads to the matches (byClock).
	GCClock func() bool
	// MatchCaches, when it says true, has each match keep to the processors behind one of the machine's last-level caches (caches.go; nil:
	// the matches run on every processor).
	MatchCaches func() bool
	// HostPlays, when it says true, keeps the server off the processors a game on this machine runs on (makeRoom; nil: it uses them all).
	// Read every second.
	HostPlays func() bool
	// MatchesPerCore gives EnvMatchesPerCore's value, read as each match is asked for (matchesPerCore; nil: one full match a core).
	MatchesPerCore func() string
	// Now is the clock for every time the server takes, the match time included; nil: time.Now. An offline replay gives the times of its
	// recording.
	Now func() time.Time
	// Traces is the folder for the traces of slow ticks (slowtrace.go); "": none are kept, and the runtime's recorder stays off.
	Traces string
	// Capacity decides how many matches the machine takes on (capacity.go).
	Capacity Capacity
	// NetSim is EnvNetSim's value, read on every datagram: a bad network between the socket and the games (netsim.go; nil or
	// "": none).
	NetSim func() string
	// Pace is EnvSendEvery's value, read every tick: the ticks between the datagrams to each client, or auto (sendpace.go; nil or
	// "": SendEvery).
	Pace func() string
	// SendQueue is EnvSendQueue's value, read on every datagram: "off" has the runners write their datagrams to the socket
	// themselves; anything else, or nil, has the send goroutine write them (sendqueue.go).
	SendQueue func() string
	// RouteProbes is EnvRouteProbes's value, read on every probe: "off" leaves the launchers' route probes unanswered, so
	// they let their games come straight to the server; anything else, or nil, answers them.
	RouteProbes func() string
	// Priority is EnvPriority's value, read every second: the process's CPU priority class (applyPriority; nil: left as it is).
	Priority func() string
	// Latency holds every game's round trip to at least this, as a custom game's Minimum Latency does for its own
	// (latency.go; EnvLatency); 0: none.
	Latency time.Duration
	// Telemetry keeps the messages of a game that no handler takes; nil: they are dropped.
	Telemetry *telemetry.Log
	// OnSecurityEvent, when set, receives high-confidence server-side anti-cheat and abuse signals.
	OnSecurityEvent func(SecurityEvent)
}

type handoff struct {
	conn     uint64
	player   Player
	match    Match
	h        gamehost.Handoff
	deadline time.Time
}

// Server is the game server. It implements gamehost.GameHost.
type Server struct {
	cfg   Config
	conn  net.PacketConn
	sendq *sendQueue // nil: the runners write to conn themselves (a detached server)
	port  int

	calls  chan func() // the host calls an offline server's caller runs (offline.go)
	events chan gamehost.Event
	stop   chan struct{}
	done   chan struct{}

	detached bool           // no goroutines: the caller steps it (offline.go)
	priority string         // the EnvPriority value last applied (applyPriority, run's goroutine only)
	gcPace   *gcPacer       // starts the collections between the ticks (gcBetween)
	began    time.Time      // the time ticks are numbered from (firstTick)
	tick     int            // the number of an offline server's last tick
	runs     sync.WaitGroup // the runners' goroutines
	sends    chan struct{}  // says that outbox has events
	sent     chan struct{}  // closed when the goroutine that sends events ended
	drops    drops
	budget   *sourceBudget // the read goroutine's alone
	traces   *slowTrace    // nil: none are kept
	panics   logx.Limiter  // the panics that ended a step, by where they were raised
	clock    matchClock

	recordCount atomic.Int64 // the lines recorded

	making sync.Mutex // matches are made one at a time

	threadWait atomic.Uint64 // how long goroutines waited for a thread, p99 of the last process window, in seconds as float64 bits (tellProcess)
	collecting sync.Mutex    // one collection at a time for admitFresh; guards collected
	collected  time.Time     // when admitFresh last collected

	mu               sync.RWMutex // held briefly, and never while a runner is waited for
	runners          []*runner    // those that run, oldest first
	caches           []cache      // the last-level caches the matches are shared out to; none: they run anywhere (findCaches, before any runs)
	allCPUs          cpuSet       // the processors this process may use (findCaches)
	half             cpuSet       // the processors the server keeps to while the host plays (serverHalf); none: it cannot make room
	playing          bool         // EnvHostPlays as makeRoom last read it (run's goroutine only)
	confined         atomic.Int32 // how often makeRoom moved the process: odd while it leaves room for a game
	confine          func(cpuSet) error
	procs            int       // GOMAXPROCS as it was before the first move (confineProcess)
	abandoned        []*runner // those given up whose goroutines have not ended (abandon)
	runnerGone       time.Time // when a runner last went off the lists (forget): what it held is garbage from then on
	admitting        float64   // the cores reserved for the matches being made
	admittingMatches int       // how many those are
	// yields are the matches that make room for an admin's (admitPriority), and when their runners went (zero: not yet). One counts for
	// nothing any more, and it stays here until a collection has seen its memory go.
	yields      map[gamehost.MatchID]time.Time
	routes      map[uint64]*route
	gamesByIP   atomic.Pointer[map[netip.Addr]int] // the connected games by IP (countGames)
	nextConn    uint64
	madeRunners int
	stopped     bool
	planned     []gamehost.Handoff // the links the next players get, in order (PlanHandoffs)
	outbox      []gamehost.Event   // the events no one has sent yet
}

type datagram struct {
	data []byte
	from *net.UDPAddr
	read time.Time // when it came off the socket
}

var _ gamehost.GameHost = (*Server)(nil)

// New returns a Server; Start opens its port.
func New(cfg Config) *Server {
	if cfg.Host == "" {
		cfg.Host = DefaultHost
	}
	if cfg.Silence == 0 {
		cfg.Silence = 10 * time.Second
	}
	if cfg.HandoffWait == 0 {
		cfg.HandoffWait = 60 * time.Second
	}
	if cfg.LeaveGrace == 0 {
		cfg.LeaveGrace = 3 * time.Second
	}
	if cfg.SendEvery == 0 {
		cfg.SendEvery = 1
	}
	if cfg.TickInterval == 0 {
		cfg.TickInterval = tickInterval
	}
	first, _ := rand.Int(rand.Reader, big.NewInt(0x100000))
	s := &Server{
		cfg: cfg, calls: make(chan func()), events: make(chan gamehost.Event, eventBuffer),
		stop: make(chan struct{}), done: make(chan struct{}), routes: map[uint64]*route{}, yields: map[gamehost.MatchID]time.Time{}, began: time.Now(),
		sends: make(chan struct{}, 1), sent: make(chan struct{}),
		tick: FirstTick, nextConn: first.Uint64() + 1, gcPace: newGCPacer(),
	}
	s.clock = newMatchClock(time.Now(), systemNow())
	if cfg.Now != nil {
		s.clock = newMatchClock(cfg.Now(), cfg.Now())
	}
	s.drops.every = time.Duration(DroppedLogSeconds * float64(time.Second))
	return s
}

// Start binds the port and runs the server goroutine. It fails when the port is taken.
func (s *Server) Start() error {
	if s.cfg.WarmUp != nil {
		s.cfg.WarmUp()
	}
	conn, err := net.ListenPacket("udp4", net.JoinHostPort(s.cfg.Host, fmt.Sprint(s.cfg.Port)))
	if err != nil {
		return err
	}
	s.port = conn.LocalAddr().(*net.UDPAddr).Port
	if u, ok := conn.(*net.UDPConn); ok { // a socket's default holds only moments of twelve games per match
		if err := u.SetReadBuffer(socketBuffer); err != nil {
			s.cfg.Log.Warnf("[game] the socket's read buffer: %v", err)
		}
		if err := u.SetWriteBuffer(socketBuffer); err != nil {
			s.cfg.Log.Warnf("[game] the socket's write buffer: %v", err)
		}
	}
	s.conn = conn
	if s.cfg.NetSim != nil {
		sim := newSimConn(conn, s.cfg.NetSim)
		sim.logf = s.cfg.Log.Infof
		sim.sim() // the value at the start is in the log
		s.conn = sim
	}
	s.sendq = newSendQueue(s.conn, s.cfg.SendQueue, s.cfg.Log, &s.drops)
	s.began = time.Now()
	s.traces = startSlowTrace(s.cfg.Traces, s.cfg.Log)
	s.budget = newSourceBudget()
	s.budget.games = s.gamesAt
	s.budget.onIPOver = func(ip string) {
		s.cfg.Log.Warnf("[game] %s is past its packet budget (%g a second for all its ports, %g more for each game connected from it); its datagrams are dropped", ip, ipRate, ipPerGame)
	}
	s.findCaches()
	s.confine = s.confineProcess
	go s.read()
	go s.sendEvents()
	go s.run()
	s.cfg.Log.Infof("[game] Game server on UDP %s:%d", s.cfg.Host, s.port)
	return nil
}

// Port is the UDP port the server listens on.
func (s *Server) Port() int { return s.port }

// Stop ends the server goroutine and closes the port.
func (s *Server) Stop() {
	select {
	case <-s.stop:
	default:
		close(s.stop)
	}
	<-s.done
}

func (s *Server) read() {
	buf := make([]byte, receiveBuffer)
	for s.receive(buf) {
	}
}

// receive takes the next datagram off the socket and hands it to its match's goroutine. It reports false when the loop
// is over. A panic ends only that datagram: it is counted with the drops, whose summary names it and gives its stack.
func (s *Server) receive(buf []byte) (more bool) {
	if p := contained(func() { more = s.take(buf) }); p != nil {
		s.drops.panicked(p)
		select {
		case <-s.stop:
			return false
		default:
			return true
		}
	}
	return more
}

// take is one turn of the read loop; it reports false when the loop is over.
func (s *Server) take(buf []byte) bool {
	n, addr, err := s.conn.ReadFrom(buf)
	if err != nil {
		select {
		case <-s.stop:
			return false
		default:
		}
		if errors.Is(err, net.ErrClosed) {
			return false
		}
		s.drops.receiveFailed(err)
		return true
	}
	from, _ := addr.(*net.UDPAddr)
	if s.budget != nil && !s.budget.allow(from, time.Now()) {
		s.drops.add(dropOverBudget)
		return true
	}
	if n > link.MaxDatagram {
		s.drops.add(dropTooLarge)
		return true
	}
	if gameroute.IsProbe(buf[:n]) && (s.cfg.RouteProbes == nil || s.cfg.RouteProbes() != "off") {
		// a joining launcher timing its sockets: same size back, so no amplification, and an answer, which no server answers
		gameroute.Answer(buf[:n])
		_, _ = s.conn.WriteTo(buf[:n], addr)
		return true
	}
	data := make([]byte, n)
	copy(data, buf[:n])
	s.route(datagram{data, from, time.Now()})
	return true
}

// route gives a datagram to the goroutine of its connection's match. It never waits for one: a match that is behind loses its own
// datagrams, and the others' still arrive.
func (s *Server) route(d datagram) {
	conn, ok := link.PeekConnection(d.data)
	if !ok {
		s.drops.add(dropNotLink)
		return
	}
	r := s.routeOf(uint64(conn))
	if r == nil {
		s.drops.add(dropUnknown)
		return
	}
	select {
	case r.inbox <- d:
	default:
		s.drops.add(dropInboxFull)
	}
}

// contained runs f and returns the panic that ended it, if one did.
func contained(f func()) *tasks.Panic {
	p, _ := tasks.Run(nil, "", func() error { f(); return nil }).(*tasks.Panic)
	return p
}

// run is the goroutine of what belongs to no match: it writes the summary of the drops, and at the end closes what the runners used.
func (s *Server) run() {
	defer close(s.done)
	defer s.conn.Close()
	defer s.sendq.close() // after the runners ended, before the port closes
	defer s.traces.stop()
	summary := time.NewTicker(time.Second)
	defer summary.Stop()
	process := newProcessStats()
	seconds := 0
	for running := true; running; {
		select {
		case <-s.stop:
			running = false
		case <-summary.C:
			s.safely("drops", func() { s.drops.flush(s.now(), s.cfg.Log) })
			s.safely("stuck", func() { s.checkStuck(time.Now()) })
			s.safely("priority", func() { s.priority = applyPriority(s.cfg.Priority, s.priority, setPriorityClass, s.cfg.Log) })
			s.safely("room for a game", s.makeRoom)
			if seconds++; seconds%int(timingEvery/time.Second) == 0 {
				s.safely("process figures", func() { s.tellProcess(process, time.Now()) })
			}
		}
	}
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	s.waitForRunners()
	<-s.sent
	s.drainEvents()
	close(s.events)
}

// stopGrace is how long a stop waits for the matches: a tick that never ends must not keep the process from ending.
var stopGrace = 10 * time.Second

// waitForRunners waits for the runners to end, for at most stopGrace. A stuck runner stays behind: its writes to the closed port fail,
// and it reaches the lobby only through the outbox (emit).
func (s *Server) waitForRunners() {
	ended := make(chan struct{})
	go func() { s.runs.Wait(); close(ended) }()
	select {
	case <-ended:
	case <-time.After(stopGrace):
		s.cfg.Log.Warnf("[game] a match still runs %.0f s after the stop, left behind; the goroutines:\n%s", stopGrace.Seconds(), stacks())
	}
}

// tellProcess says what the process did across its matches, while it has any.
func (s *Server) tellProcess(process *processStats, now time.Time) {
	s.mu.Lock()
	matches := len(s.runners)
	s.mu.Unlock()
	if matches == 0 {
		process.at = time.Time{} // a window starts with the next match, not at the last
		s.threadWait.Store(0)
		return
	}
	line := process.look(now, matches)
	s.threadWait.Store(math.Float64bits(process.waitP99))
	if line != "" {
		s.cfg.Log.Infof("%s", line)
	}
}

// sendEvents is the goroutine that gives the lobby its events. A lobby that does not read holds up this goroutine only, and a match
// that emits never waits (emit). The list holds what happens to players and matches, not what happens per tick, so it stays short
// even then.
func (s *Server) sendEvents() {
	defer close(s.sent)
	for {
		select {
		case <-s.stop:
			return
		case <-s.sends:
		}
		s.mu.Lock()
		events := s.outbox
		s.outbox = nil
		s.mu.Unlock()
		for _, e := range events {
			select {
			case s.events <- e:
			case <-s.stop:
				return
			}
		}
	}
}

// drainEvents gives the lobby what the channel still takes when the server stops.
func (s *Server) drainEvents() {
	s.mu.Lock()
	events := s.outbox
	s.outbox = nil
	s.mu.Unlock()
	for _, e := range events {
		select {
		case s.events <- e:
		default:
			return
		}
	}
}

// nextTickAfter is when the tick after the one due at due is due, and how many ticks fell behind now (they are
// skipped, not run late). So the packet frame stays on real time (62.5 per second): the client's command clock runs
// on real time and only ever jumps forward to the packet frame, so a frame number
// that fell behind would leave the client's commands further ahead of it with every stall, past its 64 predicted
// states and 32 kept commands.
// EnvPriority is the switch of the process's CPU priority class (openwatch admin switch OW174_PRIORITY above): above or high
// puts the server's threads before a game played on the same machine, normal or "" puts it back. A match's tick runs on one
// thread, and a host that also plays shares the cores with its game (live 2026-11-28: 12 players, ticks began up to 150 ms late).
// Windows only; elsewhere it says it cannot.
const EnvPriority = "OW174_PRIORITY"

// priorityClasses are EnvPriority's values: Windows' NORMAL, ABOVE_NORMAL and HIGH priority classes.
var priorityClasses = map[string]uint32{"normal": 0x20, "above": 0x8000, "high": 0x80}

// applyPriority sets the class value names when it differs from applied, the value set last, and returns the value now applied.
// "" after a value puts the normal class back; a value it cannot read is said once and not tried again until it changes.
func applyPriority(value func() string, applied string, set func(uint32) error, log logx.Logger) string {
	if value == nil {
		return applied
	}
	want := value()
	if want == applied {
		return applied
	}
	name := want
	if name == "" {
		name = "normal"
	}
	class, ok := priorityClasses[name]
	switch {
	case !ok:
		log.Warnf("[game] %s %q is not a priority: normal, above or high", EnvPriority, want)
	case set(class) != nil:
		log.Warnf("[game] the process's CPU priority could not be set to %s on this system", name)
	default:
		log.Infof("[game] the process's CPU priority is %s now (%s)", name, EnvPriority)
	}
	return want
}

// EnvTickCatchUp is the switch (on) that runs the ticks a stall left behind instead of skipping them (Config.CatchUp): a replay
// (tools/autotest.py # @setup or # @modepicks) then keeps the mode graph's timers on real time, as the client's command clock is.
const EnvTickCatchUp = "OW174_TICK_CATCHUP"

// maxCatchUp is the most ticks run back to back after a stall (2 s); a longer stall still skips the rest.
const maxCatchUp = 125

// catchUpTick is nextTickAfter for a server that runs the ticks a stall left behind: next is the tick after due when at most
// maxCatchUp fell behind (so the loop runs them at once, one after the other), and only the ticks past that are skipped.
func catchUpTick(due, now time.Time, interval time.Duration) (time.Time, int) {
	next, missed := nextTickAfter(due, now, interval)
	owed := min(missed, maxCatchUp)
	return next.Add(-time.Duration(owed) * interval), missed - owed
}

func nextTickAfter(due, now time.Time, interval time.Duration) (time.Time, int) {
	following := due.Add(interval)
	if !following.Before(now) {
		return following, 0
	}
	missed := int(now.Sub(following)/interval) + 1
	return following.Add(time.Duration(missed) * interval), missed
}

// safely runs a step and logs a panic in it instead of ending the server.
func (s *Server) safely(step string, f func()) {
	if p := contained(f); p != nil {
		s.failed(step, p)
	}
}

// failed logs a panic that ended a step, with its stack. A peer can make a datagram's handling panic again and again,
// and a defect can end every tick, so a place is logged the first time it panics and then at each power of two.
func (s *Server) failed(step string, p *tasks.Panic) {
	where, _, _ := strings.Cut(p.Stack, "\n")
	n := s.panics.Hit(step + where)
	if n == 0 {
		return
	}
	times := ""
	if n > 1 {
		times = fmt.Sprintf(" (x%d)", n)
	}
	s.cfg.Log.Warnf("[game] %s failed%s: %v\n%s", step, times, p, p.Stack)
}

// systemNow is the system's clock, read once when a server is made for the Unix time its matches begin at; the tests
// replace it.
var systemNow = time.Now

// now is the server's clock (Config.Now).
func (s *Server) now() time.Time {
	clock := s.cfg.Now
	if clock == nil {
		clock = time.Now
	}
	return clock()
}

// matchClock is the time the matches run on: Unix time when the server was made, monotonic from there, so that respawns, cooldowns and
// countdowns do not notice when the system's clock is set. It counts whole nanoseconds, which a recording holds exactly: a replay then
// sees the same seconds.
type matchClock struct {
	began  time.Time
	unixNS int64 // at began
}

// newMatchClock is a clock for which the instant began is the Unix time wall.
func newMatchClock(began, wall time.Time) matchClock {
	return matchClock{began: began, unixNS: wall.UnixNano()}
}

// atNS is the match time of an instant, in nanoseconds.
func (c matchClock) atNS(t time.Time) int64 { return c.unixNS + t.Sub(c.began).Nanoseconds() }

// at is the match time of an instant, in seconds.
func (c matchClock) at(t time.Time) float64 { return float64(c.atNS(t)) / 1e9 }

// ErrCallFailed is a call of the host interface that panicked. The panic is logged, that call fails, and the server goes on.
var ErrCallFailed = errors.New("server: the call failed")

// callTimeout bounds a call whose context has no deadline: the lobby holds its state lock during most calls, so a match that does
// not answer must not hold the lobby forever.
var callTimeout = 10 * time.Second

// call runs f on a goroutine of its own, which reaches the matches through their runners (runner.do), and returns its result, or an
// error when f panics, the server stops or ctx ends first. So a match that is behind holds up only the calls that are for it. An
// offline server's caller runs f (ServeCall). A call given up on may still run later.
func call[T any](ctx context.Context, s *Server, f func() T) (T, error) {
	var zero T
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, callTimeout)
		defer cancel()
	}
	type result struct {
		v   T
		err error
	}
	reply := make(chan result, 1)
	run := func() {
		defer func() {
			if r := recover(); r != nil {
				if r == gamehost.ErrUnavailable { // a stuck match (onMatch); the log has said so (checkStuck)
					reply <- result{err: gamehost.ErrUnavailable}
					return
				}
				p := &tasks.Panic{Value: r}
				s.cfg.Log.Warnf("[game] a call of the lobby failed: %v\n%s", p, callers())
				reply <- result{err: fmt.Errorf("%w: %v", ErrCallFailed, p)}
			}
		}()
		reply <- result{v: f()}
	}
	if s.detached {
		select {
		case s.calls <- run:
		case <-ctx.Done():
			return zero, ctx.Err()
		case <-s.done:
			return zero, gamehost.ErrUnavailable
		case <-s.stop:
			return zero, gamehost.ErrUnavailable
		}
	} else {
		select {
		case <-s.stop:
			return zero, gamehost.ErrUnavailable
		default:
			go run()
		}
	}
	select {
	case r := <-reply:
		return r.v, r.err
	case <-ctx.Done():
		return zero, ctx.Err()
	case <-s.done:
		return zero, gamehost.ErrUnavailable
	}
}

// callers is the panicking goroutine's stack by function and line, without the argument values a full trace prints
// (they can hold keys).
func callers() string {
	pc := make([]uintptr, 32)
	frames := runtime.CallersFrames(pc[:runtime.Callers(3, pc)])
	var b strings.Builder
	for {
		f, more := frames.Next()
		fmt.Fprintf(&b, "  %s (%s:%d)\n", f.Function, filepath.Base(f.File), f.Line)
		if !more {
			return b.String()
		}
	}
}

// emit sends an event to the lobby, without waiting for the lobby. An offline server's caller is the only goroutine, and its lobby
// reads after the step: it takes the channel's order and its room as it always did.
func (s *Server) emit(e gamehost.Event) {
	if s.detached {
		select {
		case s.events <- e:
		case <-s.stop:
		}
		return
	}
	s.mu.Lock()
	s.outbox = append(s.outbox, e)
	s.mu.Unlock()
	select {
	case s.sends <- struct{}{}:
	default:
	}
}

// Events implements gamehost.GameHost.
func (s *Server) Events() <-chan gamehost.Event { return s.events }

// newKey is 32 random bytes.
func newKey() (k gamehost.Key) {
	if _, err := rand.Read(k[:]); err != nil {
		panic(err)
	}
	return k
}

// nextConnection is a connection id that is not in use. The caller holds s.mu.
func (s *Server) nextConnection() uint64 {
	for {
		conn := s.nextConn
		s.nextConn = s.nextConn%0x0FFFFFFF + 1
		if _, taken := s.routes[conn]; !taken {
			return conn
		}
	}
}
