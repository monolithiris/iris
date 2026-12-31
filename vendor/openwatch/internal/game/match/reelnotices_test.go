// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/testutil"
)

// killNoticeID is the kill notice the killer is sent (combat killNotice): the ELIMINATED text with the On Fire score it earned.
const killNoticeID = 25005

// noticedMatch is ackedDeathmatch with the message codec from its start, recorded whole: ps[0] kills ps[1] in a Play of the
// Game ps[0] stars in, and the recording ends.
func noticedMatch(t *testing.T, before func(*bench, []*Player)) (*bench, []*Player, *messages.Codec, gamehost.ReplaySaved) {
	t.Helper()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	a, ps := ackedDeathmatch(t, func(d *Deps) { d.ReplaysDir, d.Messages = dir, codec })
	var mu sync.Mutex
	var saved []gamehost.ReplaySaved
	a.m.ReplayTo(func(e gamehost.Event) {
		mu.Lock()
		defer mu.Unlock()
		if s, ok := e.(gamehost.ReplaySaved); ok {
			saved = append(saved, s)
		}
	})
	a.run(11)
	if before != nil {
		before(a, ps)
	}
	a.m.takeOrder(potgOrder(ps[0].body, 0x0830000000000003, 50))
	a.m.combat.Kill(ps[1], ps[0])
	a.run(3)
	if s := a.m.potg; len(s.reel) == 0 || s.star != ps[0] {
		t.Fatal("no Play of the Game cut of ps[0]")
	}
	a.m.EndReplay(5 * time.Second)
	mu.Lock()
	defer mu.Unlock()
	if len(saved) != 1 || saved[0].File == "" {
		t.Fatalf("the recording: %+v", saved)
	}
	return a, ps, codec, saved[0]
}

// saidIn is each record's messages in a reel, as "tick id", by the record's entity (snapshot frames left out).
func saidIn(t *testing.T, data []byte, codec *messages.Codec) map[uint32][]string {
	t.Helper()
	r, err := servertest.ReadReelWith(data, codec)
	if err != nil {
		t.Fatalf("the client reader refuses the reel: %v", err)
	}
	out := map[uint32][]string{}
	for _, f := range r.Frames {
		if f.Snapshot {
			continue
		}
		for _, e := range f.Records {
			for _, m := range e.Messages {
				out[e.Entity] = append(out[e.Entity], fmt.Sprintf("%d %d", f.Tick, m.ID))
			}
		}
	}
	return out
}

// TestAPlayOfTheGameCarriesItsStarsMessagesInHisPlayerAndHisBody: the Play of the Game is cut viewed from the star's body, and
// its notices (his hit markers, his kill notice) go in his player entity's record and his body's, as a kill cam's do: the client
// delivers them in one of the two (reel.World). MEASURED 2026-11-12: cut with the body alone they sat on the body's record only,
// and his client drew no hit marker and no ELIMINATED text.
func TestAPlayOfTheGameCarriesItsStarsMessagesInHisPlayerAndHisBody(t *testing.T) {
	t.Parallel()
	a, ps, codec, _ := noticedMatch(t, nil)
	star := ps[0]
	said := saidIn(t, a.m.potg.reel, codec)
	kills := func(e uint32) int {
		n := 0
		for _, s := range said[e] {
			var tick, id int
			fmt.Sscan(s, &tick, &id)
			if id == killNoticeID {
				n++
			}
		}
		return n
	}
	if kills(star.entity) != 1 || kills(star.body) != 1 {
		t.Errorf("the star's kill notice: %d in his player entity's record, %d in his body's; want 1 and 1", kills(star.entity), kills(star.body))
	}
	if !slices.Equal(said[star.entity], said[star.body]) {
		t.Errorf("his player entity and his body carry other messages:\n entity %v\n body   %v", said[star.entity], said[star.body])
	}
}

// TestTheWholeMatchCarriesEachPlayersOwnMessagesInHisOwnRecords: the replay carries every player's messages (Views.Messages)
// in his player entity's record and his body's, and no one else's, so a playback that follows him is given what his client
// was: the killer's kill notice in the killer's records. MEASURED 2026-11-12: a replay with no messages showed no ELIMINATED.
func TestTheWholeMatchCarriesEachPlayersOwnMessagesInHisOwnRecords(t *testing.T) {
	t.Parallel()
	a, ps, codec, saved := noticedMatch(t, nil)
	data, err := os.ReadFile(saved.File)
	if err != nil {
		t.Fatal(err)
	}
	said := saidIn(t, data, codec)
	from := a.m.tick - int(12/reel.TickSeconds) // inside what the views still hold (reelKeep, 13 s)
	for _, p := range ps {
		ticks, recs := a.m.reels.Messages.Window(p.reelKey(), from, a.m.tick)
		var want []string
		for i, tick := range ticks {
			for _, s := range recs[i] {
				want = append(want, fmt.Sprintf("%d %d", tick, s.ID))
			}
		}
		recent := func(list []string) []string {
			var out []string
			for _, s := range list {
				var tick, id int
				fmt.Sscan(s, &tick, &id)
				if tick >= from {
					out = append(out, s)
				}
			}
			return out
		}
		for _, e := range []uint32{p.entity, p.body} {
			if got := recent(said[e]); !slices.Equal(got, want) {
				t.Errorf("%s's record %08X carries %v, want what his client was given: %v", p.name, e, got, want)
			}
		}
	}
	if !slices.ContainsFunc(said[ps[0].entity], func(s string) bool { return len(s) > 6 && s[len(s)-5:] == fmt.Sprint(killNoticeID) }) {
		t.Errorf("the killer's records carry no kill notice: %v", said[ps[0].entity])
	}
}

// TestABotsKillCamShowsTheBotsMessagesNotItsVictims: a bot has no game, so its kill cam is cut from its victim's views; its
// notices are the bot's own (its hit marker, its kill notice), in the bot's player entity's and body's records, and none of the
// victim's ("eliminated by", his damage indicator). MEASURED 2026-11-12 (King's Row, Soldier: 76 killed by a Brigitte bot): the
// kill cam showed the victim's "you were eliminated by Brigitte" and his damage indicator from the bot's eyes.
func TestABotsKillCamShowsTheBotsMessagesNotItsVictims(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	a, p := botPressBench(t)
	a.m.deps.Messages = codec
	bot := spawnTestBot(t, a, p, "Brigitte", gamehost.BotEnemy)
	a.run(1)
	a.m.combat.Kill(p, bot)
	data, _ := a.m.killCamReel(codec)(bot, p, 3)
	if len(data) == 0 {
		t.Fatal("no kill cam of the bot's kill")
	}
	said := saidIn(t, data, codec)
	ids := func(e uint32) (out []int) {
		for _, s := range said[e] {
			var tick, id int
			fmt.Sscan(s, &tick, &id)
			out = append(out, id)
		}
		return out
	}
	for _, e := range []uint32{bot.entity, bot.body} {
		if !slices.Contains(ids(e), killNoticeID) {
			t.Errorf("the bot's record %08X carries %v, want its kill notice %d", e, ids(e), killNoticeID)
		}
	}
	for e := range said {
		if e != bot.entity && e != bot.body {
			t.Errorf("record %08X carries %v: a kill cam carries the killer's messages only", e, ids(e))
		}
	}
	for _, id := range ids(bot.entity) {
		if id == 25000 || id == 25004 {
			t.Errorf("the kill cam carries the victim's message %d", id)
		}
	}
}

// TestTheWholeMatchCarriesABotsOwnMessagesInItsRecords: a bot has no views of records, but its messages are kept for the reels
// seen from it, and the replay carries them in its player entity's and body's records, so following the bot shows its hit
// markers and kill notice as following a player shows his.
func TestTheWholeMatchCarriesABotsOwnMessagesInItsRecords(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	a := newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) { d.ReplaysDir, d.Messages = dir, codec })
	var mu sync.Mutex
	var saved []gamehost.ReplaySaved
	a.m.ReplayTo(func(e gamehost.Event) {
		mu.Lock()
		defer mu.Unlock()
		if s, ok := e.(gamehost.ReplaySaved); ok {
			saved = append(saved, s)
		}
	})
	p := a.join(1, "blue", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroTracer)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	if err := a.m.Teleport(p, [3]float64{52, 1, 25}); err != nil {
		t.Fatalf("teleport: %v", err)
	}
	a.run(5)
	bot := spawnTestBot(t, a, p, "Brigitte", gamehost.BotEnemy)
	a.m.combat.Kill(p, bot)
	a.run(1)
	a.m.EndReplay(5 * time.Second)
	mu.Lock()
	defer mu.Unlock()
	if len(saved) != 1 || saved[0].File == "" {
		t.Fatalf("the recording: %+v", saved)
	}
	data, err := os.ReadFile(saved[0].File)
	if err != nil {
		t.Fatal(err)
	}
	said := saidIn(t, data, codec)
	for _, e := range []uint32{bot.entity, bot.body} {
		if !slices.ContainsFunc(said[e], func(s string) bool { return strings.HasSuffix(s, fmt.Sprint(" ", killNoticeID)) }) {
			t.Errorf("the bot's record %08X carries %v, want its kill notice %d", e, said[e], killNoticeID)
		}
	}
	for _, s := range said[bot.entity] {
		if strings.HasSuffix(s, " 25004") {
			t.Errorf("the bot's record carries its victim's death notice: %v", said[bot.entity])
		}
	}
}

// TestTheReelsCarryTheVoiceLinesTheirPlayerHeard: a voice line (27500, a communication wheel's "Hello") goes to every client
// that has the speaker's body, and the reels keep it as that client's message: the Play of the Game carries the star's own line
// in his records, and the replay carries it in every player's records who heard it. MEASURED 2026-11-12: a Play of the Game and
// a replay played the line's animation and not its voice.
func TestTheReelsCarryTheVoiceLinesTheirPlayerHeard(t *testing.T) {
	t.Parallel()
	spoke := false
	a, ps, codec, saved := noticedMatch(t, func(a *bench, ps []*Player) {
		for _, stimulus := range a.m.deps.Comms.Unlocks {
			if _, said := a.m.speakFor(nodes.Speech{Speaker: ps[0].body, Stimulus: stimulus}); said {
				spoke = true
				return
			}
		}
	})
	if !spoke {
		t.Skip("no voice line of the star's hero in the data")
	}
	voiced := func(list []string) bool {
		return slices.ContainsFunc(list, func(s string) bool { return strings.HasSuffix(s, fmt.Sprint(" ", messages.VoiceLineID)) })
	}
	potg := saidIn(t, a.m.potg.reel, codec)
	for _, e := range []uint32{ps[0].entity, ps[0].body} {
		if !voiced(potg[e]) {
			t.Errorf("the Play of the Game's record %08X carries %v, want the star's voice line", e, potg[e])
		}
	}
	data, err := os.ReadFile(saved.File)
	if err != nil {
		t.Fatal(err)
	}
	whole := saidIn(t, data, codec)
	for _, p := range ps {
		if !voiced(whole[p.entity]) {
			t.Errorf("the replay's %s record carries %v, want the voice line he heard", p.name, whole[p.entity])
		}
	}
}

// TestTheGameOverPreloadsEveryPlayersCosmetics: at the game over every player with a game is sent 25013 for every player with a
// body, with his sprays, voice lines and emotes, kept heroPreloadSeconds: the client's only cosmetic preload besides 25012's
// (reel.PreloadHeroes), so a Play of the Game or a highlight that plays a spray has its asset loaded.
func TestTheGameOverPreloadsEveryPlayersCosmetics(t *testing.T) {
	t.Parallel()
	a, ps := ackedDeathmatch(t, nil)
	a.run(3)
	const spray, voice uint64 = 0x02500000000016A7, 0x02500000000003E1
	ps[0].cosmetics = map[uint64]gamehost.Cosmetics{ps[0].heroGUID(): {Sprays: []uint64{spray}, VoiceLines: []uint64{voice}}}
	a.m.preloadHeroes()
	for _, viewer := range ps {
		var heroes []jamcodec.Message
		for _, s := range a.boxes[viewer].sent {
			if s.id == reel.HeroPreloadID {
				heroes = append(heroes, s.value)
			}
		}
		if len(heroes) != len(ps) {
			t.Fatalf("%s was sent %d preloads, want one for each of %d players", viewer.name, len(heroes), len(ps))
		}
		h := heroes[0]["+0x78"].(jamcodec.Message)
		if got := h["+0x18"].([]any); len(got) != 1 || got[0] != uint32(spray&0xFFFFFFFF) {
			t.Errorf("%s's preload of %s carries sprays %v, want %08X", viewer.name, ps[0].name, got, uint32(spray&0xFFFFFFFF))
		}
		if got := h["+0x30"].([]any); len(got) != 1 || got[0] != uint32(voice&0xFFFFFFFF) {
			t.Errorf("%s's preload of %s carries voice lines %v, want %08X", viewer.name, ps[0].name, got, uint32(voice&0xFFFFFFFF))
		}
		if heroes[0]["+0xE4"] != float64(heroPreloadSeconds) {
			t.Errorf("a preload kept %v s, want %d", heroes[0]["+0xE4"], heroPreloadSeconds)
		}
	}
}
