// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bytes"
	"encoding/json"
	"fmt"

	"openwatch/internal/catalog"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/heroes"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/outbox"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stats"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// Filter bits (component 26). << team picks the team's physics proxy (team 0 or 1). The client's own session
// builder gives its player 0x10040001 | that bit, but 0x10000000 is the spectator bit
// : a player with it gets the spectator's HUD panel, and a body with only it has
// no collision and no enemy outline. So the player gets 0x00040001 | the team bit, a body only the team bit.
const (
	teamBit = 0x800000
	// freeForAllTeam: the client knows five teams, bits 23-27 of the filter; team 4 is the
	// free-for-all one, whose members are all enemies. Bit 28 is the spectator.
	freeForAllTeam = runtime.FreeForAllTeam
	playerFilter   = 0x00040001
	// spectatorBit (filter bit 28) puts a character's body in the category 0x2, which no character's body stops, and its hit
	// shapes stay.
	spectatorBit = 0x10000000
)

// Player is one player of a match. All of its fields belong to the game server's goroutine. Its related fields sit in
// embedded groups, so p.name, p.loadedAt and the rest read as they did.
type Player struct {
	// entityFacts is the room filterFacts last made for the player's entity (playerFactsRoom), bodyFacts for its body (factsRoom).
	entityFacts *playerFactsRoom
	bodyFacts   *factsRoom
	// firesTold is what each made controller's fire control last told this client it holds (fireTargets).
	firesTold map[uint32]uint32
	// tagsTold is the latest list of added target tags queued for each entity (component 76, field 0).
	tagsTold map[uint32][]uint32
	// frameRound is the Match.frameRound its records were last asked in (RemoteMovements).
	frameRound int
	remote     remoteRoom            // what RemoteMovements last gave
	reelList   []*world.EntityUpdate // the room of reelRecords' list
	reelMade   []*world.EntityUpdate // and of its records
	// holdCheckpoint is the body's mover before this command's tick while its hold is on (restepAtHoldEnd).
	holdCheckpoint *mover.Checkpoint
	inputPosed     bool                             // the input recording writes the pose after the next command (inputrec.go)
	boosts         map[gamehost.Boost]bool          // the boosts test commands keep on the player (boosts.go)
	kits           map[uint64]float64               // the heroes whose files its client was told to load for the boosts, with when (kitLoaded)
	ultTimes       map[*runtime.State]float64       // the time left the .infult command holds each ultimate at (boosts.go)
	clips          map[*runtime.Instance]expr.Value // the clips .infammo changed, as they were (boosts.go)
	npcPinned      uint32                           // the target the Assassin's pin button went down on, until her graph has it (npcattack.go)
	npcFire        bool                             // the last command held the fire button in an NPC body (npcattack.go)
	npcBlast       uint32                           // the NPC body the fire button told to blow up (npcattack.go)
	npcPins        bool                             // the fire button holds the Assassin's pin button (npcattack.go)
	given          uint64                           // the NPC SwitchHero gave it, until it plays a playable hero (pickable)
	difficulties   map[uint64]gamehost.Difficulty   // the difficulty a command asked for each NPC it can play (difficultyOf)
	npcBurst       *runtime.Instance                // the Heavy Assault's gun while its burst runs (npcattack.go)
	npcReload      bool                             // the last command held the reload button in the Heavy Assault's body (npcattack.go)
	inputStage     int                              // the mode stage the input recording last wrote for this player, +1 (0: none yet)
	// nameJSON is nameJSONOf (the name when it was made) quoted as json.Marshal quotes it, for the recorder's lines (recordedName)
	nameJSON   []byte
	nameJSONOf string
	// teleported/teleportedAt: an admin or test teleport (Match.Teleport) put the body somewhere at command frame teleportedAt;
	// the owner gets its body's records (correctionPlayer.ServerMoves) until one of a later frame went
	teleported   bool
	teleportedAt int
	// faceWant/faceLeft: the command angles (yaw, pitch) a facing test command sent (Match.Face) and how many more of the
	// owner's commands the match reads for them (watchFacing)
	faceWant [2]int
	faceLeft int
	// watching is the player a spectator watches, watchSent the body its client was last sent as its view target,
	// camera the spectator's camera entity, 0 for none (spectate.go).
	watching  *Player
	watchSent uint32
	camera    uint32
	freeCam   bool // the spectator went to its own camera (Space, Spectate Self): no one is watched until it chooses
	// cameraScript runs the graphs of the spectator's camera (camerascript.go), nil before its start or after a failure.
	cameraScript *driver.BodyScript
	// cameraAt is where the server has the spectator's camera: its create's place, then where its mover stands (cameraMover,
	// flown by the commands and its graphs' movement mods, put where its graphs place it: cameraPlace); cameraKnown is false
	// once its client may have it elsewhere (with no mover: flown by its input, or a body to follow that its graphs did not
	// place it at).
	cameraAt    [3]float64
	cameraKnown bool
	cameraMover *mover.Mover
	// spectateOptions are the flags of the spectator component (84, +0x68) as the spectator's 42700 set them (spectateOptions);
	// bookmarks the static cameras it saved (21620, saveCamera), by index.
	spectateOptions uint64
	bookmarks       map[int]staticCamera
	// staticView is a spectator's static camera entity (0: not made yet), staticOn whether its view is there now, and
	// staticBreaks how many times it was moved (staticcam.go).
	staticView   uint32
	staticOn     bool
	staticBreaks int
	earlyStatics bool // the static objects were sent before the map was loaded
	// viewLast is the owner's view (yaw, pitch) of the last view line, viewLogged whether one was written (eventlog.View).
	viewLast   [2]int
	viewLogged bool
	moveWatch  moveWatch // the owner's movement lines (movewatch.go)
	m          *Match
	identity
	cardState
	scriptStreams
	loading
	board
	commandMeter
	bodyState

	hero     catalog.GameHero
	quanta   int
	team     int
	teamSlot int

	out  outbox.Outbox // the connected client, nil before it joins or after it left
	gone bool
	// deflectReflects is whether the deflection box that last took a projectile sends it back (Deflects, ReflectAim).
	deflectReflects bool
	// deflectTags are the tags of the projectile that box took (the Deflect state's tag list, DeflectedShot).
	deflectTags []uint64
	bot         *heroBot               // set for a hero bot the server plays (herobot.go), which has no client
	botViews    map[*bots.Bot]*botView // the training bots' records its client was sent, by which it poses them (bots_seen.go)

	heroOptions heroOptions // the last complete list of hero options (21604)
	nextOptions heroOptions // the list in progress
	mover       *mover.Mover
	record      *world.Movement // shownMovement's record of tick recordTick
	recordTick  int
	shownRing   []shownRecord // the body's records for the others as each command left it, oldest first (keepShown)
	queue       commands.Queue
	waiting     uint32 // the newest command frame that waits for its tick at the link, 0: none (CommandsWait)
	pace        commands.Pace
	lastCommand *commands.Command // the one before the command being run (a key's press)
	seenMissAt  int               // the match tick of the last seen-miss line (noteSeenMiss)
	skippedAt   int               // the match tick of the last capped catch-up line (noteSkipped)
	stallSteps  int               // the commands the body has stayed still in the air since it last moved (stallJump)

	bodyScript *driver.BodyScript // the body's statescript, run from the commands
	// acksCreates says the player's client acknowledged the create of one of its bodies: a new body waits for its own ack
	// with no mods (driver.BodyScript.WaitForCreate)
	acksCreates bool
	burst       []*world.EntityUpdate // owner frames OW174_FRAME_BURST holds back (Match.burst)
	flushed     int                   // owner frames flushBodyFrame queued since the last tick's (flushesPerTick)
	drawn       drawnTrail            // where the body was at its last commands (drawnPosition)
	// scriptDown: the body statescript stopped on a failure, the body is rebuilt at the next update (restartBodyScript);
	// scriptRetry are the ticks of its last rebuilds, which bound them; scriptWait the tick before which a body that kept
	// failing is not made again, scriptFresh how many such fresh respawns came in a row (the back-off doubles with each);
	// scriptCarry what the failed body held that its rebuild takes back (bodycarry.go).
	scriptDown    bool
	scriptRetry   []int
	scriptWait    int
	scriptFresh   int
	scriptFreshAt int
	scriptCarry   *bodyCarry

	// controllerDown: the controller statescript stopped on a failure and is made again at the next update (restartController)
	// with controllerKept, its entity's variables, numbered past controllerLast; controllerRetry the ticks of its last restarts.
	controllerDown bool
	controllerKept map[int]expr.Value
	// controllerWas is the failed controller's component, whose states the remade one resumes (runtime.Component.Resume).
	controllerWas *runtime.Component
	// controllerResume is set while startController remakes a failed controller: what the new script starts from.
	controllerResume *controllerResume
	controllerLast   int
	controllerRetry  []int
	// controllerFaults are the ticks of the controller's last contained panics (controllerFailed).
	controllerFaults []int

	modeBody       bool                        // the body's script runs the mode's body script (modeBodyGraph), so it asks for the respawn itself
	driving        *entities.Entity            // the pet that has the controls in place of the body, nil for none (driving.go)
	pending        *entities.Entity            // the pet a control state has named and the controls have not reached yet (possession.go)
	pendingFrame   int                         // the command frame of the body's script in which the control state named it (possessorApplied)
	handover       *handover                   // a change of the controls the client was sent and the server has not made yet (takeHandover)
	unsureUntil    int                         // the last command frame of the datagram a handover was made in: its states go unsent
	leaving        *entities.Entity            // the pet a release under the hand-over switch leaves, until its handover is sent
	releaseAfter   bool                        // a release in the command that runs now tells the client after it (releaseControl)
	pendingSince   int                         // the made-entity frame in which the control state named it (possessorWait counts from it)
	ownRecords     [][2]int                    // while pending: each own record's frame and the body script's frame when it went (its tick's chunk is built after it; possessorApplied)
	kitView        kitView                     // what the view's controllers keep from their states' begins (kitmoves.go)
	pushes         []mover.VelocityEntry       // velocity entries the script made in a command, for the frame after it (kitmoves.go)
	inCommand      bool                        // the body's script runs a command now: its velocity entries wait for hangPushes
	released       *entities.Entity            // the pet the controls left in the command that runs now (releaseControl)
	concealers     map[*runtime.State]struct{} // the states that hide this body from everybody but its allies (conceal.go)
	concealersAll  map[*runtime.State]struct{} // those that hide it from every viewer (conceal.go)
	ownConcealTold uint64                      // the concealment bits the owner's client holds for its own body: its create's, then tellOwnWord's
	pushWatch      pushWatch                   // what stepPushes saw of the body since its last push (pushes.go)
	worldKilled    uint32                      // the body the world killed (a kill volume, falling out of the map): its word carries WorldKillKind while it is dead (worldkill.go)
	phased         uint64                      // the phased bits of phasedBody's word (phased.go)
	phasedBody     uint32                      // the body they are of
	phasedOwed     []*Player                   // the clients not told yet
	ownHullBody    uint32                      // the body whose word has the bit that keeps it from the hull around it, 0 none (ownhull.go)
	ownHullID      uint32                      // that hull (ownhull.go)
	ownHullHeld    map[uint32]int              // that hull's create on this client waits for this tick (ownhull.go)
	ownHullOff     int                         // the tick the bit goes off, once the hull has left this client; 0 not yet (ownhull.go)
	freshRound     bool                        // the next body starts a new round without the previous body's charge
	ultKept        ultKept                     // the ultimate charge the next body of the same hero starts with (ultimate.go)
	ultReady       bool                        // the body's ultimate was charged at the last tick (noteUltimates)

	seen       bodySet                     // other players' bodies this player's client has
	botsNamed  map[uint32]bool             // the training bots' bodies this client was told the name of
	shown      map[uint32]*shownController // other players' controller entities on this client
	messageIDs map[uint64]bool             // the ids of its game messages whose lines are counted apart (select.go)
	refused    refusedMessages             // its game messages dropped by the stock send rules (clientmsg.go)
	afk        playerAFK                   // inactivity timers, pause state, and 20317 warning state (afk.go)

	// revivedBody is the body a resurrection made, held invincible until revivedUntil (holdRevived); 0 for none.
	revivedBody  uint32
	revivedUntil float64
}

// identity is who the player is, from the lobby.
type identity struct {
	slot    int
	account uint64
	name    string
	card    jamcodec.Message // the player's card (20308) as the lobby shows it
	ownTag  string           // the BattleTag on the one its own client gets (gamehost.PlayerSpec.OwnTag)
	rank    *gamehost.Rank   // on a competitive card
	role    int              // the role queue role; 0 = any hero
	skins   map[uint64]gamehost.Skin
	// cosmetics are every hero's equipped sprays, emotes and voice lines (component 65).
	cosmetics map[uint64]gamehost.Cosmetics
	// intros are every hero's highlight intro (gamehost.PlayerSpec.Intros), for the Play of the Game candidate.
	intros map[uint64]uint64
	// side is the side the player asked for while the mode had not named its sides yet (teams.go).
	side gamehost.Side
	// settings are the player's persisted client settings by key (gamehost.PlayerSpec.Settings), changed by 21623: every
	// body of the player starts its controls from them (driver.Config.Settings).
	settings map[uint32]uint64
	// untrained: the account has not completed hero switch training (gamehost.PlayerSpec.Untrained).
	untrained bool
	// career is the player's career before the match in its category (gamehost.PlayerSpec.Career), for the end summary's
	// career averages (careerAverages).
	career map[uint64]map[uint64]float64
}

// cardState is whether the player's client has its own card.
type cardState struct {
	cardSent  bool          // the player's client has its own card
	cardAgain optional[int] // when its own card goes to it once more
}

// bodyState is the player's controller entity and the body it plays.
type bodyState struct {
	entity uint32 // the controller entity
	// heroFilters are the hero select's "Filter categories" states on for the player's entities (component 74's list),
	// which CanUse asks (controllerFacts.SetHeroFilter).
	heroFilters heroselect.Filters
	body        uint32
	hasBody     bool   // not before the first pick
	bobBody     uint32 // the body that came in as B.O.B. last (botbob.go)
	bodyTick    int    // the tick hasBody turned on
	// stride is the body's stride phase, its client's biped updater's 0x1AD (stepStrides), of the body strideBody (a new body's
	// tracker starts at 0).
	stride     float64
	strideBody uint32
	// strideShown is stride as it was before stepStrides moved it in tick strideTick: the phase that tick's records and hit volumes
	// carry (recordStride). stillTick, airTick and groundTick are the last ticks the body had no input, was in the air and on the
	// ground (0: never), and bipedCategory its last category word on the ground (bipedPose).
	strideShown                    float64
	strideTick                     int
	stillTick, airTick, groundTick int
	bipedCategory                  uint16
	cmdTick                        int // the tick of the last command taken from the client (bodyReady)
	// possessed: a body was made for the player once, so component 75 names a hero (p.hero) from then on, a dropped pawn's too.
	possessed bool
	skin      gamehost.Skin
	held      heldBodies // what the possession states gave the player (possession.go)
	toldView  uint32     // slot 1 of the last component 44 sent (sendSlots); 0 before any
	// bodyViews are what the player's client has of the other players' bodies (bots_seen.go sawBodyRecord).
	bodyViews map[uint32]*botView
	fog       fogView // the enemies whose movement its client is not told (fog.go)
	loudUntil int     // the tick until which everyone hears the player (fogHeard)
	// ackedFrame is the tick of the newest frame its client acknowledged, counted from its next datagram with commands, whose "dg"
	// line records it (FrameArrived, recordDatagram); 0 before any.
	ackedFrame int
	// ackedNext is the newest frame acknowledged so far, ackedFrame from its next datagram with commands on.
	ackedNext int
	// picked is a hero held for the line-up spawn or the next respawn.
	picked optional[uint64]
	// lineupPickPending checks the controller's first frame after an accepted line-up pick.
	lineupPickPending bool
	// left is a pick whose body the controller's graph has still to make (select.go). Any new body clears it; if the graph
	// fails before that, the match makes the body (dropControllers).
	left optional[uint64]
	// lastKillCam is the last kill cam reel sent to the player, kept so a leave right after it saves it (leaveReel).
	lastKillCam keptReel
	killCamExit *deathKillCamExit
}

// loading is how far the player's client has got into the world.
type loading struct {
	loadedAt          optional[float64]
	stepsDone         int
	spawned           bool
	spawn             spawnPoint
	potgCandidateSent bool
}

// scriptStreams are the statescripts the player's client is sent, and what the hero select screen has shown.
type scriptStreams struct {
	script         *statescript.Stream // the player entity's statescript: the controller
	controller     *driver.BodyScript  // the hero select controller when its graph runs it (controllergraph.go), else nil
	scriptRun      int                 // Match.scriptRuns at its last run (select.go noteScriptRun)
	pickUntold     int                 // its runs left until the teammates are told of his last pick (select.go notePick)
	controllerSent bool                // the client was sent frames of it, and keeps the last once the script stops: script's numbers would clash with them
	noticeChunk    int                 // the controller's chunk that carried the last notice of a hero switch
	noticePending  bool                // a notice is written that no frame has taken yet
	modeScript     *statescript.Stream // the game mode entity's variables: the countdown
	modeRemote     *modeRemote         // the mode entity as the mode's graph gives it (modesend.go), used instead of modeScript
	nextCountdown  float64
	roomSent       bool   // the spawn room byte of component 74 that the own client has (sendSpawnRoom)
	choosing       bool   // a mission: the screen opened for a pick and none was taken since (changeHero)
	missionSig     string // a mission: what its last controller frame named (controllerSig)
	movieSkip      movieSkipListener
	selectOpen     bool             // the hand-written frame's screen flag: read on the Range, without a runner and after the controller was dropped
	controllerHero optional[uint64] // the hero (v940) the last controller frame named
}

// board is the player's score: the numbers of its own board (component 64) and the On Fire tracker.
type board struct {
	nextRows  float64 // round 49: when the other players' shared boards may go again (sendRows)
	stats     *stats.Record
	statsSent []any
	boardKey  boardKey // what the last board built was made from, while boardKept
	boardKept bool
	heroSince float64         // when the hero played now was taken: its seconds go into stats at a switch and the game over (heroTime)
	fire      *onfire.Tracker // the On Fire score (onfire)
	nextStats float64
	// fireSent and fireOnSent are the fire score and flag the player's client was last sent, nextFire when a fall may
	// be sent again (sendFire).
	fireSent   float32
	fireOnSent bool
	nextFire   float64
	// dropped: its game dropped (Disconnected) or a ranked match booted it (bootPlayer), so it may rejoin and its leave notes no
	// result until the drop is final (finalDrops); filed: its result was noted at its leave (leaverResult, finalDrops), so the
	// entry of a rejoin is not noted again (keepStats).
	dropped, filed bool
	// spared: the game server cancelled the match while the player was still in it (Match.Cancel), or the player left while the
	// whole other team was gone (Leave), so its game files no result; the player whose leave caused the cancel is gone by then
	// and keeps its leaver's result.
	spared       bool
	rejoinFrom   *Player // the dropped seat whose stats a pending handoff can take
	dropAt       optional[float64]
	playedBefore optional[float64]
}

// commandMeter measures the client's command rate.
type commandMeter struct {
	meterAt    float64 // the start (match time, s) of the window the client's command rate is measured over
	meterFrame int
}

type spawnPoint struct {
	position [3]float64
	yaw      float64 // degrees
}

// shownController is another player's controller entity as one client has it.
type shownController struct {
	script     *statescript.Stream // its statescript on that client: plain (H=0) full frames
	created    int                 // the server tick of its create; its frames go from the next one on
	pick       optional[uint64]    // the hero its last frame carried
	cardAgain  optional[int]       // when its card goes once more
	possession *possession         // the body, hero and skin theme its last 44 and 75 named
	possessed  uint32              // the body whose possession this client acknowledged
	onFire     bool                // whether its last component 64 update said the player burns
	lineupPick bool                // whether its last frame carried his line-up pick (heroselect.LineupEntryFrame)
	preview    heroAppearance      // the last pending hero appearance sent in component 75
	locked     uint64              // the locked pick with no body its last frame carried (Match.lockedPick)
	ffaScore   int
	ffaHero    uint64
	rows       []any // round 49: the shared board fields its last component 64 carried (sendRows)
	// controller is the player's controller instance on a spectator's client (showController), of the runner controllerOf;
	// controllerLost that its frame was dropped.
	controller     *driver.Stream
	controllerOf   *driver.BodyScript
	controllerLost bool
}

type heroAppearance struct {
	hero, theme, weapon uint64
}

type possession struct {
	body  uint32
	hero  uint64
	skin  gamehost.Skin
	slots [3]uint32 // component 44: the controlled body, the body looked through and the primary possessable
}

// bodySet is the bodies a client has, in the order it got them: a body is false in the frame of its create.
type bodySet struct {
	order []uint32
	seen  map[uint32]bool
}

func (s *bodySet) has(body uint32) bool { _, ok := s.seen[body]; return ok }

func (s *bodySet) add(body uint32, seen bool) {
	if s.seen == nil {
		s.seen = map[uint32]bool{}
	}
	if _, ok := s.seen[body]; !ok {
		s.order = append(s.order, body)
	}
	s.seen[body] = seen
}

func (s *bodySet) remove(body uint32) {
	if _, ok := s.seen[body]; !ok {
		return
	}
	delete(s.seen, body)
	for i, b := range s.order {
		if b == body {
			s.order = append(s.order[:i:i], s.order[i+1:]...)
			return
		}
	}
}

func newPlayer(m *Match, slot int, spec gamehost.PlayerSpec, hero catalog.GameHero, quanta int) *Player {
	entity := 0xA0000000 | uint32(slot+1)<<8
	p := &Player{
		m:        m,
		identity: identity{slot: slot, account: spec.Account, name: spec.Name, rank: spec.Rank, role: spec.Role, skins: spec.Skins, side: spec.Side, settings: spec.Settings, untrained: spec.Untrained},
		hero:     hero, quanta: quanta, team: spec.Team,
		pace: commands.Pace{Rate: world.TickMicroseconds / float64(quanta), MaxStep: driver.PlayerCatchUp + 1,
			MaxCredit: driver.MaxGap + commands.MaxCommands, ClientLead: m.deps.ClientLead},
		bodyState:     bodyState{entity: entity},
		shown:         map[uint32]*shownController{},
		scriptStreams: scriptStreams{selectOpen: true},
		board:         board{stats: stats.NewRecordOf(m.statTable), fire: m.fire.NewTracker(), heroSince: m.now},
	}
	p.body = p.entity | 1
	if m.hasTeamParticipantSlots() && !p.spectator() {
		p.teamSlot = m.nextTeamParticipantSlot(spec.Team)
	}
	for _, c := range spec.Cameras {
		if c.Map == m.maps.MapGUID && c.Index >= 0 && c.Index <= maxBookmark {
			if p.bookmarks == nil {
				p.bookmarks = map[int]staticCamera{}
			}
			p.bookmarks[c.Index] = staticCamera{position: c.Position, yaw: c.Yaw, pitch: c.Pitch, fov: c.FOV}
		}
	}
	if p.spectator() {
		p.selectOpen = false // no hero to choose
		p.camera = p.body    // its first body's id: a spectator has no hero
	}
	p.fire.SetHero(hero.GUID)
	p.card, p.ownTag = cardOf(spec), spec.OwnTag
	p.cosmetics = spec.Cosmetics
	p.intros = spec.Intros
	p.career = spec.Career
	// Where the player waits until its first body (waitPoint): the first point of its team's current list. It places no body
	// of a mode's player, whose first body and every respawn stand where the controller's order says.
	p.spawn, _ = m.waitPoint(p.team)
	p.mover = p.newMover()
	p.script = statescript.NewStream(p.entity)
	p.modeScript = statescript.NewStream(GameModeEntity)
	return p
}

// cardOf is the player's card from the lobby, or one with only the ids and the name.
func cardOf(spec gamehost.PlayerSpec) jamcodec.Message {
	if len(spec.Card) > 0 {
		dec := json.NewDecoder(bytes.NewReader(spec.Card))
		dec.UseNumber()
		var card jamcodec.Message
		if err := dec.Decode(&card); err == nil && len(card) > 0 {
			return card
		}
	}
	return jamcodec.Message{"+0x0": jamcodec.ID16(spec.Account), "+0x10": jamcodec.ID16(spec.Account), "+0x40": spec.Name}
}

// Account implements server.Player.
func (p *Player) Account() uint64 { return p.account }

// Name implements server.Player.
func (p *Player) Name() string { return p.name }

// Describe is "Alpha (a hero's name, team 1)" for the log.
func (p *Player) Describe() string {
	return fmt.Sprintf("%s (%s, team %d)", p.name, p.hero.Name, p.team+1)
}

// Team implements server.Player.
func (p *Player) Team() int { return p.team }

// Role implements server.Player.
func (p *Player) Role() int { return p.role }

// Card implements server.Player: the card as JSON for the lobby's roster.
func (p *Player) Card() json.RawMessage {
	raw, err := json.Marshal(p.card)
	if err != nil {
		return nil
	}
	return raw
}

// StepsByCommands implements combat.CommandStepper: a player whose client sends commands has its projectiles flown in its
// command frames (combat.StepShots); a hero bot and a player that left have the tick's.
func (p *Player) StepsByCommands() bool { return p.bot == nil && !p.gone && p.lastCommand != nil }

// Gone implements server.Player: left the match, or its game never connected.
func (p *Player) Gone() bool { return p.gone }

// Spared reports whether the match was cancelled with this player still in it.
func (p *Player) Spared() bool { return p.spared }

// Spawned implements server.Player.
func (p *Player) Spawned() bool { return p.spawned }

// HasClient implements server.Player.
func (p *Player) HasClient() bool { return p.out != nil }

// Attach implements server.Player.
func (p *Player) Attach(o outbox.Outbox) {
	if o == nil {
		p.clearDeathKillCamExit()
		p.out = nil
		return
	}
	p.out = &reelTap{out: o, p: p} // what goes out is also kept for reels (reels.go)
}

// hostileTo is the client's Entity_IsHostile (driver.IsHostile) between two players on their filter words (teamBit) and their
// own entities as roots: never a player to itself, never two of one team 0 to 3, always two of the free-for-all team (no group:
// driver.Party.Group), never one with the spectator bit. The bots' choice of foes and allies asks it, so that in a free-for-all,
// where every player has the one team 4 whatever its seat number (p.team), each bot is every other's foe, as the damage is.
func (p *Player) hostileTo(o *Player) bool {
	a, b := driver.WordParty(p.entity, p.teamBit()), driver.WordParty(o.entity, o.teamBit())
	return driver.IsHostile(a, b)
}

// teamBit is the filter bit of the player's team; in a free-for-all the free-for-all team's, since each player's own
// team number would run past the five teams into the spectator bit.
func (p *Player) teamBit() uint64 {
	if p.spectator() {
		return spectatorBit
	}
	if p.m.maps.FreeForAll {
		return teamBit << freeForAllTeam
	}
	return teamBit << uint(p.team)
}

// playerID is the 16-byte id of the player's entity (component 29) as (low, high): their card's key. The lobby's
// account id, which a client also holds for itself (20500): its own entity is then the local player in the team list.
func (p *Player) playerID() world.DBID {
	id := jamcodec.MessageAt(p.card, "+0x0")
	return world.DBID{jamcodec.UintAt(id, "+0x0"), jamcodec.UintAt(id, "+0x8")}
}

// ownBodyGUID is the body definition of the player's hero (type 003), whatever has the controls; bodyGUID (driving.go)
// follows them.
func (p *Player) ownBodyGUID() uint64 { return p.hero.Body }

// pools are the pools of a new body: the hero's, times the Health of its rules (Total Mayhem's 2, a custom game's setting). An NPC body that does not run the body graph 0033 has no base pools: its own
// graphs' HealthPool states give it all it has (the combat's BeginPool), so a base of the fallback's would be added to them.
func (p *Player) pools() heroes.Pools {
	if _, own := p.m.deps.Pools.Hero(p.hero.GUID); !own && p.hero.NPC {
		return heroes.Pools{}
	}
	b := p.m.deps.Pools.Body(p.hero.GUID)
	return scaledPools(heroes.Pools{b.Health, b.Armour, b.Shields}, p.m.healthScale(p))
}

// spectator reports whether the player watches the match (gamehost.SpectatorTeam): no team, no hero, and the
// filter's spectator bit on the player entity, which gives the client the spectator's HUD (GetEntityIsSpectator).
func (p *Player) spectator() bool { return p.team == gamehost.SpectatorTeam }
