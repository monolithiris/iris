// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
)

// strafingSoldier is a Soldier bot strafing right for 0.4 s after a second standing: about 1.4 m, his stride phase near 0.4 of the loop.
func strafingSoldier(t *testing.T) (*bench, *Player) {
	t.Helper()
	a, p := botPressBench(t)
	bot := spawnTestBot(t, a, p, "Soldier: 76", gamehost.BotEnemy)
	a.run(1)
	if _, err := a.m.PressWithBot(p, gamehost.BotPress{Which: gamehost.BotWhich{Team: gamehost.WhichEnemy}, Ticks: 70, Keep: true, Right: 127}); err != nil {
		t.Fatal(err)
	}
	a.run(0.4)
	return a, bot
}

// A walking body's record carries its biped block (world.BipedPose) with the stride phase it had before this tick's stepStrides, the
// one its hit volumes of the tick are posed at (recordStride): on the ground, with input, in the moving category.
func TestAWalkingBotsRecordCarriesItsStridePhase(t *testing.T) {
	a, bot := strafingSoldier(t)
	before := bot.stride
	a.step()
	record := bot.shownMovement()
	b := record.Biped
	if !b.Present {
		t.Fatal("the walking bot's record has no biped block")
	}
	if bot.recordStride() != before || before == 0 {
		t.Fatalf("the tick's record phase is %v, the phase before its step %v", bot.recordStride(), before)
	}
	if sent := world.BipedOf(b.Block()).Phase; sent != world.StridePhase(before) {
		t.Errorf("the record carries phase %v, want %v (the byte of %v)", sent, world.StridePhase(before), before)
	}
	if b.Category != 0x15 || !b.Input || !b.Ground {
		t.Errorf("the walking bot's block is %+v", b)
	}
	tick := uint32(a.m.tick)
	whole, err := world.MovementRecord(record, &tick)
	if err != nil {
		t.Fatal(err)
	}
	plain := *record
	plain.Biped = world.BipedPose{}
	without, err := world.MovementRecord(&plain, &tick)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("a whole record: %d bits, %d without the block", whole.Len(), without.Len())
}

// A walking body's hit volumes stand at the stride phase its record carries (world.StridePhase of recordStride), where the client's
// rewind poses it: not at its clip's first frame. LIVE before
// the records carried the block (dll/probes/hitprobe.cpp hitshape, runs 20261115-050731 v0_soldier, -051638 w0_soldier, -052401
// long0): a strafing Soldier bot's leg capsules stood at 0.00 to 0.02 of his walk loops in every shot, the phase 0 the client's copy
// keeps with no block. Catches: hit volumes at the first frame, or at the unquantised drawn phase, while the record sends the block.
func TestAWalkingBotsHitVolumesStandAtItsRecordsStridePhase(t *testing.T) {
	a, bot := strafingSoldier(t)
	pose := a.m.entityPose(bot.body)
	if !pose.strided {
		t.Fatalf("the bot's clip %X does not stride: the bench no longer walks it", pose.clip)
	}
	definition := a.m.deps.Graphs.Bodies()[bot.bodyGUID()]
	at := func(phase float64) []combat.Volume {
		p := pose
		_, _, _, p.seconds, _ = a.m.deps.Models.BaseStride(pose.set, pose.category, pose.in, phase)
		return combat.VolumesOf(a.m.deps.Models.LayeredHitVolumes(definition.Model, p.layers()), combat.CritTableOf(a.m.deps.Graphs, bot.bodyGUID()))
	}
	off := func(got, want []combat.Volume) float64 {
		if len(got) != len(want) || len(want) == 0 {
			t.Fatalf("%d volumes, want %d", len(got), len(want))
		}
		worst := 0.0
		for i := range want {
			for k := 0; k < 3; k++ {
				worst = max(worst, math.Abs(got[i].A[k]-want[i].A[k]), math.Abs(got[i].B[k]-want[i].B[k]))
			}
		}
		return worst
	}
	freshVolumes = true
	defer func() { freshVolumes = false }()
	got := arena{a.m}.BodyVolumes(bot.body, bot.bodyGUID())
	phase := float64(world.StridePhase(bot.recordStride()))
	if worst := off(got, at(phase)); worst > 0.001 {
		t.Errorf("the walking bot's hit volumes are up to %.3f m off its record's phase %.3f", worst, phase)
	}
	if worst := off(got, at(0)); worst < 0.02 {
		t.Errorf("the hit volumes at phase %.3f are within %.3f m of the clip's first frame: the bench does not tell them apart", phase, worst)
	}
}
