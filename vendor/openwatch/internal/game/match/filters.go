// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/clientcomp"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// wireFilters gives a body's statescript the filter words and target tags of the entities the match knows, which its
// graphs' entity filters are answered from.
func (m *Match) wireFilters(script *driver.BodyScript, p *Player) {
	if script == nil {
		return
	}
	script.World.FilterFacts = func(entity uint32) (driver.EntityFacts, bool) {
		facts, ok := m.filterFacts(p, entity)
		if ok {
			facts = m.seenFacts(p, entity, facts)
		}
		return facts, ok
	}
	script.World.FilterKnown, script.World.FilterTags = m.filterKnown, m.filterTags
	script.World.HealthScale = m.healthScaleOf
	// Another entity's hard point is where the viewer's client draws it in his own command, on the view its casts test (capped,
	// cappedCommandView): a TrackRay toward a target's hard point (Sombra's hack 0xB1B n59 at 0x01, 0xB9E n112; flag +0x15A 1) casts
	// on that view (RayHitEntities, rayEntities), so an end at another view's place aimed the cast off the body it tests by the
	// difference's travel (the present: the view delay; the whole claim over the rewind cap: the claim less the cap, review of #415).
	if hardPoint, forward := script.World.HardPoint, script.World.HardPointForward; p != nil && hardPoint != nil && forward != nil {
		script.World.HardPoint = func(entity uint32, node uint64) (at expr.Vec3, ok bool) {
			m.inOwnCommandView(p, func() { at, ok = hardPoint(entity, node) })
			return at, ok
		}
		script.World.HardPointForward = func(entity uint32, node uint64) (f expr.Vec3, ok bool) {
			m.inOwnCommandView(p, func() { f, ok = forward(entity, node) })
			return f, ok
		}
	}
	script.World.PawnFacts = m.pawnFacts
	script.World.Teams = m.objectTeamOf
	script.World.Tags = tagRouter{m}
	script.World.TagIndex = objectHost{m} // a tag spec, flag spec or entity search in the graphs of a body or a bot
}

// seenFacts are an entity's facts with its place where the viewer's client draws it while the viewer's own command runs (or the
// view Match.seenAt evaluates in): the client predicts what its body's graphs do in a command, and every place they ask of another
// entity is the one it draws for that command (its frame less its view delay, seenTime), as the searches already have it
// (searchWorld.asSeen, the same combat.SeenShift). s93: Guardian Angel's #682 = (#536 + lead) - owner() (0x6E n118), its range
// test n110 (4 < #680 < 40) and its destination #431 (n3-n5) read the ally's present place on the server, so a moving ally put the
// server's flight 0.3 m (strafing, 100 ms) to 0.7 m (sprinting away) off the flight Mercy's client predicted, uncorrected (n1 is no
// server-only state), and at the 4 m edge the server refused a cast the client made. Unchanged outside a command, for the body the
// client predicts itself, and for an entity the hit test keeps no places of. Source: hk2 (the client's 0x6E n118 aims from the
// ally it draws) and the command's rewind scope the client's search opens; HYPOTHESIS for other graphs'
// place reads in a command (only 0x6E's measured, s93_guardian_angel_test.go).
func (m *Match) seenFacts(viewer *Player, entity uint32, facts driver.EntityFacts) driver.EntityFacts {
	if facts.Place == nil || viewer == nil || viewer.bot != nil {
		return facts
	}
	var tick float64
	if s := m.seenAt; s != nil && s.viewer == viewer {
		tick = s.tick
	} else if _, at, ok := m.commandView(viewer.body); ok {
		tick = at
	} else {
		return facts
	}
	own := viewer.body
	if d := viewer.driven(); d != nil {
		own = d.pet.ID
	}
	if entity == own {
		return facts
	}
	shift, ok := m.combat.SeenShift(viewer, entity, tick)
	if !ok {
		return facts
	}
	place := *facts.Place
	place = [3]float64{place[0] + shift[0], place[1] + shift[1], place[2] + shift[2]}
	facts.Place = &place
	return facts
}

// inOwnCommandView runs f on the view of the viewer's client while his own command runs, held to the rewind cap as his casts are
// (cappedCommandView; searchWorld.Facts then answers the others there), else as the match evaluates now (a view already set,
// Match.seenAt, stays).
func (m *Match) inOwnCommandView(viewer *Player, f func()) {
	if m.seenAt == nil && viewer.bot == nil && viewer.inCommand { // inCommand first: commandView walks every player
		if _, tick, ok := m.cappedCommandView(viewer.body); ok {
			viewer.EvaluateAsSeen(tick, f)
			return
		}
	}
	f()
}

// factsRoom is what the EntityFacts of a body the match moves point at, in one allocation: the graphs' filters and searches ask
// these facts many times a tick, and a value of its own for each pointer is ten allocations an answer. Player.bodyFacts keeps
// the last one while its values hold (same): a room is never written once made, so nothing that points into one sees it change.
type factsRoom struct {
	velocity, place                [3]float64
	radius, yaw, knock, speed, eye float64
	gravity                        float64
	pitch                          int
	hero                           uint64
	onFire                         bool
	pools                          driver.Pools
}

// same reports whether two rooms hold every value bit for bit (a -0 is no 0, a NaN only its own bits), so no reader can tell
// them apart. A field added to factsRoom goes in here too; one added to driver.Pools or driver.NamedPart stops the build below.
func (r *factsRoom) same(o *factsRoom) bool {
	a := [...]float64{r.radius, r.yaw, r.knock, r.speed, r.eye, r.gravity}
	b := [...]float64{o.radius, o.yaw, o.knock, o.speed, o.eye, o.gravity}
	p, q := &r.pools, &o.pools
	if r.pitch != o.pitch || r.hero != o.hero || r.onFire != o.onFire || !sameBits(r.velocity[:], o.velocity[:]) ||
		!sameBits(r.place[:], o.place[:]) || !sameBits(a[:], b[:]) || !sameBits(p.Now[:], q.Now[:]) || !sameBits(p.Most[:], q.Most[:]) ||
		!sameBits(p.FlaggedNow[:], q.FlaggedNow[:]) || !sameBits(p.FlaggedMost[:], q.FlaggedMost[:]) ||
		len(p.Named) != len(q.Named) || (p.Named == nil) != (q.Named == nil) {
		return false
	}
	for i, x := range p.Named {
		y := q.Named[i]
		if x.ID != y.ID || x.Kind != y.Kind || x.Temporary != y.Temporary || math.Float64bits(x.Now) != math.Float64bits(y.Now) ||
			math.Float64bits(x.Most) != math.Float64bits(y.Most) {
			return false
		}
	}
	return true
}

// The fields same compares: a conversion compiles only while the two structs have these fields and no others.
var (
	_ = struct {
		Now, Most, FlaggedNow, FlaggedMost [3]float64
		Named                              []driver.NamedPart
	}(driver.Pools{})
	_ = struct {
		ID        uint64
		Kind      int
		Now, Most float64
		Temporary bool
	}(driver.NamedPart{})
)

// sameBits reports whether two lists of numbers are the same bit for bit.
func sameBits(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if math.Float64bits(a[i]) != math.Float64bits(b[i]) {
			return false
		}
	}
	return true
}

// playerFactsRoom is factsRoom for a player's entity, which the graphs ask its pawn many times a tick. Player.entityFacts keeps the
// last one while its values hold: a room is never written once made, so nothing that points into one sees it change.
type playerFactsRoom struct {
	hero   uint64
	onFire bool
	name   string
	slot   int // component 74 field 2 as participant sends it (s8)
}

// pawnFacts are filterFacts' Player and Pawn of a player's body or entity, or a training bot's body or controller, found in
// filterFacts' order without its other facts; answered false for any other entity (filterFacts answers it). seenFacts moves no
// pawn.
func (m *Match) pawnFacts(entity uint32) (player bool, pawn uint32, known, answered bool) {
	for _, p := range m.players {
		switch {
		case p.gone:
		case p.hasBody && p.body == entity:
			return false, 0, true, true
		case p.entity == entity:
			return true, m.pawnOf(p), true, true
		}
	}
	for _, b := range m.bots {
		switch {
		case b.Entity == entity:
			return false, 0, true, true
		case b.NoticeEntity != 0 && b.NoticeEntity == entity:
			return true, b.Entity, true, true
		}
	}
	return false, 0, false, false
}

// filterFacts are an entity's filter word (component 26) as the viewer's client has it and its target tags (with those the
// graphs hold on it, withHeld): a player's body (its definition's tags) or entity (none), a training bot, a body pet, any
// other made entity (its FilterWord and its definition's tags), or a map object whose kind bits the match knows
// (objectFacts); false for any other entity.
func (m *Match) filterFacts(viewer *Player, entity uint32) (driver.EntityFacts, bool) {
	for _, p := range m.players {
		switch {
		case p.gone:
		case p.hasBody && p.body == entity:
			// the dead bit as the client sets it on every sync of the word: the mode's lists of
			// the living (Elimination's 0xD0B n57/n58: none of 0x10) ask these facts through the shared mask test (p110_word3)
			facts := driver.EntityFacts{Word: p.teamBit() | p.kindBits() | (searchWorld{m}).deadBit(p), Tags: m.withHeld(entity, m.tagsOf(p.ownBodyGUID())), Owner: p.entity, Controller: p.entity,
				Possessable: m.possessable(p.ownBodyGUID())}
			var now factsRoom
			if p.mover != nil {
				now.velocity, now.place = p.mover.Velocity, p.mover.Position
				now.radius, _ = p.mover.StanceHeight()
				now.yaw = radians(float64(p.mover.Yaw))
				now.knock, now.speed, now.gravity = p.mover.KnockScale(), p.mover.SpeedScale(), p.mover.GravityScale()
				now.eye, now.pitch = eyeHeight(p), p.mover.Pitch
			}
			fire := false
			if p.bodyScript != nil {
				facts.View = p.bodyScript.World.View
				if f := p.bodyScript.World.Fire; f != nil {
					now.onFire, fire = f.OnFire(), true
				}
			}
			now.hero = p.hero.GUID
			var pools bool
			now.pools, pools = m.bodyPools(entity)
			// the last room while it holds these values bit for bit, as playerFactsRoom: the graphs ask a body many times a tick
			room := p.bodyFacts
			if room == nil || !room.same(&now) {
				made := now
				room, p.bodyFacts = &made, &made
			}
			if p.mover != nil {
				facts.Velocity, facts.Place, facts.Radius, facts.Yaw, facts.KnockScale, facts.SpeedScale = &room.velocity, &room.place, &room.radius, &room.yaw, &room.knock, &room.speed
				facts.GravityScale = &room.gravity
				facts.Eye, facts.Pitch = &room.eye, &room.pitch
			}
			if fire {
				facts.OnFire = &room.onFire
			}
			facts.Hero = &room.hero
			if pools {
				facts.Pools = &room.pools
			}
			return facts, true
		case p.entity == entity:
			var now playerFactsRoom
			if p.hasBody {
				now.hero = p.hero.GUID
			}
			now.slot = int(int8(m.participantSlot(p)))
			fire := p.bodyScript != nil && p.bodyScript.World.Fire != nil
			if fire {
				now.onFire = p.bodyScript.World.Fire.OnFire()
			}
			now.name = playerTag(p)
			room := p.entityFacts
			if room == nil || *room != now {
				made := now
				room, p.entityFacts = &made, &made
			}
			facts := driver.EntityFacts{Word: playerFilter | p.teamBit(), Tags: m.withHeld(entity, nil), Owner: p.entity, Player: true, Pawn: m.pawnOf(p), Controlled: m.controlledOf(p), ViewTarget: m.viewTargetOf(p), Controller: p.entity, Hero: &room.hero, Slot: &room.slot}
			if fire {
				facts.OnFire = &room.onFire
			}
			if room.name != "" { // component 29 (playerInfo)
				facts.Name = &room.name
			}
			return facts, true
		}
	}
	for _, b := range m.bots {
		// a training bot's body is controlled by its AI controller (NoticeEntity), whose definition (...1404) carries
		// component 0x5C, the AI's (STUConfigVarIsEntityAIBot), and plays the body (its pawn); the body itself carries no 0x5C
		//
		switch {
		case b.Entity == entity:
			// its feet as its movement sends them (bots.Bot.Position), as a player body's: Guardian Angel (0x6E n118) aims at
			// (#536 + lead) - owner(), and a Friendly Bot without them stood at the origin to the asking graph (live w59)
			knock, speed := m.botScales(b)
			room := &factsRoom{velocity: b.Velocity, place: b.Position, yaw: radians(b.Yaw), knock: knock, speed: speed,
				gravity: m.botGravityScale(b)}
			word := m.botFilter(viewer, b)
			if b.Dead {
				word |= mapobjs.DeadBit // as a player body's (above)
			}
			facts := driver.EntityFacts{Word: word, Tags: m.withHeld(entity, m.tagsOf(b.Body)), Controller: b.NoticeEntity, Velocity: &room.velocity, Place: &room.place, Yaw: &room.yaw, KnockScale: &room.knock, SpeedScale: &room.speed, GravityScale: &room.gravity}
			if data, ok := m.deps.Movers.Find(b.Body, m.deps.Log); ok { // a bot stands (mover.StanceHeight's stand radius)
				room.radius, room.eye = float64(float32(data.StandRadius)), data.Eye
				facts.Radius, facts.Eye = &room.radius, &room.eye
			}
			// its pools, as a player body's: a made entity asks them through these facts (entities.entityWorld.hostPools), and with none the
			// healing orb's filter (10FF n1, STUConfigVarGetEntityCombinedRestorableHealth < STUConfigVarGetEntityCombinedMaxRestorableHealth of the candidate) read null and left every Friendly Bot out
			var ok bool
			if room.pools, ok = m.bodyPools(entity); ok {
				facts.Pools = &room.pools
			}
			return facts, true
		case b.NoticeEntity != 0 && b.NoticeEntity == entity:
			// the tags its graphs give it (0xBE5 n3 gives the tutorial's first bot's controller 0x2D2, which the weapon step
			// finds to send it 0x60A: 0xB57 n141, n139)
			noFire := false // its player record (component 44) is on no fire
			facts := driver.EntityFacts{Player: true, Pawn: b.Entity, Controlled: b.Entity, Controller: entity, Bot: true, AIUnflagged: m.brainUnflagged(b.Body), Tags: m.withHeld(entity, nil), OnFire: &noFire}
			if b.Name != "" { // the name the client gives it: its hero's (component 92, botNoticeCreate), or its component 29
				name := b.Name
				facts.Name = &name
			}
			return facts, true
		}
	}
	if m.made != nil {
		if e := m.made.Get(entity); e != nil && e.Body {
			return m.bodyPetFilterFacts(e)
		} else if e != nil {
			// a made entity that is no body: its filter word as its create gives it (entities.Entity.FilterWord) and its
			// definition's tags with those graphs hold on it, as the searches have them (searchWorld.Facts), after
			// commits 71dc61a4 and a5011703: the EMP search's condition (0x0B31 n40, has 0x3A) finds the
			// barrier's tag, where every made entity was unknown to the filters
			var owner uint32
			for _, p := range m.players {
				if p.entity == e.Master {
					owner = p.entity
				}
			}
			facts := driver.EntityFacts{Word: e.FilterWord(), Ungated: e.Ungated(), Tags: m.withHeld(e.ID, m.tagsOf(e.Definition)), Owner: owner, PetMaster: e.Master, HeadAim: m.madeHeadAim(e)}
			if e.Pawn != 0 {
				facts.Player, facts.Pawn, facts.Controlled, facts.Controller = true, e.Pawn, e.Pawn, e.ID
				facts.Bot = slices.ContainsFunc(e.Record.Components, func(class string) bool { return clientcomp.Builds(class, 0x5C) })
				facts.AIUnflagged = e.Record.AIUnflagged()
				if pawn := m.made.Get(e.Pawn); facts.Bot && pawn != nil { // its 92's hero, as its create sends it (entities.Entity.aiHeroComponents)
					facts.AIHero = m.deps.Graphs.Bodies()[pawn.Definition].Hero
				}
			}
			return facts, true
		}
	}
	return m.objectFacts(entity)
}

// controllerFilters makes a brain's FilterKnown and FilterTags answer as its FilterFacts does (botai.go, herobrain.go): the
// controller, which plays the bot's body, is known and has no tags; every other entity is answered as before.
func controllerFilters(s *driver.BodyScript, controller uint32) {
	known, tags := s.World.FilterKnown, s.World.FilterTags
	if known != nil {
		s.World.FilterKnown = func(entity uint32) bool { return entity == controller || known(entity) }
	}
	if tags != nil {
		s.World.FilterTags = func(entity uint32) ([]uint64, bool) {
			if entity == controller {
				return nil, true
			}
			return tags(entity)
		}
	}
}

// filterKnown is filterFacts' second answer, for any viewer, without making the facts (or a player's rooms).
func (m *Match) filterKnown(entity uint32) bool {
	for _, p := range m.players {
		if !p.gone && (p.hasBody && p.body == entity || p.entity == entity) {
			return true
		}
	}
	for _, b := range m.bots {
		if b.Entity == entity || b.NoticeEntity != 0 && b.NoticeEntity == entity {
			return true
		}
	}
	if m.made != nil {
		if e := m.made.Get(entity); e != nil {
			return !e.Body || m.bodyPetKnown(e)
		}
	}
	return m.factsObject(entity) != nil
}

// filterTags is filterFacts' Tags and second answer, for any viewer, without making the rest of the facts: the tag tests of the
// mode's and the bodies' filters ask them many times a tick.
func (m *Match) filterTags(entity uint32) ([]uint64, bool) {
	for _, p := range m.players {
		switch {
		case p.gone:
		case p.hasBody && p.body == entity:
			return m.withHeld(entity, m.tagsOf(p.ownBodyGUID())), true
		case p.entity == entity:
			return m.withHeld(entity, nil), true
		}
	}
	for _, b := range m.bots {
		switch {
		case b.Entity == entity:
			return m.withHeld(entity, m.tagsOf(b.Body)), true
		case b.NoticeEntity != 0 && b.NoticeEntity == entity:
			return m.withHeld(entity, nil), true
		}
	}
	if m.made != nil {
		if e := m.made.Get(entity); e != nil && e.Body {
			if !m.bodyPetKnown(e) {
				return nil, false
			}
			return m.withHeld(e.ID, m.bodyPetTags(e)), true
		} else if e != nil {
			return m.withHeld(e.ID, m.tagsOf(e.Definition)), true
		}
	}
	if m.factsObject(entity) == nil {
		return nil, false
	}
	return m.objectTags(entity), true
}

// objectFacts are the filter facts of a running map object: its word as the clients have it (objectWord) and its target
// tags of the moment (the placement's and those ApplyTargetTags put on, mapobjs.Set.TagsOf). It has no team and no owner,
// so driver.hostileBetween takes it as hostile to every body. Only an object whose kind bits are known has them
// (mapobjs.Object.Kind, a pad): the word of another cannot be held against a mask of kinds. Without facts every filter that
// names a kind would pass the object by.
func (m *Match) objectFacts(entity uint32) (driver.EntityFacts, bool) {
	r := m.factsObject(entity)
	if r == nil {
		return driver.EntityFacts{}, false
	}
	tags := m.objectTags(entity)
	word := m.objectWord(r.Object)
	if r.Dead {
		word |= mapobjs.DeadBit // a broken prop (from main)
	}
	if team, given := m.objectTeam(entity); given { // a team index its graph gave it (teamindex.go)
		if bit, ok := (madeHost{m}).TeamWord(team); ok {
			word |= bit
		}
	}
	facts := driver.EntityFacts{Word: word, Tags: tags}
	if r.HasHealthPools() {
		pools, _ := r.Pools()
		facts.Pools = &pools
	}
	return facts, true
}

// factsObject is the running map object objectFacts answers for, nil for none.
func (m *Match) factsObject(entity uint32) *mapobjs.Runner {
	if m.objects == nil {
		return nil
	}
	r := m.objects.Runner(entity)
	if r == nil || r.Gone || r.Kind == 0 && !r.HasHealthPools() {
		return nil
	}
	return r
}

// objectTags are the target tags a map object carries now, sorted (objectFacts).
func (m *Match) objectTags(entity uint32) []uint64 {
	held, _ := m.objects.TagsOf(entity)
	tags := make([]uint64, 0, len(held))
	for tag := range held {
		tags = append(tags, tag)
	}
	slices.Sort(tags)
	return tags
}

// objectTeamOf is the team evaluator's answer (STUConfigVarGetTeam) for a running map object of any kind: the client's evaluator
// asks of every valid id, which reads the entity's component 26 and gives the first of its team bits 23 to
// 27, -1 with none. An object's word is objectWord with the bit of the team index a graph gave it (objectFacts), so
// its team is that index, else -1. objectFacts leaves out an object whose kind bits are not known (their kind masks), but
// the team bits of its word are the server's own. False for any other entity.
func (m *Match) objectTeamOf(entity uint32) (int, bool) {
	if m.objects == nil {
		return 0, false
	}
	r := m.objects.Runner(entity)
	if r == nil || r.Gone {
		return 0, false
	}
	word := m.objectWord(r.Object)
	if team, given := m.objectTeam(entity); given {
		if bit, ok := (madeHost{m}).TeamWord(team); ok {
			word |= bit
		}
	}
	return runtime.TeamOf(word), true
}

// ObjectTeam implements entities.TeamHost (objectTeamOf).
func (h madeHost) ObjectTeam(entity uint32) (int, bool) { return h.m.objectTeamOf(entity) }

// RelationFacts implements entities.RelationHost: the filter facts of an entity as filterFacts gives them to the viewer
// (the player whose
// entity the viewer is has them), a made entity's among them (its FilterWord and its master's player as owner, since
// commit a5011703): what the relation classes read, the team bits and the owners (hostileBetween).
func (h madeHost) RelationFacts(viewer, entity uint32) (driver.EntityFacts, bool) {
	m := h.m
	var player *Player
	for _, p := range m.players {
		if !p.gone && p.entity == viewer {
			player = p
			break
		}
	}
	return m.filterFacts(player, entity)
}

// bodyPetFilterFacts are the filter facts of a body pet: the word of its create (BodyCreate), with its master's team bit
// and the kind of a body, the target tags of its definition, and as owner the player who is its master. Without them a test
// of hostility between the pet and an enemy, such as a search of its own, knew no pet and found no one hostile. False when
// its master has no team, or when the settings leave the teams out.
func (m *Match) bodyPetFilterFacts(e *entities.Entity) (driver.EntityFacts, bool) {
	if !m.bodyPetKnown(e) {
		return driver.EntityFacts{}, false
	}
	tags := m.bodyPetTags(e)
	word := (madeHost{m}).BodyWord(e)
	if e.Died() {
		word |= mapobjs.DeadBit
	}
	controller, _ := m.controlOf(e.ID)
	if p := m.primaryPlayer(e.ID); p != nil {
		controller = p.entity // its primary possessor still, while the controls are on a pet it made (Echo's copy of D.Va in its mech)
	}
	facts := driver.EntityFacts{Word: word, Ungated: e.Ungated(), Owner: e.Master, Tags: m.withHeld(e.ID, tags), PetMaster: e.Master, HeadAim: m.madeHeadAim(e), Hero: &e.Hero, Controller: controller,
		Possessable: m.possessable(e.Definition)}
	if mv := e.Mover(); mv != nil {
		// its mover's facts, as a player's body's (above): the client's evaluators read the named entity's mover (component 0x1F)
		// whatever body it is. Without them STUConfigVarGetEntityCollisionRadius of Echo's copy of Sombra answered the native 1
		// for her 0.5, so the Translocator's capsule probe (0x0C19 n17, radius and drop of GetOwner) was blocked by the floor
		// at every beacon place and the translocate put the copy where it stood.
		room := &factsRoom{velocity: mv.Velocity, place: mv.Position, yaw: radians(float64(mv.Yaw)), knock: mv.KnockScale(), speed: mv.SpeedScale(),
			gravity: mv.GravityScale(), eye: eyeHeightOf(mv), pitch: mv.Pitch}
		room.radius, _ = mv.StanceHeight()
		facts.Velocity, facts.Place, facts.Radius, facts.Yaw, facts.KnockScale, facts.SpeedScale = &room.velocity, &room.place, &room.radius, &room.yaw, &room.knock, &room.speed
		facts.GravityScale, facts.Eye, facts.Pitch = &room.gravity, &room.eye, &room.pitch
	}
	return facts, true
}

// bodyPetKnown is bodyPetFilterFacts' second answer: the pet's master has a filter word, or a graph gave the pet a team.
func (m *Match) bodyPetKnown(e *entities.Entity) bool {
	if _, ok := (madeHost{m}).Filter(e.Master); ok {
		return true
	}
	_, given := e.TeamIndex()
	return given
}

// bodyPetTags are a body pet's own target tags (bodyPetFilterFacts).
func (m *Match) bodyPetTags(e *entities.Entity) []uint64 {
	tags := m.tagsOf(e.Definition)
	if len(tags) == 0 {
		tags = m.tagsOf(m.madeBodyOf(e.Definition)) // a copy of a hero's body has that body's tags (from main, madeBodyCopies)
	}
	return tags
}

// pawnOf is the primary possessable the player's component 44 names. There is none before the first pick, when nothing is
// sent yet; a dead player keeps it, as the component goes on naming it.
func (m *Match) pawnOf(p *Player) uint32 {
	if !p.hasBody {
		return 0
	}
	return p.possessionSlots()[2]
}

// controlledOf is the body the player's component 44 names as controlled (slot 0, +0xd0): a control the graphs handed it,
// else its own body; none before the first pick.
func (m *Match) controlledOf(p *Player) uint32 {
	if !p.hasBody {
		return 0
	}
	return p.possessionSlots()[0]
}

// tagsOf is a body definition's target tags, none when the tables are not loaded.
func (m *Match) tagsOf(body uint64) []uint64 {
	if m.deps.Comms == nil {
		return nil
	}
	return m.deps.Comms.Tags[body]
}

// heldTags are the target tags the bodies' graphs give the players', bots' and made entities while their ApplyTargetTags
// states (STUStatescriptStateApplyTargetTags) are on, by entity, with how many states hold each (a tag stays while another state gave it too, as on
// the map objects: mapobjs.Set), after commit 4976153d. The Biotic Grenade's enemy script 0C72 n7
// gives its target 0x2FB for its 4 s, which the health pack's graph 0046 n1 asks of the body that would take the pack.
type heldTags map[uint32]map[uint64]int

// tagRouter is the body scripts' runtime.Tagger: the tags a graph gives a map object go where the objects' tags are kept
// (objectHost: the mode's run, else the objects' set), those it gives anything else are held for it (heldTags).
type tagRouter struct{ m *Match }

func (r tagRouter) isObject(entity uint32) bool {
	if r.m.objects == nil {
		return false
	}
	_, isObject := r.m.objects.TagsOf(entity)
	return isObject
}

func (r tagRouter) AddTags(entity uint32, tags []uint64) {
	if r.isObject(entity) {
		objectHost(r).AddTags(nil, entity, tags)
		return
	}
	if r.m.held == nil {
		r.m.held = heldTags{}
	}
	if r.m.held[entity] == nil {
		r.m.held[entity] = map[uint64]int{}
	}
	for _, tag := range tags {
		r.m.held[entity][tag]++
	}
	delete(r.m.heldLists, entity)
}

func (r tagRouter) RemoveTags(entity uint32, tags []uint64) {
	if r.isObject(entity) {
		objectHost(r).RemoveTags(nil, entity, tags)
		return
	}
	for _, tag := range tags {
		if r.m.held[entity][tag] > 0 {
			r.m.held[entity][tag]--
		}
	}
	delete(r.m.heldLists, entity)
}

// heldList is withHeld's answer for an entity while its held tags (AddTags, RemoveTags, the only writers) and own tags stay.
type heldList struct{ own, list []uint64 }

// withHeld are the tags an entity's definition gives it and those the graphs hold on it now, in order. The list is shared: it is
// read, not changed, as the definition's own is.
func (m *Match) withHeld(entity uint32, own []uint64) []uint64 {
	holds := m.held[entity]
	if len(holds) == 0 {
		return own
	}
	if made, ok := m.heldLists[entity]; ok && slices.Equal(made.own, own) {
		return made.list
	}
	var out []uint64
	for tag, n := range holds {
		if n > 0 && !slices.Contains(own, tag) {
			if out == nil {
				out = append(make([]uint64, 0, len(own)+len(holds)), own...)
			}
			out = append(out, tag)
		}
	}
	if out == nil {
		out = own
	} else {
		slices.Sort(out[len(own):])
	}
	if m.heldLists == nil {
		m.heldLists = map[uint32]heldList{}
	}
	m.heldLists[entity] = heldList{own, out}
	return out
}

// bodyTags are the target tags of an entity the bodies' filters know (filterFacts: a player's body or entity, a bot, a body
// pet), for the map objects' graphs (their TagsOf); false for any other entity.
func (m *Match) bodyTags(entity uint32) (map[uint64]bool, bool) {
	facts, ok := m.filterFacts(nil, entity)
	if !ok {
		return nil, false
	}
	tags := map[uint64]bool{}
	for _, tag := range facts.Tags {
		tags[tag] = true
	}
	return tags, true
}
