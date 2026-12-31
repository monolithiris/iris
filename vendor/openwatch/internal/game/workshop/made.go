// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"slices"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The executor's own records of what the actions made and set (docs/WORKSHOP.md 3i batch 3), for the values that read them:
// Last Created Entity / Last Text ID / Last Heal Over Time ID..., the Destroy / Stop actions given those ids, Has Status for
// the statuses Set Status put on, and the Workshop Settings. HYPOTHESIS: stock keeps the same records in server code.

// madeInst is an action instance a Last ... value names.
type madeInst struct {
	inst   *runtime.Instance
	player Player
	name   string // the action that made it
}

// Kinds of made things (the key of Executor.made).
const (
	madeEntity = iota + 1
	madeText
	madeHealOverTime
	madeDamageOverTime
	madeHealthPool
	madeDamageMod
	madeHealingMod
)

// madeKinds are the actions whose instance is the thing a Last ... value names, by the value's kind.
var madeKinds = map[string]int{
	"Create Effect": madeEntity, "Create Beam Effect": madeEntity, "Create Icon": madeEntity, "Create Dummy Bot": madeEntity,
	"Create HUD Text": madeText, "Create In-World Text": madeText, "Create Progress Bar HUD Text": madeText,
	"Create Progress Bar In-World Text": madeText,
	"Start Heal Over Time":              madeHealOverTime, "Start Damage Over Time": madeDamageOverTime,
	"Add Health Pool To Player": madeHealthPool, "Start Damage Modification": madeDamageMod,
	"Start Healing Modification": madeHealingMod,
}

// destroyKinds are the actions that end one made thing given its id (their first argument).
var destroyKinds = map[string]bool{
	"Destroy Effect": true, "Destroy Icon": true, "Destroy HUD Text": true, "Destroy In-World Text": true,
	"Destroy Progress Bar HUD Text": true, "Destroy Progress Bar In-World Text": true, "Stop Heal Over Time": true,
	"Stop Damage Over Time": true, "Remove Health Pool From Player": true, "Stop Damage Modification": true,
	"Stop Healing Modification": true,
}

// tokenBase marks the ids the executor hands out (an identifier no asset has: type 0x7EC).
const tokenBase = 0x7EC0000000000000

// lastMade is a Last ... value: the id of the thing of that kind the event player (null: a global rule) made last.
func lastMade(kind int) valueFunc {
	return func(ev Event, _ []expr.Value) expr.Value {
		if ev.X == nil {
			return expr.Entity{}
		}
		if v, ok := ev.X.made[[2]uint64{uint64(kind), uint64(ev.Player)}]; ok {
			return v
		}
		return expr.Entity{}
	}
}

// noteMade keeps an action's instance as the event player's last made thing of its kind.
func (x *Executor) noteMade(name string, inst *runtime.Instance, p Player, ev Event) {
	kind := madeKinds[name]
	if kind == 0 {
		return
	}
	if x.made == nil {
		x.made, x.tokens = map[[2]uint64]expr.Value{}, map[uint64]madeInst{}
	}
	const maxTokens = 2048
	if len(x.tokens) >= maxTokens { // drop finished instances first, then oldest token ID to keep bounded
		for t, m := range x.tokens {
			if m.inst.Stopped || !x.isLasting(m.inst) {
				delete(x.tokens, t)
			}
		}
		if len(x.tokens) >= maxTokens {
			var oldest uint64
			for t := range x.tokens {
				if oldest == 0 || t < oldest {
					oldest = t
				}
			}
			if oldest != 0 {
				delete(x.tokens, oldest)
			}
		}
	}
	x.nextTok++
	tok := tokenBase | x.nextTok
	x.tokens[tok] = madeInst{inst: inst, player: p, name: name}
	x.made[[2]uint64{uint64(kind), uint64(ev.Player)}] = expr.Asset{GUID: tok}
}

// noteBot makes a finished Create Dummy Bot's Last Created Entity its bot, the entity its STUStatescriptActionRequestDummy wrote
// (nodes.createDummyBot): the value is "the last effect, icon entity, or dummy bot created", and a bot is used as a player.
func (x *Executor) noteBot(inst *runtime.Instance) {
	for k, v := range x.made {
		a, ok := v.(expr.Asset)
		if m := x.tokens[a.GUID]; !ok || m.inst != inst || m.name != "Create Dummy Bot" {
			continue
		}
		for _, n := range inst.Graph.Nodes {
			if n.Class != stuname.STUStatescriptActionRequestDummy {
				continue
			}
			if bot, ok := inst.Evaluate(n.Fields[stuname.M_out_Entities], nil).(expr.Entity); ok && expr.ValidEntity(bot.ID) {
				x.made[k] = bot
			}
		}
	}
}

// madeCount is how many things of a kind the executor made are still there (Entity Count, Text Count). A dummy bot is a Last
// Created Entity but not counted: Entity Count's are "created from the Create Effect, Create Beam Effect, or Create Icon
// Action" (the client's text).
func (x *Executor) madeCount(kind int) int {
	if x == nil {
		return 0
	}
	kinds := map[*runtime.Instance]bool{}
	for _, m := range x.tokens {
		if madeKinds[m.name] == kind && m.name != "Create Dummy Bot" && !m.inst.Stopped && x.isLasting(m.inst) {
			kinds[m.inst] = true
		}
	}
	return len(kinds)
}

func (x *Executor) isLasting(inst *runtime.Instance) bool {
	for _, l := range x.lasting {
		if l.inst == inst {
			return true
		}
	}
	return false
}

// destroyMade runs a Destroy / Stop action given an id the executor handed out: the instance that made it stops (its
// StopScript's path, runtime.Component.Stop). False: not such an action or id, the graph runs.
func (x *Executor) destroyMade(name string, c Call, ev Event) bool {
	if makers, ok := destroyAll[name]; ok {
		for tok, m := range x.tokens {
			if slices.Contains(makers, m.name) {
				delete(x.tokens, tok)
				x.endMade(m, ev)
			}
		}
		return true
	}
	if !destroyKinds[name] || len(c.Args) == 0 {
		return false
	}
	a, ok := c.Args[0].Eval(ev).(expr.Asset)
	if !ok || a.GUID&tokenBase != tokenBase {
		return false
	}
	m, ok := x.tokens[a.GUID]
	if !ok {
		return true // already ended
	}
	delete(x.tokens, a.GUID)
	x.endMade(m, ev)
	return true
}

// destroyAll are the Destroy All actions by the Create actions whose things they end. Their graphs send one message to every
// such thing (as Destroy Effect's 0xDF6), which our made things do not act on (endMade): the workshop test's pages kept every
// effect after Destroy All Effects (live 2026-11-10).
var destroyAll = map[string][]string{
	"Destroy All Effects":                    {"Create Effect", "Create Beam Effect"},
	"Destroy All Icons":                      {"Create Icon"},
	"Destroy All In-World Text":              {"Create In-World Text"},
	"Destroy All HUD Text":                   {"Create HUD Text"},
	"Destroy All Progress Bar HUD Text":      {"Create Progress Bar HUD Text"},
	"Destroy All Progress Bar In-World Text": {"Create Progress Bar In-World Text"},
}

// endMade ends one made thing: the entities its action made, its sections, then the action's instance.
func (x *Executor) endMade(m madeInst, ev Event) {
	if x.isLasting(m.inst) {
		if w, ok := ev.Match.(interface{ EndMade(entity uint32) }); ok {
			for _, e := range madeBy(m.inst) {
				w.EndMade(e)
			}
		}
		// its sections too (Below, not children, so Stop leaves them): Create Icon's draws on the mode entity (0x1AB1 n29),
		// and the flag stayed after Destroy Icon (live 2026-11-10)
		for _, sec := range m.inst.Below {
			if !sec.Stopped {
				sec.Comp.Destroy(sec)
			}
		}
		m.player.actions().Stop(m.inst)
	}
}

// madeBy are the entities an action's instance made: its CreateEntity nodes' output variables (Create Effect 0x1CE8 n6 #38,
// Create Icon 0x1AB1 n15). Retail's Destroy Effect (0x1CE9) and Destroy Icon (0x1C17) send 0xDF6 / 0xDFA, on which the
// graph destroys that entity (0x1CE8 n19 -> n21); stopping the instance alone left it, and its ring or icon, on the client
// (live 2026-11-10: the parkour's passed checkpoints kept their rings).
func madeBy(inst *runtime.Instance) []uint32 {
	var out []uint32
	for _, n := range inst.Graph.Nodes {
		if n == nil || n.Class != "STUStatescriptActionCreateEntity" {
			continue
		}
		ref, ok := expr.Lvalue(n.Fields["m_out_entity"])
		if !ok || ref.Scope != expr.InstanceScope {
			continue
		}
		if v := inst.FindVar(expr.InstanceScope, ref.ID, false); v != nil {
			out = append(out, expr.Entities(v.Value())...)
		}
	}
	return out
}

// noteStatus records Set Status (players, assister, status, duration) and Clear Status (players, status) for Has Status.
// HYPOTHESIS: Has Status answers the statuses the rules set; a status a hero's own graphs put on is not read (their
// statuses are per-target states of each hero's graphs, not one variable a reader could ask).
// noteScore keeps the scores the Workshop's score actions give (Score Of, Team Score). Their graphs (0x1DAE set, 0x1484 modify,
// 0x1DAF / 0x1DB0 the team's) only send game messages (0xE43, 0xA1F / 0x86F) to the targets, for the client's scoreboard; no
// variable holds the total for a value to read.
// shortcut: only the Workshop's own score actions count, not the points a mode gives for kills; upgrade if a script reads those.
func (x *Executor) noteScore(name string, c Call, ev Event) {
	if len(c.Args) < 2 {
		return
	}
	switch name {
	case "Set Ability Charge", "Set Ability Resource":
		if len(c.Args) < 3 {
			return
		}
		kind := map[string]string{"Set Ability Charge": "charge", "Set Ability Resource": "resource"}[name]
		button, v := memberName(ev, c.Args[1].Eval(ev)), num(c.Args[2].Eval(ev))
		if x.abilities == nil {
			x.abilities = map[abilityKey]float64{}
		}
		for _, p := range expr.Entities(c.Args[0].Eval(ev)) {
			x.abilities[abilityKey{p, button, kind}] = v
		}
	case "Set Player Score", "Modify Player Score":
		v := num(c.Args[1].Eval(ev))
		if x.scores == nil {
			x.scores = map[uint32]float64{}
		}
		for _, p := range expr.Entities(c.Args[0].Eval(ev)) {
			if name == "Set Player Score" {
				x.scores[p] = v
			} else {
				x.scores[p] += v
			}
		}
	case "Set Team Score", "Modify Team Score":
		v := num(c.Args[1].Eval(ev))
		if x.teamScores == nil {
			x.teamScores = map[uint64]float64{}
		}
		for _, team := range teamsOf(ev, c.Args[0].Eval(ev)) { // "one or both Teams"
			if name == "Set Team Score" {
				x.teamScores[team] = v
			} else {
				x.teamScores[team] += v
			}
		}
	}
}

// teamsOf are the teams a Team value names as the match keys them (its TeamsOf: both teams for All Teams); the member itself
// in a match that does not tell.
func teamsOf(ev Event, v expr.Value) []uint64 {
	team, _ := v.(expr.Asset)
	if t, ok := ev.Match.(interface{ TeamsOf(uint64) []uint64 }); ok {
		return t.TeamsOf(team.GUID)
	}
	return []uint64{team.GUID}
}

func (x *Executor) noteStatus(name string, c Call, ev Event) {
	if name != "Set Status" && name != "Clear Status" {
		return
	}
	if x.status == nil {
		x.status = map[[2]uint64]int{}
	}
	at := 1
	if name == "Set Status" {
		at = 2
	}
	if len(c.Args) <= at {
		return
	}
	st, _ := c.Args[at].Eval(ev).(expr.Asset)
	until := -1
	if name == "Set Status" && len(c.Args) > 3 {
		if d := num(c.Args[3].Eval(ev)); d < 9999 { // 9999: "until a Clear Status Action is executed"; 0 or less: none
			until = x.frame + int(max(d, 0)*ticksPerSecond)
		}
	}
	for _, p := range expr.Entities(c.Args[0].Eval(ev)) {
		k := [2]uint64{uint64(p), st.GUID}
		if name == "Clear Status" {
			delete(x.status, k)
		} else {
			x.status[k] = until
		}
	}
}

func hasStatus(ev Event, a []expr.Value) expr.Value {
	st, _ := a[1].(expr.Asset)
	if ev.X == nil || ev.X.status == nil {
		return false
	}
	until, ok := ev.X.status[[2]uint64{uint64(entity(a[0])), st.GUID}]
	return ok && (until < 0 || ev.X.frame < until)
}

// setting is a Workshop Setting value: the script's Workshop Settings line of that name (a[1]), else the default (a[2]).
func setting(kind string) valueFunc {
	return func(ev Event, a []expr.Value) expr.Value {
		name, _ := a[1].(string)
		if ev.X != nil {
			if override, ok := ev.X.nativeSettings[name]; ok {
				switch {
				case kind == "toggle" && override.Kind == NativeWorkshopToggle:
					return override.Number != 0
				case kind == "combo" && override.Kind == NativeWorkshopCombo,
					kind == "real" && override.Kind == NativeWorkshopNumber:
					return float64(override.Number)
				case kind == "integer" && override.Kind == NativeWorkshopNumber:
					return float64(int(override.Number))
				case kind == "hero" && override.Kind == NativeWorkshopHero:
					return expr.Asset{GUID: nativeHeroType | uint64(override.Hero)}
				}
			}
			if p, ok := ev.X.preparedSettings[name]; ok {
				return p.eval(ev, kind, a)
			}
			if text, ok := ev.X.Settings[name]; ok {
				return prepareSetting(text).eval(ev, kind, a)
			}
		}
		if kind == "toggle" {
			return expr.Truthy(a[2])
		}
		return a[2]
	}
}

// abilityKey is a player's ability (its Button member's name) and the value kind ("charge", "resource").
type abilityKey struct {
	player uint32
	button string
	kind   string
}
