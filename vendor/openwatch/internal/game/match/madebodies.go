// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/bots"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// The made entities that are copies of a hero's body (from main, madebodies.go): the tutorial's guide 0x350B is a copy of
// Tracer's body, whose hero its graphs read, and her own graph 0956 forces her bar up, which the server holds up as for a
// training bot that forces its own.

// madeBodyOf is the playable body a made body is a copy of (sameKit), the definition itself when it is none's.
func (m *Match) madeBodyOf(definition uint64) uint64 {
	record, ok := m.deps.Graphs.Definition(definition)
	if !ok {
		return definition
	}
	for _, guid := range m.deps.Graphs.BodyGUIDs() {
		if guid != definition && sameKit(record.Body, m.deps.Graphs.Bodies()[guid]) {
			return guid
		}
	}
	return definition
}

// madeBodyHero is the hero of the playable body a made body is a copy of (entities.Config.BodyHero), 0 for none.
func (m *Match) madeBodyHero(definition uint64) uint64 {
	if body, ok := m.deps.Graphs.Bodies()[m.madeBodyOf(definition)]; ok {
		return body.Hero
	}
	return 0
}

// sameKit reports whether two bodies run the same graphs, weapon manager and weapons.
func sameKit(a, b graph.Body) bool {
	if len(a.Graphs) == 0 || a.Manager != b.Manager || !slices.Equal(a.Weapons, b.Weapons) || len(a.Graphs) != len(b.Graphs) {
		return false
	}
	for i := range a.Graphs {
		if a.Graphs[i].Graph != b.Graphs[i].Graph {
			return false
		}
	}
	return true
}

// plateMade holds the plate up on made Archives enemies, as plateUnits does for the mission's other enemies,
// and on bodies whose own graph asks for it (the tutorial guide's 0x956 starts 0D24 with ForceNameplateVisible).
func (m *Match) plateMade() {
	for _, e := range m.made.Entities() {
		comp := e.Component()
		if !e.Body || comp == nil {
			continue
		}
		missionEnemy := m.waves != nil && m.madeTeam(e) == 1 && e.HasPools && !e.Died()
		if !missionEnemy && !forcesPlate(comp) {
			continue
		}
		for _, inst := range comp.Instances() {
			if inst.Stopped {
				continue
			}
			for _, node := range m.plateStates(inst.Graph) {
				key := plateKey{inst, node}
				if !runtime.NodeStateIsOn(inst, node) || m.madePlated[key] {
					continue
				}
				comp.SendMessageTo(inst, runtime.Delivery{Message: guidname.MessagePlateForced, Sender: e.ID})
				if m.madePlated == nil {
					m.madePlated = map[plateKey]bool{}
				}
				m.madePlated[key] = true
			}
		}
	}
	for key := range m.madePlated {
		// a gone entity's script is retired with its states as they were: the loop above never sees its instances again
		if key.inst.Stopped || !runtime.NodeStateIsOn(key.inst, key.node) || m.madeGone(key.inst.Comp.Entity) {
			delete(m.madePlated, key)
		}
	}
}

// forcesPlate reports whether a statescript runs the bar graph with ForceNameplateVisible set true (a subscript state that is on).
func forcesPlate(comp *runtime.Component) bool {
	return slices.ContainsFunc(comp.StatesWhere("forces the nameplate", setsPlate), func(s *runtime.State) bool { return s.Active })
}

// setsPlate reports whether the state is one that forces the nameplate while it is on.
func setsPlate(s *runtime.State) bool {
	return s.Node != nil && s.Node.Class == subScriptClass && setsTrue(s.Node.Field(stuname.M_subscriptConfiguration), guidname.IdentifierForceNameplateVisible)
}

// subScriptClass is the state that runs a graph as its child while it is on; guidname.IdentifierForceNameplateVisible is the bar graph's ForceNameplateVisible.
const (
	subScriptClass = stuname.STUStatescriptStateSubScript
)

// setsTrue reports whether a subscript's graph spec sets the schema variable to true (its m_inputs entries).
func setsTrue(spec any, id uint64) bool {
	for _, entry := range data.Lst(data.Obj(data.Obj(spec)[stuname.M_subscriptConfiguration])[stuname.M_inputs]) {
		e := data.Obj(entry)
		if data.GUID(e[stuname.M_decl]) == id && data.Truthy(data.Obj(e["m_value"])["m_value"]) {
			return true
		}
	}
	return false
}

// spawnAI has the map's AI spawner of the identifier make its training bot (from main, modeHost.SpawnAI): the Tutorial's step
// graphs make theirs (0xB57 n237 ...), which the clients are shown as the map's own bots.
func (m *Match) spawnAI(identifier uint64) {
	// ids no bot of the match ever had (combat.NewBotEntity): the highest standing bot's + 1 gave a gone bot's id again once it
	// went (tu3, user playtest 2026-11-01: training bots locked their health, "1 bot remaining" with all destroyed)
	entity := m.combat.NewBotEntity()
	m.nextNotice = max(m.nextNotice, bots.NoticeEntity)
	for _, b := range m.bots {
		m.nextNotice = max(m.nextNotice, b.NoticeEntity+1)
	}
	notice := m.nextNotice
	m.nextNotice++
	b, ok := m.deps.Bots.Spawn(m.maps.MapGUID, identifier, entity, m.tick+botRecordDelay, m.deps.speedsOf)
	if !ok {
		m.warnf("the map has no AI spawner %X", identifier)
		return
	}
	b.NoticeEntity = notice
	m.bots = append(m.bots, b)
	m.showBot(b)
	m.logf("AI spawner %X made %s as %08X", identifier&0xFFFFFFFF, b.Name, b.Entity)
}

// showBot sends a bot made after the world went out to the clients that have the bots (from main, combat.ShowBot), as the
// world's own creates send the bots (botCreates).
func (m *Match) showBot(b *bots.Bot) {
	for _, viewer := range m.players {
		if _, shown := m.botsShown[viewer.slot]; !shown || viewer.out == nil || viewer.gone {
			continue
		}
		viewer.out.QueueEntities(m.botCreates(viewer, b))
	}
}

// botCreates are a bot's creates on the viewer's client: its body, then its AI controller (botNoticeCreate), then the
// controller's component 44 naming the body as an update. The client fills the world's possessor table (body id ->
// controller; DB742151 reads it, and the kill feed's victim portrait goes through it, 0DEA #11866)
// only from 44's "after a field" listener, which the 44 system registers with the world's component
// listener registry at slot +0x10. Both 44 listeners run only from the update
// walker, around each field an update writes: the "before a field" one copies the slots
// (+0x78, +0x80) to +0xa4/+0xa8 and files nothing, the "after a field" one files table[primary slot] = the
// entity only when the new primary slot differs from that copy. A create runs neither, so a create that names the
// body in 44 leaves the table empty (stock trace s8: DB742151(body) = 0, #11866 = the body), as an update from an empty 44
// files it. A remote player's 44
// goes the same way (visibility.go, after its create), and a respawned bot's controller names its new body by an update
// after the body's create (combat.respawnBot).
func (m *Match) botCreates(viewer *Player, b *bots.Bot) []*world.EntityUpdate {
	u := world.NewEntityUpdate(b.Entity)
	u.Op = world.OpCreate
	u.Build = m.botCreate(viewer, b)
	arena{m}.BotShown(viewer, b, u) // a shooter's statescript, for the client
	updates := []*world.EntityUpdate{u}
	if b.NoticeEntity != 0 { // before any kill notice names it (25005's victim)
		identity := world.NewEntityUpdate(b.NoticeEntity)
		identity.Op = world.OpCreate
		identity.Build = func(origin int) (*world.Record, error) { return m.botNoticeCreate(origin, b) }
		updates = append(updates, identity)
		if u := (arena{m}).BotControllerUpdate(b); u != nil {
			updates = append(updates, u)
		}
	}
	return updates
}
