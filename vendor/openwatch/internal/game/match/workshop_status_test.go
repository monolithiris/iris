// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"strings"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/workshop"
)

// statusEffects are what a status does to Genji on Ecopoint in the second after Set Status: how far he walks with the
// forward throttle held, whether Ability 1 (Swift Strike) runs when pressed, and his health after a Damage of 100 a quarter
// second after the status (500 for the kill test).
type statusEffects struct {
	walked  float64
	ability bool
	health  float64
	alive   bool
}

// runStatus plays a rule that, while A holds Crouch, runs Set Status(Event Player, Null, status, 5) (no status for "") and
// after a quarter second Damage(Event Player, Null, damage) (Kill(Event Player, Null) for a damage below 0), then measures
// statusEffects.
func runStatus(t *testing.T, status string, damage int) statusEffects {
	t.Helper()
	actions := "Wait(0.250, Ignore Condition);\n"
	if status != "" {
		actions = "Set Status(Event Player, Null, " + status + ", 5);\n" + actions
	}
	switch {
	case damage > 0:
		actions += "Damage(Event Player, Null, " + itoa(damage) + ");\n"
	case damage < 0:
		actions += "Kill(Event Player, Null);\n"
	}
	a, p, _, _ := genjiWorkshopBench(t, crouchRule(actions))
	outOfSpawnRoom(p) // the room heals who stands in it and phases them
	st := workshopState{a.m}
	holdCrouch(a, p, 2, nil)
	a.run(0.4)
	var e statusEffects
	e.health, e.alive = st.Health(p.entity), st.Alive(p.entity)
	start := p.mover.Position
	for i := 0; i < 40; i++ {
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Forward: 127, Subframe: commands.NoSubframe}})
		a.step()
	}
	e.walked = math.Hypot(p.mover.Position[0]-start[0], p.mover.Position[2]-start[2])
	bit, _ := driver.ButtonBit(35)
	for i := 0; i < 20; i++ {
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: bit, Subframe: commands.NoSubframe}})
		a.step()
		e.ability = e.ability || st.UsingAbility(p.entity, 1)
	}
	return e
}

func itoa(n int) string {
	s := ""
	for ; n > 0; n /= 10 {
		s = string(rune('0'+n%10)) + s
	}
	return s
}

// Catches: a Set Status whose status does nothing to the body. Graph 0x1C4B's Switch n3 takes each status member to a
// per-target section on the targets: Rooted to a movement mod that multiplies the move speeds by 0 (n91), Stunned, Asleep,
// Frozen and Knocked Down to the crowd-control graph 0x224E (n100..n103, the one the heroes' stuns play), Invincible to
// STUStatescriptStateInvincible (n6), Unkillable to STUStatescriptStateUnkillable (n74), Phased Out to STUStatescriptStatePhaseOut (n80), Hacked to target
// tags (n60, n28), Burning to client-only effects (n47..n50). Without a status Genji walks, strikes and takes the damage.
// The texts of the members (0DE...C46A..C472) say what each does; the Workshop's Damage went past Invincible and Unkillable
// (combat.scriptHealth kept to no hold), so a script that tested them with Damage saw no effect. Phased Out ("avoids all
// enemy attacks") is not checked: a Damage with no damager is no enemy's. Rooted's text says nothing of abilities.
func TestWorkshopSetStatusActsOnTheBody(t *testing.T) {
	t.Parallel()
	base := runStatus(t, "", 100)
	if base.walked < 1 || !base.ability || base.health > 150 {
		t.Fatalf("no status: walked %.2f m, ability %v, health %.0f; want over 1 m, true, 100", base.walked, base.ability, base.health)
	}
	for _, c := range []struct {
		status string
		damage int
		check  func(statusEffects) bool
		want   string
	}{
		{"Rooted", 0, func(e statusEffects) bool { return e.walked < 0.3 }, "no walk"},
		{"Stunned", 0, func(e statusEffects) bool { return e.walked < 0.3 && !e.ability }, "no walk, no ability"},
		{"Frozen", 0, func(e statusEffects) bool { return e.walked < 0.3 && !e.ability }, "no walk, no ability"},
		{"Asleep", 0, func(e statusEffects) bool { return e.walked < 0.3 && !e.ability }, "no walk, no ability"},
		{"Knocked Down", 0, func(e statusEffects) bool { return e.walked < 0.3 && !e.ability }, "no walk, no ability"},
		{"Hacked", 0, func(e statusEffects) bool { return e.walked > 1 && !e.ability }, "walk, no ability"},
		{"Invincible", 100, func(e statusEffects) bool { return e.health > 199 }, "full health after 100 damage"},
		{"Invincible/Kill", -1, func(e statusEffects) bool { return !e.alive }, "dead after Kill (0x1482 n1 sets m_evenIfInvincible)"},
		{"Unkillable", 500, func(e statusEffects) bool { return e.alive && e.health > 0 }, "alive after 500 damage"},
	} {
		t.Run(c.status, func(t *testing.T) {
			t.Parallel()
			status, _, _ := strings.Cut(c.status, "/")
			if e := runStatus(t, status, c.damage); !c.check(e) {
				t.Errorf("%s: walked %.2f m, ability %v, health %.0f, alive %v; want %s", c.status, e.walked, e.ability, e.health, e.alive, c.want)
			}
		})
	}
}

const eventAbilityScript = `variables
{
	global:
		0: Primary
		1: Secondary
		2: Hits
}

rule("hits")
{
	event
	{
		Player Dealt Damage;
		All;
		All;
	}

	actions
	{
		Global.Hits += 1;
	}
}

rule("primary")
{
	event
	{
		Player Dealt Damage;
		All;
		All;
	}

	conditions
	{
		Event Ability == Button(Primary Fire);
	}

	actions
	{
		Global.Primary += 1;
	}
}

rule("secondary")
{
	event
	{
		Player Dealt Damage;
		All;
		All;
	}

	conditions
	{
		Event Ability == Button(Secondary Fire);
	}

	actions
	{
		Global.Secondary += 1;
	}
}
`

// Catches: an Event Ability that is always null ("The ability for the Event currently being processed by this Rule associated
// by button", 0DE...109FF; it was a stand-in). A hit's package names its loadout (m_loadout, combat.Package.Loadout), the
// loadout names its logical button (09E m_logicalButton -> 0A9 STUInputLogicalButton m_logicalButton, the client's
// STUConfigVarGetLoadoutLogicalButton), and the Press Button graph's map takes that button back to its Button member.
// Soldier: 76's rifle shot is Primary Fire, his Helix Rocket Secondary Fire.
func TestWorkshopEventAbilityIsTheHitsButton(t *testing.T) {
	t.Parallel()
	a, s, other := soldierFacing(t, [3]float64{0, 0, 10}, nil)
	script, err := workshop.ParseText(eventAbilityScript)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(a.m.deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, cov, err := workshop.Compile(cat, a.m.deps.Graphs, names, a.m.deps.Names, script)
	if err != nil || len(cov.NotBound) != 0 {
		t.Fatalf("compile: %v %v", err, cov.NotBound)
	}
	a.m.RunWorkshop(x, names)
	g := a.m.WorkshopGlobals()
	get := func(i int) float64 { return expr.Float(g.EntityVar(g.Entity, int(expr.EntityVarKey(i)))) }
	before := benchHealthOf(a, other)
	a.aimed(s, btnPrimary, 0, 1)
	a.play(s, 0, 0.3)
	if benchHealthOf(a, other) >= before || get(2) < 1 {
		t.Fatalf("the rifle shot hit nothing (health %v of %v, hits %v)", benchHealthOf(a, other), before, get(2))
	}
	if get(0) < 1 || get(1) != 0 {
		t.Errorf("after a rifle shot: Primary %v, Secondary %v; want at least 1 and 0", get(0), get(1))
	}
	a.play(s, 0x02, 1.0)
	if get(1) < 1 {
		t.Errorf("after a Helix Rocket: Secondary %v, want at least 1 (hits %v)", get(1), get(2))
	}
}

// Catches: a script's stun on a player in their spawn room, who is phased there (0x0C8E n33): 0x224E n9 takes no phased body. Retail: Zach
// Metcalf of Blizzard, 2020-02-05 (forum topic 455387): "scripted stuns now follow the same rules (i.e. cannot be stunned or frozen in
// spawn room)".
func TestWorkshopSetStatusStunsNobodyInTheirSpawnRoom(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"Stunned", "Frozen"} {
		a, p, _, _ := genjiWorkshopBench(t, crouchRule("Set Status(Event Player, Null, "+status+", 5);\n"))
		a.run(0.1)
		if p.phasedKind() == 0 {
			t.Fatal("the player is not phased in the spawn room")
		}
		holdCrouch(a, p, 2, nil)
		start := p.mover.Position
		for range 40 {
			p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Forward: 127, Subframe: commands.NoSubframe}})
			a.step()
		}
		if walked := math.Hypot(p.mover.Position[0]-start[0], p.mover.Position[2]-start[2]); walked < 1 {
			t.Errorf("%s in the spawn room: walked %.2f m, want over 1 m", status, walked)
		}
	}
}
