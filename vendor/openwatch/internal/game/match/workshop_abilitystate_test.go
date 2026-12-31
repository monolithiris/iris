// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/workshop"
)

// abilityStateScript is a rule running one Workshop action on every spawned player.
func abilityStateScript(action string) string {
	return `rule("set ability state")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		` + action + `;
	}
}
`
}

// abilityField is the value of an Ability field (an expression over its instance's variables) on the running body's Ability
// for button, and whether it has one.
func abilityField(p *Player, button int, field string) (expr.Value, bool) {
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, st := range inst.States() {
			if a, ok := st.H.(*nodes.Ability); ok && st.Active && a.StartButton() == button {
				return a.EvalFieldRef(field, false), true
			}
		}
	}
	return nil, false
}

// abilityCooldownLeft is the cooldown left on the running body's Ability for button (its output slot 0), and whether it has one.
func abilityCooldownLeft(p *Player, button int) (float64, bool) {
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, st := range inst.States() {
			if a, ok := st.H.(*nodes.Ability); ok && st.Active && a.StartButton() == button {
				left, _ := a.Output(0).(float64)
				return left, true
			}
		}
	}
	return 0, false
}

// runAbilityStateAction runs a rule with action on every spawned player of an Elimination bench with hero and returns the
// player once the action named name ran (within 0.1 s) and 0.2 s more passed.
func runAbilityStateAction(t *testing.T, hero uint64, action, name string) *Player {
	t.Helper()
	const eliminationMode, ecopointMap = guidname.ModeElimination, guidname.MapEcopointAntarctica
	deps := testDeps(t)
	game, ok := deps.Maps.Find(ecopointMap, eliminationMode, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Elimination data")
	}
	s, err := workshop.ParseText(abilityStateScript(action))
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.run(1)
	a.pick(p, hero)
	for step := 0; step < 900 && !p.hasBody && x.Ran[names.Actions[name]] < 1; step++ {
		a.run(0.1)
	}
	for step := 0; step < 50 && x.Ran[names.Actions[name]] < 1; step++ {
		a.run(0.1)
	}
	if x.Ran[names.Actions[name]] < 1 {
		t.Fatalf("%s never ran (graphs started %v)", name, x.Ran)
	}
	a.run(0.2)
	return p
}

// Catches: STUStatescriptActionSetAbilityValue ("Show an ability's state", the action of the Set Ability Cooldown / Charge / Resource graphs) run as a
// plain node, or its per-target section child made without the action's instance one level up (n7 reads parent1.#465, the
// button, and parent1.#61, the value), so a Workshop cooldown never reaches the ability: on Elimination with Genji, a rule
// setting Ability 1's cooldown to 5 on spawn leaves Swift Strike (logical button 35) with about 5 s of cooldown on the body.
func TestAWorkshopSetAbilityCooldownReachesTheBodysAbility(t *testing.T) {
	t.Parallel()
	p := runAbilityStateAction(t, strikeHero, "Set Ability Cooldown(Event Player, Button(Ability 1), 5)", "Set Ability Cooldown")
	left, found := abilityCooldownLeft(p, 35)
	if !found {
		t.Fatal("no running Ability on button 35 on the body")
	}
	if left < 4.5 || left > 5 {
		t.Errorf("Swift Strike cooldown left %.3f s after Set Ability Cooldown 5, want about 5", left)
	}
}

// Catches: Set Ability Charge (0x29B4, STUStatescriptActionSetAbilityValue mode 1) writing anything but the Ability's m_forCode_ChargeVar (stock +0x1E0, the
// charges: Tracer's Blink): a rule setting Ability 1's charge to 1 on spawn leaves Blink (logical button 35) with 1 charge.
func TestAWorkshopSetAbilityChargeReachesTheBodysAbility(t *testing.T) {
	t.Parallel()
	p := runAbilityStateAction(t, guidname.HeroTracer, "Set Ability Charge(Event Player, Button(Ability 1), 1)", "Set Ability Charge")
	v, found := abilityField(p, 35, stuname.M_forCode_ChargeVar)
	if !found {
		t.Fatal("no running Ability on button 35 on the body")
	}
	if n := expr.Float(v); n != 1 {
		t.Errorf("Blink charges %v after Set Ability Charge 1, want 1", v)
	}
}

// Catches: Set Ability Cooldown (STUStatescriptActionSetAbilityValue) writing the Ability's cooldown variable at once. The client's write is a queued
// one stamped with the body's clock, which the body's last update left at the end of
// its frame (16F+15), so it lands at the body's next first stop, 16(F+1), and the Ability's restart (event 4
// ) starts the cooldown there: a frame start. Written at once from the Workshop's graph the cooldown started
// at 16F+15, one ms before the client's.
func TestAWorkshopSetAbilityCooldownStartsTheCooldownAtTheBodysNextFrame(t *testing.T) {
	t.Parallel()
	p := runAbilityStateAction(t, strikeHero, "Set Ability Cooldown(Event Player, Button(Ability 1), 5)", "Set Ability Cooldown")
	left, found := abilityCooldownLeft(p, 35)
	if !found {
		t.Fatal("no running Ability on button 35 on the body")
	}
	comp := p.bodyScript.Comp
	start := float64(comp.Now) - (5-left)*1000
	if off := math.Mod(start+0.5, float64(comp.FrameMS)) - 0.5; math.Abs(off) > 0.1 {
		t.Errorf("Swift Strike's cooldown started at %.2f ms (%.2f ms off a frame start; %.3f s left at %d ms): the client's queued write lands at the body's next first stop", start, off, left, comp.Now)
	}
}
