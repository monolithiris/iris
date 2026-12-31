// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

// pastAssemble runs a scene's match through the mode graph's assemble stage (stage 1) with its countdown cut to a second
// (skipIdle, the admin phase-time path), so the picked heroes' bodies are made as in a live match once the assembly is over.
// s167: since a535e85f1 the world entry's 0x691 no longer moves a graph that left its waiting stage by its own rule (Control,
// Assault: stage 1 at 0.0 s) one stage on, so a scene's one second after the picks is still in the assemble stage, where the
// controller's StateHero makes no body yet. A match with no mode graph, or one past stage 1, is left as it is.
func pastAssemble(a *bench, p *Player) {
	a.t.Helper()
	for i := 0; i < 20*62 && modeStage(a) == 1; i++ {
		a.skipIdle(p, 1)
		a.step()
	}
	if modeStage(a) == 1 {
		a.t.Fatal("the mode graph is still in its assemble stage 20 s on")
	}
	a.run(0.5)
}
