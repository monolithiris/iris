// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/guidname"
)

// spawnedLog keeps the match's info lines that tell a body "spawned" (tellSpawned).
type spawnedLog struct {
	parentRuleLog
	mu    sync.Mutex
	lines []string
}

func (l *spawnedLog) Infof(format string, args ...any) {
	if msg := fmt.Sprintf(format, args...); strings.Contains(msg, "is told spawned") {
		l.mu.Lock()
		l.lines = append(l.lines, msg)
		l.mu.Unlock()
	}
}

// Catches: a hero brought back by the respawn timer (the Practice Range, any mode without a controller's respawn order) was never
// told the engine's "spawned" (game message 0x13): only a controller's order sent it, so 0x1CB's respawn presentation, the weapon
// graphs' refill and D.Va's new mech (0x26A n6) never began after a timer respawn. Over three heroes the hero kills itself as in a
// kill volume and, after the respawn wait, the new body's statescript takes "spawned" in some node.
func TestATimerRespawnTellsTheNewBodySpawned(t *testing.T) {
	t.Parallel()
	for _, hero := range []uint64{guidname.HeroTracer, chargeHero, strikeHero} {
		t.Run(fmt.Sprintf("%X", hero), func(t *testing.T) {
			t.Parallel()
			log := &spawnedLog{parentRuleLog: parentRuleLog{t}}
			a := newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) { d.Log = log })
			p := a.join(1, "blue", 0)
			a.spawn(p)
			a.pick(p, hero)
			for i := 0; i < 30*62 && (!p.hasBody || p.hero.GUID != hero); i++ {
				a.step()
			}
			if !p.hasBody {
				t.Fatal("no body of the pick")
			}
			a.run(1)
			if err := a.m.KillSelf(p); err != nil {
				t.Fatalf("kill: %v", err)
			}
			old := p.body
			a.run(a.m.respawn + 2)
			if p.body == old || a.m.combat.IsDead(p) {
				t.Fatalf("no respawn after %.1f s (body %08X, dead %v)", a.m.respawn+2, p.body, a.m.combat.IsDead(p))
			}
			want := fmt.Sprintf("body %08X is told spawned", p.body)
			for _, line := range log.lines {
				if strings.Contains(line, want) && !strings.Contains(line, "(0 nodes") {
					return
				}
			}
			t.Errorf("the respawned body %08X was not told spawned in any node (told: %q)", p.body, log.lines)
		})
	}
}
