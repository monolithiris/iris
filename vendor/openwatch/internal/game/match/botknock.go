// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/nodes"
)

// A push on a training bot moves it with a mover of its body, after commit c6a7e5c6
// (match/botknock.go): the bot's body is a hero body with the mover record a player's body has (the Training Bot bodies' own
// STUCharacterMoverComponent), so the map's floor and walls hold it as they hold a player, and the push goes through the same
// receiver, with the knockback scale of the bot's statescript's mods
// 0x1A and the ground deceleration's mod of mover.knockback_time. The bot's AI walk is the server's own (package bots): the
// flight holds it, and gives it back once the body is on the ground slower than bots.rest_speed (FITTED, the hand-over is the
// server's: in the client a bot's body is one mover throughout).

// FlightNumbers are the client-constants table's numbers of a bot's flight.
type FlightNumbers struct {
	// KnockSeconds is how long a push's cut ground friction lasts (mover.knockback_time); RestSpeed the ground speed under which
	// a flight past it ends (bots.rest_speed).
	KnockSeconds, RestSpeed float64
	// Gravity is the world's gravity, m/s^2; a made
	// entity that falls (entities.Faller) falls by its share of it.
	Gravity float64
}

// ReadFlightNumbers reads them from the client-constants table.
func ReadFlightNumbers(t *clientconst.Table) FlightNumbers {
	return FlightNumbers{KnockSeconds: t.Seconds("mover.knockback_time"), RestSpeed: t.Number("bots.rest_speed"),
		Gravity: t.Number("mover.world_gravity")}
}

// botFlight is a training bot a push moves: a mover of the bot's body on the map's collision, stepped without input.
type botFlight struct {
	mv     *mover.Mover
	frame  int // the command frame the mover has run last
	pushed int // the frame of the last push it took
	// carried is the tick a state's MoveTo last put the body (moveBot): while a MoveTo carries it, the client's MoveTo modifier
	// sets the body's place each frame in place of the mover's own step, so no gravity or ground
	// snap pulls it off the MoveTo's line (a Halt! orb lifts a bot under it toward the orb, 0x0CCE n3).
	carried int
}

// flightLimit is the most frames a flight lasts: a body that never comes to rest (one that falls off the map's floor) is put
// down, a guard of the server's, not a rule of the game.
const flightLimit = 62 * 20

// BotMover implements combat.BotFlier: the mover a push on the bot acts on, made the first time a push meets the bot standing
// (its walk's velocity kept: the receiver adds the push to the body's velocity); nil for a dead bot, one an Attach holds or one
// whose body has no mover.
func (a arena) BotMover(b *bots.Bot) *mover.Mover { return a.m.botMover(b) }

// BotKnockScale implements combat.BotKnockScaler.
func (a arena) BotKnockScale(b *bots.Bot) float64 {
	knock, _ := a.m.botScales(b)
	return knock
}

func (m *Match) botMover(b *bots.Bot) *mover.Mover {
	if b.Dead {
		return nil
	}
	if g := m.guns[b]; g != nil && !g.failed && g.script != nil {
		if _, _, _, _, held := m.attachment(g.script.Comp); held {
			return nil
		}
	}
	f := m.botFlights[b]
	if f == nil {
		data, ok := m.deps.Movers.Find(b.Body, m.deps.Log)
		if !ok {
			return nil
		}
		category := collision.Mover
		if !m.maps.FreeForAll && (b.Team == 0 || b.Team == 1) {
			category = [2]int{collision.Team0, collision.Team1}[b.Team]
		}
		f = &botFlight{mv: m.deps.Movers.New(b.Position, int(math.RoundToEven(b.Yaw)), m.collisionWorld(), data, category)}
		f.mv.SetObjects(m.objectsFunc()) // the map's objects its moves can meet, asked as a hero's are
		f.mv.SetPriority(m.botPriority[b])
		f.step(m) // it finds its ground before the push
		f.mv.Velocity = b.Velocity
		if m.botFlights == nil {
			m.botFlights = map[*bots.Bot]*botFlight{}
		}
		m.botFlights[b] = f
	}
	f.pushed = f.frame + 1 // the push acts on the next frame the mover runs (mover.KnockFrom)
	return f.mv
}

// step runs the flight's mover one command frame with no input, then gives it the movement mods the bot's statescript has on,
// as a player's body is given its own after its frame (TakeCommands).
func (f *botFlight) step(m *Match) {
	f.frame++
	f.mv.Step(commands.Command{Frame: uint32(f.frame), Yaw: f.mv.Yaw, Subframe: commands.NoSubframe}, retailQuanta/1e6, m.tick)
}

// track gives the mover what the bot's statescript has on after the frame ran, and says whether a state's velocity entries
// are on (a pull the bot is still under).
func (f *botFlight) track(m *Match, b *bots.Bot) bool {
	mods := map[mover.ModKey]mover.ModSpec{}
	var pushes []mover.StatePush
	if g := m.guns[b]; g != nil && !g.failed && g.script != nil {
		mods, pushes = statescriptMovement(g.script.Comp, f.mv)
	}
	f.mv.TrackMods(mods, f.frame)
	f.mv.TrackStatePushes(pushes, f.frame)
	return len(pushes) > 0
}

// botScales are a training bot's knockback scale (STUConfigVarGetEntityKnockbackScalar,: its mover's mods scalar 0x1A) and speed
// scale (STUConfigVarGetEntityVisualMovementSpeedScalar,: its mover's +0x4D8, written by the mover's step): its flight's mover's
// while a push carries it, else what its statescript's movement mods give (1 with none), as the push itself scales.
func (m *Match) botScales(b *bots.Bot) (knock, speed float64) {
	if f := m.botFlights[b]; f != nil {
		return f.mv.KnockScale(), f.mv.SpeedScale()
	}
	if g := m.guns[b]; g != nil && !g.failed && g.script != nil {
		mods, _ := statescriptMovement(g.script.Comp, nil)
		return mover.KnockScaleOf(mods), mover.SpeedScaleOf(mods)
	}
	return 1, 1
}

// botWalkScale is the share of its run speed a training bot's statuses leave its walk: slowed, none when frozen.
func (m *Match) botWalkScale(b *bots.Bot) float64 {
	if g := m.guns[b]; g != nil && !g.failed && g.script != nil {
		mods, _ := statescriptMovement(g.script.Comp, nil)
		return mover.WalkScaleOf(mods)
	}
	return 1
}

// botGravityScale is a training bot's gravity scale (STUConfigVarGetGravity,: its mover's +0x4A0): its flight's
// mover's while a push carries it, else its body's mover record's (Deps.gravityOf). HYPOTHESIS: a standing bot's movement mods
// on the gravity slot are not applied (the server moves no standing bot).
func (m *Match) botGravityScale(b *bots.Bot) float64 {
	if f := m.botFlights[b]; f != nil {
		return f.mv.GravityScale()
	}
	return m.deps.gravityOf(b.Body)
}

// botMovement is a training bot's movement state for its statescript (nodes.MovementWorld: TrackMovement, a movement
// action's velocity): its flight's mover's while a push carries it, else a body on the ground at its walk's velocity (flags 0).
// In the client a bot's body is one mover throughout, so every bot has a movement state (the movement action hangs
// its entries on it).
func (m *Match) botMovement(b *bots.Bot) *nodes.Movement {
	if b.Dead {
		return nil
	}
	if f := m.botFlights[b]; f != nil {
		return bodyMovement(f.mv)
	}
	return &nodes.Movement{Velocity: b.Velocity}
}

// botWall is a training bot's wall test (STUStatescriptStateTrackSlamming: a thrown body's n43) while a push carries it: its flight's mover's
// progress toward a wall, as a player's body asks its own (bodyWall); nil standing (the client's bot is a mover throughout:
// standing, the test meets the same walls, but nothing asks it of a bot at rest).
func (m *Match) botWall(b *bots.Bot) func(mover.WallTrial) (float64, bool) {
	if f := m.botFlights[b]; f != nil && !b.Dead {
		return m.bodyWall(f.mv)
	}
	return nil
}

// hangBotPushes gives the velocity entries a bot's script hung this frame to its flight's mover (made now for a standing bot,
// botMover), each acting on the mover's next frame alone, as hangPushes gives a player's body its own. A bot no mover holds
// (dead, attached, no mover record) drops them.
func (m *Match) hangBotPushes(g *botGun) {
	entries := g.pushes
	g.pushes = nil
	if len(entries) == 0 {
		return
	}
	mv := m.botMover(g.bot)
	if mv == nil {
		return
	}
	frame := m.botFlights[g.bot].frame
	for _, e := range entries {
		e.Start, e.End, e.ID[2] = frame+1, frame+2, frame+1
		if !mv.HangVelocity(e) {
			m.logf("the bot %08X's movement action at flight frame %d came too late for its mover, dropped", g.bot.Entity, frame)
		}
	}
}

// botPullStatus and botPullLeft are a training bot's side of a held MoveTo (driver.Command.HeldStatus, HeldLeft): its flight's
// mover flies the flight as a player's mover does (mover/pull.go), since in the client a bot's body is one mover throughout. Flown
// by the script's rays instead (BodyWorld.MoveToward), a hooked bot stopped at any curb 0.35 m or higher, short of the hooker,
// where a player's capsule slides over it.
func (m *Match) botPullStatus(b *bots.Bot) func([3]int) int {
	return func(key [3]int) int {
		if f := m.botFlights[b]; f != nil {
			return f.mv.PullStatus(key)
		}
		return 0
	}
}

func (m *Match) botPullLeft(b *bots.Bot) func([3]int) (int, bool) {
	return func(key [3]int) (int, bool) {
		if f := m.botFlights[b]; f != nil {
			return f.mv.PullFramesLeft(key)
		}
		return 0, false
	}
}

// holdBotPull gives the held flight the bot's script has on to its flight's mover (made now for a standing bot, which keeps it
// in flight while the pull holds it), or lets the flight's mover drop it, for the mover's next frame (trackControllers).
func (m *Match) holdBotPull(b *bots.Bot, script *driver.BodyScript) {
	cfg, key := script.Held()
	if cfg == nil {
		if f := m.botFlights[b]; f != nil {
			f.mv.SetPull(nil, key)
		}
		return
	}
	if mv := m.botMover(b); mv != nil {
		mv.SetPull(cfg, key)
	}
}

// botPushed reports whether the movement states of a bot's statescript that are on give its body velocity entries (a vortex's
// pull, a status's push): the mover moves it by them as it moves a player, so the bot is carried as a push carries it.
func (m *Match) botPushed(b *bots.Bot) bool {
	g := m.guns[b]
	if b.Dead || g == nil || g.failed || g.script == nil {
		return false
	}
	_, pushes := statescriptMovement(g.script.Comp, nil)
	return len(pushes) > 0
}

// beginPulls puts the bots under a state's velocity entries in flight, which moves them by their mover as a push does.
func (m *Match) beginPulls() {
	for _, b := range m.bots {
		if _, flying := m.botFlights[b]; !flying && (m.botPushed(b) || m.botOverlapped(b) || m.botOnMadePiece(b)) {
			m.botMover(b)
		}
	}
}

// stepFlights moves the bots a push carries one tick and gives the walk back to those that came to rest: on the ground, slower
// than the rest speed, the push's cut friction over.
func (m *Match) stepFlights(tick int) {
	m.beginPulls()
	if len(m.botFlights) == 0 {
		return
	}
	settle := int(math.Ceil(m.deps.Flights.KnockSeconds / (retailQuanta / 1e6)))
	for b, f := range m.botFlights {
		if b.Dead {
			delete(m.botFlights, b)
			continue
		}
		f.mv.Use(nil, m.collisionWorld())
		f.mv.SetObstacles(m.botObstacles(b)) // the players' bodies its solve meets (botbodies.go)
		if f.carried != 0 && tick-f.carried <= 1 {
			f.frame++ // the MoveTo moved the body this frame (botFlight.carried): the mover does not step
			f.pushed = f.frame
			// The frames of the carry are not the mover's to run: without this its next step fills them on the last command, so a
			// bot a Chain Hook pulled up fell the carry's whole time of gravity in one tick (0.6-0.9 m, user report 2026-11-21).
			f.mv.Unstepped()
		} else {
			f.step(m)
		}
		if f.track(m, b) || m.botOverlapped(b) || m.botOnMadePiece(b) {
			f.pushed = f.frame // under a pull, or still in a body's way, it does not come to rest
		}
		mv := f.mv
		b.Place(mv.Position, mv.Velocity, uint32(mv.Flags()), tick)
		still := !mv.Airborne() && math.Hypot(mv.Velocity[0], mv.Velocity[2]) < m.deps.Flights.RestSpeed
		if (still && f.frame-f.pushed >= settle && !mv.KnockPending()) || f.frame-f.pushed > flightLimit {
			delete(m.botFlights, b)
			b.Landed(tick)
		}
	}
}

// moveBot puts a bot where a state of its statescript moved its body (BodyWorld.TakeMove: a MoveTo without a held flight, a
// TeleportTo), as a player's body's mover is relocated there (movement.go): on its flight's mover, so the map's floor and
// walls take it from there and the walk is given back once it comes to rest.
func (m *Match) moveBot(b *bots.Bot, at [3]float64, tick int) {
	mv := m.botMover(b)
	if mv == nil {
		return
	}
	mv.Relocate(at)
	if f := m.botFlights[b]; f != nil {
		f.carried = tick
	}
	b.Place(mv.Position, mv.Velocity, uint32(mv.Flags()), tick)
}

// landFlight ends a bot's flight where it is (an Attach took it).
func (m *Match) landFlight(b *bots.Bot, tick int) {
	if _, flying := m.botFlights[b]; flying {
		delete(m.botFlights, b)
		b.Landed(tick)
	}
}
