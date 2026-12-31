// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "math"

// Where a filler stands (docs/BOT-AI-NOTES.md, frontline and backline): the server's own design, hand tuned. All the fillers used to walk to
// one point of the objective, where they stood in a pile and held each other up. Now each has a post round the objective by the part its
// hero plays: the tanks on it, the damage heroes round it, the supports and snipers behind it on the side away from the enemy, and the
// flankers out to the side. A support follows its nearest tank when one lives. In a fight the tanks and flankers close with their target,
// and the others hold their ground.

// botClass is the part a hero plays.
type botClass int

const (
	classMid botClass = iota
	classFront
	classBack
	classFlank
)

// botClasses (botheroes.go, from data/bot_heroes.json) are the heroes who do not play their role's usual part. A melee support's flail
// reaches 5 m (meleeReach), so from the supports' post 11 m back she held a target and swung on 33 of 1777 ticks (fillerbrigitte_test.go):
// she stands with the damage heroes (class mid) and closes with her target (melee).

// meleeHeroes (botheroes.go) close with their target in a fight whatever part they play (closesIn), as the tanks and the flankers do,
// and into their swing's reach (closeDistance).

// closeDistance is how far from its target a bot that closes in stops: closeTo, or within a melee hero's swing.
func closeDistance(p *Player) float64 {
	if heroAttacks[p.hero.Name] == attackTouch {
		return pinReach - 1
	}
	if swings(p) {
		return meleeReach - 2
	}
	return closeTo
}

// classOf is the part the bot's hero plays.
func classOf(hero, role string) botClass {
	if c, ok := botClasses[hero]; ok {
		return c
	}
	switch role {
	case "Tank":
		return classFront
	case "Support":
		return classBack
	}
	return classMid
}

// Where each part stands: how far from the objective, and how far round it from the side away from the enemy, at most.
var classPosts = map[botClass]struct{ ring, spread float64 }{
	classFront: {2, 1.2},
	classMid:   {5.5, 1.3},
	classBack:  {11, 0.9},
	classFlank: {13, 0.5}, // about the side's way: see postFor
}

const (
	postAgain    = 310 // ticks (5 s) a post stands while the objective stays
	postMoved    = 4.0 // metres the objective may move before the post is worked out again
	postArrive   = 1.0 // metres from its post where a filler stops
	postHeight   = 4.0 // metres a post may be over or under the objective's floor, or it is another floor
	followBehind = 6.0 // metres a support keeps behind the tank it follows
	followReach  = 45.0
	closeTo      = 6.0  // metres from its target where a tank or a flanker stops closing
	closeFrom    = 22.0 // metres from its target within which it closes
	backReach    = 28.0 // metres within which a support or a sniper stops to fight
)

// teamFront is where the living foes of the team are, on average; false with none.
func (m *Match) teamFront(p *Player) ([3]float64, bool) {
	w := searchWorld{m}
	var sum [3]float64
	n := 0
	for _, f := range (madeHost{m}).Foes(p.entity) {
		if facts, ok := w.Facts(f); ok && facts.Hero {
			sum[0], sum[1], sum[2] = sum[0]+facts.Position[0], sum[1]+facts.Position[1], sum[2]+facts.Position[2]
			n++
		}
	}
	if n == 0 {
		return sum, false
	}
	return [3]float64{sum[0] / float64(n), sum[1] / float64(n), sum[2] / float64(n)}, true
}

// followed is the living tank of the bot's team nearest it; false with none in followReach.
func (m *Match) followed(p *Player) ([3]float64, bool) {
	var at [3]float64
	best, found := followReach, false
	for _, e := range m.players {
		if e == p || p.hostileTo(e) || !e.hasBody || e.mover == nil || classOf(e.hero.Name, e.hero.Role) != classFront {
			continue
		}
		if v := m.combat.Vitals(e.body); v != nil && v.Dead() {
			continue
		}
		if d := flat(p.mover.Position, e.mover.Position); d < best {
			at, best, found = e.mover.Position, d, true
		}
	}
	return at, found
}

// postFor is where the filler stands for an objective at goal, and how near to it is near enough; the objective itself when no post can
// be had there (no navigation, no floor, another floor, a room that hurts it).
func (m *Match) postFor(p *Player, goal [3]float64, arrive float64) ([3]float64, float64) {
	mi := m.mindOf(p)
	if mi.hasPost && flat(mi.postBase, goal) <= postMoved && m.tick-mi.postTick < postAgain {
		return mi.post, mi.postArrive
	}
	mi.postBase, mi.postTick, mi.hasPost = goal, m.tick, true
	mi.post, mi.postArrive = goal, arrive
	class := classOf(p.hero.Name, p.hero.Role)
	post := classPosts[class]
	if !mi.postRolled {
		mi.postRolled, mi.postTurn = true, mi.rng.Float64()*2-1
	}
	base := goal
	ring := post.ring
	if class == classBack {
		if tank, ok := m.followed(p); ok {
			base, ring = tank, followBehind
		}
	}
	// the side away from the enemy, else the side the bot comes from
	away := math.Atan2(p.mover.Position[0]-base[0], p.mover.Position[2]-base[2])
	if front, ok := m.teamFront(p); ok && flat(front, base) > 1 {
		away = math.Atan2(base[0]-front[0], base[2]-front[2])
	}
	turn := mi.postTurn * post.spread
	if class == classFlank { // out to one side
		side := 1.0
		if mi.postTurn < 0 {
			side = -1
		}
		turn = side*math.Pi/2 + mi.postTurn*post.spread
	}
	want := [3]float64{base[0] + math.Sin(away+turn)*ring, base[1], base[2] + math.Cos(away+turn)*ring}
	grid := m.navigation()
	if grid == nil {
		return mi.post, mi.postArrive
	}
	voxel, ok := grid.Nearest(f32x3(want))
	if !ok {
		return mi.post, mi.postArrive
	}
	point := voxel.Point()
	at := [3]float64{float64(point[0]), float64(point[1]), float64(point[2])}
	if math.Abs(at[1]-base[1]) > postHeight+zoneHeight*2 || m.inHostileRoom(p.team, at) {
		return mi.post, mi.postArrive
	}
	mi.post, mi.postArrive = at, postArrive
	if class == classFront {
		mi.postArrive = arrive
	}
	return mi.post, mi.postArrive
}

// closesIn reports whether the bot walks at its target rather than to its post, and where: a tank or a flanker of a level that fights
// on its feet, its target seen, between closeTo and closeFrom; a melee hero closes from any distance (its swing is its only weapon).
func (m *Match) closesIn(p *Player) ([3]float64, bool) {
	s, br := p.bot.skill(), p.bot.brain
	if s == nil || s.strafe == 0 && !meleeHeroes[p.hero.Name] || br == nil || br.target == 0 || !m.mindOf(p).visible {
		return [3]float64{}, false // a melee hero closes at every level: from a post 5 m off it never reaches its swing
	}
	if c := classOf(p.hero.Name, p.hero.Role); c != classFront && c != classFlank && !meleeHeroes[p.hero.Name] {
		return [3]float64{}, false
	}
	facts, ok := searchWorld{m}.Facts(br.target)
	if !ok {
		return [3]float64{}, false
	}
	d := flat(p.mover.Position, facts.Position)
	if d <= closeDistance(p) || d > closeFrom && !meleeHeroes[p.hero.Name] {
		return [3]float64{}, false // a melee hero closes from any distance: its swing is its only weapon
	}
	if mi := m.mindOf(p); botTactics && mi.hasSpot && m.senseOf(p.team).side == sideDefend && flat(mi.post, facts.Position) > holdLeash {
		return [3]float64{}, false // it holds its ground: the enemy comes to it
	}
	return facts.Position, true
}
