// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/server"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/gamehost"
	"openwatch/internal/logx"
	"openwatch/internal/testutil"
)

// Catches: an in-place Restart (OW174_RESTART=inplace) that the game server refuses (ErrNoRestartInPlace) or makes under a
// new id the lobby does not know, a connected game named by the lobby that is not handed to the new match (no MapLoaded
// after its destroys), and an unnamed player's handoff that survives. Main's Server.RestartMatch, ported.
func TestARestartInPlaceRemakesTheMatchUnderItsIdWithTheNamedPlayers(t *testing.T) {
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	f := &servertest.Factory{}
	s := server.New(server.Config{Host: "127.0.0.1", NewMatch: f.NewMatch, Messages: codec, Log: logx.New(io.Discard)})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	spec := gamehost.MapSpec{MapGUID: guidname.MapTempleOfAnubis, ModeGUID: guidname.ModeAssault, ModeName: "Assault", TeamSizes: [2]int{6, 6}, Custom: true}
	a := gamehost.PlayerSpec{Account: 1, Name: "A", Team: 0}
	b := gamehost.PlayerSpec{Account: 2, Name: "B", Team: 1}
	handoffs, err := s.CreateMatch(ctx, spec, []gamehost.PlayerSpec{a, b}, 7)
	if err != nil {
		t.Fatal(err)
	}
	id := handoffs[0].Match
	g := servertest.NewGame(t, codec, s.Port(), handoffs[0])
	g.Connect()
	time.Sleep(200 * time.Millisecond)
	if err := s.RestartMatch(ctx, id, spec, []gamehost.PlayerSpec{a}); err != nil {
		t.Fatalf("RestartMatch: %v", err)
	}
	made := f.Made()
	if len(made) != 2 || made[1].ID() != id || made[1].Card() != 7 {
		t.Fatalf("%d matches made; the new one has id %v card %d, want the old id %v and card 7", len(made), made[1].ID(), made[1].Card(), id)
	}
	deadline := time.Now().Add(3 * time.Second)
	for made[1].Loaded() == 0 && time.Now().Before(deadline) {
		g.Receive(50 * time.Millisecond)
	}
	if made[1].Loaded() == 0 {
		t.Error("the named game was not handed to the restarted match (no MapLoaded)")
	}
	players := made[1].Players()
	if len(players) != 1 || players[0].Account() != 1 {
		t.Errorf("the restarted match has %d players, want A alone (B's handoff is dropped)", len(players))
	}
	if err := s.RestartMatch(ctx, gamehost.MatchID{99, 99}, spec, nil); !errors.Is(err, gamehost.ErrMatchEnded) {
		t.Errorf("RestartMatch of an unknown match: %v, want ErrMatchEnded", err)
	}
}
