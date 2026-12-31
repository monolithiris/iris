// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/runtime"
)

func TestThePracticeRangeControllerUsesItsAuthoredFireButton(t *testing.T) {
	t.Parallel()
	m := newBenchWith(t, practice([2]int{1, 1}), nil).m
	input := m.deps.Names.AI().FireInput
	for _, b := range m.bots {
		if !b.Shooter() {
			continue
		}
		br := m.brainOf(b)
		if br == nil {
			t.Fatalf("the shooter %08X has no controller", b.Entity)
		}
		if got := br.buttons[input]; got != commands.Fire {
			t.Fatalf("the shooter's controller maps input %X to %X, want primary fire", input, got)
		}
		return
	}
	t.Fatal("no stock shooter in the Practice Range")
}

func TestATrainingBotFiresFromItsGraphWithoutShooterSpawner(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	const armedBody = 0x0400000000001403
	var bot *bots.Bot
	for _, b := range m.bots {
		if b.Body == armedBody && len(b.Graphs()) == 0 {
			bot = b
			break
		}
	}
	if bot == nil {
		t.Fatal("no stationary training bot with the shooter's body")
	}
	a.run(0.1)
	br, gun := m.brainOf(bot), m.gunOf(bot)
	if br == nil || gun == nil {
		t.Fatal("no controller or body StateScript for the training bot")
	}
	inst := br.script.Comp.Launch(runtime.Launch{Graph: m.deps.Graphs.Graph(0xB92), Sender: bot.NoticeEntity})
	if inst == nil || br.script.Comp.SendMessageTo(inst, runtime.Delivery{Message: m.deps.Names.AI().Spawned, Sender: bot.NoticeEntity}) == 0 {
		t.Fatal("the authored shooter graph did not take Spawned")
	}
	for range 500 {
		a.step()
		if len(gun.script.Comp.Shots) != 0 {
			t.Fatal("combat did not consume the training bot's authored volley")
		}
		if gun.fired != 0 {
			return
		}
	}
	t.Fatal("the authored shooter graph did not fire")
}

// A shooter's shots leave from the guns its volley names, the model's hard points 5 and 7 (one each side) placed under the
// bot's armed pose, and turn in toward its facing's line; two shots leave from both sides. vm's
// TestAShooterFiresAlongItsFacingFromItsGunsInTurn, each shot's start taken
// back along its direction to the guns' reach, as this tree's rocket keeps no start.
func TestAShooterFiresFromTheHardPointsItsVolleyNames(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	var shooter *bots.Bot
	for _, b := range a.m.bots {
		if b.Shooter() {
			shooter = b
			break
		}
	}
	if shooter == nil {
		t.Skip("no shooter in the data")
	}
	var shots []*combat.Rocket
	seen := map[*combat.Rocket]bool{}
	for i := 0; i < 900 && len(shots) < 2; i++ {
		a.step()
		gun := a.m.guns[shooter]
		for _, r := range a.m.combat.Rockets() {
			if gun != nil && r.Shooter == combat.Combatant(gun) && !seen[r] {
				seen[r] = true
				shots = append(shots, r)
			}
		}
	}
	if len(shots) < 2 {
		t.Fatalf("the shooter fired %d shots", len(shots))
	}
	if pose := a.m.botPose(shooter); pose != a.m.deps.Names.BotPoses().ArmedClip {
		t.Fatalf("the shooter stands in %X, want the armed pose", pose)
	}
	yaw := shooter.Yaw * 2 * math.Pi / 65536
	sin, cos := math.Sin(yaw), math.Cos(yaw)
	side := func(v combat.Vec) float64 { return v[0]*cos - v[2]*sin }
	ahead := func(v combat.Vec) float64 { return v[0]*sin + v[2]*cos }
	var guns [2]props.Vec
	for k, hard := range []uint64{props.HardpointKind<<48 | 5, props.HardpointKind<<48 | 7} {
		at, ok := a.m.botNode(shooter, hard)
		if !ok {
			t.Fatalf("the shooter's model has no hard point %#x", hard)
		}
		guns[k] = at
	}
	t.Logf("the guns under the armed pose: %v", guns)
	if guns[0][0]*guns[1][0] >= 0 {
		t.Fatalf("the guns %v are not one each side", guns)
	}
	var froms []float64
	for _, r := range shots {
		rel := combat.Vec{r.Position[0] - shooter.Position[0], r.Position[1] - shooter.Position[1], r.Position[2] - shooter.Position[2]}
		// back along the direction to the guns' reach ahead of the bot
		back := (ahead(rel) - float64(guns[0][2])) / ahead(r.Direction)
		start := combat.Vec{rel[0] - r.Direction[0]*back, rel[1] - r.Direction[1]*back, rel[2] - r.Direction[2]*back}
		from := side(start)
		k := 0
		if math.Abs(from-float64(guns[1][0])) < math.Abs(from-float64(guns[0][0])) {
			k = 1
		}
		if math.Abs(from-float64(guns[k][0])) > 0.01 || math.Abs(start[1]-float64(guns[k][1])) > 0.05 {
			t.Errorf("a shot left from %.3f m to the side and %.3f m up, want the gun at %v", from, start[1], guns[k])
		}
		if turn := side(r.Direction); turn*from >= 0 {
			t.Errorf("a shot from %.2f m to the side turned %.3f, not in toward the facing's line", from, turn)
		}
		froms = append(froms, from)
	}
	if froms[0]*froms[1] > 0 {
		t.Errorf("two shots left the same side (%.2f, %.2f)", froms[0], froms[1])
	}
}

// The sight test's centre hard point of a training bot (0x01 of its model, the bind pose) is over its feet within its body,
// as the match places it for the searches and STUConfigVarGetEntityHardPointPosition (searchWorld.HardPoint); a made-up entity has none.
func TestABotsCentreHardPointIsPlacedOverItsFeet(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	if len(a.m.bots) == 0 {
		t.Skip("no training bots in the data")
	}
	b := a.m.bots[0]
	w := searchWorld{a.m}
	at, ok := w.HardPoint(b.Entity, a.m.deps.Names.Sight().Centre)
	if !ok {
		t.Fatalf("bot %08X has no centre hard point", b.Entity)
	}
	f, _ := w.Facts(b.Entity)
	if up := at[1] - b.Position[1]; up <= 0 || up >= f.Height || math.Hypot(at[0]-b.Position[0], at[2]-b.Position[2]) > f.Radius {
		t.Errorf("the centre hard point %v is not within the bot at %v (height %.2f, radius %.2f)", at, b.Position, f.Height, f.Radius)
	}
	if _, ok := w.HardPoint(0x7FFFFFF0, a.m.deps.Names.Sight().Centre); ok {
		t.Error("an entity the match does not know has a hard point")
	}
}
