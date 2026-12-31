// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"openwatch/internal/game/guidname"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/comms"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/workshop"
	"openwatch/internal/game/world"
)

// workshopRun is a Workshop rule set the match drives (docs/WORKSHOP.md E10): each Update ticks the executor with the match's
// players, the values read the match (workshopState), and the action graphs run on the settings (mode) entity's component
// while the mode runs from its graph (else on a component of the player's own); conditions run on the player's own component. The global variables
// are the game mode entity's (Set Global Variable writes the settings entity's variables, docs/WORKSHOP.md s1).
type workshopRun struct {
	x        *workshop.Executor
	globals  *workshop.Globals
	comps    map[*Player]*runtime.Component
	global   *runtime.Component // the settings entity's component Ongoing - Global runs on while the mode is not graph-run
	teams    map[uint64]int     // Team enum member id -> the match's team index (-1: every team)
	buttons  map[uint64]int     // Button enum member id -> logical button (workshop.ButtonMap: the Press Button graph's own map)
	slots    [4]int             // Is Using Ability slot (1, 2, 3 = ultimate) -> the logical button of "Ability 1"/"Ability 2"/"Ultimate"
	frame    int
	failed   bool
	critical bool            // the hit combat's Scale saw last is critical (combatScale)
	names    *workshop.Names // the catalogue's names; also the loadouts' logical buttons (abilityOf)
	weapons  map[int]bool    // graph index -> it is a weapon graph (weaponGraph)
	makes    map[uint64]bool // the entity definitions the catalogue's action graphs make (workshopMakes)
	rounds   int             // the round ends seen (Match Round), between marks a round end in progress
	between  bool
}

// workshopMakes reports whether a Workshop action graph makes entities of the definition (its CreateEntity nodes): those live
// until their Destroy action ends them, not entities.LifeSeconds (entities.Config.Lasts).
func (m *Match) workshopMakes(definition uint64) bool {
	w := m.workshop
	if w == nil || w.x == nil {
		return false
	}
	if w.makes == nil {
		w.makes = map[uint64]bool{}
		for _, a := range w.x.Cat.Actions {
			g := w.x.Graph.Graph(a.Graph)
			if a.Graph == 0 || g == nil {
				continue
			}
			for _, n := range g.Nodes {
				if n == nil || n.Class != "STUStatescriptActionCreateEntity" {
					continue
				}
				// the definition as nodes.makeEntity reads it: a constant, or the wrapper STUConfigVarEntityDefinition {m_entityDef}
				for _, field := range []string{"m_entityDefinition", "m_entityDef", "m_controllerDef"} {
					switch v := n.Fields[field].(type) {
					case data.Object:
						if def := data.GUID(v["m_entityDef"]); def != 0 {
							w.makes[def] = true
						}
					default:
						if def := data.GUID(v); def != 0 {
							w.makes[def] = true
						}
					}
				}
			}
		}
	}
	return w.makes[definition]
}

// RunWorkshop makes the match drive x from its next Update. names gives the Team members ("All Teams", "Team 1", "Team 2"):
// HYPOTHESIS, team index 0 is Team 1 (the lobby's first team).
func (m *Match) RunWorkshop(x *workshop.Executor, names *workshop.Names) {
	w := &workshopRun{x: x, comps: map[*Player]*runtime.Component{}, teams: map[uint64]int{}}
	w.globals = workshop.NewGlobals(&runtime.BaseWorld{Roster: objectHost{m}}, GameModeEntity)
	if names != nil {
		for name, team := range map[string]int{"All Teams": -1, "Team 1": 0, "Team 2": 1} {
			for _, mb := range names.Members[name] {
				w.teams[mb.ID] = team
			}
		}
		if i, ok := names.Actions["Press Button"]; ok && x.Graph != nil {
			w.buttons = workshop.ButtonMap(x.Graph, x.Cat.Actions[i].Graph)
		}
		for slot, name := range map[int]string{1: "Ability 1", 2: "Ability 2", 3: "Ultimate"} {
			for _, mb := range names.Members[name] {
				if b, ok := w.buttons[mb.ID]; ok {
					w.slots[slot] = b
				}
			}
		}
	}
	x.Match = workshopState{m}
	x.Vars = w.globals
	w.names = names
	m.workshop = w
}

// ShowWorkshop puts t into the GameSetup the match sends in 20300 (rule tree +0x00, compact text +0x110: workshop.Tree.Setup),
// where the client's Workshop screens read it. Players joining later get it with their 20300.
func (m *Match) ShowWorkshop(t *workshop.Tree) {
	m.setup = t.Setup()
}

// WorkshopGlobals is the rule set's global variable store (nil: no rule set).
func (m *Match) WorkshopGlobals() *workshop.Globals {
	if m.workshop == nil {
		return nil
	}
	return m.workshop.globals
}

// stepWorkshop ticks the rule set: Ongoing - Each Player runs for every player in the match that has spawned into the world.
// A panic in a graph stops the rule set (logged), not the match.
func (m *Match) stepWorkshop() {
	w := m.workshop
	if w == nil || w.failed {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			w.failed = true
			m.logf("workshop: stopped: %v", r)
			m.noteCrash("workshop", nil, nil, recovered(r), "the Workshop script stops")
		}
	}()
	w.frame++
	if between := (workshopState{m}).BetweenRounds(); between != w.between {
		if between {
			w.rounds++
		}
		w.between = between
	}
	var ps []workshop.Player
	carried := false // a client takes the mode entity's frames from the graph: a finished action waits for one to carry it
	for _, p := range m.players {
		carried = carried || !p.gone && p.ModeFromGraph()
	}
	for _, p := range m.players {
		if p.gone || !p.spawned {
			continue
		}
		c := w.comps[p]
		if c == nil {
			c = runtime.NewComponent(runtime.Config{Names: m.deps.Names, Entity: p.entity, Registry: nodes.Shared(), Graphs: m.deps.Graphs, World: w.globals, Rand: m.random,
				Log: func(f string, a ...any) { m.logf("workshop %s: %s", p.name, fmt.Sprintf(f, a...)) }})
			w.comps[p] = c
		}
		wp := workshop.Player{Entity: p.entity, Comp: c}
		if m.modeFromGraph() {
			// the action graphs run on the settings entity (STUConfigVarGetMasterEntity = the mode entity, workshop.Player.Actions): the
			// mode's runner steps them with its graph, its frames carry them to every client (Instance.Sent), and what an
			// action sends to the settings (Destroy All HUD Text's 0xE36) reaches the actions' own entries there
			wp.Actions, wp.Driven, wp.Unsent = m.modePlay.mode.Comp, true, !carried
		}
		ps = append(ps, wp)
	}
	if w.global == nil {
		w.global = runtime.NewComponent(runtime.Config{Names: m.deps.Names, Entity: GameModeEntity, Registry: nodes.Shared(), Graphs: m.deps.Graphs, World: w.globals, Rand: m.random,
			Log: func(f string, a ...any) { m.logf("workshop global: %s", fmt.Sprintf(f, a...)) }})
	}
	g := workshop.Player{Entity: GameModeEntity, Comp: w.global}
	if m.modeFromGraph() {
		g.Actions, g.Driven, g.Unsent = m.modePlay.mode.Comp, true, !carried
	}
	w.x.Global = &g
	w.x.Tick(w.frame, ps)
}

// workshopState answers the Workshop's match and player values from the match (workshop.MatchState).
type workshopState struct{ m *Match }

func (s workshopState) player(entity uint32) *Player {
	for _, p := range s.m.players {
		if p.entity == entity && !p.gone {
			return p
		}
	}
	return nil
}

// Spawned: the player has a hero body in the world ("Has Spawned"), and its client has it: the client drives the new body
// (a command since it was made), or a second went by (a bot, a client that sends none). A Teleport the moment the body was
// made reached a client that had not made it yet, which put it at the spawn: the Doomfist parkour's start teleport after a
// late pick (live 2026-11-10).
// EndMade takes away an entity a Workshop action made (workshop.madeBy), as the action's Destroy has its graph do.
func (s workshopState) EndMade(entity uint32) {
	if s.m.made != nil {
		s.m.made.DestroyEntity(GameModeEntity, entity)
	}
}

func (s workshopState) Spawned(entity uint32) bool {
	p := s.player(entity)
	return p != nil && p.hasBody && s.m.bodyReady(p)
}

// bodyReady reports whether the player's client has the body it plays (Spawned).
func (m *Match) bodyReady(p *Player) bool {
	if p.bot != nil || p.mover == nil || m.tick-p.bodyTick >= bodyReadyTicks {
		return true
	}
	return p.cmdTick > p.bodyTick
}

// bodyReadyTicks is how long a body with no input from its client waits to be spawned for the Workshop: a second.
const bodyReadyTicks = 62

func (s workshopState) Alive(entity uint32) bool {
	p := s.player(entity)
	return p != nil && p.hasBody && !s.m.combat.IsDead(p)
}

// ButtonHeld: the member's logical button (the Press Button graph's map, workshop.ButtonMap) is held on the player's body
// statescript, the same held set the hero graphs' button conditions read (docs/WORKSHOP.md 3c).
func (s workshopState) ButtonHeld(entity uint32, button uint64) bool {
	p := s.player(entity)
	logical, ok := s.m.workshop.buttons[button]
	if p == nil || !ok || !p.hasBody {
		return false
	}
	held, _ := s.m.buttonHeld(p.body, logical)
	return held
}

func (s workshopState) BetweenRounds() bool {
	return s.m.stage() == stageRoundEnd
}

// Host is the first player of the match with a client (HYPOTHESIS: the custom game's host is the lobby's first seat).
func (s workshopState) Host() uint32 {
	for _, p := range s.m.players {
		if !p.gone && p.bot == nil {
			return p.entity
		}
	}
	return 0
}

// Hero is the hero of the player's body (0 before the first pick).
func (s workshopState) Hero(entity uint32) uint64 {
	if p := s.player(entity); p != nil && p.hasBody {
		return p.hero.GUID
	}
	return 0
}

// UsingAbility: an ability node (STU ability, nodes.Ability) of the player's body statescript is running (flag 1) and its hold
// button (m_holdButton) or start button (m_startButton) is the slot's Button member's logical button (Ability 1 35, Ability 2 36,
// Ultimate 37 from the Press Button graph's map). The button test is the client's ability-for-a-button lookup (hold
// button +0x150 first, then start button +0x158), the one the Workshop's own Set Ability Cooldown/Charge/Resource graphs and
// STUConfigVarGetAbilityValue use, so a hold-keyed ability with no start button counts (Doomfist's Seismic Slam 0x0B27 n0 on 36,
// Mercy's Guardian Angel 0x006E n41 on 35). HYPOTHESIS (docs/WORKSHOP.md 3c): the stock server's own evaluator of the value
// (0x55A8 / 0x55A9 / 0x5122) is not in the client; "using" as the running state of that ability is not read from stock.
func (s workshopState) UsingAbility(entity uint32, slot int) bool {
	p := s.player(entity)
	if p == nil || !p.hasBody || p.bodyScript == nil || slot < 1 || slot > 3 || s.m.workshop.slots[slot] == 0 {
		return false
	}
	want := s.m.workshop.slots[slot]
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, st := range inst.States() {
			if a, ok := st.H.(*nodes.Ability); ok && st.Active && a.Flags&nodes.AbilityRunning != 0 && a.OnButton(want) {
				return true
			}
		}
	}
	return false
}

// Health is combat's record of the player's pools together (health, armour, shields: combat.Vitals.Total), 0 without a body.
func (s workshopState) Health(entity uint32) float64 {
	p := s.player(entity)
	if p == nil || !p.hasBody {
		return 0
	}
	if v := s.m.combat.VitalsOf(p); v != nil {
		return v.Total()
	}
	return 0
}

// UltimatePercent is the steered body's ultimate charge (#342e) over its cost (#338e) as a percentage, the pair the client's
// ultimate meter shows (FillUltimate's body); 0 before the graphs set the cost.
func (s workshopState) UltimatePercent(entity uint32) float64 {
	p := s.player(entity)
	if p == nil || !p.hasBody {
		return 0
	}
	_, steered := p.steered()
	if steered == nil || steered.UltCost() <= 0 {
		return 0
	}
	return 100 * ultCharge(steered) / steered.UltCost()
}

// Slot is the player's lobby slot (the event filter "Slot N"). HYPOTHESIS: stock numbers the slots within the team.
func (s workshopState) Slot(entity uint32) int {
	if p := s.player(entity); p != nil {
		if p.bot != nil && p.bot.dummy {
			return p.bot.dummySlot // the slot Create Dummy Bot asked for, which Players In Slot finds it in
		}
		return p.slot
	}
	return -1
}

// AllowedHeroes are the heroes the player's hero select offers (controllerFacts.UsableHeroes: the table less CanUseHero's refusals).
func (s workshopState) AllowedHeroes(entity uint32) []uint64 {
	return controllerFacts(s).UsableHeroes(entity)
}

// RoleHeroes are the playable heroes of a role ("Tank", "Damage", "Support"), in the table's order (All Tank Heroes...).
func (s workshopState) RoleHeroes(role string) []uint64 {
	var out []uint64
	if s.m.deps.Heroes == nil {
		return nil
	}
	for _, h := range s.m.deps.Heroes.All() {
		if h.Role == role && !h.NPC {
			out = append(out, h.GUID)
		}
	}
	return out
}

// TeamOf is the Team member ("Team 1", "Team 2") of the player's team index (the first member of that name RunWorkshop mapped).
// A Team form with a Target (c22): a Target that is a player gives team 0's id (4D4F) or team 1's (4D50), and
// anything else (no player, another team index) the default team 4D4E, "All Teams" (index -1), not nothing. A free-for-all's
// players are all of the client's team 4 (gameStruct, teamBit), so each answers All Teams there.
func (s workshopState) TeamOf(entity uint32) uint64 {
	team := -1
	if p := s.player(entity); p != nil && !s.m.maps.FreeForAll && (p.team == 0 || p.team == 1) {
		team = p.team
	}
	var best uint64
	for id, t := range s.m.workshop.teams {
		if t == team && (best == 0 || id < best) {
			best = id
		}
	}
	return best
}

// OnTeam is the Workshop's team filter, as graph 0x1B4A's values hold it (All Players 0x4B5C, Number Of Players 0x4BA5,
// Players On Hero 0x4C10, the living, dead and objective forms): the team is All Teams (4D4E) or the player's Team Of
// (STU_C835E012 over the player, Team Of 0x4B78's own form). So in a free-for-all, where Team Of answers All Teams, Team 1
// and Team 2 hold no player.
func (s workshopState) OnTeam(entity uint32, team uint64) bool {
	t, ok := s.m.workshop.teams[team]
	p := s.player(entity)
	return ok && p != nil && (t < 0 || !s.m.maps.FreeForAll && t == p.team)
}

// OnTeamIndex is the team filter whose stock form is not read: the rule event's team (the server runs it, no graph holds it)
// and Players Within Radius (0x1B4A 0x4ABA: STUConfigVarGatherGameParticipantBodies over the team's index). The team is All
// Teams or the player's team index here, so a free-for-all's players (index 0) are in Team 1.
func (s workshopState) OnTeamIndex(entity uint32, team uint64) bool {
	t, ok := s.m.workshop.teams[team]
	p := s.player(entity)
	return ok && p != nil && (t < 0 || t == p.team)
}

// The values that read the world (workshop.World): the steered body's mover (feet, aim, velocity, crouch, air), combat's
// pools and the map's collision. HYPOTHESIS for each (the stock values are server code): Position Of is the feet, Eye
// Position the feet plus the mover's eye height, Facing Direction Of the command aim (combat.Aim).
var _ workshop.World = workshopState{}

func (s workshopState) mover(entity uint32) *mover.Mover {
	p := s.player(entity)
	if p == nil || !p.hasBody {
		return nil
	}
	mv, _ := p.steered()
	return mv
}

func toVec(v [3]float64) expr.Vec3 { return expr.Vec3{X: v[0], Y: v[1], Z: v[2]} }

func (s workshopState) Position(entity uint32) expr.Vec3 {
	if mv := s.mover(entity); mv != nil {
		return toVec(mv.Position)
	}
	return expr.Vec3{}
}

func (s workshopState) EyePosition(entity uint32) expr.Vec3 {
	if mv := s.mover(entity); mv != nil {
		return toVec([3]float64{mv.Position[0], mv.Position[1] + mv.EyeHeight(), mv.Position[2]})
	}
	return expr.Vec3{}
}

func (s workshopState) Facing(entity uint32) expr.Vec3 {
	if mv := s.mover(entity); mv != nil {
		return toVec(combat.Aim(mv.Yaw, mv.Pitch))
	}
	return expr.Vec3{Z: 1}
}

func (s workshopState) Velocity(entity uint32) expr.Vec3 {
	if mv := s.mover(entity); mv != nil {
		return toVec(mv.Velocity)
	}
	return expr.Vec3{}
}

func (s workshopState) OnGround(entity uint32) bool {
	mv := s.mover(entity)
	return mv != nil && !mv.Airborne()
}

func (s workshopState) Crouching(entity uint32) bool {
	mv := s.mover(entity)
	return mv != nil && mv.Crouched()
}

// IsBot: a player the server plays (a hero bot: Create Dummy Bot's, the match's own bots).
func (s workshopState) IsBot(entity uint32) bool {
	p := s.player(entity)
	return p != nil && p.bot != nil
}

// MaxHealth is combat's most of the pools together (Vitals.MostTotal).
func (s workshopState) MaxHealth(entity uint32) float64 {
	p := s.player(entity)
	if p == nil || !p.hasBody {
		return 0
	}
	if v := s.m.combat.VitalsOf(p); v != nil {
		return v.MostTotal()
	}
	return 0
}

func (s workshopState) Name(entity uint32) string {
	if p := s.player(entity); p != nil {
		return p.name
	}
	return ""
}

// RayCast is the map's first triangle on the segment (collision.Shots, the category shots test).
func (s workshopState) RayCast(start, end expr.Vec3) (expr.Vec3, expr.Vec3, bool) {
	w := s.m.combatCollision()
	d := [3]float64{end.X - start.X, end.Y - start.Y, end.Z - start.Z}
	length := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
	if w == nil || length <= 0 {
		return end, expr.Vec3{}, false
	}
	dir := [3]float64{d[0] / length, d[1] / length, d[2] / length}
	dist, tri, ok := w.RayHit([3]float64{start.X, start.Y, start.Z}, dir, length, collision.Shots, nil)
	if !ok {
		return end, expr.Vec3{}, false
	}
	hit := expr.Vec3{X: start.X + dir[0]*dist, Y: start.Y + dir[1]*dist, Z: start.Z + dir[2]*dist}
	return hit, toVec(collision.TriangleNormal(tri, dir)), true
}

// Throttle is the steered mover's move input (right and forward bytes / 127): Workshop X is left.
func (s workshopState) Throttle(entity uint32) expr.Vec3 {
	if mv := s.mover(entity); mv != nil {
		t := mv.Throttles()
		return expr.Vec3{X: -float64(t[0]) / 127, Z: float64(t[1]) / 127}
	}
	return expr.Vec3{}
}

// InSpawnRoom: the player's feet are in a spawn room its team is served by (Match.inServedRoom, the room's own place
// test; Match.inSpawnRoom's true for the dead and the bodiless is the hero select's, not this).
func (s workshopState) InSpawnRoom(entity uint32) bool {
	p := s.player(entity)
	return p != nil && p.hasBody && s.m.inServedRoom(p.team, p.mover.Position)
}

// AbilityCooldown is the cooldown left of the body's ability on the Button member's logical button (the Press Button
// graph's map): the Ability's own cooldown variable, the one Set Ability Cooldown writes (nodes.Ability.CooldownLeft), on the
// Ability Set Ability Cooldown finds.
func (s workshopState) AbilityCooldown(entity uint32, button uint64) float64 {
	p := s.player(entity)
	logical, ok := s.m.workshop.buttons[button]
	if p == nil || !ok || !p.hasBody || p.bodyScript == nil {
		return 0
	}
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, st := range inst.States() {
			if a, ok := st.H.(*nodes.Ability); ok && st.Active && a.OnButton(logical) {
				return a.CooldownLeft()
			}
		}
	}
	return 0
}

// Ammo is the clip (max: its size) of the body's weapon graph: the instance variable 53 (198) of the first instance whose graph
// takes Set Ammo's message 0x13CC (workshop ammo, MEASURED over the 28 weapon graphs).
func (s workshopState) Ammo(entity uint32, max bool) (float64, bool) {
	p := s.player(entity)
	if p == nil || !p.hasBody || p.bodyScript == nil {
		return 0, false
	}
	id := ammoVar
	if max {
		id = maxAmmoVar
	}
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph == nil || !s.m.workshop.weaponGraph(inst.Graph) {
			continue
		}
		if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
			return expr.Float(v.Value()), true
		}
	}
	return 0, false
}

// The weapon graphs' clip variables and the message Set Ammo sends them (graph 0x2996 n3 -> 0x13CC; its entries write
// 0x13CC's amount param into 53, Set Max Ammo's 0x13CD into 198).
const (
	ammoVar        = 53
	maxAmmoVar     = 198
	setAmmoMessage = 0x02400000000013CC
)

// weaponGraph: the graph takes Set Ammo's message (an entry on 0x13CC), looked up once per graph.
func (w *workshopRun) weaponGraph(g *graph.Graph) bool {
	if is, ok := w.weapons[g.Index]; ok {
		return is
	}
	is := false
	for _, n := range g.Nodes {
		if n.Class == "STUStatescriptEntryGameMessage" && data.GUID(data.Obj(n.Fields["m_gameMessage"])["m_gameMessage"]) == setAmmoMessage {
			is = true
		}
	}
	if w.weapons == nil {
		w.weapons = map[int]bool{}
	}
	w.weapons[g.Index] = is
	return is
}

// MatchTime is the mode's clock (modescript.Runner.Seconds: the phase's timer the mode graph counts down, the one Set Match
// Time's 0x8D8 and Pause / Unpause Match Time's 0x6D5 to the mode entity change); 0 without a graph-run mode.
func (s workshopState) MatchTime() float64 {
	if s.m.modePlay.mode == nil {
		return 0
	}
	t, _ := s.m.modePlay.mode.Seconds()
	return t
}

// workshopKnocked tells the rule set of a push (combat's Knocked): Player Dealt / Received Knockback.
func (m *Match) workshopKnocked(knocker combat.Combatant, target combat.Target) {
	if m.workshop == nil {
		return
	}
	k, _ := knocker.(*Player)
	v, _ := target.Player.(*Player)
	if k != nil && v != nil {
		m.workshop.x.Knocked(k.entity, v.entity)
	}
}

// Phase is the match's round phase (combat.PhaseAssemble 1, PhaseSetup 2, PhasePlaying 3).
func (s workshopState) Phase() int { return int(s.m.Phase()) }

// Seconds is the time since the match began (its ticks of the command frame).
func (s workshopState) Seconds() float64 { return float64(s.m.tick) * 0.016 }

// TeamsOf are the teams a Team member names, each as its smallest member (as TeamOf gives them): both for All Teams.
func (s workshopState) TeamsOf(team uint64) []uint64 {
	t, ok := s.m.workshop.teams[team]
	if !ok {
		return []uint64{team}
	}
	var out []uint64
	for i := 0; i < 2; i++ {
		var best uint64
		for id, other := range s.m.workshop.teams {
			if other == i && (best == 0 || id < best) {
				best = id
			}
		}
		if (t < 0 || t == i) && best != 0 {
			out = append(out, best)
		}
	}
	return out
}

// OppositeTeam is the other team's member of a Team member (Team 1 <-> Team 2; All Teams stays).
func (s workshopState) OppositeTeam(team uint64) uint64 {
	t, ok := s.m.workshop.teams[team]
	if !ok || t < 0 {
		return team
	}
	var best uint64
	for id, other := range s.m.workshop.teams {
		if other == 1-t && (best == 0 || id < best) {
			best = id
		}
	}
	return best
}

// combatScale is combat's Scale: the mission's (missionScale); it notes whether the hit is critical for the Damaged that
// follows it (combat.damage calls Scale, then Damaged, for one hit: Event Was Critical Hit).
func (m *Match) combatScale(shooter combat.Combatant, target combat.Target, amount float64, critical bool) float64 {
	if m.workshop != nil {
		m.workshop.critical = critical
	}
	return m.missionScale(shooter, target, amount, critical)
}

// workshopHealed tells the rule set of a heal (combat's Healed): Player Dealt Healing / Player Received Healing.
func (m *Match) workshopHealed(healer combat.Combatant, target combat.Target, given float64) {
	m.afkCombatHeal(healer, target, given)
	if m.workshop == nil {
		return
	}
	v, _ := target.Player.(*Player)
	if v != nil { // no healer (Heal(..., Null, ...)): Player Received Healing alone
		var from uint32
		if h, _ := healer.(*Player); h != nil {
			from = h.entity
		}
		m.workshop.x.Healed(from, v.entity, given)
	}
}

// combatDamaged is combat's Damaged: the mission's counts (missionDamage) and the rule set's damage events.
func (m *Match) combatDamaged(shooter combat.Combatant, target combat.Target, dealt float64, loadout uint64) {
	m.afkCombatDamage(shooter, target, dealt)
	m.missionDamage(shooter, target, dealt)
	m.workshopDamaged(shooter, target, dealt, loadout)
}

// abilityOf is Event Ability of a hit whose package names loadout: the Button member whose logical button (the Press Button
// graph's map, workshop.ButtonMap) is the loadout's (workshop.Names.LoadoutButton: the client's
// STUConfigVarGetLoadoutLogicalButton); 0 for none. INFERRED: that stock's Event Ability ("the ability for the Event ...
// associated by button", 0DE...109FF) is the hit's loadout's button; the value is server code.
func (w *workshopRun) abilityOf(loadout uint64) uint64 {
	if loadout == 0 {
		return 0
	}
	logical := w.x.Graph.LoadoutButton(loadout)
	if logical < 0 && w.names != nil {
		logical = w.names.LoadoutButton(loadout)
	}
	var member uint64
	for id, b := range w.buttons {
		if logical >= 0 && b == logical && (member == 0 || id < member) {
			member = id
		}
	}
	return member
}

// workshopDamaged tells the rule set of a hit (combat's Damaged): Player Dealt Damage / Player Took Damage.
func (m *Match) workshopDamaged(shooter combat.Combatant, target combat.Target, dealt float64, loadout uint64) {
	if m.workshop == nil {
		return
	}
	v, _ := target.Player.(*Player)
	if v != nil { // no attacker (Damage(..., Null, ...)): Player Took Damage alone
		var from uint32
		if a, _ := shooter.(*Player); a != nil {
			from = a.entity
		}
		m.workshop.x.Damage(from, v.entity, dealt, m.workshop.critical, m.workshop.abilityOf(loadout))
		m.workshop.critical = false
	}
}

var _ combat.DeathTeller = arena{}

// Died implements combat.DeathTeller: the rule set's death events.
func (a arena) Died(killer, victim combat.Combatant) { a.m.workshopDied(killer, victim) }

// workshopDied tells the rule set of a death (combat.DeathTeller): Player Died, Dealt Final Blow, Earned Elimination.
func (m *Match) workshopDied(killer, victim combat.Combatant) {
	if m.workshop == nil {
		return
	}
	v, _ := victim.(*Player)
	k, _ := killer.(*Player)
	if v == nil {
		return
	}
	ke := v.entity
	if k != nil {
		ke = k.entity
	}
	m.workshop.x.Died(ke, v.entity)
}

// Weapon is the body's variable #31 (workshop.World.Weapon); 0 without a body.
func (s workshopState) Weapon(entity uint32) float64 {
	p := s.player(entity)
	if p == nil || !p.hasBody || p.bodyScript == nil {
		return 0
	}
	if v := p.bodyScript.Comp.EntityVar(bodyWeaponVar, false); v != nil {
		return expr.Float(v.Value())
	}
	return 0
}

// bodyWeaponVar is the body's variable the Workshop's Weapon reads (0x1B4A's 0x79D0: dynamic var 31 of the controlled body).
const bodyWeaponVar = 31

// MapName is the match's map name (catalog.GameMap.Name), as Map(...) names it.
func (s workshopState) MapName() string { return s.m.maps.Name }

func (s workshopState) MapAndMode() (uint64, uint64) { return s.m.MapAndMode() }

// ModeName is the match's game mode as the client's map list names it ("Hybrid", "Skirmish"...); a custom game's own name
// otherwise.
func (s workshopState) ModeName() string {
	if s.m.deps.Maps != nil {
		if n := s.m.deps.Maps.ModeName(s.m.maps.ModeGUID); n != "" {
			return n
		}
	}
	return s.m.maps.ModeName
}

// HealthOfType is the player's pool of a kind ("Health", "Armor", "Shields": Health Of Type's member; max: its maximum).
func (s workshopState) HealthOfType(entity uint32, kind string, max bool) float64 {
	p := s.player(entity)
	pool, ok := map[string]int{"Health": world.HealthPool, "Armor": world.ArmourPool, "Shields": world.ShieldsPool}[kind]
	if p == nil || !p.hasBody || !ok {
		return 0
	}
	if v := s.m.combat.VitalsOf(p); v != nil {
		if max {
			return v.Most[pool]
		}
		return v.Now[pool]
	}
	return 0
}

// Communicating reports whether the player chose a communication of the wheel within commsSeconds: of a kind ("Emote",
// "Voice Line", "Spray"; "Callout" for any other choice: Hello, Thanks, Need Healing...) or any ("").
// HYPOTHESIS: stock holds Is Communicating for the communication's own length; the window stands in for it.
func (s workshopState) Communicating(entity uint32, kind string) bool {
	c, ok := s.m.communicated[entity]
	return ok && s.m.now-c.at <= commsSeconds && (kind == "" || kind == c.kind)
}

// commsSeconds is how long a communication counts as going on (Communicating).
const commsSeconds = 2.0

// communication is a player's last wheel choice: when, and its kind (Communicating).
type communication struct {
	at   float64
	kind string
}

// noteCommunication keeps a player's wheel choice for Communicating.
func (m *Match) noteCommunication(p *Player, option uint64) {
	kind := "Callout"
	switch {
	case comms.RingSlot(comms.EmoteRing, option) >= 0:
		kind = "Emote"
	case comms.RingSlot(comms.VoiceRing, option) >= 0:
		kind = "Voice Line"
	case comms.RingSlot(comms.SprayRing, option) >= 0:
		kind = "Spray"
	}
	if m.communicated == nil {
		m.communicated = map[uint32]communication{}
	}
	m.communicated[p.entity] = communication{at: m.now, kind: kind}
}

// SpawnPoints are the map's spawn points of the team (a Team member; All Teams: every one), as positions.
func (s workshopState) SpawnPoints(team uint64) []expr.Vec3 {
	t, ok := s.m.workshop.teams[team]
	var out []expr.Vec3
	for _, sp := range s.m.maps.Spawns {
		if ok && (t < 0 || sp.Team < 0 || sp.Team == t) {
			out = append(out, expr.Vec3{X: expr.F32(sp.Position[0]), Y: expr.F32(sp.Position[1]), Z: expr.F32(sp.Position[2])})
		}
	}
	return out
}

// ObjectivePosition is the position of the map's objective of that index: its capture points in the order of its objects
// (objectivePoint's points), at the middle of the zone's first box. HYPOTHESIS: the objects' order is A, B, C.
func (s workshopState) ObjectivePosition(index int) (expr.Vec3, bool) {
	if s.m.objects == nil {
		return expr.Vec3{}, false
	}
	graph := s.m.deps.Names.ControlPoint()
	n := 0
	for _, r := range s.m.objects.Runners {
		if r.Gone || !hasGraph(r.Object, graph) {
			continue
		}
		if n == index {
			at := r.Position
			if len(r.Area) > 0 {
				at = r.Area[0].Centre
			}
			return expr.Vec3{X: expr.F32(at[0]), Y: expr.F32(at[1]), Z: expr.F32(at[2])}, true
		}
		n++
	}
	return expr.Vec3{}, false
}

// PlayerStat is the player's stat of the match by its Workshop member name (Player Stat, Number Of Eliminations...); 0 for a
// stat the match does not count. shortcut: All Damage Dealt is the hero damage (no barrier damage is counted apart).
func (s workshopState) PlayerStat(entity uint32, name string) float64 {
	p := s.player(entity)
	id, ok := map[string]uint64{"Eliminations": guidname.StatEliminations, "Final Blows": guidname.StatFinalBlows, "Deaths": guidname.StatDeaths,
		"Objective Kills": guidname.StatObjectiveKills, "Hero Damage Dealt": guidname.StatHeroDamage, "All Damage Dealt": guidname.StatHeroDamage,
		"Healing Dealt": guidname.StatHealing, "Weapon Accuracy": guidname.StatWeaponAccuracy}[name]
	if p == nil || p.stats == nil || !ok {
		return 0
	}
	return p.stats.Value(id)
}

// Slots is the number of slots of the team (Number Of Slots; All Teams: both).
func (s workshopState) Slots(team uint64) int {
	t, ok := s.m.workshop.teams[team]
	n := 0
	for i, size := range s.m.maps.TeamSizes {
		if ok && (t < 0 || t == i) {
			n += size
		}
	}
	return n
}

// currentObjective is the map object the mode plays now: its phase end, else its round point (objectivePoint).
func (s workshopState) currentObjective() (uint32, bool) {
	if e, ok := s.m.modePhaseEnd(); ok {
		return e, true
	}
	return s.m.modeRoundPoint()
}

// ObjectiveIndex is the index of the objective the mode plays now among the map's capture points (ObjectivePosition's
// order); 0 without one.
func (s workshopState) ObjectiveIndex() int {
	current, ok := s.currentObjective()
	if !ok || s.m.objects == nil {
		return 0
	}
	n := 0
	for _, r := range s.m.objects.Runners {
		if r.Gone || !hasGraph(r.Object, s.m.deps.Names.ControlPoint()) {
			continue
		}
		if r.Entity() == current {
			return n
		}
		n++
	}
	return 0
}

// OnObjective reports whether the player stands on the objective the mode plays now: in a capture point's area, or within
// payloadReach of the payload. HYPOTHESIS: the push radius; the cart's own pickup volume is not read.
func (s workshopState) OnObjective(entity uint32) bool {
	p := s.player(entity)
	if p == nil || !p.hasBody || p.mover == nil || s.m.objects == nil || s.m.combat.IsDead(p) {
		return false
	}
	at := p.mover.Position
	feet := [3]float64{at[0], at[1] + zoneHeight, at[2]}
	current, has := s.currentObjective()
	for _, r := range s.m.objects.Runners {
		if r.Gone || has && r.Entity() != current && !r.Routed() {
			continue
		}
		if r.Routed() && flat(at, r.Position) <= payloadReach {
			return true
		}
		if hasGraph(r.Object, s.m.deps.Names.ControlPoint()) && r.Object.Inside(feet) {
			return true
		}
	}
	return false
}

const payloadReach = 3.5

// Payload is the payload's position and how far along its route it is, 0..100 (false: no payload).
// shortcut: the progress is of the whole route, not to the next checkpoint.
func (s workshopState) Payload() (expr.Vec3, float64, bool) {
	if s.m.objects == nil {
		return expr.Vec3{}, 0, false
	}
	for _, r := range s.m.objects.Runners {
		if r.Gone || !r.Routed() {
			continue
		}
		pct := 0.0
		if l := r.RouteLength(); l > 0 {
			pct = math.Min(100, float64(r.Distance())/l*100)
		}
		return expr.Vec3{X: expr.F32(r.Position[0]), Y: expr.F32(r.Position[1]), Z: expr.F32(r.Position[2])}, pct, true
	}
	return expr.Vec3{}, 0, false
}

// EventDirection is a damage event's direction: from the attacker towards the victim (HYPOTHESIS: stock gives the hit's own
// direction; the line between the two stands in for it).
func (s workshopState) EventDirection(attacker, victim uint32) expr.Vec3 {
	a, v := s.player(attacker), s.player(victim)
	if a == nil || v == nil || a.mover == nil || v.mover == nil {
		return expr.Vec3{}
	}
	d := [3]float64{v.mover.Position[0] - a.mover.Position[0], v.mover.Position[1] - a.mover.Position[1], v.mover.Position[2] - a.mover.Position[2]}
	n := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
	if n == 0 {
		return expr.Vec3{}
	}
	return expr.Vec3{X: d[0] / n, Y: d[1] / n, Z: d[2] / n}
}

// Round is Match Round: Control's own round index + 1, else 1 + the round ends the mode went through (BetweenRounds).
func (s workshopState) Round() int {
	_, indexVar := s.m.deps.Names.ControlRound()
	if i := expr.ToInt(s.m.modeVar(indexVar), -1); i >= 0 {
		return i + 1
	}
	if s.m.workshop == nil {
		return 1
	}
	return 1 + s.m.workshop.rounds
}

// OnOffense reports whether the team attacks (Is Team On Offense; defense: !offense in a mode of sides): team 1 attacks in odd
// rounds of Assault, Escort and Hybrid. HYPOTHESIS: the sides swap each round; false for both in a mode with no sides.
func (s workshopState) OnOffense(team uint64) (offense, sided bool) {
	switch s.ModeName() {
	case "Assault", "Escort", "Hybrid":
	default:
		return false, false
	}
	t, ok := s.m.workshop.teams[team]
	if !ok || t < 0 {
		return false, true
	}
	return (t == 0) == (s.Round()%2 == 1), true
}

// HeroStat is a player's stat of the match as one hero (Player Hero Stat).
func (s workshopState) HeroStat(entity uint32, hero uint64, name string) float64 {
	p := s.player(entity)
	if p == nil || p.stats == nil {
		return 0
	}
	r := p.stats.OfHero(hero)
	id, ok := map[string]uint64{"Eliminations": guidname.StatHeroEliminations, "Final Blows": guidname.StatFinalBlows, "Deaths": guidname.StatDeaths,
		"Hero Damage Dealt": guidname.StatHeroDamage, "All Damage Dealt": guidname.StatHeroDamage, "Healing Dealt": guidname.StatHeroHealing,
		"Weapon Accuracy": guidname.StatWeaponAccuracy}[name]
	if r == nil || !ok {
		return 0
	}
	return r.Value(id)
}

// PortraitOnFire reports whether the player is on fire (Is Portrait On Fire: the On Fire meter, onfire.Tracker).
func (s workshopState) PortraitOnFire(entity uint32) bool {
	p := s.player(entity)
	return p != nil && p.fire != nil && p.fire.OnFire()
}

// OnObjectiveCount is the number of the team's players on the objective (Number Of Players On Objective).
func (s workshopState) OnObjectiveCount(team uint64) int {
	n := 0
	for _, p := range s.m.players {
		if !p.gone && s.OnTeam(p.entity, team) && s.OnObjective(p.entity) {
			n++
		}
	}
	return n
}
