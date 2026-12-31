// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientcomp"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

const (
	playerFlags = world.WithParticipant | world.PlayerPath | world.WithTransform | world.WithScale
	bodyFlags   = world.WithTransform | world.WithScale
)

// rotation is the quaternion (x, y, z, w) of a yaw in the commands' s16 units, about +Y.
func rotation(yaw int) [4]float32 {
	half := float64(yaw) * math.Pi / 65536
	return [4]float32{0, float32(math.Sin(half)), 0, float32(math.Cos(half))}
}

func floats(v [3]float64) [3]float32 { return [3]float32{float32(v[0]), float32(v[1]), float32(v[2])} }

// bodyCreate sends the hero body, including its movement state, independently of the player controller.
// Another player's body is made without PlayerPath, as the player's own is: PlayerPath makes the client add component 29
// (0x64EE90), whose dependency mask adds 44 to the body itself, and GetPrimaryPossessorEntity (0xda8520 -> 0xDA7F10) then
// returns the body before checking the reverse link. Everything that asks for the player behind a body then got the body:
// mission HUDs, and the comm wheel's chat lines ("%1$s (%2$s): Hello!", 0x5AD n78 and its siblings), whose hero
// (STUConfigVarGetEntityHeroName 0x9389b0 -> 0x7f1dd0: the possessor's 75 +0xd0) came out empty on every other client:
// "Arend (): Hello!" (owner report 2026-11-24; DATA, a teammate's client's memory: the body A0000101 -> itself, name "";
// its own body A0000201 -> A0000200, name "Mercy"). The possessor is the player's entity, by 44's update (showPossession).
// The movement block stays (WithMovement).
func (m *Match) bodyCreate(origin int, owner *Player, state *world.Movement, own bool) (*world.Record, error) {
	if own {
		return m.ownBodyCreate(origin, owner, state)
	}
	return m.placedCreateAs(origin, bodyFlags, owner.ownBodyGUID(), m.restPose(owner), owner.skinOf(), m.bodyComponents(owner, owner.teamBits()))
}

// restPose is a body's movement state at rest for a create's movement block: its place and facing, the body's gravity scale,
// the spring offsets at rest and no input ever (f24 the gravity scale, f52 = f56 the rest steps, the last input tick 0xFFFFFFFF).
func (m *Match) restPose(owner *Player) *world.Movement {
	return &world.Movement{
		Position: owner.feet(), Yaw: owner.yawNow(), Gravity: m.deps.gravityOf(owner.ownBodyGUID()), Spring: m.restSprings(owner.ownBodyGUID()),
		InputFrame: world.FramePtr(world.NoInput),
	}
}

// placedCreate is the create record of a body placed by its transform and a movement block: see bodyCreate.
func (m *Match) placedCreate(origin int, definition uint64, state *world.Movement, skin gamehost.Skin, components world.Components) (*world.Record, error) {
	return m.placedCreateAs(origin, world.PlayerPath|bodyFlags, definition, state, skin, components)
}

// placedCreateAs is placedCreate with the create's flag byte (the movement block adds WithMovement).
func (m *Match) placedCreateAs(origin int, flags int, definition uint64, state *world.Movement, skin gamehost.Skin, components world.Components) (*world.Record, error) {
	o := world.DefaultCreate()
	o.Flags = flags
	o.Position = floats(state.Position)
	o.Rotation = rotation(state.Yaw)
	o.Movement = state
	// The block's frame is written as the raw 32-bit value 0xFFFFFFFF - tick; the client takes it off its base
	// 0xFFFFFFFF, so the state sits at the tick itself and every later record is newer.
	o.FrameBack = world.CreateFrameBack(m.tick)
	o.SkinTheme, o.GoldenSkin = uint32(skin.Theme), skin.Golden
	return world.Create(origin, definition, components, o)
}

// bodyComponents is a body's components on another client: the team word (26), the health (51) and the hero (123).
func (m *Match) bodyComponents(owner *Player, filter uint64) world.Components {
	components := world.Components{{Index: 26, Values: []any{filter | owner.kindBits()}}}
	if m.bodyHas(owner, healthClass) {
		components = append(components, m.healthComponent(owner))
	}
	if m.bodyHas(owner, heroClass) {
		components = append(components, world.Component{Index: 123, Values: []any{owner.heroGUID()}})
	}
	return components
}

// healthComponent gives a new viewer the body's current pools. A body with no health record starts at its base values.
func (m *Match) healthComponent(owner *Player) world.Component {
	if v := m.combat.Vitals(owner.body); v != nil {
		return v.Whole()
	}
	pools := owner.poolsOf()
	return world.Health(float32(pools[0]), float32(pools[0]), float32(pools[1]), float32(pools[2]))
}

// tellNPCPools sends the viewer an NPC body's pools as its client first has the body: the graphs' HealthPool states may begin after the
// create was built, and an update of them before the client has the body goes nowhere (combat.sendHealth clears what changed).
func (m *Match) tellNPCPools(viewer, owner *Player) {
	v := m.combat.Vitals(owner.body)
	if v == nil || !owner.hero.NPC || !m.bodyHas(owner, healthClass) {
		return
	}
	component := v.Whole()
	update := world.NewEntityUpdate(owner.body)
	update.Op = world.OpUpdate
	update.Build = func(origin int) (*world.Record, error) { return world.Update(origin, world.Components{component}) }
	viewer.Queue(update)
}

// The classes of the components a create carries only for a definition that holds them: the health (51) and the hero (123, which
// the client's component mapper gives to STUCharacterBodyComponent: CODE, after upstream's pull request #79, Xref's reading of the 1.74 PC
// client's mapper). A component the entity's definition lacks fails the client's whole frame.
const (
	healthClass = "STUHealthComponent"
	heroClass   = stuname.STUCharacterBodyComponent
)

// bodyHas says whether a body's definition holds a component, so that its create carries it. A playable hero's definition
// holds every one a body's create carries; an NPC body's is the install's manifest (graph.Body.ComponentFields): the Zomnic,
// the Shock-Tire, the Zombardier and the Gunship have no hero component and the Boat no health either (MEASURED, the install).
func (m *Match) bodyHas(owner *Player, class string) bool {
	if !owner.hero.NPC {
		return true
	}
	body, ok := m.deps.Graphs.Bodies()[owner.ownBodyGUID()]
	_, has := body.ComponentFields[class]
	return !ok || has
}

// ownBodyCreate is the owner's own body: its hero's health pools (component 51), team bit and hero inside the create,
// and its projectile lease (component 90).
func (m *Match) ownBodyCreate(origin int, owner *Player, state *world.Movement) (*world.Record, error) {
	components := m.ownComponents(owner)
	if lease := m.combat.Projectiles().Lease(owner); len(lease) > 0 {
		components = append(components, world.Component{Index: 90, Values: []any{lease}})
	}
	o := world.DefaultCreate()
	o.Flags = bodyFlags
	o.Position = floats(owner.feet())
	o.Rotation = rotation(owner.yawNow())
	o.Movement = state
	// The state is stamped with the tick, as placedCreate does. The client files the create's state in ring A of component 0x1C
	// as the newest one of the server (0x64a970, its frame also at +0x3E0), and lets a later record in only with a higher
	// frame, compared unsigned (0x7ca7cf to 0x7ca7e7). Under the default 0xFFFFFFFE none of the owner's records ever got in,
	// and what is drawn from the server's states stayed at the spawn point: a charge, whose holder is
	// STUStatescriptStateSuppressMovementPrediction (live 2026-10-17).
	o.FrameBack = world.CreateFrameBack(m.tick)
	skin := owner.skinOf()
	o.SkinTheme, o.GoldenSkin = uint32(skin.Theme), skin.Golden
	return world.Create(origin, owner.keyedBodyGUID(), components, o)
}

// ownComponents are the components the owner's own body carries in its create but the lease: the health (51), the team word
// (26) and the hero (123), the ones its definition holds.
func (m *Match) ownComponents(owner *Player) world.Components {
	var components world.Components
	if m.bodyHas(owner, healthClass) {
		components = append(components, m.healthComponent(owner))
	}
	components = append(components, world.Component{Index: 26, Values: []any{owner.teamBits() | owner.kindBits()}})
	owner.ownConcealTold = owner.concealBits() // built at the send: the create carries the word of that moment (tellOwnWord)
	if m.bodyHas(owner, heroClass) {
		components = append(components, world.Component{Index: 123, Values: []any{owner.heroGUID()}})
	}
	return components
}

// BodyKind is the bits added to every body's filter word (component 26) on every client. The client copies the
// word's low 48 bits into the entity's class word (component 1's +0x270, by FilterBits_SyncFromComponent26 RVA
// 0xB8B020 and SceneObject_SetWord270Masked), and a weapon trace's entity stage (Trace_Cast RVA 0xBEEEB0 ->
// TargetTrees_SweepClass with the class key 0x10000) only searches the entities whose class word holds bit 16: a body
// with the team bit alone is not a candidate of the shooter's own projectile sweep. 0x14041 is the kind bits a bot's
// body or its pawn is given, bit 16 among them. Without them the shooter's own projectiles passed through every body;
// bit 16 alone was enough in a test.
const BodyKind uint64 = 0x14041

// PlayerKind is kind bit 18, the kind of a body a player controls (its player entity possesses it): the bit 0x40000 of the filters'
// kind masks (m_acceptBitmask) that 56 graphs name (the hero graphs' searches for an enemy player: Echo's Duplicate 0x19EB, Sombra's
// detection 0xC9B, the graph 0x2535 nine heroes share; the mode graphs' searches for the players on a point or at a flag). The
// client builds none of a body's kind bits itself (gap-sv4): its own target scan (0xCAE3B0) takes its candidates from the entity trees
// by the class word, the low 48 bits of component 26, so a body without the bit is no candidate of those searches on the client, and
// the server's own search must find the same bodies. A training bot has no player entity that possesses it (botNoticeCreate), so it
// does not carry the bit (HYPOTHESIS: refuted by a retail range's bot that Echo can copy).
const PlayerKind uint64 = 0x40000

// AIKind is kind bit 1 (0x2), INFERRED as the kind of a mission's AI unit body from the data: Retribution's zone 0x14D4 n5 lists the
// Talon units' bodies (tag 0x46F) to destroy by accept 0x2 and the enemy team's 0x1000000, and the graphs that want only the
// players' bodies reject it (0xDF4, 0xEC5: accept 0x40000, reject 0x2). Authored NPC bodies also carry it (madeHost.BodyWord).
const AIKind uint64 = 0x2

// kindBits are the kind bits of the player's body in component 26: BodyKind and PlayerKind, AIKind on a mission unit's,
// WorldKillKind on a dead body the world killed (worldkill.go), and the bits of a phased body (phased.go).
func (p *Player) kindBits() uint64 {
	bits := BodyKind | PlayerKind | p.phasedKind()
	if p.npc() {
		bits |= AIKind
	}
	if p.worldKilledNow() {
		bits |= WorldKillKind
	}
	return bits
}

// friendlyBot reports whether the bot is on the viewer's team: allies do not stop each other's bodies.
func (m *Match) friendlyBot(viewer *Player, b *bots.Bot) bool {
	return viewer != nil && !m.maps.FreeForAll && b.Team == viewer.team
}

// botCreate is a training bot's body, as a player's body on another client: placed by its transform, moved by movement
// records from the next frame on. Without a player body's 123 (the hero): the bots' bodies have no such component, and
// the client fails the whole frame on one it cannot place (assert 0xD62712AE, "Failed to deserialize component update
// ... 143E ... /123"; 143E has 1, 3, 4, 22, 24, 25, 26, 28, 31, 35, 39, 43, 47, 49, 51, 69, 76, 78, 83, 86, 90, 97,
// 115, 119, 122, 127).
func (m *Match) botCreate(viewer *Player, b *bots.Bot) func(origin int) (*world.Record, error) {
	m.sawCreate(viewer, b) // a new entity on the viewer's client, its ring empty (bots_seen.go)
	return func(origin int) (*world.Record, error) {
		rest := m.deps.restOf(b.Body)
		state := &world.Movement{
			Position: b.Position, Yaw: int(math.RoundToEven(b.Yaw)), Gravity: m.deps.gravityOf(b.Body), Spring: [2]int{rest, rest},
			InputFrame: world.FramePtr(world.NoInput),
		}
		flags := world.PlayerPath | bodyFlags // see bodyCreate
		if _, ok := m.botControllerDefinition(b); ok && b.NoticeEntity != 0 {
			// No PlayerPath: its builder (0x64EE90) adds 29 to the body, 29's mask brings 44, and the client's possessor lookup
			// (0xDA7F10) takes a body's own 44 before the world's table. The body was then its own possessor and the kill feed
			// (0DEA #11866) took the victim's portrait from the body, which holds no hero (feedprobe, 2026-11-21: C0001002 ->
			// C0001002; the player's own body, made without PlayerPath, A0000101 -> A0000100). Without it the possessor is the
			// AI controller, whose 75 holds the hero (botCharacter). The movement block stays (WithMovement).
			flags = bodyFlags
		}
		return m.placedCreateAs(origin, flags, b.Body, state, gamehost.Skin{}, m.botComponents(viewer, b))
	}
}

// botNoticeCreate is a training bot's AI controller on the clients (aiControllerCreate); a bot whose body names no such
// controller definition keeps the name-only player controller (29, the BattleTag). The bot's body in the three slots of 44 goes
// as an update after this create (botCreates).
func (m *Match) botNoticeCreate(origin int, b *bots.Bot) (*world.Record, error) {
	if def, ok := m.botControllerDefinition(b); ok {
		return aiControllerCreate(origin, def, b.Team, b.Hero)
	}
	return nameOnlyCreate(origin, b.NoticeEntity, b.Team, b.Name)
}

// aiControllerCreate is an AI's controller on the clients: a training bot's (botNoticeCreate) or an AI player's of a hero no
// player picks, a mission unit's (npcControllerCreate). Its body's definition names the controller's (m_defaultController,
// graph.Body.Controller: ...1404 for the training bots, 0x1D41 for Retribution's Trooper, 0x1E7E for its Sniper), whose STUAIBot
// the client builds as component 92 and, through 92's mask, 44 (the possessor). The create sends the team word (26), 75's hero
// (aiCharacter, the kill feed's victim portrait) and 92's hero (STUConfigVarIsEntityAIBot of it is true; graph 1FC0's elimination
// label, the kill feed and the bar name it by that hero through CD7F3617: the name builder 0xDA3F80 reads 92 at 0xDA493A and
// asks the world's naming service at 0xDA4CF3). The definition builds no 29, which the client would refuse. 44 goes as an
// update after the body's create and this one (aiPossessorUpdate).
//
// The kill feed reads this controller: a unit's body graph 0x0C18 sends 0x765 at its death unless its #10155 is true (n16's
// m_falsePlug; the data sets it for the ordinary units), and the mode's 0x0DEA n4 looks the victim up as #11866 =
// DB742151(body), the possessor table, then names it (#9333, GetEntityName) and portrays it (#9331, GetHeroIcon of
// GetEntityHero, 0xCDF220: component 75 at 0xCDF37C). With the name-only entity the line's victim half drew blank.
func aiControllerCreate(origin int, definition uint64, team int, hero uint64) (*world.Record, error) {
	components := world.Components{
		{Index: 26, Values: []any{uint64(playerFilter) | (uint64(teamBit) << uint(team))}},
		aiCharacter(hero),
		{Index: 92, Values: []any{hero}},
	}
	return world.Create(origin, definition, components, createOptions(world.WithTransform|world.WithScale))
}

// npcControllerCreate is the player entity of an AI player whose hero no player picks (Player.npc, a mission unit) on the
// clients: its body's AI controller (aiControllerCreate) when the body's definition names one the client builds with 92 and 44,
// else the name-only controller (29), which a kill notice (25005's victim) and "ELIMINATED <name>" (0x1FC0) read.
func (m *Match) npcControllerCreate(origin int, p *Player) (*world.Record, error) {
	if def, ok := m.aiControllerDefinition(p.ownBodyGUID()); ok {
		return aiControllerCreate(origin, def, p.team, p.hero.GUID)
	}
	return nameOnlyCreate(origin, p.entity, p.team, p.name)
}

// nameOnlyCreate is the name-only controller at the entity: its team word and its name (29), nothing else. A mission unit's
// player entity whose body names no AI controller is made so (npcControllerCreate), as its body alone cannot name it to the HUD.
func nameOnlyCreate(origin int, entity uint32, team int, name string) (*world.Record, error) {
	components := world.Components{
		{Index: 26, Values: []any{uint64(playerFilter) | (uint64(teamBit) << uint(team))}},
		{Index: 29, Values: []any{world.DBID{uint64(entity), 0xB07}, name}},
	}
	// 0x20 (WithParticipant) would add component 74 and may create a
	// phantom team-list participant; only a name-bearing entity is needed.
	return world.Create(origin, guidname.EntityPlayer, components, createOptions(world.PlayerPath|world.WithTransform|world.WithScale))
}

// botControllerDefinition is the definition of the bot's AI controller (aiControllerDefinition of its body).
func (m *Match) botControllerDefinition(b *bots.Bot) (uint64, bool) {
	return m.aiControllerDefinition(b.Body)
}

// aiControllerDefinition is the definition of the AI controller a body definition names (m_defaultController) when the client
// builds it with the AI's component (92) and the possessor (44).
func (m *Match) aiControllerDefinition(bodyDefinition uint64) (uint64, bool) {
	body, ok := m.deps.Graphs.Bodies()[bodyDefinition]
	if !ok || body.Controller == 0 {
		return 0, false
	}
	def, ok := m.deps.Graphs.EntityDef(body.Controller)
	if !ok || !clientcomp.Created(def.Components, 92) || !clientcomp.Created(def.Components, 44) {
		return 0, false
	}
	return body.Controller, true
}

// aiPossessorUpdate is the update of an AI controller naming its body in the three slots of component 44 (controlled, looked
// through, primary), after the controller's create and the body's: the client files its possessor table (body -> controller,
// DB742151) and the body's possessor (43) only from 44's update listener (botCreates).
func aiPossessorUpdate(controller, body uint32) *world.EntityUpdate {
	u := world.NewEntityUpdate(controller)
	u.Op = world.OpUpdate // without the operation the frame writes the entity's id alone and no record (writeEntity)
	u.Build = func(origin int) (*world.Record, error) {
		return world.Update(origin, world.Components{{Index: 44, Values: []any{body, body, body}}})
	}
	return u
}

// aiCharacter is component 75 of an AI's controller (92's mask builds it): the hero it plays and its last valid hero, as a
// player's possession names them (possessionOf). The kill feed's victim portrait reads it: graph 0DEA n59 (#9331) is the hero
// icon (STUConfigVarGetHeroIcon) of HeroOf (STUConfigVarGetEntityHero, 0xcdf220: 75's +0xd0) of DB742151(victim), the
// controller; with 75 unwritten the hero is 0 and the line's victim side stays blank. INFERRED: that the stock server writes
// the AI's hero.
func aiCharacter(hero uint64) world.Component {
	return world.Component{Index: 75, Values: []any{hero, nil, nil, hero}}
}

// botComponents is a bot's components on the viewer's client: the team word (26) and the health (51).
func (m *Match) botComponents(viewer *Player, b *bots.Bot) world.Components {
	return world.Components{
		{Index: 26, Values: []any{m.botFilter(viewer, b)}},
		world.Health(float32(b.Health), float32(b.Health), 0, 0),
	}
}

// botFilter is a bot's filter word (component 26) on the viewer's client: its team bit, the spectator bit for an ally
// (which puts the body in the category no body's filter stops, client routine) and the kind bits.
func (m *Match) botFilter(viewer *Player, b *bots.Bot) uint64 {
	filter := uint64(teamBit) << uint(b.Team)
	if m.friendlyBot(viewer, b) {
		filter |= spectatorBit
	}
	return filter | BodyKind
}

// cardNumber is a number of the player's card, nil when it has none.
func cardNumber(card jamcodec.Message, key string) any {
	v, ok := card[key]
	if !ok || v == nil {
		return nil
	}
	n, ok := jamcodec.Uint(v)
	if !ok {
		return nil
	}
	return n
}

// inSpawnRoom is field 6 of component 74 of a player's entity, the client's byte +0xf6.
// STUConfigVarGetHeroSelectCanSelectHero reads it (0xcf1f40) as "in a spawn room", and hero select asks that before it
// opens the screen or takes a pick (288B n187 and n200: 1 opens, 0 refuses; C++ sessions 5 and 12). Nothing in the client
// writes it, so
// the server sets it, from the room's volume: the living body stands in a room that serves its team now (spawnRoom.team),
// as stepSpawnRooms asks for its heal. The room's message 0x723 to the body is no substitute: a new body has it only from
// the room's next scan, and the byte would fall for some frames at every respawn. HYPOTHESIS: the game takes its byte from
// the volume too; refuted by a live session where a hero change is refused inside the team's own room, or offered outside
// every room. It is set before the first body too (the first pick
// comes before there is a body to stand in a room) and while the body is dead. For a living body of a team with no room,
// the byte follows its controller until the mode gives players control (roomlessInPlay).
// The result screen closes hero select for every player.
func (m *Match) inSpawnRoom(p *Player) bool {
	if m.heroSelectEnded() {
		return false
	}
	if !p.hasBody || m.combat.IsDead(p) {
		return true
	}
	if !m.hasRoom(p.team) {
		return !m.roomlessInPlay(p) && controllerAllowsSelect(p)
	}
	return m.inServedRoom(p.team, p.mover.Position)
}

// fieldAllowHeroSelect is STUStatescriptStateHeroSelect's m_allowHeroSelect (+0xE8, a bool config var).
const fieldAllowHeroSelect = "m_allowHeroSelect"

// controllerAllowsSelect is the byte for a living pawn of a team no room serves: whether a hero select state on the player's
// controller (heroselect.FilterClass, which puts itself on the entity's component 74 list at its begin, PC 0xD0FF40) allows the
// select. Its tick (PC slot 28 0xD104E0, console 0x2628DD0) evaluates m_allowHeroSelect (PC 0xD10C30) and keeps it at +0x210
// (0xD10C97). No client code reads +0x210 back (no reader of the offset on the class or its callers, PC listing), so the step
// from that byte to the participant's m_heroSelectCanSelectHero (MECGameModeParticipant +0x86) is the server's: INFERRED, the
// only writer the data gives the field. In the general controller 0xC90 the state is n6, whose m_allowHeroSelect is #8419, a
// Stack set to 1 while 0x68A is held (n9) or with no pawn (n65 on 0x727, n266 on 0x669) and to 0 on 0x832 (n150). The missions'
// controllers (0x0D2A, 0x0F44, 0x194E, their n0 -> n1) hold 0x68A to the owner only while it has no primary possessed entity,
// where the attack modes have the spawn room's body script send it (0xC8E n42, n70). So once a mission's team has spawned the
// byte is 0 and the client's hero select keeps its screen shut on the hero select button (0x288B n26, logical button 81 ->
// n174 -> n180 GetHeroSelectCanSelectHero, client 0xCF1F40, false -> n181 the notice). A hand-written controller (no graph) runs no such
// state and allows nothing here, as those controllers do once there is a pawn.
func controllerAllowsSelect(p *Player) bool {
	if p.controller == nil {
		return false
	}
	for _, inst := range p.controller.Comp.Instances() {
		for _, s := range inst.States() {
			if s.Active && s.Node.Class == heroselect.FilterClass && expr.Truthy(s.EvalField(fieldAllowHeroSelect, false)) {
				return true
			}
		}
	}
	return false
}

// roomlessInPlay reports whether a living body of a team no room serves (Freezethaw's and Elimination's rooms on Ecopoint keep
// team -1) stands in a match that has given the players control: no volume to stand in, so the game's in-spawn-room byte is 0,
// for its client (inSpawnRoom) and its controller's graph (controllerFacts.InSpawnRoom). Answered 1, 288B n183 (BooleanSwitch on
// !CanSelectHero && !#2114) never closed the screen (v2438, RemoteSyncVar to the client) of a player whose hero the controller
// gave without a lock (0C90 n49 -> n54 0x6FE -> n38 -> n270 / n40 v940), while a locked pick closes it by n170 -> n171: live
// 2026-11-21 20:36:22 the client stayed on the hero select in stage 3 and took no movement. Before control (the setup, the hero
// select's own time), dead, between bodies and in a match with no graph frames it stays 1, so no hero is locked there.
// HYPOTHESIS: refuted by a retail Elimination round whose hero select reopens on a living body.
func (m *Match) roomlessInPlay(p *Player) bool {
	return p.hasBody && !m.combat.IsDead(p) && !m.hasRoom(p.team) && m.modeFromGraph() && m.modePlay.playing
}

// Free-for-all 0xF73 n32 starts the result screen with 0x695 before EndMatch marks the match over.
func (m *Match) heroSelectEnded() bool {
	const resultMessage = 0x0240000000000695
	return m.over() || m.mode != nil && m.mode.Raised(resultMessage)
}

// participant are the values of component 74, the hero select participant: the portrait frame, the slot, the role queue's
// role and the spawn room byte (inSpawnRoom).
func (m *Match) participant(p *Player) []any {
	var role any
	if p.role != 0 {
		role = p.role
	}
	inRoom := 0
	if m.inSpawnRoom(p) {
		inRoom = 1
	}
	return []any{cardNumber(p.card, "+0x28"), nil, m.participantSlot(p), nil, nil, role, inRoom, 1, nil}
}

func (m *Match) participantSlot(p *Player) int {
	if p.bot != nil && p.bot.dummy {
		// a Workshop dummy bot is in the slot of its team Create Dummy Bot gave it: Destroy All Dummy Bots 0x2115 n3 takes it
		// away by its team and STUConfigVarGetEntitySlot (destroyDummyBot), which the match's own bot slot (-1 as the s8) missed
		return p.bot.dummySlot
	}
	// Elimination 0D6F indexes its assigned hero list by the slot on the player's team.
	if m.hasTeamParticipantSlots() && !p.spectator() {
		return p.teamSlot
	}
	return p.slot
}

// slotTeam is the team whose slots Player At Slot (ParticipantAt) finds a participant in: the filter word's team
// (runtime.TeamOf), the free-for-all team (4) in a free-for-all, where every player's own team stays 0 or 1.
func slotTeam(p *Player) int {
	return runtime.TeamOf(p.teamBit())
}

// slotTeamOf is the slot team of a participant put on team (slotTeam of its filter word, teamBit): the free-for-all team in a
// free-for-all, whatever team a graph names (a Workshop Team Of answers a player's own 0 there), else the team.
func (m *Match) slotTeamOf(team int) int {
	if m.maps.FreeForAll && team != gamehost.SpectatorTeam {
		return freeForAllTeam
	}
	return team
}

func (m *Match) hasTeamParticipantSlots() bool {
	return m.maps.ModeGUID == guidname.ModeElimination && !m.maps.FreeForAll
}

func (m *Match) nextTeamParticipantSlot(team int) int {
	taken := map[int]bool{}
	for _, p := range m.players {
		if !p.gone && p.team == team {
			taken[p.teamSlot] = true
		}
	}
	slot := 0
	for taken[slot] {
		slot++
	}
	return slot
}

// freeDummySlot is the first slot of a slot team that nobody holds (slotHolder), a player, a seat's bot or a dummy bot: Create
// Dummy Bot's slot -1 ("-1 for first available slot").
func (m *Match) freeDummySlot(team int) int {
	slot := 0
	for m.slotHolder(team, slot) != nil {
		slot++
	}
	return slot
}

// slotHolder is the participant of the slot team in the slot, as ParticipantAt finds it: one who has not left whose slot team
// and slot byte (participantSlot as an s8, the slots players and seat bots have always had) are the asked ones; nil when the
// slot is free. Only Create Dummy Bot asks it: the dummy bot keeps out of every slot Player At Slot already answers.
func (m *Match) slotHolder(team, slot int) *Player {
	for _, p := range m.players {
		if !p.gone && slotTeam(p) == team && int(int8(m.participantSlot(p))) == slot {
			return p
		}
	}
	return nil
}

// sendSpawnRoom tells the player's own client when its spawn room byte changes. The other clients keep the one of the
// create: no graph of theirs reads it of another player.
func (m *Match) sendSpawnRoom(p *Player) {
	in := m.inSpawnRoom(p)
	if in == p.roomSent {
		return
	}
	p.roomSent = in
	update := world.NewEntityUpdate(p.entity)
	update.Op = world.OpUpdate
	update.Build = func(origin int) (*world.Record, error) { // the values of the moment the record is built
		return world.Update(origin, world.Components{{Index: 74, Values: m.participant(p)}})
	}
	p.out.QueueEntities([]*world.EntityUpdate{update})
}

// playerCreate is a player's entity, on the player's own client or another's. The same flags for both: the client adds
// the command components (59, 63) only to the entity 20302 named. It carries the team in the filter
// bits (26, which the client copies into the component GetTeam and IsEnemy read), the player's info (29) and the hero
// select participant (74) with the portrait frame, which makes every client load the frame the team list draws
// , and the role queue role; on the player's own client also the body the player possesses (44, 75)
// and their Tab board numbers (64, owner-only). Other clients get their 44 and 75 once their body is on them
// (showPlayers).
func (m *Match) playerCreate(origin int, p *Player, own bool) (*world.Record, error) {
	components := world.Components{
		{Index: 26, Values: []any{uint64(playerFilter) | p.teamBit()}},
		{Index: 29, Values: playerInfo(p)},
		{Index: 74, Values: m.participant(p)},
	}
	if m.maps.FreeForAll {
		// everyone is on one team in a free-for-all: the group tells the player's client which hero and objects are its own
		components = append(components, world.Component{Index: world.GroupComponent, Values: []any{p.entity}})
	}
	if own {
		p.roomSent = m.inSpawnRoom(p)
	}
	if own && p.hasBody {
		components = append(components, possessionOf(p)...)
	}
	if own {
		p.statsSent = m.board(p)
		components = append(components, world.Component{Index: 64, Values: p.statsSent})
	} else if rows := m.sharedBoard(p); rows != nil {
		// round 48: a mission's end board lists only player entities with component 64 (0xA716D0); round 49: and fills each
		// column from the player's own stat slots (sharedBoard)
		components = append(components, world.Component{Index: 64, Values: rows})
	}
	return world.Create(origin, guidname.EntityPlayer, components, createOptions(playerFlags))
}

func createOptions(flags int) world.CreateOptions {
	o := world.DefaultCreate()
	o.Flags = flags
	return o
}

// playerInfo is component 29 (MPlayerComponentData): the player's id, their BattleTag (m_battleTag: the client names
// the entity by it, as in the hero switch line of the chat), their level (m_playerLevel, the HUD panel's number) and on
// a competitive card their rank (m_rankedLevel, m_heroicRank, m_rankedLevelTier), which the team list shows
// .
func playerInfo(p *Player) []any {
	var rating, place, tier any
	if p.rank != nil {
		rating, place, tier = p.rank.Rating, p.rank.Place, p.rank.Tier
	}
	var tag any
	if t := playerTag(p); t != "" {
		tag = t
	}
	return []any{p.playerID(), tag, cardNumber(p.card, "+0x38"), nil, nil, nil, nil, rating, place, tier}
}

// playerTag is the BattleTag component 29 carries for a player: the card's (+0x40), else the player's name; "" for none.
func playerTag(p *Player) string {
	if t, _ := p.card["+0x40"].(string); t != "" {
		return t
	}
	return p.name
}

// possessionOf are components 44 (three slots: the body controlled, the body looked through and the primary possessable,
// the
// hero's: Player.possessionSlots) and 75 (its hero, skin theme, the last valid hero and field 4, the skin theme of the end board's
// row: the snapshot 0x5FE7E0, node n234 of mode graph 0x100B at the match's end, keeps no row for a player whose +240 is 0, and
// the row's binder 0xA6EA00 takes its portrait from that STUSkinTheme). LIVE 2026-11-07: the row and its portrait follow it.
func possessionOf(p *Player) world.Components {
	look := p.appearanceOf(p.hero, p.skin)
	var theme, weapon any
	if look.theme != 0 {
		theme = look.theme
	}
	if look.weapon != 0 {
		weapon = look.weapon
	}
	rowTheme := look.theme
	if rowTheme == 0 {
		rowTheme = p.hero.GUID // keep the row with older data packs that have no default theme
	}
	// 44 needs all three slots even for the own body: with field 1 alone the hero stands under the map
	components := world.Components{
		slotsComponent(p.possessionSlots()),
		{Index: 75, Values: []any{p.hero.GUID, theme, weapon, p.hero.GUID, rowTheme}},
	}
	return append(components, p.loadoutComponents()...) // the hero's equipped items go with its possession
}

// board is component 64's board fields for the player's own client: the mode's player stats with their medals among
// their teammates (all players in a free-for-all; hero bots never) and their hero's stats.
func (m *Match) board(p *Player) []any {
	values, _ := m.boardTimed(p)
	return values
}

// boardTimed is board, and whether a value of it was asked with the time played, which grows with no write of a record.
func (m *Match) boardTimed(p *Player) (board []any, timed bool) {
	medals := m.medalsOf(p, &timed)
	var hero uint64
	if p.hasBody {
		hero = p.hero.GUID
	}
	playerValues := m.boardValues(p)
	playerValues.timed = &timed
	heroValues := playerValues
	heroValues.record = p.stats.OfHero(hero)
	values := m.deps.Stats.Component(m.maps.ModeGUID, hero, medals, playerValues.of, heroValues.of)
	if m.waves != nil { // a mission's end board: fields 0-4, the mode's player stats with his numbers (round 48)
		for i, e := range m.deps.Stats.PlayerStats(m.maps.ModeGUID) {
			if i < endRowsMost {
				values[i] = world.StatPair{Stat: e.Stat, Value: float32(playerValues.of(e.Stat))}
			}
		}
	}
	return onfire.Own(values, p.fire), timed
}

func (m *Match) boardValues(p *Player) matchValues {
	values := matchValues{record: p.stats, unrecordedTime: m.unrecordedHeroTime(p)}
	if m.deps.Graphs != nil {
		values.src = m.deps.Graphs
	}
	return values
}

// onBoardOf reports whether a player's medals count the other's numbers.
func (m *Match) onBoardOf(p, o *Player) bool {
	return !o.gone && o.bot == nil && (m.maps.FreeForAll || o.team == p.team)
}

// medalsOf is the medal of each of the player's stats among their teammates (board, sendSummary).
func (m *Match) medalsOf(p *Player, timed *bool) map[uint64]int {
	var team []matchValues
	index := -1
	for _, o := range m.players {
		if m.onBoardOf(p, o) {
			if o == p {
				index = len(team)
			}
			values := m.boardValues(o)
			values.timed = timed
			team = append(team, values)
		}
	}
	if index < 0 {
		index = len(team)
		values := m.boardValues(p)
		values.timed = timed
		team = append(team, values)
	}
	mode := m.maps.ModeGUID
	// The medals of the board. Once (cause not found) the client froze its cooldowns, ultimate charge and
	// reloads until the next respawn after an elimination while the board carried a medal; the server's script and the
	// acknowledged frames were fine. Should it come back, the medal fields are the first suspect.
	return m.deps.Stats.MedalsOf(len(team), mode, index, func(player int, stat uint64) float64 {
		return team[player].of(stat)
	})
}

// gameModeCreate sends in component 114 field 2 (m_gameRulesetGUID, the component's +0x140) the game setup's ruleset (+0xA8),
// in every match. The client's game struct getter 0xD9C0E0 compares the two (0xD9C300, 0xD9C307) and on a difference calls
// 0xD9DDB0(field 1, field 2), which looks field 2 up unchecked (0xB90030 -> 0x444F00), or clears the ruleset when it is 0
// (0xD9DE23), then stores field 2 into +0xA8 (0xD9DE28) and field 1 into +0xB0 (0xD9DE69): a 0 wipes a mission's ruleset and
// its forced skins. The ruleset getter 0xD9D860 (from 0xD9D500, the forced skin's path) takes field 2 when it is not 0 (0xD9DA51)
// and else the setup's +0xA8, through the checked lookup 0x173BA30 and an is-a test. Equal values keep both readers on the
// setup's ruleset; an ordinary match's setup names none, and the field is 0 there.
func (m *Match) gameModeCreate(origin int) (*world.Record, error) {
	return world.Create(origin, m.modeDefinition(), world.Components{modeComponent(m.maps.ModeGUID, m.setupRuleset())}, world.DefaultCreate())
}

// modeComponent carries the mode (0C5) and m_gameRulesetGUID (0C0). The
// native lookup at 0xB90030 requires STUGameRuleset. A queue card (0C7)
// fails that check and crashes the client at the unchecked copy.
func modeComponent(mode, ruleset uint64) world.Component {
	return world.Component{Index: 114, Values: []any{nil, mode, ruleset}}
}
