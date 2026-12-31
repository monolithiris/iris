// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"maps"
	"math"
	"math/rand"
	"slices"
	"strings"

	"openwatch/internal/catalog"
	"openwatch/internal/game/script/expr"
)

// Seats the queue card says the match fills with bots.
//
// What the data says (data/game_queue_ai_174.json, read from the card's m_teamLimits by ` queue-ai` over the 190 cards of the
// install): the three Play vs AI cards give team 1, the red team, to the AI at a level of 1, 2 or 3; no other card names an AI team
// (a Quick Play or competitive card lists none, so its seats are the players'). A team the card gives to the AI is filled to the
// ruleset's team size at the start and no player takes a seat in it (teamPlaces). The operator's FillBots setting (the card's
// settings in the lobby, always on for a card with an AI team: matchmaker start.go) additionally puts a bot on every other seat still empty when the first player has come, so that a match
// started early, with fewer players than the teams hold, shows full teams on the hero select; a player who joins such a team
// takes the place of one of its bots (makeRoom).
//
// What the data does not say: which heroes the original's AI plays (UNKNOWN: the bots take the card's role slots, the heroes
// shuffled by the match's id), and how the AI plays. A filler is a hero bot as the test bots are: it starts on a point of its team's
// wait room, one point each (herobot.go). No asset of the install reads a Versus AI level for a bot's behaviour (gap-sv3 in
// KNOWN-GAPS.md), so what the card's level (heroBot.level) changes is the server's own design: botskill.go.

// seatRoles are the hero roles of a team's seats, in the order they are given out: the card's role slots (catalog.GameMap.Roles,
// from the card's own slots or, for a card with none, the slots most cards of a team's size give: matchmaker.RoleMix), tanks first,
// then damage and support, as the role queue lists them. With no slots the seats take any role (the empty role).
func (m *Match) seatRoles() []string {
	var out []string
	for _, role := range []string{"Tank", "Damage", "Support"} {
		for i := 0; i < m.maps.Roles[role]; i++ {
			out = append(out, role)
		}
	}
	return out
}

// isAITeam says whether the queue card gave the team to the AI.
func (m *Match) isAITeam(team int) bool { return m.aiLevel(team) > 0 }

// aiLevel is the level the card gave the team, 0 for a team that is the players'.
func (m *Match) aiLevel(team int) int {
	for _, a := range m.maps.AI {
		if a.Team == team && a.Level > 0 {
			return a.Level
		}
	}
	return 0
}

// fillerLevel is the level a filler plays at: its team's, else that of the team the card gave to the AI, so that the players' own
// fillers are as good as the bots they face.
func (m *Match) fillerLevel(team int) int {
	if team > 0 {
		return team
	}
	for _, a := range m.maps.AI {
		if a.Level > 0 {
			return a.Level
		}
	}
	return 0
}

// fillSeats puts the bots on the seats the card gives to the AI and, with Fill, on every other empty seat, once, on the first tick
// a player is in the match: the players of its hand-offs hold their seats by then. A free for all is left alone.
func (m *Match) fillSeats() {
	if m.filled || (len(m.maps.AI) == 0 && !m.maps.Fill) || m.maps.FreeForAll {
		return
	}
	humans := [2]int{}
	present := false
	for _, p := range m.players {
		if p.gone || p.bot != nil {
			continue
		}
		present = true
		if p.team >= 0 && p.team < 2 {
			humans[p.team]++
		}
	}
	if !present {
		return
	}
	// A mode that runs from its graph writes the spawn tag of each team a moment into the match, and the waiting point of a team
	// is the first point that carries it (waitPoint); before it the point is the map's first, which is not the team's room in an
	// attack map. The bots wait for the mode's own answer, the write of the tags, and for nothing else: whether the mode's graph
	// writes any is read from the data when the mode starts (modePlay.writesTags), so a mode that names none is not waited for
	// and one that does is waited for as long as its graph takes.
	if !m.tagsWritten() {
		return
	}
	m.filled = true
	for team := 0; team < 2; team++ {
		level := m.aiLevel(team)
		if level == 0 && !m.maps.Fill {
			continue
		}
		seats := m.maps.TeamSizes[team] - humans[team]
		if level > 0 {
			seats = m.maps.TeamSizes[team] // the AI's team holds no player
		}
		m.fillTeam(team, level, seats)
	}
}

// fillTeam puts seats bots on the team, one at each seat of the role mix the team's members leave open (openRoles): a player who
// plays a hero holds a seat of the hero's role, one who has not picked yet holds the first seat left, and balanceFillers moves the
// bots to the roles still open when the pick comes.
func (m *Match) fillTeam(team, level, seats int) {
	if seats <= 0 {
		return
	}
	rng := m.fillRand(team)
	byRole := m.fillHeroes(rng)
	taken := map[uint64]bool{} // the heroes the team plays: its fillers' and its players' (one of each hero a team)
	for _, p := range m.players {
		if !p.gone && p.team == team && p.hasBody && (p.bot == nil || p.bot.fill) {
			taken[p.hero.GUID] = true
		}
	}
	points := m.candidatePoints(team)
	if len(points) == 0 {
		m.warnf("no spawn point for the team %d's bots", team+1)
		return
	}
	if len(points) < seats {
		m.warnf("the team %d has %d spawn points for %d bots: some stand on one point", team+1, len(points), seats)
	}
	used := make([]bool, len(points))
	start := rng.Intn(len(points))
	roles := m.openRoles(team)
	for seat := 0; seat < seats; seat++ {
		slot, free := m.botSlot()
		if !free {
			m.warnf("no slot is free for the team %d's seat %d", team+1, seat+1)
			return
		}
		role := "" // a seat past the mix (a team larger than its slots, or a card with none) takes any role
		if seat < len(roles) {
			role = roles[seat]
		}
		hero, ok := pickFillHero(byRole, role, taken)
		if !ok {
			m.warnf("no hero is left for the team %d's seat %d", team+1, seat+1)
			return
		}
		taken[hero.GUID] = true
		// a bot's point is picked as the spawn manager's PickEntity picks: a random
		// candidate, the next one on when it was picked already, a point taken again only once every point has been
		chosen := start
		for used[chosen] {
			chosen = (chosen + 1) % len(points)
			if chosen == start {
				clear(used)
				break
			}
		}
		used[chosen] = true
		start = rng.Intn(len(points))
		at := points[chosen]
		spot := at.position
		units := wrapYaw(int(math.Round(at.yaw * 65536 / 360)))
		m.addBot(nil, hero, spot, units, slot, team, heroBot{fill: true, level: m.fillerLevel(level)})
	}
	m.logf("team %d is filled with bots (%d seats, level %d)", team+1, seats, m.fillerLevel(level))
}

// fillRand is the source of a team's filler draws: one seed for all the match's draws (seedOf), so a seed given, the same bots in
// every match.
func (m *Match) fillRand(team int) *rand.Rand {
	return rand.New(rand.NewSource(int64(m.seed) ^ int64(team+1)*0x2545F491))
}

// fillHeroes are the heroes a filler may play by role, in the order a fill takes them: shuffled by rng (fillRand), the
// simulator's first.
func (m *Match) fillHeroes(rng *rand.Rand) map[string][]catalog.GameHero {
	byRole := map[string][]catalog.GameHero{}
	for _, h := range m.deps.Heroes.All() {
		if !h.NPC {
			byRole[h.Role] = append(byRole[h.Role], h)
		}
	}
	for _, role := range []string{"Tank", "Damage", "Support"} { // in a fixed order: the shuffle is the match id's alone
		list := byRole[role]
		rng.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
		if len(fillPrefer) > 0 { // the simulator's heroes first (OW_SIM_HEROES), in its order
			rank := func(h catalog.GameHero) int {
				if i := slices.Index(fillPrefer, h.Name); i >= 0 {
					return i
				}
				return len(fillPrefer)
			}
			slices.SortStableFunc(list, func(a, b catalog.GameHero) int { return rank(a) - rank(b) })
		}
	}
	return byRole
}

// roleNeeds is how many more of each role of the mix (seatRoles) the team wants: the mix less every member of the team who plays a
// hero (players, fillers and other bots), by the hero's role; a role the team has too many of is below 0. waiting counts the
// team's players who have no hero yet.
func (m *Match) roleNeeds(team int) (needs map[string]int, waiting int) {
	needs = map[string]int{}
	for _, role := range m.seatRoles() {
		needs[role]++
	}
	for _, p := range m.players {
		if p.gone || p.team != team || p.spectator() {
			continue
		}
		if !p.hasBody {
			if p.bot == nil {
				waiting++
			}
			continue
		}
		needs[p.hero.Role]--
	}
	return needs, waiting
}

// openRoles are the roles of the seats the team's members leave open, in the mix's order (tanks, damage, support), less the first
// seats left, one for each player who has not picked a hero yet.
func (m *Match) openRoles(team int) []string {
	needs, waiting := m.roleNeeds(team)
	var out []string
	for _, role := range []string{"Tank", "Damage", "Support"} {
		for i := 0; i < needs[role]; i++ {
			out = append(out, role)
		}
	}
	return out[min(waiting, len(out)):]
}

// balanceFillers moves the team's fillers off a role the team has too many of onto one it lacks, and off a hero a player of the team
// picked (onto a role the team lacks, else another hero of its own role), once a player's pick has made the mix uneven: a lone
// support's team gets two tanks, two damage and one support bot, not a third support (retail's Play vs AI lets the players pick
// any hero and fills the team's roles around them; INFERRED from the reports, the install holds no AI pick rule). A filler
// changes hero only where a player may: alive in its team's spawn room, or before the heroes are assembled. The AI's own team and
// a free for all are left alone.
func (m *Match) balanceFillers(team int) {
	for _, move := range m.planFillers(team, nil, catalog.GameHero{}) {
		m.switchHero(move.filler, move.hero)
		renameFiller(move.filler)
	}
}

// fillerMove is a filler's change of hero that balanceFillers makes.
type fillerMove struct {
	filler *Player
	hero   catalog.GameHero
}

// planFillers is balanceFillers' choice, made before any body changes: the fillers that move and the hero each takes. coming is a
// filler about to be made at a spawn point as the hero as (fillerHeroAt), counted as standing in its spawn room with that hero;
// nil for none.
func (m *Match) planFillers(team int, coming *Player, as catalog.GameHero) []fillerMove {
	if !m.filled || m.maps.FreeForAll || team < 0 || team > 1 || m.isAITeam(team) || len(m.seatRoles()) == 0 {
		return nil
	}
	needs, _ := m.roleNeeds(team)
	if coming != nil {
		if coming.hasBody {
			needs[coming.hero.Role]++
		}
		needs[as.Role]--
	}
	heroOf := func(p *Player) catalog.GameHero {
		if p == coming {
			return as
		}
		return p.hero
	}
	var byRole map[string][]catalog.GameHero
	taken := map[uint64]bool{}
	played := map[uint64]bool{} // the heroes the team's players play
	for _, p := range m.players {
		if !p.gone && p.team == team && (p.hasBody || p == coming) {
			taken[heroOf(p).GUID] = true
			if p.bot == nil {
				played[p.hero.GUID] = true
			}
		}
	}
	fillers := slices.DeleteFunc(m.heroBots(), func(b *Player) bool {
		if b == coming {
			return b.gone || b.team != team || !b.bot.fill || b.bot.customAI != 0
		}
		return b.gone || b.team != team || !b.bot.fill || b.bot.customAI != 0 || !b.hasBody || m.combat.IsDead(b) ||
			(m.assembled && !m.inSpawnRoom(b))
	})
	slices.SortFunc(fillers, func(a, b *Player) int { return b.slot - a.slot }) // the later seats move first, as makeRoom takes them
	var moves []fillerMove
	for _, b := range fillers {
		from := heroOf(b).Role
		twice := played[heroOf(b).GUID] // a player picked the filler's hero: the filler gives it up
		if needs[from] >= 0 && !twice {
			continue
		}
		to := ""
		for _, role := range []string{"Tank", "Damage", "Support"} {
			if needs[role] > 0 && needs[from] < 0 {
				to = role
				break
			}
		}
		if to == "" {
			if !twice {
				continue
			}
			to = from // another hero of its own role
		}
		if byRole == nil {
			byRole = m.fillHeroes(m.fillRand(team))
		}
		hero, ok := pickFillHero(byRole, to, taken)
		if !ok || hero.Role != to {
			continue
		}
		taken[hero.GUID] = true
		if to != from {
			needs[from]++
			needs[to]--
		}
		m.logf("team %d's filler %s takes %s: the team lacks a %s or a player plays the filler's hero", team+1, heroOf(b).Name, hero.Name, to)
		moves = append(moves, fillerMove{b, hero})
	}
	return moves
}

// fillerHeroAt is the hero a filler about to be made at a spawn point (its respawn, a round's new body, the mode's come back)
// plays: hero, or the one the team's balance gives it when a player took its hero or its role while it was dead or out of its
// room. The hero is chosen before the body is made, as the controller's graph does for any pawn (0xC90: n83 writes the hero
// variable 940 from the chosen hero 8849, and the StateHero n0 makes the one body of the hero 940), so the filler gets one body
// of the hero it plays and the respawn keeps no cooldowns of a hero it left. The other fillers' moves come with the balance the
// body's switchHeroAt runs after.
// It reports whether the hero changed: the caller renames the filler after its body (renameFiller).
func (m *Match) fillerHeroAt(p *Player, hero catalog.GameHero) (catalog.GameHero, bool) {
	if p.bot == nil || !p.bot.fill {
		return hero, false
	}
	for _, move := range m.planFillers(p.team, p, hero) {
		if move.filler == p {
			return move.hero, true
		}
	}
	return hero, false
}

// renameFiller names a filler after the hero it now plays, as addBot named it after its first: the hero select's team list shows
// the player info's name (component 29, playerTag: the card's tag), which kept the first hero's under the new hero's portrait
// (live 2026-12-08, "MOIRA" under Wrecking Ball). The tag keeps its number.
func renameFiller(b *Player) {
	tag, _ := b.card["+0x40"].(string)
	number := ""
	if i := strings.LastIndexByte(tag, '#'); i >= 0 {
		number = tag[i:]
	}
	b.name = b.hero.Name
	card := maps.Clone(b.card)
	card["+0x40"] = b.hero.Name + number
	b.card = card
}

// candidatePoints are the points the mode's spawn manager chooses a team's bodies from: its live candidate list of the team
// (liveCandidates), else the first phase's candidates of the team (catalog.GameMap.Spawns, read from the mode graph's spawn tags
// and the manager's all-of tags, modescript.FirstSpawns), else the team's wait room (waitPoints).
func (m *Match) candidatePoints(team int) []spawnPoint {
	if out := m.liveCandidates(team); len(out) > 0 {
		return out
	}
	var out []spawnPoint
	for _, s := range m.maps.Spawns {
		if s.Team == team {
			out = append(out, spawnPoint{s.Position, s.Yaw})
		}
	}
	if len(out) > 0 {
		return out
	}
	return m.waitPoints(team)
}

// fillPrefer are heroes a fill takes first, by name: set by the simulator alone (OW_SIM_HEROES), to play the heroes a change is about.
var fillPrefer []string

// pickFillHero is the first hero of the role the team has no bot of yet, else the first of any role (the empty role names none).
func pickFillHero(byRole map[string][]catalog.GameHero, role string, taken map[uint64]bool) (catalog.GameHero, bool) {
	for _, h := range byRole[role] {
		if !taken[h.GUID] {
			return h, true
		}
	}
	for _, name := range []string{"Tank", "Damage", "Support"} {
		for _, h := range byRole[name] {
			if !taken[h.GUID] {
				return h, true
			}
		}
	}
	return catalog.GameHero{}, false
}

// makeRoom takes a filler bot off the team of a player who has taken a seat that its bots held: the team then has the players it has
// and the bots for the seats left. A team the card gave to the AI keeps its bots (no player takes a seat there).
func (m *Match) makeRoom(p *Player) {
	if p.team < 0 || p.team > 1 || m.maps.FreeForAll || m.isAITeam(p.team) {
		return
	}
	count := 0
	var fillers []*Player
	for _, o := range m.players {
		if o.gone || o.team != p.team {
			continue
		}
		count++
		if o.bot != nil && o.bot.fill && o.bot.customAI == 0 { // a room's AI player is the room's to take away (SetAI)
			fillers = append(fillers, o)
		}
	}
	if len(fillers) == 0 || count <= m.maps.TeamSizes[p.team] {
		return
	}
	// the last filler goes: the seats are given out in the order of the role mix, so the later ones are the less settled
	m.removeBot(slices.MaxFunc(fillers, func(a, b *Player) int { return a.slot - b.slot }))
}

// testBots counts the hero bots players requested. Fillers, Workshop dummy bots and a custom room's own AI do not use this cap.
func (m *Match) testBots() int {
	n := 0
	for _, b := range m.heroBots() {
		if !b.bot.fill && !b.bot.dummy && b.bot.customAI == 0 {
			n++
		}
	}
	return n
}

// tagsWritten says whether the running mode has written the spawn tag of each team. A match with no mode graph, and a mode whose
// graph writes no spawn tag in its first phase (modescript.SpawnTags: the free-for-all and ball modes', whose rooms are the
// map's), have none to wait for.
func (m *Match) tagsWritten() bool {
	r := m.modePlay.mode
	if !m.modeFromGraph() || r == nil || !m.modePlay.writesTags {
		return true
	}
	for team := 0; team < 2; team++ {
		if tag, ok := r.SpawnTag(team); !ok || tag == 0 {
			return false
		}
	}
	return true
}

// liveCandidates are the points of the spawn manager's candidate list of the team as the running mode holds it now
// (spawn_manager.candidates.0 / .1, filled by 0xC8F's FindEntities n1 / n2 from the team's current spawn tag and the manager's
// all-of tags): the list a controller's spawn request 0x685 is answered from (0x687, nodes.pickEntity). The static first-phase
// list (catalog.GameMap.Spawns) names one phase's rooms only: on Ilios (Control) the round's point is drawn at run time
// (0xEC2 0x27A2) and the fillers stood in another round's spawn rooms 110-250 m from the point (ai5, ai6). Empty when the mode
// holds no list.
func (m *Match) liveCandidates(team int) []spawnPoint {
	r := m.modePlay.mode
	ids := m.deps.Names.Spawn().Candidates
	if r == nil || r.Comp == nil || team < 0 || team >= len(ids) {
		return nil
	}
	var v expr.Value
	if ev := r.Comp.EntityVar(ids[team], false); ev != nil {
		v = ev.Value()
	}
	for _, in := range r.Comp.Instances() {
		if v != nil {
			break
		}
		if iv := in.FindVar(expr.InstanceScope, ids[team], false); iv != nil {
			v = iv.Value()
		}
	}
	list, _ := v.(expr.Array)
	var out []spawnPoint
	for _, item := range list {
		e, ok := item.(expr.Entity)
		if !ok {
			continue
		}
		if point, ok := m.modePlay.points[e.ID]; ok {
			out = append(out, spawnPoint{[3]float64{point.Position.X, point.Position.Y, point.Position.Z}, yawOfRotation(point.Rotation)})
		}
	}
	return out
}

// fillerRespawnPoint sets the spawn from the team's live candidates. A team filler has no controller to ask the mode (0x685).
func (m *Match) fillerRespawnPoint(p *Player) bool {
	if p.bot == nil || !p.bot.fill {
		return false
	}
	if points := m.liveCandidates(p.team); len(points) > 0 {
		// a pick of the match's own (its seed, the tick, the body), not the process's random source: a test's match plays the same every run
		pick := rand.New(rand.NewSource(int64(m.seed) ^ int64(m.tick)<<20 ^ int64(p.entity)))
		p.spawn = points[pick.Intn(len(points))]
		return true
	}
	return false
}

// A team filler has no hero select controller to drop its pawn for the next round.
func (m *Match) resetFillerPawn(target uint32) bool {
	if !m.assembled || m.maps.FreeForAll {
		return false
	}
	for _, p := range m.players {
		if !p.gone && p.bot != nil && p.bot.fill && p.controller == nil && p.hasBody && (p.entity == target || p.body == target) {
			m.combat.CancelRespawn(p)
			m.dropPawn(p)
			return true
		}
	}
	return false
}
