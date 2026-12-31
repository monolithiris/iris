// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"math/rand"
	"slices"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/modescript"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// A hero bot is a player the server plays, for testing the heroes: a hero on the other team of the player who asked for
// it, standing in front of them. It is a Player in the match's list, so every client is shown its entity, card and body
// as another player's, and combat hits it, kills it and makes it again at its spawn point as it does a player; its
// spawn point is where it was put. It has no client: nothing is queued for it and no game sends it commands (the match
// gives it one of its own each tick, no keys pressed). The match leaves it out of what it tells the game server
// (Players, the free places, the snapshot), of the game struct and of the board's medals. It goes with the player who
// asked for it, and the match ends with its last player who is not a bot.

// Where a bot is put: BotDistance metres in front of the feet of the player who asks, nearer when a wall is closer
// (keeping botClearance from it) but no nearer than BotNearest, on the floor found there.
const (
	BotDistance  = 4.0
	BotNearest   = 1.5
	botClearance = 1.0  // metres kept from a wall in front
	botChest     = 1.0  // the height over the feet at which a wall is looked for
	botStepUp    = 1.0  // how far over the feet the floor in front may be
	botDrop      = 4.0  // how far under them
	botPush      = 40.0 // how much further than BotDistance a bot may be put to be out of a room that hurts it
	botPushStep  = 1.0  // the steps it is looked for in
	// botAccounts is under every account number of the lobby's, which all have bit 28 set.
	botAccounts uint64 = 0x0F000000
	// botSlotFirst to botSlotLast are the slots bots take, apart from the players' (one each, from 0 in the order they
	// joined, so their projectile ids stay theirs) and within component 74's signed byte.
	botSlotFirst, botSlotLast = 100, 127
	// slotRest is how long a bot's slot rests after its bot went before another bot takes it: the client ignores a
	// destroyed entity id for 30 s.
	slotRest = 30.0
)

// heroBot is what makes a Player a bot.
type heroBot struct {
	owner      *Player             // the player who asked for it; nil for a filler (fill.go), which belongs to the match
	customAI   uint64              // a custom game room's AI player (customai.go): the room's id of it; 0 for any other
	fill       bool                // it holds a seat the queue card gave to the AI, or one the players left empty (fill.go)
	level      int                 // a filler's AI level, 1 to 3, from the card (0: none)
	yaw        int                 // where it faces, in s16 units
	sentYaw    int                 // the yaw of the last command it took (heroCommand: a dummy's body turned off it was turned by a state)
	sentBody   uint32              // the body that took that command: a new body (a respawn's) was turned by nothing yet
	scripted   uint32              // the body its statescript was last started for
	failed     uint32              // the body whose step panicked: it is not stepped again
	dummy      bool                // a Workshop dummy bot (dummybots.go): the match's, made and taken away by graphs
	dummySlot  int                 // its slot in its team
	brain      *botBrain           // its AI controller (herobrain.go), made at its first step; nil before and for a hero with no AI
	passive    bool                // a test command's target (gamehost.BotOptions.Passive): it never gets a brain
	follow     bool                // it walks after its owner (gamehost.BotOptions.Follow, botdrive.go's driveGoal)
	pocket     bool                // it is its owner's bodyguard (gamehost.BotOptions.Pocket, botpocket.go), or one that roams
	roams      bool                // it goes its own way (gamehost.BotOptions.Ally, roamOf)
	difficulty gamehost.Difficulty // an NPC's (gamehost.BotOptions.Difficulty)
	press      botPress            // the buttons a test command holds for it (PressWithAllyBot), over what its AI asks
	drive      *botDrive           // a filler's walk to its goal while its AI asks for no move (botdrive.go)
	mind       *botMind            // what a filler keeps from tick to tick for its skill (botskill.go)
	ctlTried   bool                // its controller graph was started once (startBotController), or tried and failed
	ctlPicked  bool                // its controller was given the bot's hero as its pick
	graphWalk  heroGraphWalk
}

// botPress is a test command's hold of a hero bot's buttons until a tick, facing a player's body (its eyes at the target's
// middle) while it lasts.
type botPress struct {
	buttons int
	until   int
	at      *Player
	// the command's throttles while it holds
	forward, right int
}

// botFloor is what placing a bot asks of the map's collision (*collision.World).
type botFloor interface {
	RayHit(origin, direction [3]float64, length float64, category int, ignore func(collision.TriInfo) bool) (float64, collision.TriInfo, bool)
	Ground(x, z, top, bottom float64, category int) (collision.Ground, bool)
}

// botSpot is where a bot stands for a player whose feet are at feet and who faces yaw; false when there is no room. A
// nil floor is the flat floor of a map whose collision is loading: the bot stands at the player's height. A spot the
// hostile test names (a spawn room that serves another team than the bot's: its graph's intruder scan hurts the bot there
// by 400 a second, which killed every enemy bot put in front of a player standing in their own room) is passed over for
// the next metre ahead, as far as botPush further than BotDistance and the wall allow.
func botSpot(floor botFloor, feet [3]float64, yaw int, hostile func(spot [3]float64) bool) ([3]float64, bool) {
	angle := float64(yaw) * 2 * math.Pi / 65536
	ahead := [3]float64{math.Sin(angle), 0, math.Cos(angle)}
	limit := BotDistance + botPush
	if floor != nil {
		chest := [3]float64{feet[0], feet[1] + botChest, feet[2]}
		if wall, _, hit := floor.RayHit(chest, ahead, limit+botClearance, collision.Mover, nil); hit {
			limit = min(limit, wall-botClearance)
		}
	}
	first := min(BotDistance, limit)
	if first < BotNearest {
		return feet, false
	}
	for distance := first; distance <= limit; distance += botPushStep {
		spot := [3]float64{feet[0] + ahead[0]*distance, feet[1], feet[2] + ahead[2]*distance}
		if floor != nil {
			ground, ok := floor.Ground(spot[0], spot[2], feet[1]+botStepUp, feet[1]-botDrop, collision.Mover)
			if !ok {
				continue
			}
			spot[1] = ground.Y
		}
		if hostile != nil && hostile(spot) {
			continue
		}
		return spot, true
	}
	return feet, false
}

// placedSpot is a chosen spot for a bot (gamehost.BotPlace): its At, else Ahead along the facing yaw and Right to its right
// of the player's feet, put on the floor below it (within botStepUp above and botDrop below); false when there is no floor
// there or the spot is in a room that hurts the bot (hostile).
func placedSpot(floor botFloor, feet [3]float64, yaw int, place gamehost.BotPlace, hostile func(spot [3]float64) bool) ([3]float64, bool) {
	spot := feet
	if place.At != nil {
		spot = *place.At
	} else {
		angle := float64(yaw) * 2 * math.Pi / 65536
		fx, fz := math.Sin(angle), math.Cos(angle)
		spot[0] += fx*place.Ahead - fz*place.Right // right of a facing (fx, fz) is (-fz, fx), as herobrain steers
		spot[2] += fz*place.Ahead + fx*place.Right
	}
	if floor != nil {
		ground, ok := floor.Ground(spot[0], spot[2], spot[1]+botStepUp, spot[1]-botDrop, collision.Mover)
		if !ok {
			return spot, false
		}
		spot[1] = ground.Y
	}
	if hostile != nil && hostile(spot) {
		return spot, false
	}
	return spot, true
}

// yawToward is the yaw (65536 a turn, 0 along +Z) of a body at from that faces to.
func yawToward(from, to [3]float64) int {
	angle := math.Atan2(to[0]-from[0], to[2]-from[2])
	return wrapYaw(int(math.Round(angle * 65536 / (2 * math.Pi))))
}

// heroBots are the bots in the match.
func (m *Match) heroBots() []*Player {
	var out []*Player
	for _, p := range m.players {
		if p.bot != nil {
			out = append(out, p)
		}
	}
	return out
}

// botSlot is a slot for a new bot: one no bot holds and, if a bot held it, one that has rested since; false for none.
func (m *Match) botSlot() (int, bool) {
	held := map[int]bool{}
	for _, b := range m.heroBots() {
		held[b.slot] = true
	}
	for slot := botSlotFirst; slot <= botSlotLast; slot++ {
		if rested, used := m.botSlotsFree[slot]; !held[slot] && (!used || m.now >= rested) {
			return slot, true
		}
	}
	return 0, false
}

// addBot makes a bot of the owner's that plays hero at spot, facing yaw, in the slot and in the team, and brings it into the
// world. The bot is named as its hero is: two bots of one hero have one name and stay apart by their entities. kind says what
// bot it is (passive, a filler, a room's AI player, a dummy) before it comes in, as its controller asks (startBotController).
func (m *Match) addBot(owner *Player, hero catalog.GameHero, spot [3]float64, yaw, slot, team int, kind heroBot) *Player {
	m.botsMade++
	account := botAccounts + uint64(m.botsMade)
	name := hero.Name
	p := newPlayer(m, slot, gamehost.PlayerSpec{Account: account, Name: name, Hero: hero.GUID, Team: team}, hero, int(retailQuanta))
	kind.owner, kind.yaw = owner, yaw
	p.bot, p.difficulties = &kind, map[uint64]gamehost.Difficulty{hero.GUID: kind.difficulty}
	m.assignBotSkin(p, hero.GUID)
	var ownerCard jamcodec.Message
	if owner != nil {
		ownerCard = owner.card
	}
	p.card = botCard(ownerCard, account, fmt.Sprintf("%s#%d", name, 1000+account%9000))
	p.spawn = spawnPoint{spot, float64(yaw) * 360 / 65536}
	if last, held := m.botBodies[slot]; held {
		p.body = last
		p.NewBody() // the slot's bodies go on from its last bot's: none of that bot's ids is made again at once
	} else {
		p.mover = p.newMover()
	}
	m.players = append(m.players, p)
	m.modePlayersChanged()
	p.stepsDone, p.spawned = 4, true
	m.notices.EnteredWorld(noticePlayer{p})
	m.startBotController(p)
	if !p.hasBody {
		m.switchHero(p, hero)
	}
	return p
}

// assignBotSkin gives a bot the skin it wears for a hero: a random skin of the hero's from the item table
// (Deps.BotSkins), one no other bot of the match wears for that hero while one is left, kept for the bot's lifetime and
// the same on every body of that hero (a respawn, a filler's new body). A hero with no skin in the table (an NPC) keeps
// its own look. Now and then the skin comes with the hero's golden weapon, where the graph data has it.
func (m *Match) assignBotSkin(p *Player, hero uint64) gamehost.Skin {
	if skin, ok := p.skins[hero]; ok && skin.Theme != 0 {
		return skin
	}
	list := m.deps.BotSkins[hero]
	if len(list) == 0 {
		return gamehost.Skin{}
	}
	used := map[int]bool{}
	for _, b := range m.players {
		if b == p || b.bot == nil || b.hero.GUID != hero {
			continue
		}
		if skin, ok := b.skins[hero]; ok && skin.Theme != 0 {
			used[skin.Theme] = true
		}
	}
	pool := make([]gamehost.Skin, 0, len(list))
	for _, skin := range list {
		if !used[skin.Theme] {
			pool = append(pool, skin)
		}
	}
	if len(pool) == 0 {
		pool = list
	}
	seed := uint64(m.seed) ^ uint64(p.account)*0x9E3779B97F4A7C15 ^ hero*0xBF58476D1CE4E5B9
	rng := rand.New(rand.NewSource(int64(seed)))
	skin := pool[rng.Intn(len(pool))]
	if rng.Intn(8) == 0 && m.deps.Graphs.SkinWeapon(uint64(skin.Theme), true) != 0 {
		skin.Golden = true
	}
	if p.skins == nil {
		p.skins = map[uint64]gamehost.Skin{}
	}
	p.skins[hero] = skin
	return skin
}

// botCard is a bot's card: its owner's (the icon, the frame and the level) with the bot's id and name.
func botCard(owner jamcodec.Message, account uint64, tag string) jamcodec.Message {
	card := make(jamcodec.Message, len(owner)+3)
	for k, v := range owner {
		card[k] = v
	}
	card["+0x0"], card["+0x10"], card["+0x40"] = jamcodec.ID16(account), jamcodec.ID16(account), tag
	return card
}

// botScript starts the statescript of a bot's body when the body is new: its first, a respawn's, or one it changed to. A
// player's starts with the create of the own body its client is sent (ownBodyUpdates); a bot has no client, so switchHero
// starts it, and the next step does for a body it changed to.
func (m *Match) botScript(p *Player) {
	if !p.hasBody || p.bot.scripted == p.body {
		return
	}
	p.bot.scripted = p.body
	m.startBodyScript(p, world.NewEntityUpdate(p.body))
}

// stepHeroBots gives each bot its command of the tick: what its AI asks (heroCommand), else no keys, facing the way it was put.
func (m *Match) stepHeroBots(tick int) {
	bots := m.heroBots()
	if len(bots) > 0 && tick%precutEvery == 0 {
		m.precutPaths()
	}
	for _, p := range bots {
		if p.bot.fill {
			m.watchEvents() // what a filler hears happen: once a tick, before any decides
			break
		}
	}
	for _, p := range bots {
		if p.bot.failed != p.body {
			m.guarded(p, func() {
				if p.bot.fill && !m.maps.FreeForAll && p.controller == nil && p.freshRound && !p.hasBody {
					if m.modeFromGraph() && (m.modePlay.stage <= modescript.StageAssemble || !m.fillerRespawnPoint(p)) {
						return
					}
					hero, moved := m.fillerHeroAt(p, p.hero) // chosen before the body, as any pick is (fillerHeroAt)
					m.switchHeroAt(p, hero, &p.spawn)
					if moved {
						renameFiller(p)
					}
					m.tellSpawned(p)
				}
				m.startBotController(p)
				m.botScript(p)
				m.heroThink(p, tick)
				c := m.heroCommand(p, tick)
				m.runTactics(p, &c, tick)
				m.heroGraphInput(p, &c, tick)
				if !p.bot.graphWalk.ownsMove || p.bot.press.until > tick || m.goesToRevive(p) || p.bot.pocket {
					m.drive(p, &c, tick)
				}
				m.keepApart(p, &c)
				m.travel(p, &c, tick)
				m.steer(p, &c, tick)
				m.holdBurst(p, &c)
				if p.bobFalls() {
					c.Forward, c.Right, c.Buttons = 0, 0, 0
				}
				keepBurst(p)
				if !m.fillerMayFight(p) {
					c.Buttons &= commands.Jump
					if !m.fillerMayMove(p) {
						c.Forward, c.Right, c.Buttons = 0, 0, 0
					}
				}
				m.traceBot(p, &c, tick)
				p.bot.sentYaw, p.bot.sentBody = c.Yaw, p.body
				p.TakeCommands([]commands.Command{c})
				if p.bot.mind != nil {
					p.bot.mind.stepped = m.tick
				}
			})
		}
	}
}

// A team filler has a body while players load and assemble. Keep it at the
// spawn until its side can move, while still stepping the mover for physics.
func (m *Match) fillerMayMove(p *Player) bool {
	if m.maps.FreeForAll || m.waves != nil {
		return true
	}
	if m.custom.On && m.worldSent && m.modePlay.stage == modescript.StageWaiting {
		return true
	}
	if m.maps.ModeGUID == guidname.ModeControl && m.modePlay.stage == 2 {
		return true // Control's spawn doors stay shut during setup (0xEC2 n24).
	}
	defend, setup := m.defendingTeamInSetup()
	return setup && p.team == defend
}

// startBotController runs the bot's controller from its team's controller graph, as a player's does (startController), once the
// mode's graphs run: Deathmatch's controller 0xF74 launches 0x104B, which puts the player in the mode's player list 0x2C2A
// (0x873) that the scoreboard 0xF75 n42 (STUStatescriptStateForEachIndex, StatescriptStateForEachIndex) makes one row section of per index (n43
// reads list[index]; the client's begin, mirror), and keeps the score 0x9C3 those rows and the leader row
// read. With none, a hero bot had no row and scored nothing (s199). A bot's pawn is the body it already has: the graph's ask
// for the same hero is no new body (controllerSpawn). A Workshop dummy bot runs one only in a free-for-all, where the rows are
// the controllers' (the team controller 0x0C90 n3, n50, n53, n131, n146, n217, n284 reads the dummy mark 0x5C89 on its own
// entity: stock runs controllers for dummy bots); in a team mode the team's slots list it and its controller's hero select
// and spawn order are not ported for it. Not for a mission unit (npc). A bot whose AI brain runs (heroBrainOf, on the same player
// entity) runs it too and fights on (s199b: the bench, not the controller, had held its commands, TestS101).
func (m *Match) startBotController(p *Player) {
	if !p.bot.ctlTried {
		if p.bot.dummy && !m.maps.FreeForAll || p.npc() || p.gone || !m.controllerFromGraph() {
			return
		}
		p.bot.ctlTried = true
		if p.bot.fill && !m.maps.FreeForAll {
			// KNOWN-GAP (s199b): a team mode's filler or room AI player keeps no controller. Its body is made (switchHero) before
			// its controller's hero select takes its pick, so 0xC90 never sends its first spawn request (n263 -> n259 -> 0x685),
			// its StateHero never begins (v940 stays 0) and the mode's later 0x687 brings nothing: a living filler told 0x5D1 at
			// Control's round change stayed in the last round's room (TestALivingFillerToldToComeBackStandsAtALiveCandidate);
			// fillerComeBack and fillerRespawnPoint bring it back meanwhile. A free-for-all has no such order and is never filled,
			// so its room AI players run their controller there and are listed in Deathmatch's rows.
			return
		}
		m.startController(p)
	}
	// the bot picks the hero it plays on the controller's hero select screen (288B), as a player's client does (21616 PickHero),
	// once the screen runs: without a pick the graph's StateHero never began, so the controller took the mode's 0x687 after a
	// death as nothing and the bot stayed dead. Its StateHero then asks for the hero the bot already has, which makes no new
	// body (controllerSpawn).
	if p.controller == nil || p.bot.ctlPicked || screenInstance(p) == 0 {
		return
	}
	p.bot.ctlPicked = true
	pick := clientPick(p, p.hero.GUID)
	m.controllerMessage(p, pick, guidname.MessagePickHero, jamcodec.BytesAt(pick, "+0x80"))
}

func (p *Player) isPracticePartner() bool {
	return p.bot != nil && p.bot.dummy && p.m.maps.ModeGUID == guidname.ModePracticeRange
}

// guarded runs a step of a hero bot. A panic in it is logged and ends the bot's steps for this body, as a panic in a
// body's statescript ends that script: the other bots, the match and the others on the game server go on.
func (m *Match) guarded(p *Player, step func()) {
	defer func() {
		if r := recover(); r != nil {
			failure := recovered(r)
			m.warnf("%s's step failed: %v; it takes no more steps in this body", p.name, failure)
			m.noteCrash("bot", p, compOf(p.bodyScript), failure, "the bot takes no more steps in this body")
			p.bot.failed = p.body
		}
	}()
	step()
}

// retireBrain ends the bot's AI controller.
func (m *Match) retireBrain(b *Player) {
	br := b.bot.brain
	if br == nil {
		return
	}
	m.stopHeroGraphMove(b, br.engine)
	if br.script != nil {
		br.script.Retire()
	}
	b.bot.brain = nil
}

// removeBot removes the bot and its body from the match and from each client that saw it.
func (m *Match) removeBot(b *Player) {
	if b.npc() || b.isPracticePartner() {
		m.notices.Forget(noticePlayer{b})
	} else {
		m.notices.Left(noticePlayer{b})
	}
	b.gone, b.spawned = true, false
	m.modePlayersChanged()
	m.leaveReplay(b)            // its messages not read yet stay in the recording
	m.reels.Forget(b.reelKey()) // the messages kept for reels seen from it (Player.QueueReliable): its slot goes to a later bot
	m.retireBodyPets(b)
	m.stopBodyScript(b)
	m.stopController(b) // its controller graph (startBotController) ends as a leaving player's
	m.letGo(b)
	m.retireBrain(b)
	if b.hasBody {
		m.destroyForOthers(b, b.body)
	}
	for _, viewer := range m.players {
		if _, shown := viewer.shown[b.entity]; shown {
			delete(viewer.shown, b.entity)
			destroy := world.NewEntityUpdate(b.entity)
			destroy.Op = world.OpDestroy
			viewer.Queue(destroy)
		}
	}
	m.players = slices.DeleteFunc(m.players, func(p *Player) bool { return p == b })
	if m.botSlotsFree == nil {
		m.botSlotsFree, m.botBodies = map[int]float64{}, map[int]uint32{}
	}
	m.botSlotsFree[b.slot] = m.now + slotRest
	m.botBodies[b.slot] = b.body
	if b.bot.owner == nil {
		m.logf("%s, a filler, is gone", b.Describe())
	} else {
		m.logf("%s, %s's bot, is gone", b.Describe(), b.bot.owner.name)
	}
}

// removeBotsOf takes away the bots the player asked for and returns how many there were.
func (m *Match) removeBotsOf(owner *Player) int {
	n := 0
	for _, b := range m.heroBots() {
		if b.bot.owner == owner {
			m.removeBot(b)
			n++
		}
	}
	return n
}

// wrapYaw is an angle in s16 units within -32768 to 32767, as a command carries it.
func wrapYaw(units int) int { return int(int16(units)) }
