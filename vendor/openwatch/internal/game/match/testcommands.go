// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"
	"fmt"
	"math"

	"openwatch/internal/catalog"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/query"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
)

// The commands a local admin tests with (server.Tester): the ultimate's charge, the time left of the phase and the hero
// bots (herobot.go).

var (
	_ server.Tester     = (*Match)(nil)
	_ server.SelfKiller = (*Match)(nil)
	_ server.Teleporter = (*Match)(nil)
	_ server.Facer      = (*Match)(nil)
	_ server.BotKiller  = (*Match)(nil)
	_ server.BotPresser = (*Match)(nil)
)

// errNoAllyBot: the player has spawned no living hero bot of their own team.
var errNoAllyBot = errors.New("match: no living ally hero bot of the player")

// errNoEnemyBot: the player has spawned no living hero bot of the other team.
var errNoEnemyBot = errors.New("match: no living enemy hero bot of the player")

// errKillRefused: every body of the player refused the kill (a StateInvincible held each).
var errKillRefused = errors.New("match: every body refused the kill")

// KillSelf implements server.SelfKiller: the player's hero dies as in a kill volume (combat.KillByCommand with no killer:
// every body the player has, each as its holds say; god mode does not spare it). A dead or bodiless player is refused.
func (m *Match) KillSelf(sp server.Player) error {
	p := m.playerOf(sp)
	switch {
	case p == nil || p.gone || p.bot != nil:
		return gamehost.ErrNotPlaying
	case m.combat.IsDead(p):
		return gamehost.ErrDead
	case !m.combat.KillByCommand(p, nil):
		return errKillRefused
	}
	m.logf("%s killed by a test command", p.Describe())
	return nil
}

// KillWithEnemyBot implements server.BotKiller: a kill between the player's hero and the first living hero bot of the other
// team the player spawned (SpawnBot). playerDies: the bot is the killer and the player the victim; else the player kills the
// bot. Both go through combat.KillByCommand with a killer, the instakill strike of the damage path (combat.damage -> died), so the
// died message names the enemy hero as the killer and the kill notices, elimination and kill feed are sent as for any kill.
func (m *Match) KillWithEnemyBot(sp server.Player, playerDies bool) error {
	p := m.playerOf(sp)
	if p == nil || p.gone || p.bot != nil {
		return gamehost.ErrNotPlaying
	}
	var bot *Player
	for _, b := range m.heroBots() {
		if b.bot.owner == p && b.team != p.team && !b.gone && b.hasBody && !m.combat.IsDead(b) {
			bot = b
			break
		}
	}
	victim, killer := bot, p
	if playerDies {
		victim, killer = p, bot
	}
	switch {
	case bot == nil:
		return errNoEnemyBot
	case m.combat.IsDead(p):
		return gamehost.ErrDead
	case !m.combat.KillByCommand(victim, killer):
		return errKillRefused
	}
	m.logf("%s killed by %s by a test command", victim.Describe(), killer.Describe())
	return nil
}

// PressWithAllyBot implements server.BotPresser: the last living hero bot of the player's team the player spawned holds
// buttons for ticks ticks, facing the player's hero (PressWithBot with WhichAlly).
func (m *Match) PressWithAllyBot(sp server.Player, buttons, ticks int) error {
	_, err := m.PressWithBot(sp, gamehost.BotPress{Which: gamehost.BotWhich{Team: gamehost.WhichAlly}, Buttons: buttons, Ticks: ticks})
	if errors.Is(err, gamehost.ErrNoSuchBot) {
		return errNoAllyBot
	}
	return err
}

// PressWithBot implements server.BotPresser: the living hero bot the player spawned that press.Which picks (every one with
// Which.All) holds the buttons for press.Ticks ticks through the bot's command, as a player's command carries them, so its
// body's statescript takes the press as a player's (heroCommand: the hold goes over what its AI asks; a passive bot has no
// AI, so only the press makes it act). It faces the player's hero (alive or dead: a dead hero keeps its body where it fell),
// its eyes at the middle of the body the hero drives (D.Va's mech), unless press.Keep: then it keeps its facing, turned to
// press.Yaw first when set. The log line says when the map (a wall, the payload) stands between the bot's eyes and the hero:
// its rockets and beams end there, which a live run took for a press that did nothing (2026-11-21, Eichenwalde's payload).
// The Bot returned is the last one pressed.
func (m *Match) PressWithBot(sp server.Player, press gamehost.BotPress) (gamehost.Bot, error) {
	p, bots, err := m.pickedBots(sp, press.Which)
	if err != nil {
		return gamehost.Bot{}, err
	}
	for _, b := range bots {
		hold := botPress{buttons: press.Buttons, until: m.tick + max(1, press.Ticks), at: p, forward: press.Forward, right: press.Right}
		if press.Keep {
			hold.at = nil
			if press.Yaw != nil {
				b.bot.yaw = wrapYaw(int(math.RoundToEven(*press.Yaw * 65536 / 360)))
			}
		}
		b.bot.press = hold
		facing := "at " + p.Describe()
		if hold.at == nil {
			facing = fmt.Sprintf("facing yaw %d", b.bot.yaw)
		} else if !m.pressLineClear(b, p) {
			facing += " (the map stands between them: what it fires ends there)"
		}
		m.logf("%s holds buttons %#x for %d ticks %s by a test command", b.Describe(), press.Buttons, press.Ticks, facing)
		m.record(map[string]any{"t": "botpress", "p": p.name, "k": m.tick, "bot": b.entity, "buttons": press.Buttons, "ticks": press.Ticks, "keep": press.Keep, "yaw": press.Yaw})
	}
	return bots[len(bots)-1].botInfo(), nil
}

// pressLineClear reports whether nothing of the map stands between a pressed bot's eyes and the middle of the body its
// target drives (heroCommand's aim), as a bot's sight is tested (searchWorld.Clear).
func (m *Match) pressLineClear(b, target *Player) bool {
	if !b.hasBody || !target.hasBody || b.mover == nil {
		return true
	}
	tm, _ := target.steered()
	if tm == nil {
		return true
	}
	seen := target.body
	if d := target.driven(); d != nil {
		seen = d.pet.ID
	}
	from, to := b.mover.Position, tm.Position
	return searchWorld{m}.Clear(query.SightRay{
		From:   [3]float64{from[0], from[1] + eyeHeight(b), from[2]},
		To:     [3]float64{to[0], to[1] + eyeHeightOf(tm)/2, to[2]},
		Caster: b.body, Target: seen,
	})
}

// FillBotUltimate implements server.BotPresser: the ultimate charge of the living hero bot the player spawned that which
// picks (every one with which.All) becomes share of its cost, as FillUltimate fills the player's own; the Ultimate returned
// is the last one's.
func (m *Match) FillBotUltimate(sp server.Player, which gamehost.BotWhich, share float64) (gamehost.Ultimate, error) {
	_, bots, err := m.pickedBots(sp, which)
	if err != nil {
		return gamehost.Ultimate{}, err
	}
	var ult gamehost.Ultimate
	for _, b := range bots {
		if ult, err = m.fillUltimateOf(b, share); err != nil {
			return ult, err
		}
	}
	return ult, nil
}

// livingTestBots are the living hero bots the player spawned that which picks for HurtBots and HealBots: the one whose body is
// which.Entity; else every one (which.All is not asked), of the other team with WhichEnemy, of the player's own with WhichAlly;
// the player's own hero alone with WhichSelf.
func (m *Match) livingTestBots(p *Player, which gamehost.BotWhich) []*Player {
	targets := m.heroBots()
	if which.Team == gamehost.WhichSelf {
		targets = []*Player{p} // the matrix's self-heal and death rows
	}
	var out []*Player
	for _, b := range targets {
		switch {
		case which.Team == gamehost.WhichSelf && (!b.hasBody || m.combat.IsDead(b)):
		case which.Team != gamehost.WhichSelf && (b.bot.owner != p || b.gone || !b.hasBody || m.combat.IsDead(b)):
		case which.Entity != 0 && uint32(b.entity) != which.Entity:
		case which.Entity == 0 && which.Team == gamehost.WhichEnemy && b.team == p.team:
		case which.Entity == 0 && which.Team == gamehost.WhichAlly && b.team != p.team:
		default:
			out = append(out, b)
		}
	}
	return out
}

// HealBots implements server.BotPresser: the pools of the living hero bots the player spawned that which picks (livingTestBots)
// go up to share of their maximum total by the heal a health pack gives, as HealPlayer heals the player's own hero
// (combat.HealEntity: no healer credited, the body's healing taken modifiers apply). Pools already at or above the share take
// nothing; a dead bot is not picked. A test tool to keep the allies of a long run alive (bot.hurt only lowers).
// gamehost.ErrNoSuchBot for none.
func (m *Match) HealBots(sp server.Player, which gamehost.BotWhich, share float64) ([]gamehost.Bot, error) {
	if !(share >= 0 && share <= 1) {
		return nil, gamehost.ErrShare
	}
	p := m.playerOf(sp)
	if p == nil || p.gone || p.bot != nil {
		return nil, gamehost.ErrNotPlaying
	}
	var healed []gamehost.Bot
	for _, b := range m.livingTestBots(p, which) {
		target := b.steeredBody() // the driven mech's pools, as HurtBots lowers them
		subject, ok := m.combat.Resolve(target)
		if !ok || subject.Vitals == nil {
			continue
		}
		v := subject.Vitals
		given := 0.0
		if want := share*v.MostTotal() - v.Total(); want > 1e-6 {
			given = m.combat.HealEntity(target, want)
		}
		m.logf("%s was healed %.1f to %.0f of %.0f by a test command", b.Describe(), given, v.Total(), v.MostTotal())
		healed = append(healed, b.botInfo())
	}
	if len(healed) == 0 {
		return nil, gamehost.ErrNoSuchBot
	}
	return healed, nil
}

// HurtBots implements server.BotPresser: the pools of the living hero bots the player spawned that which picks (the one whose
// body is which.Entity; else every one, of the other team with WhichEnemy, of the player's own with WhichAlly) go down to share
// of their maximum total, as a hit takes them, with no attacker (combat.LowerTo): the hurt allies a heal census measures.
// gamehost.ErrNoSuchBot for none.
func (m *Match) HurtBots(sp server.Player, which gamehost.BotWhich, share float64) ([]gamehost.Bot, error) {
	if !(share >= 0 && share <= 1) {
		return nil, gamehost.ErrShare
	}
	p := m.playerOf(sp)
	if p == nil || p.gone || p.bot != nil {
		return nil, gamehost.ErrNotPlaying
	}
	var hurt []gamehost.Bot
	for _, b := range m.livingTestBots(p, which) {
		switch {
		case share == 0:
			// nothing left is a death, as a hit's (combat.KillByCommand: the body's own holds as a hit's): pools at zero on a living body
			// would leave a teammate Resurrect cannot take and a heal brings back. A teammate of the player dies by a hero bot
			// of the other team the player spawned, when there is one: with no killer the death is the victim's own
			// (killOutright), and Huge Rez (0x00CA n52, 0x0BA4 n25's 12060) never counts the Resurrect of a self-inflicted one.
			var killer *Player
			if b.team == p.team && which.Team != gamehost.WhichSelf {
				killer = m.enemyBotOf(p, b)
			}
			if killer != nil {
				if !m.combat.KillByCommand(b, killer) {
					continue
				}
				m.logf("%s was killed by %s by a test command", b.Describe(), killer.Describe())
			} else {
				if !m.combat.KillByCommand(b, nil) {
					continue
				}
				m.logf("%s was killed by a test command", b.Describe())
			}
			hurt = append(hurt, b.botInfo())
		default:
			taken := m.combat.LowerTo(b.steeredBody(), share) // the controls may drive a pet (D.Va's mech): its pools are the ones a hit takes // the pools are kept by the body (Combat.vitals)
			m.logf("%s lost %.1f to %.0f%% of its pools by a test command", b.Describe(), taken, share*100)
			hurt = append(hurt, b.botInfo())
		}
	}
	if len(hurt) == 0 {
		return nil, gamehost.ErrNoSuchBot
	}
	return hurt, nil
}

// enemyBotOf is a living hero bot the player spawned on the other team from b, nil for none.
func (m *Match) enemyBotOf(p, b *Player) *Player {
	for _, k := range m.heroBots() {
		if k.bot.owner == p && !k.gone && k.hasBody && !m.combat.IsDead(k) && k.team != b.team {
			return k
		}
	}
	return nil
}

// TeleportBots implements server.BotPresser: the living hero bots the player spawned that which picks (the last one, or all of the
// team or both with which.All) are put at position, at rest, as Teleport puts the player's own hero; a following bot walks from
// there. A test tool: it moves bodies only.
func (m *Match) TeleportBots(sp server.Player, which gamehost.BotWhich, position [3]float64) ([]gamehost.Bot, error) {
	p, bots, err := m.pickedBots(sp, which)
	if err != nil {
		return nil, err
	}
	var moved []gamehost.Bot
	for _, b := range bots {
		if !m.teleportOther(b.body, expr.Vec3{X: position[0], Y: position[1], Z: position[2]}) {
			continue
		}
		b.bot.drive = nil // its way was found from where it stood
		at := b.mover.Position
		m.logf("%s was put at (%.3f, %.3f, %.3f) by %s's test command", b.Describe(), at[0], at[1], at[2], p.name)
		moved = append(moved, b.botInfo())
	}
	if len(moved) == 0 {
		return nil, gamehost.ErrNoSuchBot
	}
	m.record(map[string]any{"t": "botteleport", "p": p.name, "at": position, "bots": len(moved)})
	return moved, nil
}

// testBot is the player and the living hero bot of theirs that which picks: the one whose body is which.Entity, else the
// last spawned (of the other team with WhichEnemy, of the player's own with WhichAlly). gamehost.ErrNoSuchBot for none.
func (m *Match) testBot(sp server.Player, which gamehost.BotWhich) (*Player, *Player, error) {
	which.All = false
	p, bots, err := m.pickedBots(sp, which)
	if err != nil {
		return p, nil, err
	}
	return p, bots[0], nil
}

// pickedBots is testBot for every bot which picks with which.All (in the order they were spawned), else the one testBot picks.
func (m *Match) pickedBots(sp server.Player, which gamehost.BotWhich) (*Player, []*Player, error) {
	p := m.playerOf(sp)
	if p == nil || p.gone || p.bot != nil {
		return nil, nil, gamehost.ErrNotPlaying
	}
	var found []*Player
	for _, b := range m.heroBots() {
		switch {
		case b.bot.owner != p || b.gone || !b.hasBody || m.combat.IsDead(b):
		case which.Entity != 0 && uint32(b.entity) != which.Entity:
		case which.Entity == 0 && which.Team == gamehost.WhichEnemy && b.team == p.team:
		case which.Entity == 0 && which.Team == gamehost.WhichAlly && b.team != p.team:
		default:
			found = append(found, b) // the match's order, which is the order they were spawned in
		}
	}
	if len(found) == 0 {
		return p, nil, gamehost.ErrNoSuchBot
	}
	if !which.All || which.Entity != 0 {
		found = found[len(found)-1:]
	}
	return p, found, nil
}

// Teleport implements server.Teleporter: the player's living body is put at position by the path a statescript's
// TeleportTo of another entity takes (teleportOther: its mover is relocated, at rest). The owner's client predicts its own
// body and is told of a move only by a record of it (correction.Correcting), so a teleport is a server-forced move: the
// body's break counter (+12) is raised (mover.Discontinue, as a TeleportTo of the body itself does) and the owner gets its
// body's records until one of a frame after the teleport went (correctionPlayer.ServerMoves). The client compares its
// predicted state of the record's frame with the record; different, it checks +12
// : equal, it puts the body in the server's state and replays its later commands; different,
// it takes the server's state with no replay, so the body stays where the teleport put it.
func (m *Match) Teleport(sp server.Player, position [3]float64) error {
	p := m.playerOf(sp)
	switch {
	case p == nil || p.gone || p.bot != nil || !p.hasBody || p.mover == nil:
		return gamehost.ErrNotPlaying
	case m.combat.IsDead(p):
		return gamehost.ErrDead
	}
	at := p.mover.Position
	if d := p.driven(); d != nil {
		// the controls drive a pet (D.Va's mech): the body the client predicts is the pet's, so the pet goes there; the parked
		// body follows it by its own graph's Attach. Moving the parked body alone left the mech where it stood.
		d.mover.Relocate(position)
		d.mover.Discontinue()
		p.teleported, p.teleportedAt = true, int(p.queue.LastFrame())
		p.inputPosed = true
		at = d.mover.Position
	} else {
		if !m.teleportOther(p.body, expr.Vec3{X: position[0], Y: position[1], Z: position[2]}) {
			return gamehost.ErrNotPlaying
		}
		at = p.mover.Position
	}
	eventlog.TestTeleport(p.teleportedAt)
	p.stallSteps = 0 // a teleport is a move: the still time before a stall hop starts again (stallJump)
	m.logf("%s was put at (%.3f, %.3f, %.3f) by a test command%s", p.Describe(), at[0], at[1], at[2], m.roofUnder(at))
	m.record(map[string]any{"t": "teleport", "p": p.name, "k": m.tick, "at": position})
	return nil
}

// roofHeadroom is how far over a teleport's feet the ground probe starts (roofUnder): a hero's height, so a slab the body is put
// into is met too.
const roofHeadroom = 2.0

// roofUnder is the note a teleport's log line takes when the first ground under the feet is clip geometry (a face only the
// characters meet, killvolumes.go clipOnly): the maps' invisible roofs. Eichenwalde has one over the whole playable area
// (player clip, mask 0x1a, a slab from y 32 to 33 and a slope 31.98..32.78 over the street at x 14, z -72 whose top there is
// y 32.505), so a teleport above it stands the hero on the roof, as the client's own body does, and nothing falls through it.
// "" for any other ground, or none.
func (m *Match) roofUnder(feet [3]float64) string {
	w := m.collisionWorld()
	if w == nil {
		return ""
	}
	g, ok := w.Ground(feet[0], feet[2], feet[1]+roofHeadroom, feet[1]-100, collision.Mover)
	if !ok || g.Mask == 0 || g.Mask&^m.clipOnly() != 0 {
		return ""
	}
	return fmt.Sprintf(", over the map's invisible roof (clip, mask 0x%x) at y %.3f: the body stands on it", g.Mask, g.Y)
}

// faceWatch is how many of the owner's commands after a facing test command the match reads for the facing (watchFacing).
const faceWatch = 120

// faceSlack is how near (units of 1/65536 turn, about 1 degree) a command's angles must come to the sent facing to be the
// client's taking of it.
const faceSlack = 182

// Face implements server.Facer: the view of the player's living hero turns to the aim by the message 25009 a placed body's
// view is turned by (viewLook: the body's rotation by the yaw, then the pitch about its right), and the mover takes the angles
// at once (its next command's own replace them). The client keeps its view itself (component 59) and its commands carry it,
// so the match reads the owner's next commands and logs whether they came to the facing (watchFacing).
func (m *Match) Face(sp server.Player, aim gamehost.FaceAim) (gamehost.Facing, error) {
	p := m.playerOf(sp)
	switch {
	case p == nil || p.gone || p.bot != nil || !p.hasBody || p.mover == nil:
		return gamehost.Facing{}, gamehost.ErrNotPlaying
	case m.combat.IsDead(p):
		return gamehost.Facing{}, gamehost.ErrDead
	}
	yaw, pitch := aim.Yaw, aim.Pitch
	if aim.At != nil {
		eye := p.mover.Position
		dx, dy, dz := aim.At[0]-eye[0], aim.At[1]-(eye[1]+p.mover.EyeHeight()), aim.At[2]-eye[2]
		if dx*dx+dy*dy+dz*dz < 1e-6 {
			return gamehost.Facing{}, gamehost.ErrFacing
		}
		yaw, pitch = math.Atan2(dx, dz)*180/math.Pi, math.Atan2(dy, math.Hypot(dx, dz))*180/math.Pi
	}
	if math.IsNaN(yaw) || math.IsInf(yaw, 0) || math.IsNaN(pitch) || math.IsInf(pitch, 0) {
		return gamehost.Facing{}, gamehost.ErrFacing
	}
	pitch = max(-89, min(89, pitch))
	yawUnits := wrapYaw(int(math.RoundToEven(yaw * 65536 / 360)))
	pitchUnits := int(math.RoundToEven(-pitch * 65536 / 360)) // the command's pitch is positive down
	p.QueueReliable(messages.ViewTurnID, viewLook(p.body, yawUnits, pitchUnits))
	p.mover.Yaw, p.mover.Pitch = yawUnits, pitchUnits
	p.faceWant, p.faceLeft = [2]int{yawUnits, pitchUnits}, faceWatch
	out := gamehost.Facing{Hero: p.hero.Name, Entity: p.body, Yaw: float64(yawUnits) * 360 / 65536, Pitch: -float64(pitchUnits) * 360 / 65536,
		YawUnits: yawUnits, PitchUnits: pitchUnits}
	m.logf("%s's view was turned to yaw %.2f pitch %.2f (units %d, %d) by a test command", p.Describe(), out.Yaw, out.Pitch, yawUnits, pitchUnits)
	m.record(map[string]any{"t": "face", "p": p.name, "yaw": out.Yaw, "pitch": out.Pitch})
	return out, nil
}

// watchFacing reads one of the owner's commands after a facing test command (Face): the first whose angles come within
// faceSlack of the facing is logged as the client's taking of it; none in faceWatch commands is logged as kept.
func (m *Match) watchFacing(p *Player, c commands.Command) {
	if p.faceLeft <= 0 {
		return
	}
	p.faceLeft--
	dyaw := wrapYaw(c.Yaw - p.faceWant[0])
	if max(dyaw, -dyaw) <= faceSlack && max(c.Pitch-p.faceWant[1], p.faceWant[1]-c.Pitch) <= faceSlack {
		m.logf("%s's client took the facing: command frame %d looks yaw %d pitch %d (sent %d, %d)", p.Describe(), c.Frame, c.Yaw, c.Pitch,
			p.faceWant[0], p.faceWant[1])
		p.faceLeft = 0
		return
	}
	if p.faceLeft == 0 {
		m.logf("%s's client kept its own facing: %d commands after the turn the last looks yaw %d pitch %d (sent %d, %d)", p.Describe(),
			faceWatch, c.Yaw, c.Pitch, p.faceWant[0], p.faceWant[1])
	}
}

// FillUltimate implements server.Tester: it sets the charge of the body under the controls to a share of its cost. A
// piloted pet comes before the pilot, for its charge and cost are the ones the client shows. A dead body is refused.
func (m *Match) FillUltimate(sp server.Player, share float64) (gamehost.Ultimate, error) {
	p := m.playerOf(sp)
	if p == nil || p.gone || p.bot != nil {
		return gamehost.Ultimate{}, gamehost.ErrNotPlaying
	}
	m.record(map[string]any{"t": "ult", "p": p.name, "k": m.tick, "share": share})
	return m.fillUltimateOf(p, share)
}

// HealPlayer implements server.HeroRestorer: the pools of the player's living hero go up to share of their maximum total by the
// heal a health pack gives (combat.HealEntity: health first, then armour and shields, under the body's healing taken modifiers,
// no healer credited), and the body's statescript is told its health as after any heal. Pools already at or above the share
// take nothing. A dead hero is refused: a heal raises nobody.
func (m *Match) HealPlayer(sp server.Player, share float64) (gamehost.Health, error) {
	p := m.playerOf(sp)
	switch {
	case !(share >= 0 && share <= 1):
		return gamehost.Health{}, gamehost.ErrShare
	case p == nil || p.gone || p.bot != nil || !p.hasBody:
		return gamehost.Health{}, gamehost.ErrNotPlaying
	case m.combat.IsDead(p):
		return gamehost.Health{}, gamehost.ErrDead
	}
	target := p.steeredBody() // the driven mech's pools, as HurtBots lowers them
	subject, ok := m.combat.Resolve(target)
	if !ok || subject.Vitals == nil {
		return gamehost.Health{}, gamehost.ErrNotPlaying
	}
	v := subject.Vitals
	given := 0.0
	if want := share*v.MostTotal() - v.Total(); want > 1e-6 {
		given = m.combat.HealEntity(target, want)
	}
	m.logf("%s was healed %.1f to %.0f of %.0f by a test command", p.Describe(), given, v.Total(), v.MostTotal())
	m.record(map[string]any{"t": "heal", "p": p.name, "share": share})
	return gamehost.Health{Hero: p.hero.Name, Total: v.Total(), Most: v.MostTotal(), Given: given}, nil
}

// ClearCooldowns implements server.HeroRestorer: the running cooldown of every ability of the player's living hero (button
// 0), or of the one on that logical button (its start or hold button), is set to 0 as the Workshop's Set Ability Cooldown
// sets it (nodes.Ability.ClearCooldown: a queued write of the cooldown variable; the ability is ready from the body's next
// update). gamehost.ErrNoAbility when a named button has no ability on the hero.
func (m *Match) ClearCooldowns(sp server.Player, button int) (gamehost.Cooldowns, error) {
	p := m.playerOf(sp)
	switch {
	case p == nil || p.gone || p.bot != nil || !p.hasBody || p.bodyScript == nil:
		return gamehost.Cooldowns{}, gamehost.ErrNotPlaying
	case m.combat.IsDead(p):
		return gamehost.Cooldowns{}, gamehost.ErrDead
	}
	out := gamehost.Cooldowns{Hero: p.hero.Name, Cleared: []int{}}
	found := false
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, st := range inst.States() {
			a, ok := st.H.(*nodes.Ability)
			if !ok || !st.Active || (button != 0 && !a.OnButton(button)) {
				continue
			}
			found = true
			if a.ClearCooldown() {
				out.Cleared = append(out.Cleared, a.MatrixButton())
			}
		}
	}
	if button != 0 && !found {
		return out, gamehost.ErrNoAbility
	}
	m.logf("%s's cooldowns on %v cleared by a test command", p.Describe(), out.Cleared)
	m.record(map[string]any{"t": "cooldown", "p": p.name, "button": button})
	return out, nil
}

// fillUltimateOf sets the ultimate charge of the body p's controls drive to share of its cost.
func (m *Match) fillUltimateOf(p *Player, share float64) (gamehost.Ultimate, error) {
	_, steered := p.steered()
	switch {
	case !(share >= 0 && share <= 1):
		return gamehost.Ultimate{}, gamehost.ErrShare
	case !p.hasBody || steered == nil || steered.UltCost() <= 0:
		return gamehost.Ultimate{}, gamehost.ErrNoUltimate
	case m.combat.IsDead(p):
		return gamehost.Ultimate{}, gamehost.ErrDead
	}
	cost := steered.UltCost()
	steered.SetUltCharge(share * cost)
	charge := ultCharge(steered)
	m.logf("%s's ultimate charge set to %.0f of %.0f by a test command", p.Describe(), charge, cost)
	return gamehost.Ultimate{Hero: p.hero.Name, Charge: charge, Cost: cost}, nil
}

// SetRemainingTime implements server.Tester: it sets how long the present phase of the mode's graph still lasts.
// modescript.Runner.SetSeconds writes the variable, and the chases that count it down go on from there. The clients follow,
// as they have the mode entity from the graph, and the assembly ends when the graph ends the phase (assemblyOver). It is
// refused when the clients' frames have no runner behind them (modeFromGraph: the Practice Range, a record without a graph,
// a graph that panicked), and when the graph has no timer for the phase of
// now. With PhaseOptions.Assemble it is refused (ErrNotAssembling) unless the match is assembling and the graph holds its assemble
// message (assemblyOver): the timer is then the assemble/setup stage's own, so the cut ends that stage and nothing else. A mode
// with no assemble phase (modePlaysFromStart: Skirmish 0x0D76 n2 holds 0x694 from its root state and counts the whole match on
// 0x517, 1800 s by n105) is refused.
func (m *Match) SetRemainingTime(sp server.Player, seconds float64, options ...gamehost.PhaseOptions) (gamehost.PhaseTime, error) {
	p, r := m.playerOf(sp), m.modePlay.mode
	if p == nil || p.gone || p.bot != nil {
		return gamehost.PhaseTime{}, gamehost.ErrNotPlaying
	}
	if !(seconds > 0 && seconds <= gamehost.MaxPhaseSeconds) { // so written, NaN is refused too
		return gamehost.PhaseTime{}, gamehost.ErrSeconds
	}
	if !m.modeFromGraph() {
		return gamehost.PhaseTime{}, gamehost.ErrNoPhaseTimer
	}
	if _, ok := r.Seconds(); !ok {
		return gamehost.PhaseTime{}, gamehost.ErrNoPhaseTimer
	}
	for _, o := range options {
		if o.Assemble && !(m.assembling() && r.Raised(guidname.MessageAssembling)) {
			return gamehost.PhaseTime{}, gamehost.ErrNotAssembling
		}
	}
	r.SetSeconds(seconds)
	m.logf("phase time set by %s: %.1f s", p.Describe(), seconds)
	return gamehost.PhaseTime{Seconds: seconds}, nil
}

// SetModeVar implements server.ModeVarSetter: the mode entity's variable id becomes value, written on the mode entity's component
// as a graph's SetVar writes it, so every state that reads or watches it (the Tutorial's step graphs 0xB55-0xB59 each switch on
// 0x1721, TutorialCurrentPhase, at their root: B55 n0, B59 n1) follows it from this tick. A bool variable takes 0/1 as false/true.
func (m *Match) SetModeVar(sp server.Player, id int, value float64) (gamehost.ModeVar, error) {
	p := m.playerOf(sp)
	r := m.modePlay.mode
	switch {
	case p == nil || p.gone || p.bot != nil:
		return gamehost.ModeVar{}, gamehost.ErrNotPlaying
	case r == nil:
		return gamehost.ModeVar{}, gamehost.ErrNoModeGraph
	}
	// Where the graphs keep it: an entity variable, else the instance variable of the mode graph's instances that hold it
	// (Control's meters 0x1330 / 0x1331 and owner 0x1332 are 0xEC2's instance variables, 0x1330 the output of its ChaseVar
	// n130: s196c, an entity write of them was read by nothing and the round never ended).
	var was expr.Value
	var holders []*runtime.Instance
	if v := r.Comp.EntityVar(id, false); v != nil {
		was = v.Value()
	} else {
		for _, in := range r.Comp.Instances() {
			if v := in.FindVar(expr.InstanceScope, id, false); v != nil {
				if holders == nil {
					was = v.Value()
				}
				holders = append(holders, in)
			}
		}
	}
	var now expr.Value = value
	switch was.(type) {
	case bool:
		now = value != 0
	case float64, float32: // a chased meter stays a float
	default:
		if value == float64(int(value)) {
			now = int(value)
		}
	}
	if len(holders) == 0 {
		r.Comp.Set(id, now)
	}
	for _, in := range holders { // a state chasing it goes on from the written value (a test act, not a graph's write)
		in.WriteRestarting(expr.VarRef{Scope: expr.InstanceScope, ID: id}, now)
	}
	m.logf("%s set the mode's variable %#x from %v to %v by a test command", p.Describe(), id, was, now)
	return gamehost.ModeVar{ID: id, Was: was, Now: now}, nil
}

// JumpModeState implements server.ModeStateJumper: the mode entity's running instance of the graph jumps to the state at node
// (runtime.Instance.JumpTo: the states before it end, the actions they would run on the way run, then it begins).
func (m *Match) JumpModeState(sp server.Player, graph, node int) (gamehost.ModeState, error) {
	p := m.playerOf(sp)
	r := m.modePlay.mode
	switch {
	case p == nil || p.gone || p.bot != nil:
		return gamehost.ModeState{}, gamehost.ErrNotPlaying
	case r == nil:
		return gamehost.ModeState{}, gamehost.ErrNoModeGraph
	}
	inst := r.Comp.Running(graph)
	if inst == nil {
		return gamehost.ModeState{}, gamehost.ErrNoModeState
	}
	j, err := inst.JumpTo(node)
	if err != nil {
		return gamehost.ModeState{}, gamehost.ErrNoModeState
	}
	m.logf("%s jumped the mode's graph %#x to n%d by a test command: ended %v, ran %v", p.Describe(), graph, node, j.Ended, j.Ran)
	return gamehost.ModeState{Graph: graph, Node: node, Ended: j.Ended, Ran: j.Ran}, nil
}

// PassModeVar implements server.ModeStateJumper: of the graphs the mode entity runs, the one with a SetVar that writes the
// variable's next value (its value + 1: the Tutorial's step graph 0xB54+N writes TutorialCurrentPhase N+1 at its end) is played on
// to that write (runtime.Instance.PassTo: its lessons' states end, the actions on their plugs run, the write with them), so the
// next step begins as after a played one, with the locks the skipped step lets go let go (0xB57's 0x579 for the body's 0xB40).
func (m *Match) PassModeVar(sp server.Player, id int) (gamehost.ModeState, error) {
	p := m.playerOf(sp)
	r := m.modePlay.mode
	switch {
	case p == nil || p.gone || p.bot != nil:
		return gamehost.ModeState{}, gamehost.ErrNotPlaying
	case r == nil:
		return gamehost.ModeState{}, gamehost.ErrNoModeGraph
	}
	value := func() expr.Value {
		if v := r.Comp.EntityVar(id, false); v != nil {
			return v.Value()
		}
		return nil
	}
	was := value()
	next := expr.Int(was) + 1
	for _, inst := range r.Comp.Instances() {
		j, err := inst.PassTo(id, next)
		if err != nil {
			continue
		}
		now := value()
		m.logf("%s passed the mode's graph %#x on to its write of %#x = %d by a test command: ended %v, ran %v; the variable %v -> %v",
			p.Describe(), inst.Graph.Index, id, next, j.Ended, j.Ran, was, now)
		return gamehost.ModeState{Graph: inst.Graph.Index, Ended: j.Ended, Ran: j.Ran, Var: &gamehost.ModeVar{ID: id, Was: was, Now: now}}, nil
	}
	return gamehost.ModeState{}, gamehost.ErrNoModeState
}

// SpawnBot implements server.Tester: a bot that plays the hero on the other team (the player's own with BotSelf), put in
// front of the player and facing them (botSpot).
func (m *Match) SpawnBot(sp server.Player, hero uint64, options ...gamehost.BotOptions) (gamehost.Bot, error) {
	owner := m.playerOf(sp)
	if owner == nil || owner.gone || owner.bot != nil {
		return gamehost.Bot{}, gamehost.ErrNotPlaying
	}
	var option gamehost.BotOptions
	if len(options) > 1 {
		return gamehost.Bot{}, gamehost.ErrBotTeam
	}
	if len(options) == 1 {
		option = options[0]
	}
	companion := option.Pocket || option.Ally
	if companion {
		option.Team, option.Follow = gamehost.BotSelf, option.Pocket
	}
	if option.Team != gamehost.BotEnemy && option.Team != gamehost.BotSelf {
		return gamehost.Bot{}, gamehost.ErrBotTeam
	}
	if option.Puppet {
		return gamehost.Bot{}, gamehost.ErrNoPuppet // a player does not steer a bot here (gap-pr79)
	}
	data, ok := m.spawnable().Get(hero)
	if !ok || companion && data.NoMover {
		return gamehost.Bot{}, gamehost.ErrUnknownHero
	}
	if option.Team == gamehost.BotSelf && !(companion && m.stage() >= m.playStage()) { // a bodyguard is who was asked for, once the line-up is over
		if data, ok = m.allyHero(owner.team, data); !ok {
			return gamehost.Bot{}, gamehost.ErrUnknownHero
		}
	}
	slot, free := m.botSlot()
	switch {
	case m.testBots() >= gamehost.MaxBots:
		return gamehost.Bot{}, gamehost.ErrTooManyBots
	case !free:
		return gamehost.Bot{}, gamehost.ErrBotSlotsResting
	}
	var floor botFloor
	if w := m.collisionWorld(); w != nil {
		floor = w
	}
	team := 1
	if owner.team == 1 {
		team = 0
	}
	if option.Team == gamehost.BotSelf {
		team = owner.team
	}
	hostile := func(spot [3]float64) bool { return m.inHostileRoom(team, spot) }
	spot, ok := botSpot(floor, owner.mover.Position, owner.mover.Yaw, hostile)
	yaw := wrapYaw(owner.mover.Yaw + 32768)
	if option.Place != nil {
		spot, ok = placedSpot(floor, owner.mover.Position, owner.mover.Yaw, *option.Place, hostile)
		yaw = yawToward(spot, owner.mover.Position)
	}
	if !ok {
		return gamehost.Bot{}, gamehost.ErrNoRoom
	}
	kind := heroBot{passive: option.Passive, follow: option.Follow, pocket: companion, roams: option.Ally, difficulty: option.Difficulty}
	if companion {
		kind.level = len(botSkills)
	}
	b := m.addBot(owner, data, spot, yaw, slot, team, kind)
	at := b.mover.Position
	m.logf("%s put a bot in the match: %s at (%.1f, %.1f, %.1f)", owner.name, b.Describe(), at[0], at[1], at[2])
	teamWord := "enemy"
	if option.Team == gamehost.BotSelf {
		teamWord = "ally"
	}
	rec := map[string]any{"t": "bot", "p": owner.name, "k": m.tick, "hero": data.Name, "guid": "0x" + hex(data.GUID), "team": teamWord, "passive": option.Passive, "puppet": option.Puppet, "at": at, "entity": b.entity}
	if option.Follow {
		rec["follow"] = true
	}
	if option.Ally {
		rec["ally"] = true
	}
	if option.Difficulty != 0 {
		rec["difficulty"] = option.Difficulty
	}
	m.record(rec)
	return b.botInfo(), nil
}

// botInfo is the bot as the lobby is told of it.
func (p *Player) botInfo() gamehost.Bot {
	return gamehost.Bot{Entity: p.entity, Name: p.name, Hero: p.hero.Name, Team: p.team + 1, Match: p.m.id, Position: p.mover.Position}
}

// RemoveBots implements server.Tester.
func (m *Match) RemoveBots(sp server.Player) int {
	p := m.playerOf(sp)
	if p == nil {
		return 0
	}
	m.record(map[string]any{"t": "botsgone", "p": p.name, "k": m.tick})
	return m.removeBotsOf(p)
}

// godMode is combat.Config.Spared: with OW174_GOD_MODE on, the hero of a player who plays from a game (not a bot, not a
// mission's unit) takes no damage, so one player can play a mission through alone. Read at each hit, so it can be switched mid-match.
func (m *Match) godMode(c combat.Combatant) bool {
	p, ok := c.(*Player)
	return ok && p.bot == nil && m.deps.Settings.Body.Get(bodyscript.EnvGodMode, "off") == "on"
}

// allyHero is the hero an ally bot of the team plays: the one asked for, unless it is a hero the team's card does not offer or
// one a teammate has on a story card (heroAllowed, storyTaken: a story's line-up has one actor per hero), when it is the first
// such hero that is free; false when none is. An NPC body (a training bot) is played as asked.
func (m *Match) allyHero(team int, asked catalog.GameHero) (catalog.GameHero, bool) {
	if _, playable := m.deps.Heroes.Get(asked.GUID); !playable {
		return asked, true
	}
	free := func(hero uint64) bool { return m.heroAllowed(team, hero) && !m.storyHeld(team, hero) }
	if free(asked.GUID) {
		return asked, true
	}
	for _, hero := range m.deps.Heroes.All() {
		if free(hero.GUID) {
			return hero, true
		}
	}
	return catalog.GameHero{}, false
}
