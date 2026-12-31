// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"strings"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
)

var _ server.Booster = (*Match)(nil)

// boostAuras are the auras the abilities put on their target (DATA): Ana's 0xB9E n33, Mercy's 0x6B n66 and the Supercharger's 0xD00
// n8. Their graphs hold the modifiers, the effects and the HUD's marks. The lamp has none: Baptiste's window changes the shots
// (combat.Amplifier).
var boostAuras = map[gamehost.Boost]uint64{
	gamehost.BoostNano:        0x04A0000000000269,
	gamehost.BoostDamage:      0x04A0000000000016,
	gamehost.BoostSupercharge: 0x04A000000000027E,
}

// boostKits are the heroes whose files hold the auras' effects. A client loads a hero's files with the first body of that hero, and gives an
// effect up whose file it has not loaded: with no such hero in the match a boost showed nothing (live 2026-12-30).
var boostKits = map[gamehost.Boost]uint64{
	gamehost.BoostNano:        guidname.HeroAna,
	gamehost.BoostDamage:      guidname.HeroMercy,
	gamehost.BoostSupercharge: guidname.HeroOrisa,
}

const (
	kitSeconds = 86400.0 // seconds the clients keep a hero's files: longer than a match
	// kitWait is the seconds a boost waits for the clients to load them. INFERRED: live, 2.5 s after the hero's first body were enough.
	kitWait = 3.0
)

// auraSeconds is the variable the Nano Boost's graph 0xB9F times its glow by (n11, n14).
const auraSeconds = 0x237

// noAmmoRule is the custom games' rule "No Ammunition Requirement". A body's own value goes before the match's: the weapon graphs
// stack it on #10268 (0x1D2 n91), with which a shot takes no round (n31, n37).
const (
	noAmmoRule = 0x281A
	noAmmoVar  = 10268
	// infiniteClip is the clip of the units that never reload (DATA: the Eradicator, the Zombardier).
	infiniteClip = 100000000
)

// boostHolder holds the auras a test command keeps on a body.
type boostHolder struct{}

// ToggleBoost implements server.Booster: the boost of the player, or of the named player of the match, goes on or off. It stays
// over the player's deaths and hero changes.
func (m *Match) ToggleBoost(sp server.Player, boost gamehost.Boost, name string) (gamehost.Boosted, error) {
	p := m.playerOf(sp)
	if p == nil || p.gone || p.bot != nil {
		return gamehost.Boosted{}, gamehost.ErrNotPlaying
	}
	if m.Ranked() {
		return gamehost.Boosted{}, gamehost.ErrRanked
	}
	if name != "" {
		if p = m.playerCalled(name); p == nil {
			return gamehost.Boosted{}, gamehost.ErrNoPlayer
		}
	}
	on := !p.boosts[boost]
	if p.boosts == nil {
		p.boosts = map[gamehost.Boost]bool{}
	}
	p.boosts[boost] = on
	if record, ok := boostAuras[boost]; ok && !on {
		for _, script := range m.scriptsOf(p) {
			script.Comp.ReleaseAura(record, boostHolder{})
		}
	}
	if boost == gamehost.BoostAmmo && !on {
		for _, script := range m.scriptsOf(p) {
			script.Comp.Set(noAmmoRule, expr.Truthy(script.Comp.World.Ruleset(noAmmoRule)))
		}
	}
	m.logf("%s's boost %s is %v by a test command", p.Describe(), boost, on)
	return gamehost.Boosted{Player: p.name, On: on}, nil
}

// playerCalled is the match's player of the name, in any letter case.
func (m *Match) playerCalled(name string) *Player {
	name, _, _ = strings.Cut(name, "#") // a BattleTag's number
	for _, p := range m.players {
		if !p.gone && !p.spectator() && strings.EqualFold(p.name, name) {
			return p
		}
	}
	return nil
}

// scriptsOf are the statescripts of the bodies the player holds: its own and the pet it drives.
func (m *Match) scriptsOf(p *Player) []*driver.BodyScript {
	var out []*driver.BodyScript
	if p.bodyScript != nil {
		out = append(out, p.bodyScript)
	}
	if d := p.driven(); d != nil && d.script != nil {
		out = append(out, d.script)
	}
	return out
}

// keepBoosts puts the player's boosts on the body its commands run, where they are not on yet: a new body has none.
func (m *Match) keepBoosts(p *Player, script *driver.BodyScript) {
	if len(p.boosts) == 0 || m.combat.IsDead(p) {
		return
	}
	if p.boosts[gamehost.BoostNoCooldown] {
		refillAbilities(script.Comp)
	}
	if p.boosts[gamehost.BoostAmmo] {
		p.keepAmmo(script.Comp)
	} else {
		p.restoreClips()
	}
	if p.boosts[gamehost.BoostUltimate] {
		m.holdUltimate(p, script)
	} else {
		p.ultTimes = nil
	}
	for _, boost := range gamehost.Boosts {
		record, ok := boostAuras[boost]
		if !ok || !p.boosts[boost] || !m.kitLoaded(p, boostKits[boost]) || runsAura(script.Comp, record) {
			continue
		}
		// No sender: the graphs show the one who sent an aura their caster's view of it (0xB9F n25), not the effect on oneself.
		aura := runtime.Aura{Record: record, Holder: boostHolder{}}
		if boost == gamehost.BoostNano {
			fields, _ := m.deps.Graphs.Aura(record)
			aura.Vars = []runtime.VarValue{{Scope: expr.InstanceScope, ID: auraSeconds, Value: data.Float(fields.Fields["m_auraDuration"])}}
		}
		script.Comp.ApplyAura(aura)
	}
}

// kitLoaded has every client of the match load the hero's body with all it uses, and reports whether the player's has had the time to.
// CODE: the preload of 25013 takes the hero's m_gameplayEntity (STUHero +0x28) beside its cosmetics.
func (m *Match) kitLoaded(p *Player, hero uint64) bool {
	for _, viewer := range m.players {
		if _, sent := viewer.kits[hero]; sent || viewer.gone || !viewer.HasClient() || !viewer.Ready() {
			continue
		}
		if viewer.kits == nil {
			viewer.kits = map[uint64]float64{}
		}
		viewer.kits[hero] = m.now
		reel.PreloadHeroes(viewer, []reel.HeroData{{Hero: hero, Skin: uint32(viewer.skinFor(hero).Theme)}}, kitSeconds)
	}
	at, sent := p.kits[hero]
	return sent && m.now-at >= kitWait || slices.ContainsFunc(m.players, func(o *Player) bool { return !o.gone && o.hasBody && o.hero.GUID == hero })
}

func runsAura(comp *runtime.Component, record uint64) bool {
	for _, inst := range comp.Auras() {
		if inst.Aura == record && !inst.Stopped {
			return true
		}
	}
	return false
}

// keepAmmo has the body's weapons use no ammunition. A gun without the rule (the Trooper's 0x102E, the Enforcer's 0x13EB) gets the
// clip that never ends; one whose shot takes a round in spite of the rule (Zarya's 0x241 n41) is filled between its volleys.
func (p *Player) keepAmmo(comp *runtime.Component) {
	if v := comp.EntityVar(noAmmoRule, false); v == nil || !expr.Truthy(v.Value()) {
		comp.Set(noAmmoRule, true)
	}
	for _, inst := range comp.Instances() {
		clip, ammo := inst.FindVar(expr.InstanceScope, maxAmmoVar, false), inst.FindVar(expr.InstanceScope, ammoVar, false)
		if inst.Stopped || clip == nil || ammo == nil || !firesRounds(inst.Graph) || inVolley(ammo) {
			continue
		}
		if inst.FindVar(expr.InstanceScope, noAmmoVar, false) == nil && expr.Float(clip.Value()) < infiniteClip {
			if p.clips == nil {
				p.clips = map[*runtime.Instance]expr.Value{}
			}
			p.clips[inst] = clip.Value()
			setClip(inst, infiniteClip)
		} else if expr.Float(ammo.Value()) < expr.Float(clip.Value()) {
			inst.WriteRestarting(expr.VarRef{Scope: expr.InstanceScope, ID: ammoVar}, clip.Value())
		}
	}
}

// restoreClips gives the guns .infammo changed their own clip back, each once its volley is over: a volley's end writes the rounds
// it left.
func (p *Player) restoreClips() {
	for inst, clip := range p.clips {
		if ammo := inst.FindVar(expr.InstanceScope, ammoVar, false); ammo == nil || !inVolley(ammo) {
			setClip(inst, clip)
			delete(p.clips, inst)
		}
	}
}

func setClip(inst *runtime.Instance, rounds expr.Value) {
	for _, id := range []int{maxAmmoVar, ammoVar} {
		inst.WriteRestarting(expr.VarRef{Scope: expr.InstanceScope, ID: id}, rounds)
	}
}

// firesRounds: a volley of the graph takes its shots from the clip.
func firesRounds(g *graph.Graph) bool {
	return slices.ContainsFunc(g.Nodes, func(n *graph.Node) bool {
		ammo, ok := expr.Lvalue(n.Fields["m_out_Ammo"])
		return ok && ammo.ID == ammoVar
	})
}

func inVolley(ammo *runtime.Var) bool {
	return slices.ContainsFunc(ammo.Links, func(l runtime.Link) bool {
		_, volley := l.State.H.(*nodes.WeaponVolley)
		return volley && l.State.Active
	})
}

func refillAbilities(comp *runtime.Component) {
	for _, inst := range comp.Instances() {
		for _, st := range inst.States() {
			if a, ok := st.H.(*nodes.Ability); ok && st.Active {
				a.ClearCooldown()
				a.Refill()
			}
		}
	}
}

// The ultimates' variables (DATA). An ultimate that lasts counts #215 down to its end (0x1EF n13, 0x259 n8, 0x317 n6 and the
// others') or waits for it (0x44 n4, 0x2B n13), Bastion's and Brigitte's #1211 (0x12F n102, 0x12BE n6); #842 is on while one runs.
const (
	ultTimeLeft = 215
	formLeft    = 1211
	ultRuns     = 842
	ultButton   = 37
)

// strikeUlts are the ultimates over in one strike (Earthshatter, EMP, Minefield): what they time is the hero's own lock, which
// must end.
var strikeUlts = map[int]bool{0xBE: true, 0xB31: true, 0x1517: true}

// holdUltimate keeps the ultimate that runs where it is, and the charge full while none does.
func (m *Match) holdUltimate(p *Player, script *driver.BodyScript) {
	for _, inst := range script.Comp.Instances() {
		if inst.Stopped || inst.Graph == nil || strikeUlts[inst.Graph.Index] {
			continue
		}
		ultimate := m.isUltimate(inst.Graph)
		for _, st := range inst.States() {
			if !st.Active {
				delete(p.ultTimes, st)
				continue
			}
			switch st.Node.Class {
			case "STUStatescriptStateChaseVar":
				left, ok := expr.Lvalue(st.Node.Fields["m_out_Var"])
				if !ok || !(ultimate && left.ID == ultTimeLeft || left.Scope == expr.EntityScope && left.ID == formLeft) {
					continue
				}
				v := inst.FindVar(left.Scope, left.ID, false)
				if v == nil {
					continue
				}
				now := expr.Float(v.Value())
				if held, known := p.ultTimes[st]; !known {
					if p.ultTimes == nil {
						p.ultTimes = map[*runtime.State]float64{}
					}
					p.ultTimes[st] = now
				} else if now < held {
					inst.WriteRestarting(left, held)
				}
			case "STUStatescriptStateWait":
				if left, ok := expr.Lvalue(st.Node.Fields["m_timeout"]); ultimate && ok && left.ID == ultTimeLeft {
					if h, ok := st.H.(nodes.Holder); ok {
						h.Hold()
					}
				}
			}
		}
	}
	if v := script.Comp.EntityVar(ultRuns, false); v != nil && expr.Truthy(v.Value()) {
		return
	}
	if cost := script.UltCost(); cost > 0 && ultCharge(script) < cost {
		script.SetUltCharge(cost)
	}
}

// isUltimate reports whether the graph has an ability on the ultimate's button.
func (m *Match) isUltimate(g *graph.Graph) bool {
	if g == nil {
		return false
	}
	if known, ok := m.ultGraphs[g.Index]; ok {
		return known
	}
	is := false
	for _, n := range g.Nodes {
		for _, field := range [...]string{"m_startButton", "m_logicalButton"} {
			if data.Int(data.Obj(n.Fields[field])["m_logicalButton"]) == ultButton {
				is = true
			}
		}
	}
	if m.ultGraphs == nil {
		m.ultGraphs = map[int]bool{}
	}
	m.ultGraphs[g.Index] = is
	return is
}

// Amplifies implements combat.Amplifier: the player's shots count as shot through Baptiste's window.
func (p *Player) Amplifies() bool { return p.boosts[gamehost.BoostLamp] }
