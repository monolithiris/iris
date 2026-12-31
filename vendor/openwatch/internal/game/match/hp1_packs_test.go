// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/packs"
	"openwatch/internal/game/script/expr"
)

// packOwnerVar is the pack's #0x18FC, the hacker (0x46 n11 watches it, n12's team reads it).
const packOwnerVar = packs.Hacker

// padsOf are the health pack pads of a bench's match.
func padsOf(a *bench) []*mapobjs.Runner {
	var out []*mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if r.Instance(packs.PackGraph) != nil {
			out = append(out, r)
		}
	}
	return out
}

// hurtBody takes amount from a body as a hit does: its pools, and its script told.
func hurtBody(a *bench, p *Player, amount float64) {
	sub, ok := a.m.combat.Resolve(p.body)
	if !ok {
		a.t.Fatalf("%s's body has no health", p.name)
	}
	sub.Vitals.Damage(amount)
	sub.Tell()
}

// A hacked pack is its hacker's team's: 0x46 n12's team is "(#0x18FC ? team(#0x18FC) : -1)" and n11 begins n12 again when
// #0x18FC changes, so the enemy's finder does not find it, and a teammate's does. Fails without the finder's team (every
// body found every volume) and without the volume's re-read (a hack left the volume's team at -1).
func TestAHackedPackIsTakenOnlyByTheHackersTeam(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapLijiangGarden, guidname.ModeCaptureTheFlag, "", false, []int{3, 3})
	if !ok {
		t.Skip("no Capture the Flag data")
	}
	a := newBenchWith(t, game, serverOnly(nil))
	hacker, mate, enemy := a.join(1, "H", 0), a.join(2, "M", 0), a.join(3, "E", 1)
	// the hacker's teammate plays another hero: the team's hero limit (0C90 #8430 = 1, n179's block list #10476) refuses the
	// hero a teammate holds
	for i, p := range []*Player{hacker, mate, enemy} {
		a.spawn(p)
		a.pick(p, []uint64{strikeHero, guidname.HeroSoldier76, strikeHero}[i])
	}
	for sec := 0; sec < 120 && modeStage(a) < stageRound; sec++ {
		a.run(1)
	}
	pads := padsOf(a)
	if len(pads) == 0 {
		t.Fatal("no pads")
	}
	pad := pads[0]
	at, _, _ := pad.Pose()
	pad.Comp.Set(packOwnerVar, expr.Entity{ID: hacker.body})
	a.run(0.1)

	enemyAt, mateAt := at, [3]float64{at[0] + 20, at[1], at[2]}
	a.onTick = func() {
		enemy.mover.Relocate(enemyAt)
		mate.mover.Relocate(mateAt)
	}
	hurtBody(a, enemy, 60)
	hurtBody(a, mate, 60)
	a.run(1)
	if !packs.Here(pad) {
		t.Fatal("an enemy of its hacker took the hacked pack")
	}
	enemyAt, mateAt = mateAt, at
	before := a.m.combat.Vitals(mate.body).Total()
	a.run(1)
	if packs.Here(pad) || a.m.combat.Vitals(mate.body).Total() <= before {
		t.Fatalf("the hacker's teammate did not take the hacked pack (here %v, health %.0f from %.0f)", packs.Here(pad), a.m.combat.Vitals(mate.body).Total(), before)
	}
}

func TestSombraCanTakeHerHackedPackInFFA(t *testing.T) {
	t.Parallel()
	const eichenwaldeHalloween = 0x08000000000007F4
	game, ok := testDeps(t).Maps.Find(eichenwaldeHalloween, guidname.ModeDeathmatch, "Deathmatch", true, []int{2})
	if !ok {
		t.Fatal("no Eichenwalde (Halloween) Deathmatch")
	}
	a := newBenchCard(t, game, 7, nil)
	hacker := a.join(1, "Sombra", 0)
	a.spawn(hacker)
	a.pick(hacker, guidname.HeroSombra)
	opponent := a.join(2, "Opponent", 0)
	a.spawn(opponent)
	a.pick(opponent, guidname.HeroSoldier76)
	for sec := 0; sec < 90 && modeStage(a) < stageRound; sec++ {
		a.run(1)
	}
	a.run(3)
	if modeStage(a) != stageRound || !hacker.hasBody || !opponent.hasBody {
		t.Fatal("both players must reach the match")
	}

	var pad *mapobjs.Runner
	for _, candidate := range padsOf(a) {
		if _, small := candidate.Runs(packs.SmallRoot); small && packs.Here(candidate) {
			pad = candidate
			break
		}
	}
	if pad == nil {
		t.Fatal("no small pack")
	}
	at, _, _ := pad.Pose()
	away := [3]float64{at[0] + 8, at[1], at[2]}
	hackerAt, opponentAt := away, at
	a.onTick = func() {
		hacker.mover.Relocate(hackerAt)
		opponent.mover.Relocate(opponentAt)
	}
	pad.Comp.Set(packs.Hacker, expr.Entity{ID: hacker.body})
	a.run(0.15)
	hurtBody(a, opponent, 100)
	before := a.m.combat.Vitals(opponent.body).Total()
	a.run(0.7)
	if got := a.m.combat.Vitals(opponent.body).Total() - before; got != 0 || !packs.Here(pad) {
		t.Fatalf("opponent healed %.0f, pack present %t", got, packs.Here(pad))
	}

	hackerAt, opponentAt = at, away
	hurtBody(a, hacker, 100)
	before = a.m.combat.Vitals(hacker.body).Total()
	a.run(0.7)
	if got := a.m.combat.Vitals(hacker.body).Total() - before; got != 75 || packs.Here(pad) {
		t.Fatalf("Sombra healed %.0f, pack present %t; want 75 HP and the pack consumed", got, packs.Here(pad))
	}
}

func TestSombraCanUseAHealthPackAfterHerHackInCustomBountyHunter(t *testing.T) {
	t.Parallel()
	const lijiangGardenLunar = 0x0800000000000711
	const bountyHunter = 0x0230000000000070
	game, ok := testDeps(t).Maps.Find(lijiangGardenLunar, bountyHunter, "Bounty Hunter", true, []int{2})
	if !ok {
		t.Fatal("no Lunar Lijiang Garden Bounty Hunter fixture")
	}
	a := newCustomBench(t, game, Custom{On: true, Owner: 1})
	hacker, opponent := a.join(1, "Sombra", 0), a.join(2, "Opponent", 0)
	a.spawn(hacker)
	a.spawn(opponent)
	a.pick(hacker, guidname.HeroSombra)
	a.pick(opponent, guidname.HeroSoldier76)
	for sec := 0; sec < 90 && modeStage(a) < stageRound; sec++ {
		a.run(1)
	}
	a.run(2)
	if modeStage(a) != stageRound || !hacker.hasBody || !opponent.hasBody {
		t.Fatal("both players must reach the match")
	}
	var pad *mapobjs.Runner
	for _, candidate := range padsOf(a) {
		if _, small := candidate.Runs(packs.SmallRoot); small && packs.Here(candidate) {
			pad = candidate
			break
		}
	}
	if pad == nil {
		t.Fatal("no small health pack")
	}
	at, _, _ := pad.Pose()
	aim := [3]float64{at[0], at[1] + 0.5, at[2]}
	hackerAt, opponentAt := [3]float64{at[0], at[1], at[2] - 3}, [3]float64{at[0] + 20, at[1], at[2]}
	a.onTick = func() {
		hacker.mover.Relocate(hackerAt)
		opponent.mover.Relocate(opponentAt)
	}
	a.run(0.2)
	yaw, pitch, _ := toward(hacker, aim)
	s := &scene{t: t, a: a, frames: map[*Player]uint32{}}
	s.drive(1.6, actor{hacker, steady(input{buttons: btnSecondary, yaw: yaw, pitch: pitch, held: true})})
	if owner := expr.ToEntity(pad.Var(packs.Hacker)); owner != hacker.body {
		t.Fatalf("Hack set pack owner %08x, want Sombra's body %08x", owner, hacker.body)
	}
	away := opponentAt
	opponentAt = at
	hurtBody(a, opponent, 100)
	opponentHealth := a.m.combat.Vitals(opponent.body).Total()
	a.run(0.7)
	if hp := a.m.combat.Vitals(opponent.body).Total(); hp != opponentHealth || !packs.Here(pad) {
		t.Fatalf("the other player could take the hacked pack: health %.0f, pack present %t", hp, packs.Here(pad))
	}
	opponentAt = away
	hackerAt = at
	hurtBody(a, hacker, 100)
	before := a.m.combat.Vitals(hacker.body).Total()
	a.run(0.7)
	if heal := a.m.combat.Vitals(hacker.body).Total() - before; heal != 75 || packs.Here(pad) {
		t.Fatalf("Sombra's hacked pack healed %.0f, pack present %t", heal, packs.Here(pad))
	}
	hackerAt, opponentAt = away, at
	a.run(3)
	if !packs.Here(pad) || a.m.combat.Vitals(opponent.body).Total() != opponentHealth {
		t.Fatal("the hacked pack did not respawn or its restriction was lost on respawn")
	}
	for sec := 0; sec < 65 && a.m.combat.Vitals(opponent.body).Total() == opponentHealth; sec++ {
		a.run(1)
	}
	if heal := a.m.combat.Vitals(opponent.body).Total() - opponentHealth; heal != 75 {
		t.Fatalf("the pack healed the other player %.0f after the hack duration (owner %v, pack present %t)", heal, pad.Var(packs.Hacker), packs.Here(pad))
	}
}

// A small pack (75, back in 10 s) over and over: at full health it stays; hurt on it, it is taken at once and heals; hurt again
// while it is away, the body that stays takes it the moment it is back. The pack's one-shot heal (0x46 n0) must end each time, or
// the second pickup takes the pack and heals nothing. Client batch tools/autotest/hp1_pack_repeat.txt shows the same.
func TestASmallPackHealsEveryTimeItIsTaken(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), serverOnly(nil))
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	run := func(seconds float64) { // the body's graphs run on its commands
		for end := a.now + seconds; a.now < end; {
			frame := uint32(a.tick) + 1
			if p.lastCommand != nil && p.lastCommand.Frame >= frame {
				frame = p.lastCommand.Frame + 1
			}
			p.TakeCommands([]commands.Command{{Frame: frame, Subframe: commands.NoSubframe}})
			a.step()
		}
	}
	run(3)
	var pad *mapobjs.Runner
	for _, r := range padsOf(a) {
		if _, small := r.Runs(packs.SmallRoot); small {
			pad = r
			break
		}
	}
	if pad == nil {
		t.Fatal("no small pack")
	}
	at, _, _ := pad.Pose()
	a.onTick = func() { p.mover.Relocate(at) }
	run(1)
	if !packs.Here(pad) {
		t.Fatal("a body at full health took the pack")
	}
	sub, _ := a.m.combat.Resolve(p.body)
	for i := range 3 {
		hurtBody(a, p, 100)
		before := sub.Vitals.Total()
		start := a.now
		for a.now-start < 11 && sub.Vitals.Total() <= before {
			run(0.016)
		}
		if got := sub.Vitals.Total() - before; got != 75 {
			t.Fatalf("pickup %d healed %.0f, want the pack's 75", i, got)
		}
		if packs.Here(pad) {
			t.Fatalf("pickup %d left the pack there", i)
		}
		if took := a.now - start; i > 0 && took < 9 {
			t.Fatalf("pickup %d came %.1f s after the last: the pack was back too soon", i, took)
		}
		hurtBody(a, p, 1) // keeps her hurt whatever the heal left; the next loop's wait runs from here
		run(0.1)
	}
}
