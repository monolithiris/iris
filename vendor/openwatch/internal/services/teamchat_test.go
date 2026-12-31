// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package services_test

import (
	"path/filepath"
	"slices"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/services"
)

// connected is a logged-in client of an account, as the lobby registers it.
type connected struct{ account *accounts.Account }

func (c connected) Account() *accounts.Account { return c.account }

// teamChatSocial is a Social with the named accounts connected.
func teamChatSocial(t testing.TB, names ...string) (*services.Social, []*accounts.Account) {
	t.Helper()
	dir := t.TempDir()
	registry, err := accounts.NewRegistry(filepath.Join(dir, "profiles"), filepath.Join(dir, "template.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	s := services.NewSocial(registry, nil, nil, nil)
	var out []*accounts.Account
	for _, name := range names {
		a, err := registry.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		s.Register(a, connected{a})
		out = append(out, a)
	}
	return s, out
}

func memberNames(members []*accounts.Account) []string {
	var names []string
	for _, a := range members {
		names = append(names, a.Name)
	}
	slices.Sort(names)
	return names
}

// A team's chat channel holds the connected players of that team of that match and no one else: not the other team, not
// the same team of another match, not the server's bot. A new seat takes a player from one team's channel to the other's,
// or from another match's; leaving takes it out, but only for its own match; and a client that goes takes its seat along.
func TestATeamChatHoldsItsTeamOnly(t *testing.T) {
	s, players := teamChatSocial(t, "Alpha", "Bravo", "Charlie", "Delta")
	a, b, c, d := players[0], players[1], players[2], players[3]
	match, other := [2]uint64{0x11, 0x22}, [2]uint64{0x33, 0x44}
	blue := s.OpenTeamChat(match, 0, []*accounts.Account{a, b})
	red := s.OpenTeamChat(match, 1, []*accounts.Account{c})
	s.OpenTeamChat(other, 0, []*accounts.Account{d})
	if got := s.TeamChatOf(a); !slices.Equal(memberNames(s.ChannelMembers(got)), []string{"Alpha", "Bravo"}) {
		t.Fatalf("Alpha's team chat %v holds %v", got, memberNames(s.ChannelMembers(got)))
	}
	if blue["+0x10"] != services.ChannelTeam || blue["+0x14"] != 0 || red["+0x14"] != 1 {
		t.Fatalf("team channels %v and %v", blue, red)
	}
	if got := memberNames(s.ChannelMembers(red)); !slices.Equal(got, []string{"Charlie"}) {
		t.Fatalf("the other team's chat holds %v", got)
	}
	if got := memberNames(s.ChannelMembers(services.TeamChannel(match, 1))); !slices.Equal(got, []string{"Charlie"}) {
		t.Fatalf("the team channel a client sends holds %v", got)
	}

	left, joined := s.SetTeamChat(b, match, 1)
	if left["+0x14"] != 0 || joined["+0x14"] != 1 {
		t.Fatalf("the move left %v and joined %v", left, joined)
	}
	if left, joined := s.SetTeamChat(b, match, 1); left != nil || joined != nil {
		t.Fatalf("a seat it holds already left %v and joined %v", left, joined)
	}
	if got := memberNames(s.ChannelMembers(red)); !slices.Equal(got, []string{"Bravo", "Charlie"}) {
		t.Fatalf("after the move the other team's chat holds %v", got)
	}
	// Delta's seat is of another match: the seat of this one replaces it, and the other match's team loses it.
	left, joined = s.SetTeamChat(d, match, 1)
	if id := left["+0x0"].(map[string]any); id["+0x0"] != other[0] || joined["+0x0"].(map[string]any)["+0x0"] != match[0] {
		t.Fatalf("Delta left %v and joined %v", left, joined)
	}
	if got := memberNames(s.ChannelMembers(services.TeamChannel(other, 0))); len(got) != 0 {
		t.Fatalf("the other match's team chat still holds %v", got)
	}
	s.LeaveTeamChat(d.ID, nil)

	if got := s.LeaveTeamChat(c.ID, &other); got != nil {
		t.Fatalf("leaving another match took Charlie out of %v", got)
	}
	if got := s.LeaveTeamChat(c.ID, &match); got["+0x14"] != 1 {
		t.Fatalf("leaving the match gave %v", got)
	}
	if got := memberNames(s.ChannelMembers(red)); !slices.Equal(got, []string{"Bravo"}) {
		t.Fatalf("after the leave the team's chat holds %v", got)
	}

	s.Unregister(a.ID)
	if got := memberNames(s.ChannelMembers(blue)); len(got) != 0 || s.TeamChatOf(a) != nil {
		t.Fatalf("a client that went keeps its seat: the chat holds %v", got)
	}
	s.Register(a, connected{a})
	if got := memberNames(s.ChannelMembers(blue)); len(got) != 0 {
		t.Fatalf("its next client is in the team chat of %v", got)
	}
}

// Left is told of every party and team chat channel an account leaves, after the Social's lock is released (it may call
// the Social itself): its party left, another party joined, its team seat moved, given up, or taken by a later match.
func TestLeftIsToldOfEveryPartyAndTeamChannelLeft(t *testing.T) {
	s, accs := teamChatSocial(t, "Alpha", "Bravo")
	a, b := accs[0], accs[1]
	type left struct {
		account uint64
		chat    [3]uint64 // id low, type, index
	}
	var got []left
	s.Left = func(account uint64, chat content.Message) {
		s.TeamChatOf(a) // the lock is free
		id := jamcodec.MessageAt(chat, "+0x0")
		got = append(got, left{account, [3]uint64{jamcodec.UintAt(id, "+0x0"), jamcodec.UintAt(chat, "+0x10"), jamcodec.UintAt(chat, "+0x14")}})
	}
	partyB := s.PartyOf(b)
	partyA := s.PartyOf(a)
	s.Join(a, partyB) // a leaves its own party for b's
	s.Leave(a)        // and b's
	match, later := [2]uint64{7, 1}, [2]uint64{8, 1}
	s.OpenTeamChat(match, 0, []*accounts.Account{a})
	s.SetTeamChat(a, match, 1)                       // a move
	s.OpenTeamChat(later, 0, []*accounts.Account{a}) // a later match takes the seat
	s.LeaveTeamChat(a.ID, &later)                    // its game leaves that match
	want := []left{
		{a.ID, [3]uint64{partyA.PartyID[0], services.ChannelGroup, 0}},
		{a.ID, [3]uint64{partyB.PartyID[0], services.ChannelGroup, 0}},
		{a.ID, [3]uint64{7, services.ChannelTeam, 0}},
		{a.ID, [3]uint64{7, services.ChannelTeam, 1}},
		{a.ID, [3]uint64{8, services.ChannelTeam, 0}},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("told %v, want %v", got, want)
	}
	s.LeaveTeamChat(a.ID, nil) // none held: nothing
	s.SetTeamChat(b, match, 0) // a first seat: nothing left
	if len(got) != len(want) {
		t.Fatalf("told %v after nothing was left", got[len(want):])
	}
}

// A client that goes (Unregister) gives up its team seat, and a party merged into a listed group leaves its party: Left
// is told of both, as of every other leave.
func TestLeftIsToldWhenAClientGoesAndWhenAPartyMerges(t *testing.T) {
	s, accs := teamChatSocial(t, "Alpha", "Bravo", "Charlie")
	a, b, c := accs[0], accs[1], accs[2]
	var got [][2]uint64 // {account, chat type}
	s.Left = func(account uint64, chat content.Message) {
		got = append(got, [2]uint64{account, jamcodec.UintAt(chat, "+0x10")})
	}
	s.OpenTeamChat([2]uint64{7, 1}, 0, []*accounts.Account{a})
	s.Unregister(a.ID)
	if s.TeamChatOf(a) != nil || !slices.Contains(got, [2]uint64{a.ID, services.ChannelTeam}) {
		t.Fatalf("the client that went: told %v", got)
	}
	got = nil
	from, into := s.PartyOf(b), s.PartyOf(c)
	s.MergeInto(from, into)
	if !slices.Contains(got, [2]uint64{b.ID, services.ChannelGroup}) {
		t.Fatalf("the merge: told %v", got)
	}
}

// The teams the game server pushes are kept per match and account: the matchmaker's seats seed them, a push changes
// one (and says so only when it did), a spectator's team is below 0, a match's members are listed by team, and a leave
// forgets the account there and the match with its last one. A client that goes keeps its team: its game still plays.
func TestTheTeamsTheGameServerPushesAreKept(t *testing.T) {
	s, accs := teamChatSocial(t, "Alpha", "Bravo", "Charlie")
	a, b, c := accs[0], accs[1], accs[2]
	match := [2]uint64{7, 8}
	s.OpenTeamChat(match, 0, []*accounts.Account{a})
	s.OpenTeamChat(match, 1, []*accounts.Account{b})
	if team, ok := s.MatchTeam(match, b.ID); !ok || team != 1 {
		t.Fatalf("Bravo's seeded team: %d %v", team, ok)
	}
	if !s.SetMatchTeam(match, b.ID, 0) || s.SetMatchTeam(match, b.ID, 0) {
		t.Fatal("a push tells whether it changed the team")
	}
	s.SetMatchTeam(match, c.ID, -1)
	if got := s.TeamMembers(match, 0, nil); len(got) != 2 || !slices.Contains(got, a.ID) || !slices.Contains(got, b.ID) {
		t.Fatalf("team 0: %v", got)
	}
	if got := s.TeamMembers(match, 1, nil); len(got) != 0 {
		t.Fatalf("team 1: %v", got)
	}
	s.Unregister(b.ID)
	if team, ok := s.MatchTeam(match, b.ID); !ok || team != 0 {
		t.Fatal("a client that went lost its game's team")
	}
	for _, acc := range accs {
		s.LeaveMatchTeam(match, acc.ID)
	}
	if _, ok := s.MatchTeam(match, a.ID); ok || len(s.TeamMembers(match, 0, nil)) != 0 {
		t.Fatal("a match everyone left is still kept")
	}
	if _, ok := s.MatchTeam([2]uint64{9, 9}, a.ID); ok {
		t.Fatal("a team in a match never told")
	}
}

// What a team line's sender check and a 51401's or 51402's team cost: one lookup of the team the game server pushed.
func BenchmarkATeamLookup(b *testing.B) {
	s, accs := teamChatSocial(b, "Alpha")
	match := [2]uint64{7, 8}
	for i := uint64(0); i < 12; i++ {
		s.SetMatchTeam(match, 1000+i, int(i%2))
	}
	s.SetMatchTeam(match, accs[0].ID, 1)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if team, ok := s.MatchTeam(match, accs[0].ID); !ok || team != 1 {
			b.Fatal("no team")
		}
	}
}

// What a team voice channel's member list costs (51401 and 51402), into a buffer kept: a match of 12.
func BenchmarkATeamsMembers(b *testing.B) {
	s, _ := teamChatSocial(b)
	match := [2]uint64{7, 8}
	for i := uint64(0); i < 12; i++ {
		s.SetMatchTeam(match, 1000+i, int(i%2))
	}
	buf := make([]uint64, 0, 12)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf = s.TeamMembers(match, 1, buf[:0])
	}
}

// What a pushed team that changes nothing costs the lobby (the TeamChanged that follows a move the lobby made itself).
func BenchmarkAPushedTeamThatChangesNothing(b *testing.B) {
	s, _ := teamChatSocial(b)
	match := [2]uint64{7, 8}
	s.SetMatchTeam(match, 1000, 1)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.SetMatchTeam(match, 1000, 1)
	}
}
