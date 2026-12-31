// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/query"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/gamehost"
)

// The attacks that only an NPC's AI controller starts, for a player who plays the NPC and for a bodyguard. DATA:
//   - the body graphs 0xC89 (n59, the Zomnic and the Shock-Tire) and 0xDA4 (n33, the Detonator) blow up on game message
//     0x682, which their controllers send (0xC87 n20, 0xD8D n5). The fire button sends it;
//   - the Assassin's 0x1157 pins, while logical button 36 is held (n3), the entity her controller's #1650 names (n51). Her
//     controller 0x1158 presses it within #12018 = 2.5 m of that target (n9, n21). The fire button does the same.
const (
	messageBlowUp = guidname.TypeMessage | 0x682
	aiTargetVar   = 1650
	pinGraph      = 0x1157
	pinTargetVar  = 536
	pinReach      = 2.5
	fireBit       = 0x01 // logical button 20
	pinBit        = 0x10 // logical button 36

	reloadBit = 0x400 // logical button 14

	heavyGun       = 0x114F
	heavyTrigger   = 28 // the gun in use, from the press on: its spin-up (n36) and its burst hang under it
	heavyBurst     = 48 // its burst, of #13657 s
	heavyReload    = 15
	heavyReloadVar = 51 // the gun reloads once the pause after its last shot is over (n65)
	heavyBurstVar  = 13657
	heavyBurstTime = 10.0 // #13657 as the gun sets it (n43)
)

// npcAttack starts the attack of a player's NPC body from the command, and gives the button bits it adds to it.
func (m *Match) npcAttack(p *Player, script *driver.BodyScript, command commands.Command) int {
	if !p.hero.NPC || p.bot != nil && !p.bot.pocket || script != p.bodyScript || m.combat.IsDead(p) {
		return 0
	}
	before := p.npcFire
	p.npcFire = command.Buttons&fireBit != 0
	if p.npcFire && !before && script.Comp.SendMessage(messageBlowUp, nil, p.body) > 0 {
		p.npcBlast = p.body
	}
	if p.hero.GUID != guidname.HeroAssassin {
		return 0
	}
	var controller *runtime.Component
	if p.controller != nil {
		controller = p.controller.Comp
	} else if p.bot != nil && p.bot.brain != nil && p.bot.brain.script != nil {
		controller = p.bot.brain.script.Comp
	}
	if controller == nil {
		return 0
	}
	if command.Buttons&(fireBit|pinBit) == 0 && !m.keepsPin(p, script) {
		p.npcPins = false
		return 0
	}
	if !p.npcPins {
		target, found := m.pinTarget(p)
		if !found {
			return 0
		}
		controller.Set(aiTargetVar, expr.Entity{ID: target})
		p.npcPins, p.npcPinned = true, target
	} else if p.bot != nil && p.npcPinned != 0 {
		// a bot's body has no controller its graph reads (n51), so the pin's target is given to it once the button is down
		if pin := script.Comp.Running(pinGraph); pin != nil {
			pin.Write(expr.VarRef{Scope: expr.InstanceScope, ID: pinTargetVar}, true, expr.Entity{ID: p.npcPinned})
		}
		p.npcPinned = 0
	}
	return pinBit
}

// marksBlast marks the blast that a bot's own AI sets off, as npcAttack does the button's: its harm comes after its own death.
func (m *Match) marksBlast(p *Player, script *driver.BodyScript) {
	deliver := script.World.Deliver
	script.World.Deliver = func(target uint32, message uint64, params *runtime.Params, sender uint32) bool {
		took := deliver(target, message, params, sender)
		if took && message == messageBlowUp && target == p.body {
			p.npcBlast = p.body
		}
		return took
	}
}

// heavyAssaultGun has the Heavy Assault of a player, or of a bot one made, reload when his burst has run out; one that a melee or a charge cut
// off needs none. His gun reloads only for a new target of an AI (0x114F n59 to n66, which this does as n66). The owner's client gets the
// variable with the frame that ends the burst: the gun reads it 0.3 to 0.45 s later (n4), so the client begins the reload itself.
//
// A player who plays him holds the gun as a hero's (the owner's rules, 2026-12-30): it spins and fires while the button is down, the burst's
// time is what he has between two reloads, and the reload button reloads.
func heavyAssaultGun(p *Player, script *driver.BodyScript, buttons int) {
	if p.hero.GUID != guidname.HeroHeavyAssault || p.bot != nil && p.bot.owner == nil {
		return
	}
	gun := script.Comp.Running(heavyGun)
	if gun == nil {
		return
	}
	set := func(id int, value expr.Value) {
		gun.WriteRestarting(expr.VarRef{Scope: expr.InstanceScope, ID: id}, value)
	}
	reloads := false
	if p.bot == nil {
		if buttons&fireBit == 0 {
			endNode(gun, heavyTrigger)
		}
		pressed := buttons&reloadBit != 0
		reloads = pressed && !p.npcReload && !nodeOn(gun, heavyReload)
		p.npcReload = pressed
	}
	if nodeOn(gun, heavyBurst) {
		p.npcBurst = gun
	} else if p.npcBurst == gun {
		p.npcBurst = nil
		fired, left := burstOf(gun)
		switch {
		case p.boosts[gamehost.BoostAmmo]:
			set(heavyBurstVar, heavyBurstTime)
		case fired >= left:
			reloads = true
		case p.bot == nil:
			set(heavyBurstVar, left-fired)
		}
	}
	if reloads {
		set(heavyReloadVar, true)
		if p.bot == nil {
			set(heavyBurstVar, heavyBurstTime)
		}
	}
}

// burstOf is how long the gun's last burst ran and how long it could, in seconds.
func burstOf(gun *runtime.Instance) (fired, whole float64) {
	for _, st := range gun.States() {
		if st.Node.Pos == heavyBurst {
			return float64(st.EndedAt-st.Start) / 1000, expr.Float(st.EvalField("m_timeout", false))
		}
	}
	return 0, 0
}

// keepsPin reports whether a bot's Assassin holds on to whom she has pinned, though her aim is off them.
func (m *Match) keepsPin(p *Player, script *driver.BodyScript) bool {
	pin := script.Comp.Running(pinGraph)
	if p.bot == nil || !p.npcPins || pin == nil {
		return false
	}
	if o := m.chargeOf(p); o != nil && flat(p.mover.Position, o.mover.Position) > 2*chargeLeash {
		return false
	}
	held := pin.FindVar(expr.InstanceScope, pinTargetVar, false)
	return p.npcPinned != 0 || held != nil && expr.ValidEntity(expr.ToEntity(held.Value()))
}

// Blasts implements combat.Blaster: the body the player plays was told to blow up.
func (p *Player) Blasts() bool { return p.npcBlast != 0 && p.npcBlast == p.body }

// pinTarget is the nearest living hero body of another team within the Assassin's reach.
func (m *Match) pinTarget(p *Player) (target uint32, found bool) {
	w := searchWorld{m}
	self, ok := w.Facts(p.body)
	if !ok {
		return 0, false
	}
	candidates := w.BorrowCandidates()
	defer w.ReturnCandidates(candidates)
	nearest := pinReach
	for _, f := range candidates {
		if f.Entity == p.body || !f.Hero || f.Word&query.DeadBit != 0 || !m.castHostile(self, f) {
			continue
		}
		d := math.Sqrt(math.Pow(f.Position[0]-self.Position[0], 2) + math.Pow(f.Position[1]-self.Position[1], 2) + math.Pow(f.Position[2]-self.Position[2], 2))
		if d <= nearest {
			target, nearest, found = f.Entity, d, true
		}
	}
	return target, found
}
