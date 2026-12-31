// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
)

// A Tutorial training bot's hit volumes stand where its client draws it: the Visor phase's bots (body 0x14D2, spawner 0x1CF5)
// run no presentation graph 0xBA8 (their body lists 0x33, 0xBE2, 0xA5B and 0x2206 only), so they have no armed flag, and in the
// bind pose the model's root sits 0.5 m low (head 1.48 m over the feet against 1.98 in every clip the bots' set plays). The client
// poses them in their set's base clip like any body (match.entityPose). Catches: the bind pose for a bot with no pose graph (user
// playtest 2026-11-03, cd4161a4: "training bots' hitboxes don't match where I shoot").
func TestATutorialBotsHitVolumesStandInItsSetsBaseClip(t *testing.T) {
	t.Parallel()
	w := walkBench(t)
	w.m.spawnAI(guidname.IdentifierSpawnerTutorialBot172)
	w.idle(0.5, nil)
	var b = w.m.bots[len(w.m.bots)-1]
	if b.Body != guidname.EntityTrainingBot170 {
		t.Fatalf("the spawner made body %X", b.Body)
	}
	var head *combat.Volume
	volumes := (arena{w.m}).BotVolumes(b)
	for i := range volumes {
		if volumes[i].Head {
			head = &volumes[i]
		}
	}
	if head == nil {
		t.Fatalf("the bot has no head volume: %d volumes", len(volumes))
	}
	if y := (head.A[1] + head.B[1]) / 2; y < 1.8 {
		t.Fatalf("the bot's head is %.2f m over its feet (pose %X), the bind pose's; its set's base clip has it at 1.98", y, w.m.botPose(b))
	}
}

// A bot whose script is not made (none yet, or a failed one) still stands in its model's set's base clip: the client's model
// component plays the set its definition names whatever the bot runs, as a body's script starts with it (driver body.go,
// AnimSets[0]). Catches: botPose's bind pose for a bot with no script, its volumes 0.87 m off (set 0x5A8 base clip 0x3920 against
// the bind pose; the sweep of p110_tuvisor over every definition's model, set and base clip).
func TestABotWithNoScriptStandsInItsModelsSetsBaseClip(t *testing.T) {
	t.Parallel()
	w := walkBench(t)
	w.m.spawnAI(guidname.IdentifierSpawnerTutorialBot172)
	w.idle(0.5, nil)
	b := w.m.bots[len(w.m.bots)-1]
	delete(w.m.guns, b)
	if pose := w.m.botPose(b); pose != guidname.ClipBotBase {
		t.Fatalf("a scriptless bot of body %X stands in %X, want its set 0x5A8's base clip 0x3920", b.Body, pose)
	}
}
