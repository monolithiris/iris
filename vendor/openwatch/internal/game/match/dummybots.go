// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/nodes"
)

// The Workshop's dummy bots (nodes.DummyBotWorld) in the match: a Create Dummy Bot puts a hero bot of the match's (no owner,
// not a filler) in the team's slot, through the same addBot the panel's and the fillers' bots take; a Destroy Dummy Bot takes
// the slot's bot away as a bot that leaves goes (removeBot). One participant per team and slot, in the slots Player At Slot
// finds them by (participantSlot, slotHolder): a create into a held slot makes none, whoever holds it, and slot -1 takes the
// first slot nobody of the team holds. The team must be one the mode takes (dummyTeam): All Teams in a free-for-all, Team 1
// or Team 2 in a team mode.

var _ mapobjs.DummyBotHost = objectHost{}

// CreateDummyBot makes the bot the object's graph asks for and returns its entity.
func (h objectHost) CreateDummyBot(r *mapobjs.Runner, bot nodes.DummyBot) (uint32, bool) {
	return h.m.createDummyBot(bot)
}

// DestroyDummyBot takes the bot of the team's slot away.
func (h objectHost) DestroyDummyBot(r *mapobjs.Runner, team, slot int) {
	h.m.destroyDummyBot(team, slot)
}

// matchDummyBots are the match's dummy bots as the body and controller worlds hand them on (driver.BodyWorld.DummyBots): the
// Practice Range computer's section-12 child on the player's body destroys and remakes the partner there (0x265F n8/n5).
type matchDummyBots struct{ m *Match }

var _ nodes.DummyBotWorld = matchDummyBots{}

func (d matchDummyBots) CreateDummyBot(owner uint32, bot nodes.DummyBot) (uint32, bool) {
	return d.m.createDummyBot(bot)
}

func (d matchDummyBots) DestroyDummyBot(owner uint32, team, slot int) {
	d.m.destroyDummyBot(team, slot)
}

func (m *Match) createDummyBot(want nodes.DummyBot) (uint32, bool) {
	team, ok := m.dummyTeam(want.Team)
	if !ok {
		m.warnf("no dummy bot for team %d: the mode's teams take no such team", want.Team)
		return 0, false
	}
	want.Team = team
	// the team whose slots the bot will be found in: the free-for-all team in a free-for-all
	slots := m.slotTeamOf(want.Team)
	if want.Slot == -1 { // "-1 for first available slot" (Create Dummy Bot's text; graph 0x203A clamps the slot to -1..23)
		want.Slot = m.freeDummySlot(slots)
	}
	if want.Team < 0 || want.Team > 4 || want.Slot < 0 {
		m.warnf("no dummy bot for team %d slot %d", want.Team, want.Slot)
		return 0, false
	}
	hero, ok := m.spawnable().Get(want.Hero)
	if !ok {
		m.warnf("no dummy bot of hero %016X: not a hero of the match", want.Hero)
		return 0, false
	}
	if holder := m.slotHolder(slots, want.Slot); holder != nil {
		// "Adds a new bot to the specified slot on the specified team so long as the slot is available" (07C CA6B): a held
		// slot is not, a player's or a dummy bot's alike, so no bot comes and Last Created Entity stays as it was. Graph 0x203A
		// hands the slot on unchecked, and the Practice Range computer 0x265F destroys its partner (n8) before each Create (n5):
		// a Create does not clear the slot itself.
		m.warnf("no dummy bot for team %d slot %d: %s holds the slot", want.Team, want.Slot, holder.Describe())
		return 0, false
	}
	slot, free := m.botSlot()
	if !free {
		m.warnf("no slot is free for the dummy bot of team %d slot %d", want.Team, want.Slot)
		return 0, false
	}
	spot := [3]float64{want.Position.X, want.Position.Y, want.Position.Z}
	b := m.addBot(nil, hero, spot, dummyYaw(want.Facing.X, want.Facing.Z), slot, want.Team, heroBot{dummy: true, dummySlot: want.Slot})
	m.logf("a dummy bot is made: %s in team %d slot %d at (%.1f, %.1f, %.1f)", b.Describe(), want.Team, want.Slot, spot[0], spot[1], spot[2])
	return b.entity, true
}

// dummyTeam is the team index a dummy bot's team (graph 0x203A's STU_382A5949: Team 1 0, Team 2 1, All Teams -1) names here.
// Create and Destroy Dummy Bot's text (0DE000000000BC8B, 0DE000000000CC23): 'The "All" option only works in free-for-all game
// modes, while the "Team" options only work in team-based game modes'. A free-for-all's players hold index 0 here (the
// client's team 4, which Destroy All Dummy Bots 0x2115 n24 names: STU_65ABFCCC, the bot's own team); false: the mode takes
// no such team.
func (m *Match) dummyTeam(team int) (int, bool) {
	if m.maps.FreeForAll {
		return 0, team == -1 || team == freeForAllTeam
	}
	return team, team >= 0
}

// dummyBotVar is the entity variable 0x5C89 that marks a Workshop dummy bot. No graph writes it (the engine's Create Dummy Bot
// does); every graph that reads it as an entity variable reads it so: Set Facing 0x1DB2 n18 / Start Facing 0x1DAC n31 take their
// server-only branch for a target that has it (aim mods 28-31, n21 / n41) where a player's client turns its own view (LimitAim),
// and Destroy All Dummy Bots 0x2115 n1, Start Forcing Dummy Bot Name 0x3023 n10 and Communicate 0x1D51 n7 filter the
// participants by it. Unset, neither facing action turned a dummy bot and Destroy All Dummy Bots took none. The bot's body holds
// it (the facing actions' sections read it there), and its own entity, the participant, answers it (modeFacts.EntityVarOf;
// in a body's or an object's world through scriptOf): the Practice Range computer 0x265F n1 tracks no target whose controller
// has it, and Sombra's 0x0B1B n50 widens her cone to 45 degrees for an owner whose possessor has it. The team controllers
// 0x0C90 (n3, n50, n53, n131, n146, n217, n284) and Elimination's 0xD6F (n15, n43) read it on their own entity, the
// participant; a dummy bot runs one only in a free-for-all (startBotController), so in a team mode they do not reach it.
const dummyBotVar = 0x5C89

// destroyDummyBot takes away the dummy bot of a team (as Create Dummy Bot names it, dummyTeam) and slot.
func (m *Match) destroyDummyBot(team, slot int) {
	if team, ok := m.dummyTeam(team); ok {
		m.removeDummyBot(team, slot)
	}
}

// removeDummyBot takes away the dummy bot of a team index and slot.
func (m *Match) removeDummyBot(team, slot int) {
	for _, b := range m.heroBots() {
		if b.bot.dummy && m.slotTeamOf(b.team) == m.slotTeamOf(team) && b.bot.dummySlot == slot {
			m.removeBot(b)
		}
	}
}

// dummyYaw is the s16 yaw of a facing direction (x, z), as the bots' aim is turned into one (botBrain.steer); a zero
// direction faces yaw 0.
func dummyYaw(x, z float64) int {
	if x == 0 && z == 0 {
		return 0
	}
	return wrapYaw(int(math.RoundToEven(math.Atan2(x, z) * 65536 / (2 * math.Pi))))
}

// modeDummyBots makes the dummy bots the mode entity's graphs ask for (the Workshop's actions run there: modescript.Config.DummyBots).
type modeDummyBots struct{ m *Match }

func (h modeDummyBots) CreateDummyBot(_ uint32, bot nodes.DummyBot) (uint32, bool) {
	return h.m.createDummyBot(bot)
}

func (h modeDummyBots) DestroyDummyBot(_ uint32, team, slot int) { h.m.destroyDummyBot(team, slot) }
