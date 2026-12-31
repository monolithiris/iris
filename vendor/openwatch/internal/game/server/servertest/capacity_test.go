// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/gamehost"
	"openwatch/internal/logx"
)

func fullSpec() gamehost.MapSpec {
	return gamehost.MapSpec{MapGUID: guidname.MapTempleOfAnubis, ModeGUID: guidname.ModeAssault, ModeName: "Assault", TeamSizes: [2]int{6, 6}}
}

// playersOf are twelve players of no other match.
func playersOf(match int) []gamehost.PlayerSpec {
	specs := make([]gamehost.PlayerSpec, 12)
	for i := range specs {
		specs[i] = gamehost.PlayerSpec{Account: uint64((match+1)*100 + i), Name: fmt.Sprintf("M%dP%d", match, i), Team: i % 2}
	}
	return specs
}

// A machine holds so many full matches: the next one is refused before any of it is made, says why, and leaves the running ones be;
// once one has ended, there is room again.
func TestAMatchTheMachineCannotHoldIsRefused(t *testing.T) {
	f := &servertest.Factory{}
	s := server.New(server.Config{Host: "127.0.0.1", NewMatch: f.NewMatch, Log: logx.New(io.Discard), Capacity: server.Capacity{Cores: 4, FullMatchCores: 1.5, Share: 0.75}})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var ids []gamehost.MatchID
	var first []gamehost.Handoff
	for m := 0; m < 2; m++ {
		handoffs, err := s.CreateMatch(ctx, fullSpec(), playersOf(m), 0)
		if err != nil {
			t.Fatalf("match %d of the 2 that 4 cores hold: %v", m, err)
		}
		ids = append(ids, handoffs[0].Match)
		if m == 0 {
			first = handoffs
		}
	}
	before := len(f.Made())
	_, err := s.CreateMatch(ctx, fullSpec(), playersOf(2), 0)
	if !errors.Is(err, gamehost.ErrAtCapacity) {
		t.Fatalf("the third match of 4 cores at 1.5 each: %v, want ErrAtCapacity", err)
	}
	if !strings.Contains(err.Error(), "cores") {
		t.Errorf("the refusal does not say what ran out: %q", err)
	}
	if got := len(f.Made()); got != before {
		t.Errorf("a refused match was made: %d matches, had %d", got, before)
	}
	for _, id := range ids {
		if _, err := s.Lineup(ctx, id); err != nil {
			t.Errorf("a running match after the refusal: %v", err)
		}
	}
	for _, h := range first { // its players all gone, the match ends
		if err := s.ReleaseHandoff(ctx, h.Conn); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, err = s.CreateMatch(ctx, fullSpec(), playersOf(3), 0)
		if err == nil {
			break
		}
		if !errors.Is(err, gamehost.ErrAtCapacity) || time.Now().After(deadline) {
			t.Fatalf("after a match ended, a new one: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The first match always runs: a machine smaller than one full match is still better than no match.
func TestTheFirstMatchIsNeverRefused(t *testing.T) {
	f := &servertest.Factory{}
	s := server.New(server.Config{Host: "127.0.0.1", NewMatch: f.NewMatch, Log: logx.New(io.Discard), Capacity: server.Capacity{Cores: 1, FullMatchCores: 1.5, Share: 0.75}})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := s.CreateMatch(ctx, fullSpec(), playersOf(0), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateMatch(ctx, fullSpec(), playersOf(1), 0); !errors.Is(err, gamehost.ErrAtCapacity) {
		t.Fatalf("the second match on 1 core: %v", err)
	}
}

// A match for a few seats reserves its share of a full match: a Practice Range does not take the room of a twelve-player match.
func TestASmallMatchTakesItsShare(t *testing.T) {
	f := &servertest.Factory{}
	s := server.New(server.Config{Host: "127.0.0.1", NewMatch: f.NewMatch, Log: logx.New(io.Discard), Capacity: server.Capacity{Cores: 2, FullMatchCores: 1.5, Share: 0.75}})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	practice := gamehost.MapSpec{MapGUID: guidname.MapTempleOfAnubis, ModeGUID: guidname.ModeAssault, ModeName: "Assault", TeamSizes: [2]int{1, 0}}
	for m := 0; m < 4; m++ {
		specs := []gamehost.PlayerSpec{{Account: uint64(m + 1), Name: fmt.Sprintf("P%d", m)}}
		if _, err := s.CreateMatch(ctx, practice, specs, 0); err != nil {
			t.Fatalf("one-seat match %d on 1.5 usable cores: %v", m, err)
		}
	}
	if _, err := s.CreateMatch(ctx, fullSpec(), playersOf(5), 0); !errors.Is(err, gamehost.ErrAtCapacity) {
		t.Fatalf("a full match with 0.5 of 1.5 cores reserved already: %v", err)
	}
}
