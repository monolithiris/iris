// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// panelGraphs are the missions' copies of the TEAM SCORE panel (0x1462 Retribution, 0x1951 Storm Rising): each gates its
// presenter on 0x717 not being held (0x1462 n41, 0x1951 n36, client-only) and IsModeLiveGame.
var panelGraphs = []int{0x1462, 0x1951}

// hideOn reports whether the client was sent the mode's hold of 0x717 on (the stage graph's remote send, lineupHide).
func hideOn(a *bench, v *clientview.Client) bool {
	hide := lineupHide(a.m.mode.StageInstance())
	if hide == nil {
		a.t.Fatal("the mode's stage graph holds no remote 0x717")
	}
	return v.State(GameModeEntity, hide.Inst.Graph.Index, hide.Node.State)
}

// panelShown is the client's panel by its gate: the panel graph's instance on the mode entity and 0x717 not held. The gate's
// nodes are client-only, which the model does not run (package clientview), so the test reads the hold the client was sent:
// no other holder of 0x717 in the data is on at these moments (the movie's 0x13A6 n3 ends with the movie; the rest are the
// end of the match, a special's cut-scene and other modes').
func panelShown(a *bench, v *clientview.Client) bool {
	for _, g := range panelGraphs {
		if v.Instance(GameModeEntity, g) != 0 {
			return !hideOn(a, v)
		}
	}
	return false
}

// Catches: the TEAM SCORE panel drawn at a mission's line-up (the owner's play; the original's frames have none there). The
// server holds the HUD's hide (0x717) from the mode's line-up message 0xA0F to the play stage, on the client as the mode's
// stage graph's own remote send of it, and lets it go at the first tick of play, when the panel shows. Retribution and Storm
// Rising through the one path; Uprising, whose mode holds no 0xA0F, never gets it.
func TestAMissionsLineUpHidesTheHUDUntilPlay(t *testing.T) {
	missions := []struct {
		name  string
		bench func(t *testing.T) (*bench, *Player)
	}{
		{"Retribution", func(t *testing.T) (*bench, *Player) { return retributionBench(t, guidname.CardRetributionStoryNormal) }},
		{"Storm Rising", func(t *testing.T) (*bench, *Player) {
			a, p := newStormRisingStory(t)
			a.spawn(p)
			return a, p
		}},
	}
	for _, mission := range missions {
		t.Run(mission.name, func(t *testing.T) {
			a, p := mission.bench(t)
			v := viewOf(t, a, p)
			a.ackDelay(p, pingTrip, nil)
			lineup := 0
			for ticks := 0; a.m.stage() < a.m.playStage(); ticks++ {
				if ticks > 200*30 {
					t.Fatalf("the mode graph is at stage %d 200 s in", a.m.stage())
				}
				if a.m.mode.Comp.Running(archives.MovieGraph) != nil && ticks%30 == 0 {
					skipMovie(a)
				}
				if a.m.lineupAcceptsPicks() && expr.Truthy(v.Var(p.entity, 0, heroselect.SelectShown)) {
					lineup++
					if !hideOn(a, v) || panelShown(a, v) {
						t.Fatalf("at the line-up (stage %d) the client has the hide %v and the panel %v", a.m.stage(), hideOn(a, v),
							panelShown(a, v))
					}
				}
				if ticks%30 == 0 {
					a.pickLineup()
				}
				a.step()
			}
			if lineup == 0 {
				t.Fatal("the client never had the line-up")
			}
			if lineupHide(a.m.mode.StageInstance()).Active {
				t.Fatal("the server holds the hide at the first tick of play")
			}
			for range observers.LazyTicks { // the mode entity's next frame
				a.step()
			}
			if hideOn(a, v) || !panelShown(a, v) {
				t.Fatalf("a frame into play (stage %d) the client has the hide %v and the panel %v", a.m.stage(), hideOn(a, v),
					panelShown(a, v))
			}
		})
	}
}

// Catches: the line-up's hide on a mission whose mode holds no line-up message 0xA0F (Uprising: the ordinary hero select, whose
// own screen 0x288B n162 a held 0x717 would hide through #7265 and n124).
func TestAMissionWithNoLineUpGetsNoHUDHide(t *testing.T) {
	a, _ := uprisingBench(t)
	ticks := 0
	for ; a.m.stage() < a.m.playStage(); ticks++ {
		if ticks > 200*30 {
			t.Fatalf("the mode graph is at stage %d 200 s in", a.m.stage())
		}
		if ticks%30 == 0 {
			if a.m.mode.Comp.Running(archives.MovieGraph) != nil {
				skipMovie(a)
			}
			a.pickLineup()
		}
		if a.m.mode.Raised(lineupMessage) {
			t.Fatal("Uprising's mode holds the line-up message")
		}
		if hide := lineupHide(a.m.mode.StageInstance()); hide != nil && hide.Active {
			t.Fatalf("the HUD's hide is held at stage %d", a.m.stage())
		}
		a.step()
	}
	if ticks == 0 {
		t.Fatal("the mission began in its play stage")
	}
}

// skipMovie delivers the two messages of 0x1195's vote wait together to advance directly past the movie.
func skipMovie(a *bench) {
	for _, message := range []uint64{guidname.MessageMovieEnds, guidname.MessageMovieSwitchEnds} {
		a.m.modeMessage(message, &runtime.Params{ByID: map[int]expr.Value{}}, GameModeEntity)
	}
}
