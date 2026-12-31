// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package projectiles

import (
	"math"
	"slices"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/world"
	"openwatch/internal/logx"
)

// The server's part.
const (
	// Predicted is a volley's sync after LET_GAME_DECIDE: SHOTS_AND_PROJECTILES, the lease's kind.
	Predicted = 1
	// LeaseFirst is the first lease id; the server's own ids stay below.
	LeaseFirst = 0x00100000
	// LeaseSpan is the frames (= ids) of one window: 18.6 hours.
	LeaseSpan = 1 << 22
	// DefinitionsPerBody is the leased definitions per slot. The client's allocator walks the whole block array, so the number
	// is the server's: no body of the install names more than five.
	DefinitionsPerBody = 8
	// WindowsFirst is the definitions of a slot whose windows lie in the first region of ids (a body of that many or fewer is
	// laid out as the first version laid it); the rest lie after every slot's first.
	WindowsFirst = 4
	// MaxSlots is the slots that lease: the ids of one body's windows must stay in the entity id space (29 bits).
	MaxSlots = 15
	// FieldGraph is its initial graph.
	FieldGraph = 0x0258
	// FieldFirst and FieldSpan are the field entities' ids; SeenFirst and SeenSpan the server projectiles the other
	// clients see.
	FieldFirst, FieldSpan = 0xA0080000, 0x00040000
	SeenFirst, SeenSpan   = 0xA00C0000, 0x00040000
	// FieldSeconds: 0258: #567 = 5, st1 Wait #567 - 0.5 then st4 Wait 0.5, then DestroyEntity (DATA).
	FieldSeconds = 5.0
	// FadeSeconds: 0258 st1 ends: st5 (its DataFlowMapping) goes off.
	FadeSeconds = 4.5
	// HealPerSecond: 0258 #420 = 35 a player, ApplyAura 025F.053's 002A (DATA; per second: unverified).
	HealPerSecond = 35.0
	// HealRadius: 0258 #422 = 5: st0 TrackTargets m_radius (DATA).
	HealRadius = 5.0
	// HealUp is TrackTargets' offset (0, 1, 0) from the field (DATA; unverified: the sphere's centre).
	HealUp = 1.0
	// FrameMS is the length of a tick.
	FrameMS = 16
	// HitscanSeconds is how long after its create the entity of a hitscan volley (FiredHitscan) is deleted. HYPOTHESIS H6: a
	// recording has the client's own entity for such a volley live 0.96 to 1.00 s; deletes at 0.1 s and at 5 s did not settle it.
	// Refuted by a live test of the three in which another than 1 s is best for the shot's sound, the hit's sound and the tracer.
	HitscanSeconds = 1.0
)

// Vec is a point or direction.
type Vec = [3]float64

// Player is a player of the match as the projectiles need them. The match implements it with its Player type.
type Player interface {
	observers.Viewer
	// Connected reports whether the player's client is connected.
	Connected() bool
	// Spawned reports whether the player has the world.
	Spawned() bool
	// Body is the player's current body entity.
	Body() uint32
	// HasBody reports whether the player has picked a hero and so has a body.
	HasBody() bool
	// Script is the body's statescript; nil when it has none.
	Script() *driver.BodyScript
	// Feet is where the server's mover has the body.
	Feet() Vec
	// NewestFrame is the newest command frame the client sent, 0 before the first.
	NewestFrame() int
}

// Arena is the match as the projectiles see it.
type Arena interface {
	// Players are the players in slot order.
	Players() []Player
	// Tick is the server's frame number.
	Tick() int
	// Label names the match for the log.
	Label() string
}

// Config is what Projectiles are made of.
type Config struct {
	Arena     Arena
	Observers interface {
		Has(viewer observers.Viewer, body uint32) bool
	}
	// Heal heals the healer and the teammates whose body is within radius of centre (combat's HealArea).
	Heal func(healer Player, centre Vec, radius, amount float64)
	// PetMaster is what a pet the shooter's projectile leaves (the Biotic Field) carries of its master: the master's team
	// word (component 26, the team bit a made entity's master gives it) and the master's player entity (component 72);
	// false for a shooter that has none.
	PetMaster func(shooter Player) (word uint64, master uint32, ok bool)
	Graphs    *graph.Store
	Encoder   *statescript.Encoder
	Log       logx.Logger
	// Names are the version tables' names (expr.Names.Volley): the volley's fields and the projectiles' frames.
	Names *expr.Names
}

// ServerShooter is a player the server shoots for: a training bot. It has no client to predict anything, so its shots take
// no lease and no confirmation; they only go, as server projectiles with a shot record, to the clients that have its body.
type ServerShooter interface {
	ServerShooter() bool
}

// A Steerer is a player whose controls drive another body than their own (a possessed pet: Echo's Duplicate, a pilot's mech):
// the buttons run that body's statescript, so its volleys are that body's (combat.Command takes the driven script's shots), and
// a shot names it, not the parked own body. The shot record goes in the driven body's ch2 with that body's volley instance (a
// client finds the volley state in the entity the record came in), and the shot lives while the controls drive it.
// SteeredShooter false: the player's own body.
type Steerer interface {
	SteeredShooter() (body uint32, script *driver.BodyScript, ok bool)
}

// shooterOf is the body a player's shots leave from and its statescript: the driven body's while the player drives one with a
// script, else the player's own.
func shooterOf(player Player) (uint32, *driver.BodyScript) {
	if s, ok := player.(Steerer); ok {
		if body, script, steered := s.SteeredShooter(); steered && script != nil {
			return body, script
		}
	}
	return player.Body(), player.Script()
}

// OwnerLeaseID is the ID the player's client can predict for this shot.
func (p *Projectiles) OwnerLeaseID(player Player, definition uint64, frame int) uint32 {
	if s, ok := player.(ServerShooter); ok && s.ServerShooter() {
		return 0
	}
	_, script := shooterOf(player)
	if script != player.Script() {
		return 0
	}
	id, _ := p.LeaseID(player, definition, frame)
	return id
}

// Shot is one projectile the owner's client shoots itself.
type Shot struct {
	// Server is a server shooter's shot: no owner client.
	Server bool
	// Watched is a projectile of a player's shot but the first, as the other clients have it (Split).
	Watched bool
	// Local is a shot shown to its own client as a server copy, like another client's: a sync 1 volley the client does not
	// predict (FormServer: it never runs it), a predicted one whose definition has no lease block,. A sync NONE (3)
	// volley gets none: its client's own projectile is the only one (HYPOTHESIS: the stock server sent no copy; not read
	// from the client). The copy has no lease and no confirmation.
	Local  bool
	Player Player
	// Body and Script are the shooter's body that fired it and its statescript (shooterOf): a driven pet's while the player
	// drives one.
	Body       uint32
	Script     *driver.BodyScript
	Definition uint64
	Frame      int // f: the command frame the VM fired it in
	// Count is the projectiles of the shot: the client's allocator gives one id to each.
	Count    int
	Instance int
	State    int
	// Spawn is the entity it leaves where it lands, 0 for none: the server opens the Biotic Field (guidname.EntityField) here; any
	// other's shot (03E2, 174E, a turret's 28B7) flies and ends as a rocket's does, and the combat makes the entity where it
	// ended (LandingOf, combat.Config.Landing).
	Spawn uint64
	// Where is the shooter's feet when it fired; a Biotic Field's, where its canister met the floor once it did (FieldLanded).
	Where Vec
	// Bound is the frames the projectile lives at most (lifetime, range / speed).
	Bound int
	// SeenReports is the number of the last owner frame looked at.
	SeenReports int
	// Reports are (K, chunk last) of the first owner frame that carried it (takeReport): at most one.
	Reports [][2]int
	// Created are the ids confirmed.
	Created []uint32
	// CreatedTick is the tick of the confirmation; HasCreated false before it.
	CreatedTick int
	HasCreated  bool
	// ownerLease is the made entity's ID when it also confirms the predicted entity.
	ownerLease uint32
	// ReleaseAt is the tick of the release and destroy; HasRelease false until the server's rocket ended.
	ReleaseAt  int
	HasRelease bool
	// Hitscan is a shot of FiredHitscan: the server flies nothing for it (its damage is combat's hitscan) and a plain destroy ends
	// it after HitscanSeconds.
	Hitscan bool
	// Ended is set once the shot is out of the match's shots.
	Ended bool
	// Kept is a shot whose projectile entity is the server's made entity itself (FiredAs): its id is the made entity's, which
	// outlives the flight (its graphs end it), so the shot's end destroys nothing.
	Kept bool
	// Stands is the server's made entity a stopped shot stays drawn as (combat.keepStopped: Junkrat's Concussion Mine 0x0F9B,
	// Sombra's Translocator 0x1575): the clients' copy is that entity, so the shot ends when the entity goes (jm1).
	Stands uint32
	// rests is a copy that stays where its projectile came down, with no stick block, as Stands' look (Rests).
	rests bool
	// expired: its flight ran out (Expired), at expiredAt; its end is a finished state with the expiry byte.
	expired   bool
	expiredAt Vec
	// Hit is where the server's projectile ended on a body or a wall; HasHit false for one that only ran out. Struck is
	// the body it ended on (0: a wall).
	Hit    Vec
	HasHit bool
	Struck uint32
	// Plain is a hit by a projectile with no explosion (a shuriken): its copy ends where the server's did.
	Plain bool
	// SelfEnded: the client's copy ended itself (FinishedItself); its destroy carries no state.
	SelfEnded bool
	// ownerFinished: the owner's copies were finished at the hit (finishOwnerAtHit); the shot's end leaves them out.
	ownerFinished bool
	// FieldIDs are (viewer slot, field entity id); SeenIDs (viewer slot, server projectile id) on the other clients.
	FieldIDs [][2]uint32
	stuck    *stuckState // set when it stuck on a body
	// stick is the last stick block told, stickAt where (StuckMoved).
	stick    Stuck
	stickAt  Vec
	hasStick bool
	SeenIDs  [][2]uint32
	// BoundIDs are (viewer slot, made entity id) named in a record (BindOwner): told of the stick as SeenIDs, but the entity outlives the shot.
	BoundIDs [][2]uint32
	// FinishBound: the end sends the BoundIDs entities the shot's finish (finishBound), for a made entity with no mover whose flight
	// explodes (Sigma's Accretion 0x18B7). Moira's orbs and Halt keep none, as before (review of #419).
	FinishBound bool
	// FieldTick is the tick the field opened in (its canister met the floor), HasField false before; OwnerField is set once the
	// shooter's own client has its field (parented to his confirmed canister).
	FieldTick  int
	HasField   bool
	OwnerField bool
	// Landed is set once the server's canister ended (FieldLanded): LandedTick, LandedAt.
	Landed     bool
	LandedTick int
	LandedAt   Vec
	// LandedUp is the floor's normal there when the landing spec orients the field to it (m_orientToHitNormal), else zero.
	LandedUp Vec
	Faded    bool
	// Arrivals are the field entities whose create arrived.
	Arrivals []*fieldArrived
}

// Projectiles are the match's predicted projectiles: leases, confirmations, releases and the Biotic Field.
type Projectiles struct {
	cfg       Config
	t         expr.VolleyNames
	shots     []*Shot
	nextField int
	nextSeen  int
	defsCache map[*driver.BodyScript][]Grant
	// held are shot records waiting for the frame of the shooter's statescript that fired them (Release).
	held []heldRecord
	// tick is the tick of the last Update.
	tick int
}

// New returns the projectiles of a match.
func New(cfg Config) *Projectiles {
	return &Projectiles{cfg: cfg, t: cfg.Names.Volley(), defsCache: map[*driver.BodyScript][]Grant{}}
}

// Shots are the shots in flight, oldest first.
func (p *Projectiles) Shots() []*Shot { return p.shots }

// Fired is told of a projectile the VM fired in command frame frame, count of them in the shot (a fan); it returns its Shot
// (combat tells it when the server's projectile ended), nil when the client draws it by itself. A rocket also goes to the
// clients that have the shooter's body: a server projectile and its shot record (unverified: they start it). origin and
// direction are where and which way it flew; nil leaves the other clients out. What the owner's client does with a sync 1
// volley (Classify): a predicted one it makes under an id of its lease, which the server confirms; one it does not predict,
// or one whose definition has no lease block, it never shoots, so the server's entity and shot record are all that is drawn
// (a Local shot).
func (p *Projectiles) Fired(player Player, state *runtime.State, frame, count int, definition uint64, boundSeconds float64, origin, direction *Vec, cone float32) *Shot {
	return p.fired(player, state, frame, count, definition, boundSeconds, origin, direction, 0, cone)
}

// FiredBound is Fired for a volley whose one projectile the server's made entity bound shows: the other clients get no entity of
// their own, the record names bound (showOthers), and the owner's client, whose predicted copy is another entity, gets a record
// naming it too (bindOwner). See bindOwner for why.
func (p *Projectiles) FiredBound(player Player, state *runtime.State, frame, count int, definition uint64, boundSeconds float64, origin, direction *Vec, bound uint32, cone float32) *Shot {
	return p.fired(player, state, frame, count, definition, boundSeconds, origin, direction, bound, cone)
}

func (p *Projectiles) fired(player Player, state *runtime.State, frame, count int, definition uint64, boundSeconds float64, origin, direction *Vec, bound uint32, cone float32) *Shot {
	server := false
	if s, ok := player.(ServerShooter); ok {
		server = s.ServerShooter()
	}
	local := false
	var leaseID uint32
	body, script := shooterOf(player)
	if !server {
		switch {
		case Sync(state) == Predicted && data.Truthy(state.Node.Field(p.t.LocalPrediction)):
			leaseID = p.OwnerLeaseID(player, definition, frame)
			if leaseID == 0 {
				// no lease block for it: the client made nothing, the server's entity is the one drawn. A driven body's
				// component 90 is sent no lease blocks (only the own body's create carries Lease), so its client has no id
				// to make a copy under (HYPOTHESIS: that the stock server leased no ids to a possessed pet is not read
				// from the client; it is what the server here sends)
				local = true
			}
		case Sync(state) == Predicted:
			local = true
		default:
			return nil
		}
	}
	spawned := defs(p.t, state.Node.Field(p.t.Landing))
	shot := &Shot{
		Server: server, Local: local, Player: player, Body: body, Script: script, Definition: definition, Frame: frame, Count: max(1, count),
		Instance: state.Inst.ID, State: state.Index,
		Where: player.Feet(), Bound: boundFrames(boundSeconds), SeenReports: script.ReportCount(),
	}
	if bound != 0 && bound == leaseID {
		shot.ownerLease, shot.Kept = leaseID, true
	}
	if len(spawned) > 0 {
		shot.Spawn = spawned[0]
	}
	p.shots = append(p.shots, shot)
	if shot.Spawn != guidname.EntityField && origin != nil && direction != nil {
		p.showOthers(shot, state, *origin, *direction, bound, cone)
		if bound != 0 && !shot.Server && !shot.Local {
			p.bindOwner(shot, state, frame, *origin, *direction, bound, cone)
		}
	}
	return shot
}

// FiredHitscan is a volley of sync 1 and speed 0 that the VM fired in the command frame. The owner's client makes an entity of the
// definition under a leased id for it and drops it unless the server creates the same id: the shot is
// confirmed as a projectile's is (from the owner's frames, else after the unreported frames) and deleted HitscanSeconds after the
// create; the other clients get the server entity and shot record of Fired. A volley its owner does not predict, or whose
// definition is not leased, is a Local copy that lives HitscanSeconds (Fired).
func (p *Projectiles) FiredHitscan(player Player, state *runtime.State, frame int, definition uint64, origin, direction *Vec, cone float32) *Shot {
	shot := p.Fired(player, state, frame, 1, definition, HitscanSeconds, origin, direction, cone)
	if shot != nil {
		shot.Hitscan = true
	}
	return shot
}

// showOthers gives every other client with the shooter's body a server entity of the projectile's definition (under
// the map until a record starts it) and the shot record in the shooter's ch2 naming it. A Local shot's owner gets the
// same (its client holds its own body's statescript, so no observer check for it).
func (p *Projectiles) showOthers(shot *Shot, state *runtime.State, origin, direction Vec, bound uint32, cone float32) {
	theme, golden := skinOf(shot.Player)
	for _, viewer := range p.viewers(shot.Player) {
		owner := viewer.Slot() == shot.Player.Slot()
		if (owner && !shot.Local) || !viewer.Connected() || (!owner && !viewer.Seen(shot.Body)) {
			continue // Seen is the other bodies a client has; the owner has its own
		}
		if !owner && !p.has(viewer, shot.Body) {
			continue // its client has no statescript of the body, so no volley record of it
		}
		// one entity for each projectile of the shot, all named by the one record
		var ids []uint32
		var creates []*world.EntityUpdate
		copies := max(1, shot.Count)
		if bound != 0 {
			copies--
		}
		for range copies {
			entity := uint32(SeenFirst + p.nextSeen%SeenSpan)
			p.nextSeen++
			ids = append(ids, entity)
			shot.SeenIDs = append(shot.SeenIDs, [2]uint32{uint32(viewer.Slot()), entity})
			create := world.NewEntityUpdate(entity)
			create.Op, create.Build = world.OpCreate, ConfirmRecord(shot.Definition, theme, golden)
			creates = append(creates, create)
		}
		if bound != 0 { // the made entity is the drawn shot: the set creates it, and it outlives the shot (BoundIDs)
			ids = append(ids, bound)
			shot.BoundIDs = append(shot.BoundIDs, [2]uint32{uint32(viewer.Slot()), bound})
		}
		volleys := 0
		if v, ok := state.H.(*nodes.WeaponVolley); ok {
			volleys = v.Volleys & 0xFF
		}
		record := ShotRecord{
			Frame: shot.Frame, Instance: shot.Instance, State: shot.State, Activation: state.Counter, Origin: origin,
			Direction: direction, IDs: ids, Volleys: volleys, Cone: cone,
		}
		events := world.NewEntityUpdate(shot.Body)
		events.Ch2 = ShotEvents([]ShotRecord{record})
		out := to(viewer, shot.Player)
		out.Queue(creates...)
		p.held = append(p.held, heldRecord{viewer: out, update: events, tick: p.tick})
	}
}

// FiredAs is a shot whose projectile entity is the server's made entity of the volley (entity, shown to the clients by the
// made set): every client that would get the volley's shot record (ShotSeen's: the owner too when the volley is not predicted)
// gets it naming that entity, so the client flies, sticks and draws that entity as the shot's projectile. Symmetra's Sentry
// Turret 0x2658 is a projectile definition (STUProjectileVisualComponent, model 0D0:C02) whose volley 0x157E n30 has
// lifetime 0 and prediction 0: sent as a plain create after its stick with a record that named no entity, the client held it
// (health 30, graphs 33/157F/1590/2206, its ally marker on the wall) but drew no model on the floor or the wall (sk7 run
// 20261101-160119, Practice Range; user 2026-11-01 "Sym turrets still don't have a model on the actual wall or floor").
// HYPOTHESIS (gap-projectile-confirmation): the stock server's send of this volley is not in the client; that a projectile
// visual draws only through the projectile system's records is what the live run showed, not read code.
func (p *Projectiles) FiredAs(player Player, state *runtime.State, frame int, definition uint64, boundSeconds float64, origin,
	direction Vec, entity uint32, cone float32) *Shot {
	return p.FiredAsEach(player, state, frame, definition, boundSeconds, origin, direction, []uint32{entity}, cone)[0]
}

// FiredAsEach is FiredAs for a shot of several projectiles: one record names every entity (showOthers' form, the client takes each id as
// one projectile of the volley), and each entity is a shot of its own, since each flies to its own stick.
func (p *Projectiles) FiredAsEach(player Player, state *runtime.State, frame int, definition uint64, boundSeconds float64, origin,
	direction Vec, entities []uint32, cone float32) []*Shot {
	body, script := shooterOf(player)
	shots := make([]*Shot, len(entities))
	for i := range entities {
		shots[i] = &Shot{
			Local: true, Kept: true, Player: player, Body: body, Script: script, Definition: definition, Frame: frame, Count: 1,
			Instance: state.Inst.ID, State: state.Index, Where: player.Feet(),
			Bound: boundFrames(boundSeconds), SeenReports: script.ReportCount(),
		}
	}
	ownerToo := p.NoOwnerCopy(state)
	volleys := 0
	if v, ok := state.H.(*nodes.WeaponVolley); ok {
		volleys = v.Volleys & 0xFF
	}
	for _, viewer := range p.viewers(player) {
		owner := viewer.Slot() == player.Slot()
		if (owner && !ownerToo) || !viewer.Connected() || (!owner && !viewer.Seen(body)) {
			continue
		}
		if !owner && !p.has(viewer, body) {
			continue // its client has no statescript of the body, so no volley record of it
		}
		for i, entity := range entities {
			shots[i].SeenIDs = append(shots[i].SeenIDs, [2]uint32{uint32(viewer.Slot()), entity})
		}
		record := ShotRecord{
			Frame: frame, Instance: state.Inst.ID, State: state.Index, Activation: state.Counter, Origin: origin,
			Direction: direction, IDs: entities, Volleys: volleys, Cone: cone,
		}
		events := world.NewEntityUpdate(body)
		events.Ch2 = ShotEvents([]ShotRecord{record})
		p.held = append(p.held, heldRecord{viewer: to(viewer, player), update: events, tick: p.tick})
	}
	p.shots = append(p.shots, shots...)
	return shots
}

// Split gives each projectile of a shot a shot of its own, the k-th with the k-th entity each viewer was given: each ends where it lands,
// as FiredAsEach's do. As one, the end of the first took all of them away at the place it hit (the Eradicator's three, 0x0D9E n14, live
// 2026-12-29). The copies a player's own client predicted stay with the first (Watched). A shot nobody else was given is given back alone.
func (p *Projectiles) Split(shot *Shot) []*Shot {
	if shot == nil {
		return nil
	}
	predicted := !shot.Server && !shot.Local
	if shot.Count <= 1 || len(shot.BoundIDs) > 0 || predicted && len(shot.SeenIDs) == 0 {
		return []*Shot{shot}
	}
	parts := make([]*Shot, shot.Count)
	for k := range parts {
		part := *shot
		part.Count, part.SeenIDs, part.Watched = 1, nil, predicted && k > 0
		parts[k] = &part
	}
	if predicted {
		parts[0].Count = shot.Count
	}
	given := map[uint32]int{}
	for _, id := range shot.SeenIDs {
		part := parts[given[id[0]]%len(parts)]
		part.SeenIDs = append(part.SeenIDs, id)
		given[id[0]]++
	}
	p.shots = append(slices.DeleteFunc(p.shots, func(s *Shot) bool { return s == shot }), parts...)
	return parts
}

// NoOwnerCopy says the owner's client makes no copy of the volley's projectile: its prediction byte is off.
func (p *Projectiles) NoOwnerCopy(state *runtime.State) bool {
	return !data.Truthy(state.Node.Field(p.t.LocalPrediction))
}

// bindOwner names the shot's made entity in a shot record to the shooter's own client, whose predicted copies are not this entity.
// CODE: a component 50 is inert until a record names its entity. lists every component whose +0x76 is 0 at +0x640;
// finds the record whose id list (+0x60) holds such an id, takes the owner from the record's +0x98 (the id of the
// entity block the record came in) and the volley state from +0x90, and calls, which fills
// +0x18/+0x1C and sets +0x76. Unnamed, the owner reads zero, so flow 0x6B's
// provider takes the viewer for a stranger, and the update leaves the entity where it was created. A
// predicted owner's client binds from the record without shooting again: skips its shot on the set prediction byte.
func (p *Projectiles) bindOwner(shot *Shot, state *runtime.State, frame int, origin, direction Vec, entity uint32, cone float32) {
	player := shot.Player
	if !player.Connected() {
		return
	}
	volleys := 0
	if v, ok := state.H.(*nodes.WeaponVolley); ok {
		volleys = v.Volleys & 0xFF
	}
	shot.BoundIDs = append(shot.BoundIDs, [2]uint32{uint32(player.Slot()), entity})
	record := ShotRecord{
		Frame: frame, Instance: state.Inst.ID, State: state.Index, Activation: state.Counter, Origin: origin,
		Direction: direction, IDs: []uint32{entity}, Volleys: volleys, Cone: cone,
	}
	events := world.NewEntityUpdate(shot.Body)
	events.Ch2 = ShotEvents([]ShotRecord{record})
	held := heldRecord{viewer: owner(player), update: events, tick: p.tick}
	if shot.ownerLease != 0 {
		held.confirm = shot
	}
	p.held = append(p.held, held)
}

// ShotsOnly is a volley's sync that sends the shots but no projectile entity: rapid-fire cannons, shotguns
// and the like (a volley with no projectile lifetime, or more than 7 projectiles a shot).
const ShotsOnly = 2

// None is a volley's sync that sends nothing: a burst of 2 or more shots at 5.5 a second or more (a shuriken fan).
// Its client shoots local projectiles that never test bodies (Shot.Local).
const None = 3

// ShotSeen gives every other client with the shooter's body the shot record of one shot of a ShotsOnly volley, in the
// shooter's ch2 and with no projectile entity. Without it nothing told the other clients of the shot: a rifle volley
// (sync NONE) is shot by them from the body's own statescript frame, but a ShotsOnly one needs its record, or its
// tracers and muzzle effects do not play for them (a cannon fired invisibly). Nothing is leased or kept: the shots
// do their damage on the server (package combat). Unverified: that the client plays a shot from a record with no ids.
// The owner gets it too when its client does not run the volley: the client's volley update runs a volley on the
// owner's client only for sync 3 or a set prediction byte (+288, m_localPrediction; census.Classify), so an unpredicted ShotsOnly
// volley (Symmetra's Sentry Turret 0x157E n30: lifetime 0, prediction 0) is drawn for its owner from the record alone.
func (p *Projectiles) ShotSeen(player Player, state *runtime.State, frame int, origin, direction Vec, cone float32) {
	ownerToo := !data.Truthy(state.Node.Field(p.t.LocalPrediction))
	body, _ := shooterOf(player)
	for _, viewer := range p.viewers(player) {
		owner := viewer.Slot() == player.Slot()
		if (owner && !ownerToo) || !viewer.Connected() || (!owner && !viewer.Seen(body)) {
			continue
		}
		if !owner && !p.has(viewer, body) {
			continue // its client has no statescript of the body, so no volley record of it
		}
		volleys := 0
		if v, ok := state.H.(*nodes.WeaponVolley); ok {
			volleys = v.Volleys & 0xFF
		}
		record := ShotRecord{
			Frame: frame, Instance: state.Inst.ID, State: state.Index, Activation: state.Counter, Origin: origin,
			Direction: direction, Volleys: volleys, Cone: cone,
		}
		events := world.NewEntityUpdate(body)
		events.Ch2 = ShotEvents([]ShotRecord{record})
		to(viewer, player).Queue(events)
	}
}

// heldRecord is a shot record for a viewer, held until the frame of the shooter's statescript that fired the shot went.
type heldRecord struct {
	viewer Player
	update *world.EntityUpdate
	tick   int
	// confirm waits for the made create to confirm the owner's predicted entity.
	confirm *Shot
}

// Release queues the shot records held since before this tick, once the tick's frames are queued (the match calls it
// at the end of a tick): a record goes after the shooter's statescript frame of the release (its charge, #5292 for
// Symmetra's orb, is what the client draws the projectile from), the owner's (sent in the tick it fired) and the other
// clients' (observers, sent in the next tick's combat update) alike. Queued with the copy's create it went ahead of that
// frame and a tapped orb was drawn at the last charge (main's TestHerOrbsRecordFollowsTheFrameOfItsCharge; live rounds 7-9).
func (p *Projectiles) Release(tick int) {
	kept := p.held[:0]
	for _, h := range p.held {
		if h.confirm != nil && h.confirm.Ended && !h.confirm.HasCreated {
			continue
		}
		if h.tick >= tick || (h.confirm != nil && (!h.confirm.HasCreated || h.confirm.CreatedTick >= tick)) {
			kept = append(kept, h)
			continue
		}
		if h.viewer.Connected() {
			h.viewer.Queue(h.update)
		}
	}
	clear(p.held[len(kept):])
	p.held = kept
}

// HoldsOwnerCreate waits for the same acknowledgement as a bare projectile confirmation.
func (p *Projectiles) HoldsOwnerCreate(player Player, id uint32) bool {
	if id&0x1FFFFFFF < LeaseFirst {
		return false
	}
	return slices.ContainsFunc(p.shots, func(shot *Shot) bool {
		return shot.ownerLease == id && shot.Player == player && !shot.HasCreated
	})
}

// boundFrames is a bound in seconds in frames; a projectile with no end by time (+Inf: no lifetime) is bound by none.
func boundFrames(seconds float64) int {
	if math.IsInf(seconds, 1) || seconds*1000/FrameMS >= math.MaxInt32 {
		return math.MaxInt32
	}
	return int(math.Ceil(seconds * 1000 / FrameMS))
}
