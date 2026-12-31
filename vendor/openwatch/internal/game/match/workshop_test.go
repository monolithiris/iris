// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/workshop"
	"openwatch/internal/jamcodec"
)

// Catches: a match that does not drive the Workshop executor (E10), players counted before they are in the world, values that
// do not read the match: on Elimination (Ecopoint: Antarctica) with two players, synthetic_arena.txt loads, "reset cooldowns"
// (Has Spawned(Event Player) == True) fires for nobody before the players picked a hero and once for each after, and its
// Set Ability Cooldown graph runs 3 times per firing on the players' own Workshop components.
func TestAMatchRunsTheSyntheticWorkshopScript(t *testing.T) {
	t.Parallel()
	const eliminationMode, ecopointMap = guidname.ModeElimination, guidname.MapEcopointAntarctica
	deps := testDeps(t)
	game, ok := deps.Maps.Find(ecopointMap, eliminationMode, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Elimination data")
	}
	raw, err := os.ReadFile(filepath.Join("..", "workshop", "testdata", "synthetic_arena.txt"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := workshop.ParseText(string(raw))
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
	x, cov, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("coverage: %s", cov)
	for n, why := range cov.NotBound {
		t.Logf("not bound %q: %s", n, why)
	}
	fired := map[string]int{}
	x.Logf = func(f string, a ...any) {
		if len(a) >= 2 {
			if name, ok := a[1].(string); ok {
				fired[name]++
			}
		}
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	var ps []*Player
	for i := 0; i < 2; i++ {
		p := a.join(uint64(i+1), string(rune('A'+i)), i)
		a.spawn(p)
		ps = append(ps, p)
	}
	tr, err := workshop.TreeFromScript(names, s)
	if err != nil {
		t.Fatal(err)
	}
	a.m.ShowWorkshop(tr)
	gs := jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(a.m.InstanceMessage(ps[0]), "+0x80"), "+0x0"), "+0x0")
	if back, err := workshop.SetupTree(gs); err != nil || len(back.Rules) != len(s.Rules) || jamcodec.UintAt(gs, "+0xB0") == 0 {
		t.Errorf("20300 GameSetup: rules back %v (err %v), mode %#x; want %d rules and the mode", back, err, jamcodec.UintAt(gs, "+0xB0"), len(s.Rules))
	}
	a.run(1)
	if fired["reset cooldowns"] != 0 {
		t.Errorf("reset cooldowns fired %d times before anyone picked a hero", fired["reset cooldowns"])
	}
	for _, p := range ps {
		a.pick(p, strikeHero)
	}
	for sec := 0; sec < 90 && !(ps[0].hasBody && ps[1].hasBody); sec++ {
		a.run(1)
	}
	a.run(1)
	// the action graphs run on the players' controllers (workshop.Player.Driven): each next action waits for the controller's
	// frame that carried the last one
	for sec := 0; sec < 5 && x.Ran[names.Actions["Set Ability Cooldown"]] < 6; sec++ {
		a.run(1)
	}
	t.Logf("fired %v; graphs started %v; body %v %v spawned %v; controllers %v %v", fired, x.Ran, ps[0].hasBody, ps[1].hasBody, ps[0].spawned, ps[0].controller != nil, ps[1].controller != nil)
	if fired["reset cooldowns"] != 2 {
		t.Errorf("reset cooldowns fired %d times, want once per player (2)", fired["reset cooldowns"])
	}
	if got := x.Ran[names.Actions["Set Ability Cooldown"]]; got != 6 {
		t.Errorf("Set Ability Cooldown graph started %d times, want 6", got)
	}

	// Inputs (docs/WORKSHOP.md 3c): A holds command bits; Is Button Held reads the Press Button graph's member -> logical button
	// map against the body script's held set, Is Using Ability 1 the running ability whose start button is Ability 1's.
	hold := func(p *Player, buttons int, ticks int, each func()) {
		for i := 0; i < ticks; i++ {
			p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: buttons, Subframe: commands.NoSubframe}})
			a.step()
			if each != nil {
				each()
			}
		}
	}
	if fired["fire triggers melee"] != 0 {
		t.Errorf("fire triggers melee fired %d times before anyone held Primary Fire", fired["fire triggers melee"])
	}
	hold(ps[0], commands.Fire, 20, nil)
	hold(ps[0], 0, 20, nil)
	hold(ps[0], 0x400|commands.Crouch, 20, nil) // Reload (bit 0x400 -> logical 14) + Crouch (0x80 -> 12)
	hold(ps[0], 0, 20, nil)
	// Elimination's round intro holds the ability stack (abilityHeldOff): an ability pressed during it pushes and is taken off
	// at once, as on the client. Wait for the round (the hold lifts) before pressing.
	waited := 0
	for ; waited < 30 && abilityHeldOff(ps[0], 35); waited++ {
		a.run(1)
	}
	if abilityHeldOff(ps[0], 35) {
		t.Fatalf("the ability stack is still held after %d s", waited)
	}
	t.Logf("ability stack held off for %d more s", waited)
	using := 0
	hold(ps[0], 0x08, 10, func() { // Ability 1 (bit 0x08 -> logical 35): Genji's Swift Strike
		if (workshopState{a.m}).UsingAbility(ps[0].entity, 1) {
			using++
		}
	})
	hold(ps[0], 0, 60, nil)
	using2 := 0
	hold(ps[0], 0x10, 30, func() { // Ability 2 (bit 0x10 -> logical 36): Deflect, a 2 s ability
		if (workshopState{a.m}).UsingAbility(ps[0].entity, 2) {
			using2++
		}
	})
	t.Logf("using ability 2 for %d of 30 ticks", using2)
	st := workshopState{a.m}
	t.Logf("inputs: fired %v; using ability 1 for %d ticks; after: using 1/2/3 %v %v %v", fired, using,
		st.UsingAbility(ps[0].entity, 1), st.UsingAbility(ps[0].entity, 2), st.UsingAbility(ps[0].entity, 3))
	if fired["fire triggers melee"] != 1 {
		t.Errorf("fire triggers melee fired %d times, want once (A held Primary Fire)", fired["fire triggers melee"])
	}
	if fired["reload crouch self damage"] != 1 {
		t.Errorf("reload crouch self damage fired %d times, want once", fired["reload crouch self damage"])
	}
	if using < 2 {
		t.Errorf("Is Using Ability 1 read true for %d of 10 ticks of Swift Strike, want it to while the ability runs", using)
	}
	if using2 < 20 {
		t.Errorf("Is Using Ability 2 read true for %d of 30 ticks of Deflect (2 s), want every tick after the start", using2)
	}

	// Health and Ultimate Charge Percent read the real values (ws5): Health = combat's pools of the body (Genji's 200 from
	// the hero data), less damage dealt to it; Ultimate Charge Percent = 100 * #342e / #338e of the body the graphs set.
	hold(ps[0], 0, 60, nil)
	vit := a.m.combat.VitalsOf(ps[0])
	if vit == nil {
		t.Fatal("no vitals for A's body")
	}
	// "reload crouch self damage" ran Damage(Event Player, Null, 60) on A (its Workshop Damage hurt no one before
	// STUConfigVarGetEntityGameModeParticipantPossessable was answered, so this read full health)
	if h := st.Health(ps[0].entity); h <= 0 || vit.MostTotal() != 200 || math.Abs(h-(vit.MostTotal()-60)) > 0.01 {
		t.Errorf("Health(A) = %v, want Genji's full pools %v (200) less the rule's 60", h, vit.MostTotal())
	}
	before := st.Health(ps[0].entity)
	vit.Damage(30)
	if h := st.Health(ps[0].entity); math.Abs(h-(before-30)) > 0.01 {
		t.Errorf("Health(A) after 30 damage = %v, want %v", h, before-30)
	}
	_, body := ps[0].steered()
	cost := body.UltCost()
	if cost <= 0 {
		t.Fatalf("A's body has no ultimate cost (#338e) after %d ticks", a.tick)
	}
	body.SetUltCharge(cost / 2)
	if pc := st.UltimatePercent(ps[0].entity); math.Abs(pc-50) > 0.5 {
		t.Errorf("Ultimate Charge Percent(A) at half charge = %v, want 50 (cost %v)", pc, cost)
	}
	body.SetUltCharge(cost)
	if pc := st.UltimatePercent(ps[0].entity); math.Abs(pc-100) > 0.01 {
		t.Errorf("Ultimate Charge Percent(A) at full charge = %v, want 100", pc)
	}
	usingUlt := 0
	hold(ps[0], 0x20, 30, func() { // Ultimate (bit 0x20 -> logical 37): Dragonblade
		if st.UsingAbility(ps[0].entity, 3) {
			usingUlt++
		}
	})
	t.Logf("health %v of %v, ult cost %v, using ultimate %d of 30 ticks", st.Health(ps[0].entity), vit.MostTotal(), cost, usingUlt)
	if usingUlt < 10 {
		t.Errorf("Is Using Ultimate read true for %d of 30 ticks of Dragonblade, want it while the ultimate runs", usingUlt)
	}
}

// Catches: a real match that never runs a Workshop script (no production caller of RunWorkshop/ShowWorkshop), and legacy
// player names written as rule names into a match without one. The OW174_WORKSHOP switch names synthetic_arena.txt: the
// match New makes drives it (the Set Ability Cooldown graph runs for both players after their picks) and its 20300 GameSetup
// carries the 7 rules; a match made with the switch empty sends an empty rule tree and runs no rule set.
func TestTheWorkshopSwitchRunsATextExportInTheNextMatch(t *testing.T) {
	t.Parallel()
	const eliminationMode, ecopointMap = guidname.ModeElimination, guidname.MapEcopointAntarctica
	deps := testDeps(t)
	game, ok := deps.Maps.Find(ecopointMap, eliminationMode, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Elimination data")
	}
	path, err := filepath.Abs(filepath.Join("..", "workshop", "testdata", "synthetic_arena.txt"))
	if err != nil {
		t.Fatal(err)
	}
	src := gamedatatest.Source(t)
	switchTo := func(file string) func(*Deps) {
		return func(d *Deps) {
			d.Settings.Body = bodyscript.NewSettings(func(name string) string {
				if name == bodyscript.EnvWorkshop {
					return file
				}
				return ""
			})
			d.Workshop = &WorkshopSource{Open: func() (workshop.Opener, error) { return src, nil }}
		}
	}
	rulesSent := func(a *bench, p *Player) (int, error) {
		gs := jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(a.m.InstanceMessage(p), "+0x80"), "+0x0"), "+0x0")
		back, err := workshop.SetupTree(gs)
		if err != nil {
			return 0, err
		}
		return len(back.Rules), nil
	}

	off := newBenchWith(t, game, switchTo(""))
	if off.m.workshop != nil {
		t.Errorf("a match made with OW174_WORKSHOP empty runs a rule set")
	}
	if n, err := rulesSent(off, off.join(1, "A", 0)); n != 0 || err != nil {
		t.Errorf("no rule set: 20300 GameSetup holds %d rules (err %v), want an empty rule tree", n, err)
	}

	a := newBenchWith(t, game, switchTo(path))
	if a.m.workshop == nil {
		t.Fatal("a match made with OW174_WORKSHOP set runs no rule set")
	}
	x := a.m.workshop.x
	var ps []*Player
	for i := 0; i < 2; i++ {
		p := a.join(uint64(i+1), string(rune('A'+i)), i)
		a.spawn(p)
		ps = append(ps, p)
	}
	if n, err := rulesSent(a, ps[1]); n != 7 || err != nil {
		t.Errorf("20300 GameSetup holds %d rules (err %v), want synthetic_arena.txt's 7", n, err)
	}
	for _, p := range ps {
		a.pick(p, strikeHero)
	}
	for sec := 0; sec < 90 && !(ps[0].hasBody && ps[1].hasBody); sec++ {
		a.run(1)
	}
	a.run(1)
	cat, names, err := a.m.deps.Workshop.load(a.m.deps.Graphs)
	if err != nil || cat == nil {
		t.Fatal(err)
	}
	for sec := 0; sec < 5 && x.Ran[names.Actions["Set Ability Cooldown"]] < 6; sec++ {
		a.run(1) // driven actions wait for the controller's frames (workshop.Player.Driven)
	}
	if got := x.Ran[names.Actions["Set Ability Cooldown"]]; got != 6 {
		t.Errorf("Set Ability Cooldown graph started %d times, want 6 (3 per player's cooldowns firing)", got)
	}
}

// Catches: a Workshop Press Button that does nothing. Its graph 0x1381 holds STUStatescriptStateAIPressButton on the player's
// body for one server frame, and no engine read that state on a player's body. On Elimination, A holds Crouch only. The
// rule presses Ability 1 (Genji's Swift Strike), and the body must run the ability that no command of A pressed.
func TestWorkshopPressButtonPressesOnThePlayersBody(t *testing.T) {
	t.Parallel()
	const eliminationMode, ecopointMap = guidname.ModeElimination, guidname.MapEcopointAntarctica
	deps := testDeps(t)
	game, ok := deps.Maps.Find(ecopointMap, eliminationMode, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Elimination data")
	}
	s, err := workshop.ParseText(`rule("crouch presses ability 1")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Is Button Held(Event Player, Button(Crouch)) == True;
	}

	actions
	{
		Press Button(Event Player, Button(Ability 1));
	}
}`)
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
	var ps []*Player
	for i := 0; i < 2; i++ {
		p := a.join(uint64(i+1), string(rune('A'+i)), i)
		a.spawn(p)
		a.pick(p, strikeHero)
		ps = append(ps, p)
	}
	for sec := 0; sec < 90 && !(ps[0].hasBody && ps[1].hasBody); sec++ {
		a.run(1)
	}
	for waited := 0; waited < 30 && abilityHeldOff(ps[0], 35); waited++ {
		a.run(1)
	}
	if abilityHeldOff(ps[0], 35) {
		t.Fatal("the ability stack is still held after the round intro")
	}
	st := workshopState{a.m}
	if st.UsingAbility(ps[0].entity, 1) {
		t.Fatal("A uses Ability 1 before the rule pressed it")
	}
	used := 0
	for i := 0; i < 30; i++ {
		ps[0].TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: commands.Crouch, Subframe: commands.NoSubframe}})
		a.step()
		if st.UsingAbility(ps[0].entity, 1) {
			used++
		}
	}
	if got := x.Ran[names.Actions["Press Button"]]; got != 1 {
		t.Errorf("Press Button graph started %d times, want 1", got)
	}
	if used == 0 {
		t.Errorf("Swift Strike never ran in 30 ticks after the rule pressed Ability 1")
	}
}
