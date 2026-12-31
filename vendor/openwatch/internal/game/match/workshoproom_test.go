// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server"
	"openwatch/internal/game/workshop"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// An imported Workshop preset can run and populate GameSetup on a host without a text source.
func TestARoomsWorkshopScriptRunsInItsMatch(t *testing.T) {
	t.Parallel()
	const eliminationMode, ecopointMap = 0x0230000000000009, 0x08000000000006D1
	base := testDeps(t)
	game, ok := base.Maps.Find(ecopointMap, eliminationMode, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Elimination data")
	}
	raw, err := os.ReadFile(filepath.Join("..", "workshop", "testdata", "synthetic_arena.txt"))
	if err != nil {
		t.Fatal(err)
	}
	src := gamedatatest.Source(t)
	deps := *base
	deps.Log = parentRuleLog{t}
	deps.Bots = &bots.Table{}
	deps.Workshop = &WorkshopSource{Open: func() (workshop.Opener, error) { return src, nil }}
	prepared, err := deps.PrepareWorkshop(nil, string(raw))
	if err != nil {
		t.Fatal(err)
	}
	deps.Workshop = nil
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}, acked: map[*Player]int{}}
	c := CustomOf(gamehost.MapSpec{Custom: true, WorkshopNative: prepared})
	a.m = NewCustom(&deps, game, 7, c, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	if a.m.workshop == nil {
		t.Fatal("the room's script was not compiled into its match")
	}
	p := a.join(1, "A", 0)
	gs := jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(a.m.InstanceMessage(p), "+0x80"), "+0x0"), "+0x0")
	if jamcodec.StringAt(gs, "+0x110") == "" {
		t.Fatal("20300 GameSetup +0x110 holds no compact text")
	}
	back, err := workshop.SetupTree(gs)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Rules) != 7 {
		t.Fatalf("20300 GameSetup holds %d rules, want synthetic_arena.txt's 7", len(back.Rules))
	}
}

func TestWorkshopResultPlaysOnlyTheCurrentMatchPOTG(t *testing.T) {
	base := testDeps(t)
	game, ok := base.Maps.Find(guidname.MapTempleOfAnubis, guidname.ModeAssault, "Assault", false, []int{1, 1})
	if !ok {
		t.Fatal("no Temple of Anubis Assault data")
	}
	previous, players, codec := highlightBench(t, 2)
	owner, other := players[0], players[1]
	previous.m.takeOrder(potgOrder(owner.body, guidname.PotgResurrection, 40))
	previous.m.takeOrder(potgOrder(other.body, guidname.PotgResurrection, 60))
	previous.run(3)
	if _, err := previous.m.SetRemainingTime(owner, 1); err != nil {
		t.Fatal(err)
	}
	previous.run(12)
	saved := sentOf(previous, owner, reel.HighlightID)
	if len(saved) != 1 {
		t.Fatalf("the previous match sent %d personal highlights, want 1", len(saved))
	}

	src := gamedatatest.Source(t)
	source := &WorkshopSource{Open: func() (workshop.Opener, error) { return src, nil }}

	for _, outcome := range []struct {
		name, action string
		winner       int
	}{
		{"victory", "Declare Team Victory(Team 1)", 0},
		{"draw", "Declare Match Draw", nodes.NoWinner},
	} {
		for _, scored := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/scored=%t", outcome.name, scored), func(t *testing.T) {
				a := newCustomBench(t, game, Custom{On: true})
				a.m.deps.Messages, a.m.deps.Workshop = codec, source
				a.m.deps.Settings.AssembleSeconds = 2
				p := a.join(other.account, other.name, 0)
				q := a.join(owner.account, owner.name, 1)
				for _, player := range []*Player{p, q} {
					a.spawn(player)
					a.pick(player, strikeHero)
				}
				a.m.StartGameMode()
				a.onTick = func() {
					a.m.RemoteMovements(p)
					a.m.RemoteMovements(q)
				}
				for limit := a.now + 90; a.now < limit && (modeStage(a) != stageRound || !q.hasBody); {
					a.skipIdle(p, 1, 2)
					a.step()
				}
				if modeStage(a) != stageRound || !q.hasBody {
					t.Fatalf("the game did not start: stage %d, bodies %t %t", modeStage(a), p.hasBody, q.hasBody)
				}

				for _, player := range []*Player{p, q} {
					gameSetup, clear := -1, -1
					for i, packet := range a.boxes[player].sent {
						switch packet.id {
						case messages.GameStructID:
							if gameSetup == -1 {
								gameSetup = i
							}
						case reel.CandidateID:
							raw, err := codec.Encode(packet.id, packet.value)
							if err != nil {
								t.Fatal(err)
							}
							_, candidate, err := codec.ReadMessage(raw)
							if err != nil {
								t.Fatal(err)
							}
							fields := jamcodec.MessageAt(candidate, "+0x78")
							if clear >= 0 || candidate["+0x158"] != int64(0) || fields["+0x10"] != uint64(0) ||
								fields["+0x84"] != int64(-1) {
								t.Fatalf("%s entered with invalid POTG reset %v", player.name, candidate)
							}
							clear = i
						}
					}
					if gameSetup < 0 || clear <= gameSetup {
						t.Errorf("%s's game setup queued at %d, POTG reset at %d, want reset during game entry", player.name, gameSetup, clear)
					}
				}
				var loading *Player
				if scored {
					a.run(11)
					a.m.takeOrder(potgOrder(q.body, guidname.PotgResurrection, 40))
					a.run(3)
					loading = a.join(3, "Loading", 1)
				}
				payload, err := a.m.deps.PrepareWorkshop(nil, fmt.Sprintf(`rule("Declare the result")
{
	event { Ongoing - Global; }
	actions { %s; }
}`, outcome.action))
				if err != nil {
					t.Fatal(err)
				}
				prepared, err := compileNativeWorkshop(a.m.deps, payload)
				if err != nil {
					t.Fatal(err)
				}
				a.m.startWorkshop(prepared)
				var potgStep bool
				for limit := a.now + 30; a.now < limit && !potgStep; {
					a.step()
					potgStep = a.m.modePlay.mode.Comp.Running(0x282) != nil
				}
				if winner, named := a.m.wonBy(); !named || winner != outcome.winner {
					t.Fatalf("Workshop result = %d (%t), want %d", winner, named, outcome.winner)
				}
				if !potgStep {
					t.Fatal("the results sequence did not reach the POTG playback step")
				}
				a.run(1)
				var plays []jamcodec.Message
				for _, candidate := range sentOf(a, q, reel.CandidateID) {
					record := jamcodec.MessageAt(candidate, "+0x78")
					if jamcodec.UintAt(record, "+0x10") != 0 {
						plays = append(plays, record)
					}
				}
				highlights := sentOf(a, q, reel.HighlightID)
				if !scored {
					if len(plays) != 0 || len(highlights) != 0 {
						t.Fatalf("the unscored match sent %d players for POTG and %d highlights", len(plays), len(highlights))
					}
					return
				}
				if len(plays) != 1 || len(highlights) != 1 {
					t.Fatalf("the scored match sent %d candidates and %d personal highlights, want one each", len(plays), len(highlights))
				}
				potgID := plays[0]["+0x84"]
				highlight := jamcodec.MessageAt(highlights[0], "+0x78")
				highlightID := highlight["+0x84"]
				var kind2, kind3 bool
				for _, announcement := range sentOf(a, q, reel.AnnouncementID) {
					switch announcement["+0x94"] {
					case int64(reel.KindPOTG):
						kind2 = announcement["+0x98"] == potgID
					case int64(reel.KindHighlight):
						kind3 = announcement["+0x98"] == highlightID
					}
				}
				if potgID == highlightID || !kind2 || !kind3 {
					t.Fatalf("POTG ID %v (kind 2: %t), highlight ID %v (kind 3: %t)", potgID, kind2, highlightID, kind3)
				}
				a.spawn(loading)
				if got := sentOf(a, loading, reel.CandidateID); len(got) != 1 || jamcodec.MessageAt(got[0], "+0x78")["+0x84"] != potgID {
					t.Fatalf("the player who entered while results ran has candidates %v, want only the current match's POTG", got)
				}
			})
		}
	}
}
