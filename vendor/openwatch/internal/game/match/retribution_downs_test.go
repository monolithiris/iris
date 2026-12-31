// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// Catches: a downed mission player respawning, the incapacitation graph 0x125E not running on its body, a teammate who stands by
// it not reviving it (0x125B's held 0x9FB fills #9841e to #9842e), or the revived body staying dead.
func TestARetributionPlayerIsDownedAndATeammateRevivesHim(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.runToPlay()
	a.live(4, p, q) // 0x100B n122 sets #10335e 3 s into the play stage
	if p.bodyScript.Comp.Running(downedGraph) == nil {
		t.Fatal("0x125E does not run on the player's body")
	}
	f := p.feet()
	q.mover.Position = [3]float64{f[0] + 20, f[1], f[2]}
	a.live(1, p, q)
	a.m.combat.Kill(p, nil)
	a.live(3, p, q)
	if !a.m.combat.IsDead(p) || a.m.over() {
		t.Fatalf("dead %v, over %v: the downed player came back or the mission ended", a.m.combat.IsDead(p), a.m.over())
	}
	left := p.bodyScript.Comp.EntityVar(8836, false)
	if left == nil || toF(left) <= 0 || toF(left) >= downedSeconds {
		t.Fatalf("the down countdown #8836e is %v", left)
	}
	q.mover.Position = [3]float64{f[0] + 1, f[1], f[2]}
	for i := 0; i < 20 && a.m.combat.IsDead(p); i++ {
		a.live(0.5, p, q)
	}
	if a.m.combat.IsDead(p) {
		t.Fatalf("not revived with a teammate by him: revive %v of %v", p.bodyScript.Comp.EntityVar(reviveProgress, false), p.bodyScript.Comp.EntityVar(reviveNeeded, false))
	}
}

// Catches: a mission player who picks another hero while down coming back as the hero that died. A mission never respawns, so
// the pick comes with the revive (docs/RETRIBUTION.md round 27 item 10); the resurrection's rule that drops a dead pick
// (dropDeadPick) is the PvP one.
func TestARetributionPickMadeWhileDownComesWithTheRevive(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.runToPlay()
	a.live(4, p, q)
	var other uint64
	for _, h := range a.m.deps.Heroes.All() {
		if h.GUID != p.hero.GUID && a.m.heroAllowed(p.team, h.GUID) && !a.m.storyTaken(p, h.GUID) {
			other = h.GUID
			break
		}
	}
	if other == 0 {
		t.Skip("the mission offers no second hero")
	}
	f := p.feet()
	q.mover.Position = [3]float64{f[0] + 20, f[1], f[2]}
	a.live(1, p, q)
	a.m.combat.Kill(p, nil)
	a.live(1, p, q)
	a.pick(p, other)
	a.live(0.5, p, q)
	q.mover.Position = [3]float64{f[0] + 1, f[1], f[2]}
	for i := 0; i < 20 && a.m.combat.IsDead(p); i++ {
		a.live(0.5, p, q)
	}
	if a.m.combat.IsDead(p) {
		t.Fatal("not revived with a teammate by him")
	}
	if p.hero.GUID != other {
		t.Errorf("revived as %X, want the hero %X picked while down", p.hero.GUID, other)
	}
}

// Catches: a down whose countdown runs out not losing the mission (0x125E n16 sends 0x709 to the mode, 0x100B n24 ends it).
func TestARetributionDownThatRunsOutLosesTheMission(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.runToPlay()
	a.live(4, p, q)
	f := p.feet()
	q.mover.Position = [3]float64{f[0] + 30, f[1], f[2]}
	a.live(1, p, q)
	a.m.combat.Kill(p, nil)
	a.live(downedSeconds-5, p, q)
	if a.m.over() {
		t.Fatal("the mission ended before the down ran out")
	}
	a.live(8, p, q)
	if !a.m.over() {
		t.Fatal("the mission goes on after a down ran out")
	}
	if team, named := a.m.wonBy(); named && team == 0 {
		t.Fatal("the players won")
	}
}

func toF(v *runtime.Var) float64 { return expr.ToFloat(v.Value(), 0) }

// live runs the match with every player sending a command each tick (a body's script runs on its client's commands), its
// position kept where the test put it.
func (a *bench) live(seconds float64, players ...*Player) {
	for end := a.now + seconds; a.now < end; {
		for _, p := range players {
			frame := commandsOf(p) + 1
			at := p.mover.Position
			p.TakeCommands([]commands.Command{{Frame: frame, Subframe: commands.NoSubframe}})
			p.mover.Position, p.mover.Velocity = at, [3]float64{} // no fall: the bench has no floor (mover.FellOut)
			p.stallSteps = 0                                      // a body the test holds is no stall: no stall hop (stallJump)
		}
		a.run(0.016)
	}
}

// Catches: a mission player revived by a teammate who can be hurt the moment he stands. The revive's 0x6FB (0x125E n35) makes the
// controller respawn him in place and play 0x0EC6 on him (0x0D29 n7 -> n6 Respawn -> n5 0x67 -> n58 PlayScript; 0x0F45 and 0x194F
// the same): a PhaseOut (n0) under a 2.25 s Wait (n1), the same hold as the 0x00CB Mercy's Resurrect brings. The server also
// holds the body invincible for reviveInvincibleFor (holdRevived). Both are on at the revive and at 2.0 s, and off 2.5 s after.
func TestARetributionRevivedPlayerIsPhasedOutForAMoment(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.runToPlay()
	a.live(4, p, q)
	f := p.feet()
	q.mover.Position = [3]float64{f[0] + 20, f[1], f[2]}
	a.live(1, p, q)
	a.m.combat.Kill(p, nil)
	a.live(3, p, q)
	if !a.m.combat.IsDead(p) {
		t.Fatal("the player is not down")
	}
	q.mover.Position = [3]float64{f[0] + 1, f[1], f[2]}
	for i := 0; i < 800 && a.m.combat.IsDead(p); i++ {
		a.live(0.0125, p, q)
	}
	if a.m.combat.IsDead(p) {
		t.Fatal("not revived with a teammate by him")
	}
	a.live(0.1, p, q)
	phased := func() bool { on, _ := nodes.PhasedOut(p.bodyScript.Comp, a.m.deps.Names); return on }
	if !phased() {
		t.Error("0.1 s after the revive the player is not phased out (0x0EC6 n0)")
	}
	if !a.m.combat.Invincible(p.body) {
		t.Error("the revived body is not held invincible by the server (holdRevived)")
	}
	a.live(1.9, p, q)
	if !phased() {
		t.Error("2.0 s after the revive the player is not phased out, want 0x0EC6's 2.25 s Wait still on")
	}
	a.live(0.5, p, q)
	if phased() {
		t.Error("2.5 s after the revive the player is still phased out, want 0x0EC6's 2.25 s Wait over")
	}
	if a.m.combat.Invincible(p.body) {
		t.Error("2.5 s after the revive the body is still held invincible, want holdRevived's 2.25 s over")
	}
}

// Catches: a mission player Mercy resurrects who can be hurt the moment he stands. Her Resurrect sends 0x686 to him (0x00CA n22
// -> n25), and his team body script respawns him and sends himself 0x67 and 0x6B (0x0D29 n10 -> n12 -> n11 -> n13 -> n14 -> n15;
// 0x0F45 and 0x194F n9 -> .. -> n14), on which his 0x01C7 n34 -> n32 plays 0x00CB: a PhaseOut (n0) under a 2.25 s Wait (n1).
// Retail brings the same body back; the server makes a new one for a mission's revive, so the messages reached the replaced
// body's statescript (forwardRevived). Mercy stands 4.5 m off, out of reach of the teammate revive (0x125B), which the test
// checks did not fill. Phased out 0.1 s and 2.0 s after the revive, not 2.5 s after.
func TestAMercyResurrectedRetributionPlayerIsPhasedOutForAMoment(t *testing.T) {
	a, victim, mercy := mercyRetributionBench(t)
	f := victim.feet()
	mercy.mover.Relocate([3]float64{f[0], f[1], f[2] - 4.5})
	a.live(1, victim, mercy)
	a.m.combat.Kill(victim, nil)
	a.live(1.5, victim, mercy)
	if !a.m.combat.IsDead(victim) {
		t.Fatal("the player is not down")
	}
	old := victim.body
	for i := 0; i < 400 && a.m.combat.IsDead(victim); i++ {
		aim := victim.feet()
		aim[1] += 0.3
		yaw, pitch := symAimAt(a, mercy, aim)
		press := 0
		if i == 0 {
			press = btnAbility2
		}
		at := mercy.mover.Position
		mercy.TakeCommands([]commands.Command{{Frame: commandsOf(mercy) + 1, Subframe: commands.NoSubframe, Yaw: yaw, Pitch: pitch, Buttons: press}})
		victim.TakeCommands([]commands.Command{{Frame: commandsOf(victim) + 1, Subframe: commands.NoSubframe}})
		a.step()
		mercy.mover.Position, mercy.mover.Velocity = at, [3]float64{}
	}
	if a.m.combat.IsDead(victim) {
		t.Fatal("Mercy's Resurrect did not bring the player back in 6.4 s")
	}
	if victim.body == old {
		t.Fatal("the revive kept the body: the mission's revive makes a new one, which this test is about")
	}
	if got := victim.bodyScript.Comp.EntityVar(reviveProgress, false); got != nil && toF(got) > 0 {
		t.Fatalf("the teammate revive filled to %v: the revive was not Mercy's", got)
	}
	a.live(0.1, victim, mercy)
	phased := func() bool { on, _ := nodes.PhasedOut(victim.bodyScript.Comp, a.m.deps.Names); return on }
	if !phased() || victim.bodyScript.Comp.Running(0x00CB) == nil {
		t.Errorf("0.1 s after Mercy's Resurrect: phased out %v, 0x00CB running %v, want both (0x00CB n0 by 0x01C7 n32)", phased(), victim.bodyScript.Comp.Running(0x00CB) != nil)
	}
	a.live(1.9, victim, mercy)
	if !phased() {
		t.Error("2.0 s after Mercy's Resurrect the player is no longer phased out, want 0x00CB's 2.25 s Wait (n1) running")
	}
	a.live(0.5, victim, mercy)
	if phased() {
		t.Error("2.5 s after Mercy's Resurrect the player is still phased out, want 0x00CB's 2.25 s Wait over")
	}
}

// mercyRetributionBench is an All Heroes Retribution in its play stage with a second player of team 0 on Mercy.
func mercyRetributionBench(t *testing.T) (a *bench, victim, mercy *Player) {
	t.Helper()
	a, victim = retributionBench(t, guidname.CardRetributionAllHeroesNormal)
	mercy = a.join(2, "Mercy", 0)
	a.spawn(mercy)
	for waited := 0.0; !mercy.picked.IsSet(); waited += 0.5 {
		if waited > 150 {
			t.Fatal("the Mercy pick was never taken")
		}
		if a.m.mode.Comp.Running(archives.MovieGraph) == nil {
			a.pick(mercy, guidname.HeroMercy)
		}
		a.run(0.5)
	}
	a.runToPlay()
	if mercy.hero.GUID != guidname.HeroMercy {
		t.Fatalf("the second player plays %X, not Mercy", mercy.hero.GUID)
	}
	a.live(4, victim, mercy) // 0x100B n122 sets #10335e 3 s into the play stage
	return a, victim, mercy
}
