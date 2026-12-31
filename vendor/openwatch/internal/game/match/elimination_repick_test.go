// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// eliminationRound is an Elimination match of two in its first round, both playing chargeHero.
func eliminationRound(t *testing.T) (a *bench, re, foe *Player) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapEcopointAntarctica, guidname.ModeElimination, "", false, []int{3, 3})
	if !ok {
		t.Skip("no Elimination data")
	}
	a = newBenchWith(t, game, nil)
	if a.m.modePlay.mode == nil {
		t.Fatal("no mode script")
	}
	var ps []*Player
	for i := 0; i < 2; i++ {
		p := a.join(uint64(i+1), string(rune('A'+i)), i%2)
		a.spawn(p)
		a.pick(p, chargeHero)
		ps = append(ps, p)
	}
	for sec := 0; sec < 90 && modeStage(a) < stageRound; sec++ {
		a.run(1)
	}
	if got := modeStage(a); got != stageRound {
		t.Fatalf("stage %d after 90 s, want the round (%d)", got, stageRound)
	}
	return a, ps[0], ps[1]
}

// nextEliminationRound runs until p has a body in the next round, calling noBody (nil: nothing) once the reset took the old one.
func nextEliminationRound(t *testing.T, a *bench, p *Player, noBody func()) {
	t.Helper()
	for sec := 0; sec < 20 && modeStage(a) == stageRound; sec++ {
		a.run(1)
	}
	dropped := false
	for i := 0; i < 60*62; i++ {
		a.step()
		if !p.hasBody && !dropped {
			dropped = true
			if noBody != nil {
				noBody()
			}
		}
		if dropped && p.hasBody && modeStage(a) == stageRound {
			break
		}
	}
	if !dropped || !p.hasBody {
		t.Fatalf("no next round's body (dropped %v, body %v, stage %d)", dropped, p.hasBody, modeStage(a))
	}
}

// A hero picked during an Elimination round is the hero of the next round: the round's reset drops the pawn, and the next
// round's StateHero (0xC90 n254, Hero := LockedHeroSelection from n21) makes the controller's locked pick, which n21 computes
// from HeroOf when the pick cannot be used. Stock HeroOf reads the hero record of component 75 at
// +0xd0, which the possession leaves in place while there is no pawn; answered 0 without a body, the next round brought back the
// first pick (sweep md1/md2: Necropolis, .hero Reaper then Junkrat again).
func TestAnEliminationRePickKeepsTheNewHeroNextRound(t *testing.T) {
	t.Parallel()
	a, re, foe := eliminationRound(t)
	a.m.SwitchHero(re, strikeHero)
	for i := 0; i < 5*62 && re.hero.GUID != strikeHero; i++ {
		a.step()
	}
	if re.hero.GUID != strikeHero || !re.hasBody {
		t.Fatalf("the re-pick made no body of the new hero (hero %X, body %v)", re.hero.GUID, re.hasBody)
	}
	a.run(1)
	a.m.combat.Kill(re, foe)
	nextEliminationRound(t, a, re, nil)
	if re.hero.GUID != strikeHero {
		t.Errorf("the next round made hero %X, want the re-pick %X", re.hero.GUID, strikeHero)
	}
}

// Catches (review of #638): a hero picked while dead in an Elimination round not used in the next one, which made the hero that died.
// The round's reset drops the dead body, and from then on HeroOf answered the old hero for the pick. A later pick wins.
func TestAnEliminationPickMadeWhileDeadComesNextRound(t *testing.T) {
	t.Parallel()
	for name, later := range map[string]bool{"while dead": false, "and another with no body": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, re, foe := eliminationRound(t)
			want := heroNamed(t, "Ana")
			a.m.combat.Kill(re, foe)
			a.run(1)
			a.pick(re, want)
			var noBody func()
			if later {
				want = heroNamed(t, "Zenyatta")
				noBody = func() {
					a.pick(re, want)
					if re.picked.IsSet() { // the team's hero limit would count it
						t.Error("the pick made while dead still stands beside the later one")
					}
				}
			}
			nextEliminationRound(t, a, re, noBody)
			if re.hero.GUID != want || re.picked.IsSet() {
				t.Errorf("the next round made %s (a pick left %v), want %X, the last pick", re.hero.Name, re.picked.IsSet(), want)
			}
		})
	}
}
