// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bufio"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/archives"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
	"openwatch/internal/logx"
	"openwatch/internal/version"
)

// The replay of a recording (docs/ARCHIVES-SNAPSHOTS.md, "The replay of a recording"). A played match leaves its input
// recording (<match>-inputs.jsonl: the match line with the seed, the build, the map spec and the switches set when it was
// made, then every player's join, load and leave, datagram, message and test command at the tick it came) and the server's
// log (its admin acts with their arguments). The replay makes the same match headless with the recorded seed and switches,
// hands every input to it at its tick, and records the replay as the server records any match; the two recordings agree
// line for line as far as the replay plays the same match.

// recordingEnv names a recording's directory for TestARecordingReplays: the folder holding the match's <match>-inputs.jsonl
// and the server's log of it (server-console.log or openwatch.log). tools/go.py sets it from "replay_recording" in
// private/local.json.
const recordingEnv = "OW_REPLAY_RECORDING"

// recording is a recording's directory as the replay reads it.
type recording struct {
	inputs   string           // the input recording's path
	lines    []map[string]any // its lines, the match line first
	seed     uint64           // the match's seed (0: the recording names none)
	build    string           // the build the match was played on ("": not named)
	switches map[string]string
	acts     []loggedAct
}

// loggedAct is an admin act of the server's log.
type loggedAct struct {
	name string
	args map[string]string // nil: the line names none (the server's log held no arguments then)
	// inMatch: logged after the match was made, where no tick places it (the server's log has the wall clock only).
	inMatch bool
}

var (
	loggedActLine   = regexp.MustCompile(`admin: (\S+) done(.*)$`)
	loggedActArg    = regexp.MustCompile(` (\w+)=("(?:[^"\\]|\\.)*")`)
	loggedSeedLine  = regexp.MustCompile(`\[game\] ([^:]+): seed (\d+) \(`)
	loggedInputLine = regexp.MustCompile(`\[game\] ([^:]+): input recording: (.*)$`)
	recordingName   = regexp.MustCompile(`^[0-9a-f]{32}-inputs\.jsonl(\.gz)?$`)
)

// readRecording reads a recording's directory: its one match input recording (a reel cut's <match>-<name>-inputs.jsonl is
// left out) and the server's log, if the directory holds one.
func readRecording(t *testing.T, dir string) (*recording, error) {
	t.Helper()
	inputs, err := matchInputs(dir)
	if err != nil {
		return nil, err
	}
	rec := &recording{inputs: inputs, lines: readReplayLines(t, inputs)}
	if len(rec.lines) == 0 || rec.lines[0]["t"] != "match" {
		return nil, fmt.Errorf("%s: no match line", inputs)
	}
	first := rec.lines[0]
	rec.seed, _ = strconv.ParseUint(fmt.Sprint(first["seed"]), 10, 64)
	rec.build, _ = first["build"].(string)
	if sw, ok := first["switches"].(map[string]any); ok {
		rec.switches = map[string]string{}
		for name, v := range sw {
			rec.switches[name] = fmt.Sprint(v)
		}
	}
	for _, name := range []string{"server-console.log", "openwatch.log"} {
		if text, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			rec.readLog(string(text), strings.TrimSuffix(strings.TrimSuffix(filepath.Base(inputs), ".gz"), "-inputs.jsonl"))
			break
		}
	}
	return rec, nil
}

// matchInputs is the one <match>-inputs.jsonl of dir.
func matchInputs(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var found []string
	for _, e := range entries {
		if recordingName.MatchString(e.Name()) {
			found = append(found, filepath.Join(dir, e.Name()))
		}
	}
	if len(found) != 1 {
		return "", fmt.Errorf("%s holds %d match input recordings, not one", dir, len(found))
	}
	return found[0], nil
}

// readLog takes the admin acts of a server's log, each marked made before or after the match whose recording is named
// name (its "input recording" line names the label its other lines carry), and the match's seed when the input recording
// names none.
func (rec *recording) readLog(text, name string) {
	label := ""
	for _, line := range strings.Split(text, "\n") {
		if m := loggedInputLine.FindStringSubmatch(strings.TrimRight(line, "\r")); m != nil && strings.Contains(m[2], name) {
			label = m[1]
		}
	}
	made := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if m := loggedSeedLine.FindStringSubmatch(line); m != nil && m[1] == label && label != "" {
			made = true
			if rec.seed == 0 {
				rec.seed, _ = strconv.ParseUint(m[2], 10, 64)
			}
			continue
		}
		m := loggedActLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		act := loggedAct{name: m[1], inMatch: made}
		for _, arg := range loggedActArg.FindAllStringSubmatch(m[2], -1) {
			if act.args == nil {
				act.args = map[string]string{}
			}
			act.args[arg[1]], _ = strconv.Unquote(arg[2])
		}
		rec.acts = append(rec.acts, act)
	}
}

// replayRun is a recording's replay: its bench, its players by name, the directory of its own recording, and what of the
// recording it could not hand over.
type replayRun struct {
	a       *bench
	players map[string]*Player
	dir     string
	notes   []string
}

// replayRecording makes the recording's match headless, on its map's collision and navigation, with its seed and switches
// (the replay's tests' own switches are not read), and hands every input line to it at its tick; onTick, when set, is
// called after every tick. The units' way searches are answered on the tick that asked (inlineOffTick), as in the tests
// that recorded.
func replayRecording(t *testing.T, rec *recording, onTick func(*bench)) *replayRun {
	t.Helper()
	first := rec.lines[0]
	var sizes []int
	if raw, ok := first["team_sizes"].([]any); ok {
		for _, n := range raw {
			sizes = append(sizes, int(replayNum(n)))
		}
	}
	modeName, _ := first["mode_name"].(string)
	freeForAll, _ := first["free_for_all"].(bool)
	game, ok := testDeps(t).Maps.Find(replayHex(first["map_guid"]), replayHex(first["mode"]), modeName, freeForAll, sizes)
	if !ok {
		t.Fatalf("the data cannot host the recording's map %v in mode %v", first["map_guid"], first["mode"])
	}
	game.PremadeRuleset, game.RulesCard = replayHex(first["premade_ruleset"]), replayHex(first["rules_card"]) // as Factory.NewMatch sets them
	recordedSeats(t, first, &game)
	lib := recordedWorld(t, game)
	run := &replayRun{players: map[string]*Player{}, dir: t.TempDir()}
	run.a = recordedBench(t, game, replayHex(first["card"]), recordedCustom(t, first), func(d *Deps) {
		d.Collision = lib
		d.Settings.VoiceSeed = rec.seed
		d.Settings.Body = switchLookup(rec.switches)
		d.InputsDir = run.dir
	})
	a := run.a
	a.recorded = map[*Player]bool{} // the players run only the commands the recording holds
	a.onTick = func() {
		run.sendFrames()
		if onTick != nil {
			onTick(a)
		}
	}
	for _, act := range rec.acts {
		switch {
		case act.args == nil:
			run.notef("admin act %s: the log holds no arguments", act.name)
		case act.inMatch:
			run.notef("admin act %s %v: logged while the match ran, at no tick", act.name, act.args)
		}
	}
	if start, ok := recordedStart(rec.lines); ok {
		a.tick = start - 1 // the match's first Update runs at start, as it did live
	}
	a.nowAt = map[int]float64{}
	for _, l := range rec.lines[1:] {
		if k, ok := l["k"].(float64); ok && l["t"] == "tick" {
			a.nowAt[int(k)] = replayNum(l["now"])
		}
	}
	for _, l := range rec.lines[1:] {
		kind, _ := l["t"].(string)
		switch kind {
		case "c", "pos", "stage", "hero", "pick", "tick":
			continue // what the match did with the inputs: its replay records them again
		}
		k, timed := l["k"].(float64)
		if !timed {
			run.notef("a %s line without a tick", kind)
			continue
		}
		for a.tick < int(k) {
			a.step()
		}
		run.feed(t, kind, l)
	}
	return run
}

// recordedStart is the tick of a recording's first match tick: its first tick line, else (a recording made before it had one) its
// first pick line, which the mode graph draws on its first tick. False for neither: the bench's own start stands. A live
// match's ticks are the server's, which ran long before the match (CC39 of 2026-11-30 began at 193012): a replay from the
// bench's 1000 drew the pick 192 thousand ticks early and stepped as many ticks with nobody loaded.
func recordedStart(lines []map[string]any) (int, bool) {
	for _, kind := range []string{"tick", "pick"} {
		for _, l := range lines[1:] {
			if k, ok := l["k"].(float64); ok && l["t"] == kind {
				return int(k), true
			}
		}
	}
	return 0, false
}

// sendFrames asks the match for what the runner's frame of each client asks after a tick it sends on (server.Client.sendFrame):
// the movement records of the other bodies, which it keeps as the client's rings (sawBodyRecord), and the command ack. Without
// them the replay's clients had no record of anyone: a move met the other bodies where the server had them, not where its
// client drew them (obstaclesFor), and a shot met them unshifted (combat.SeenPlacer). Catches regressions where a moving
// player passes another player closely at their client-interpolated position and applies body-push separation.
func (run *replayRun) sendFrames() {
	run.a.sendFrames(func(p *Player) bool { return run.a.recorded[p] })
}

// sendFrames is the runner's frame step (Client.sendFrame) on every send tick for each player with a client that include takes:
// the remote bodies' records the client gets and the command acknowledgement.
func (a *bench) sendFrames(include func(*Player) bool) {
	if a.tick%max(1, a.every) != 0 {
		return
	}
	for _, p := range a.m.players {
		if include(p) && p.out != nil {
			a.m.RemoteMovements(p)
			a.m.CommandAck(p, a.tick)
		}
	}
}

// feed hands one input line to the replay's match.
func (run *replayRun) feed(t *testing.T, kind string, l map[string]any) {
	a := run.a
	if kind == "every" { // the runner's send rate from the next tick on (Match.paceSends)
		a.every = int(replayNum(l["n"]))
		return
	}
	if kind == "gamemodestart" { // the room owner's call from the lobby
		a.m.StartGameMode()
		return
	}
	if kind == "ai" { // the room's Add AI and Remove AI
		rows, _ := l["ai"].([]any)
		ai := []gamehost.AISpec{}
		for _, r := range rows {
			v, _ := r.(map[string]any)
			ai = append(ai, gamehost.AISpec{ID: replayHex(v["id"]), Hero: replayHex(v["hero"]), Team: int(replayNum(v["team"])),
				Difficulty: int(replayNum(v["difficulty"]))})
		}
		a.m.SetAI(ai)
		return
	}
	name, _ := l["p"].(string)
	if kind == "join" {
		account, _ := strconv.ParseUint(fmt.Sprint(l["account"]), 10, 64)
		p := a.join(account, name, int(replayNum(l["team"])))
		a.recorded[p] = true
		run.players[name] = p
		return
	}
	p := run.players[name]
	if p == nil {
		run.notef("a %s line of %q, who never joined", kind, name)
		return
	}
	var err error
	switch kind {
	case "loaded":
		a.m.MapLoaded(p, a.now)
	case "lost":
		a.m.frameLost(p, uint32(replayNum(l["f"])))
	case "team":
		err = a.m.ChangeTeam(p, int(replayNum(l["team"])))
	case "pause":
		on, _ := l["on"].(bool)
		a.m.Pause(p, on)
	case "dropped":
		a.m.Disconnected(p)
	case "skin":
		golden, _ := l["golden"].(bool)
		a.m.SkinChanged(p, replayHex(l["hero"]), gamehost.Skin{Theme: int(replayNum(l["theme"])), Golden: golden})
	case "switchhero":
		a.m.SwitchHero(p, replayHex(l["guid"]))
	case "leave":
		reason, _ := l["reason"].(string)
		a.m.Leave(p, reason)
	case "dg":
		raw, _ := l["cs"].([]any)
		cs := make([]commands.Command, 0, len(raw))
		for _, r := range raw {
			v, _ := r.([]any)
			if len(v) < 13 {
				continue
			}
			n := func(i int) int { return int(replayNum(v[i])) }
			cs = append(cs, commands.Command{Frame: uint32(n(0)), Buttons: n(1), Forward: n(2), Right: n(3), Yaw: n(4), Pitch: n(5),
				Action: n(6), Extra: n(7), Subframe: n(8), ClickYaw: n(9), ClickPitch: n(10), HasClick: n(11) == 1, Follows: uint32(n(12))})
		}
		if g, ok := l["g"]; ok { // the grid's tick the pace judged against, a stall's (GridTick)
			a.m.GridTick(int(replayNum(g)))
		}
		if h, ok := l["h"]; ok { // the newest frame its client had acknowledged (FrameArrived)
			p.ackedFrame = int(replayNum(h))
		}
		p.TakeCommands(cs)
	case "msg":
		feedRecordedMessage(t, a.m, p, l, true)
	case "bot":
		team := gamehost.BotEnemy
		if l["team"] == "ally" {
			team = gamehost.BotSelf
		}
		passive, _ := l["passive"].(bool)
		puppet, _ := l["puppet"].(bool)
		_, err = a.m.SpawnBot(p, replayHex(l["guid"]), gamehost.BotOptions{Team: team, Passive: passive, Puppet: puppet})
	case "teleport":
		at, _ := l["at"].([]any)
		if len(at) == 3 {
			err = a.m.Teleport(p, [3]float64{replayNum(at[0]), replayNum(at[1]), replayNum(at[2])})
		}
	case "ult":
		_, err = a.m.FillUltimate(p, replayNum(l["share"]))
	case "botsgone":
		a.m.RemoveBots(p)
	default:
		run.notef("a %s line, which the replay does not hand over", kind)
	}
	if err != nil {
		run.notef("%s of %s at tick %d: %v", kind, name, a.tick, err)
	}
}

func (run *replayRun) notef(format string, args ...any) {
	run.notes = append(run.notes, fmt.Sprintf(format, args...))
}

// agreement compares the replay's own recording with the recording it replayed, line by line (the match line but its
// match id): the number of lines that agree, the tick of the last of them, and the first that differs ("" when all agree).
func (run *replayRun) agreement(t *testing.T, rec *recording) (agreed, tick int, differs string) {
	t.Helper()
	path, err := matchInputs(run.dir)
	if err != nil {
		t.Fatal(err)
	}
	got := readReplayLines(t, path)
	want := rec.lines
	if !slices.ContainsFunc(want, func(l map[string]any) bool { return l["t"] == "tick" }) { // made before the tick lines
		got = slices.DeleteFunc(got, func(l map[string]any) bool { return l["t"] == "tick" })
	}
	if len(got) > 0 && len(want) > 0 {
		g, w := maps0(got[0]), maps0(want[0])
		delete(g, "match")
		delete(w, "match")
		if !reflect.DeepEqual(g, w) {
			return 0, 0, fmt.Sprintf("the match lines differ: recorded %v, replayed %v", w, g)
		}
	}
	for i := 1; i < len(want) && i < len(got); i++ {
		if !reflect.DeepEqual(got[i], want[i]) {
			return i, tick, fmt.Sprintf("line %d: recorded %v, replayed %v", i+1, want[i], got[i])
		}
		if k, ok := want[i]["k"].(float64); ok {
			tick = int(k)
		}
	}
	if len(got) != len(want) {
		return min(len(got), len(want)), tick, fmt.Sprintf("the recording has %d lines, the replay %d", len(want), len(got))
	}
	return len(want), tick, ""
}

// maps0 is a shallow copy of a line.
func maps0(l map[string]any) map[string]any {
	c := make(map[string]any, len(l))
	for k, v := range l {
		c[k] = v
	}
	return c
}

// recordedWorld is the map's collision and navigation for a recorded match, loaded before it is made, with the units' way
// searches answered on the tick that asked (inlineOffTick) so that a match plays the same twice.
func recordedWorld(t *testing.T, game catalog.GameMap) *collision.Library {
	t.Helper()
	inlineOffTick = true
	t.Cleanup(func() { inlineOffTick = false })
	lib := gameModels(t)
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	lib.NavigationNow(game.MapGUID)
	return lib
}

// recordedBench is a bench for a match a server makes as it makes any (no script random stream of the test's own, no seed
// unless tune gives one: the match draws its own); it records its inputs (TestMain turns that off for the other tests) and
// its input recording is closed when the test ends.
func recordedBench(t *testing.T, game catalog.GameMap, card uint64, custom Custom, tune func(*Deps)) *bench {
	t.Helper()
	t.Setenv("OW174_INPUT_RECORD", "on")
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Rand = nil
	deps.Settings.VoiceSeed = 0
	deps.Log = quiet{}
	tune(&deps)
	a.m = NewCustom(&deps, game, card, custom, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	t.Cleanup(a.m.inputs.close)
	return a
}

// recordedSeats gives game the bots' seats a recording's match line names (matchLine). A recording made before the line held them
// replays a match with bots as one without.
func recordedSeats(t *testing.T, first map[string]any, game *catalog.GameMap) {
	t.Helper()
	text, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	var seats struct {
		AI    []gamehost.AITeam `json:"ai"`
		Fill  bool              `json:"fill"`
		Roles map[string]int    `json:"roles"`
	}
	if err := json.Unmarshal(text, &seats); err != nil {
		t.Fatalf("the recording's bot seats: %v", err)
	}
	for _, a := range seats.AI {
		game.AI = append(game.AI, catalog.AITeam{Team: a.Team, Level: a.Level})
	}
	game.Fill, game.Roles = seats.Fill, seats.Roles
}

// TestARecordingNamesTheBotsSeats: the recording's first line names the teams the queue card gives to the AI, the fill and its
// roles, and a replay takes them back; a match with no bots names none.
func TestARecordingNamesTheBotsSeats(t *testing.T) {
	replayed := func(game catalog.GameMap) (line map[string]any, back catalog.GameMap) {
		text, err := json.Marshal((&Match{deps: &Deps{}, maps: game}).matchLine())
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(text, &line); err != nil {
			t.Fatal(err)
		}
		recordedSeats(t, line, &back)
		return line, back
	}
	want := catalog.GameMap{AI: []catalog.AITeam{{Team: 1, Level: 2}}, Fill: true, Roles: map[string]int{"Tank": 1, "Support": 2}}
	if line, got := replayed(want); !reflect.DeepEqual(got, want) {
		t.Errorf("the replay's seats are %+v, want %+v (line %v)", got, want, line)
	}
	line, _ := replayed(catalog.GameMap{})
	for _, key := range []string{"ai", "fill", "roles"} {
		if v, ok := line[key]; ok {
			t.Errorf("a match with no bots names %s: %v", key, v)
		}
	}
}

// recordedCustom is the custom game room's settings of a recording's match line (matchLine), the zero Custom for a match
// that was not a room's. A recording made before the line held them replays a room's match as a plain one: its stages
// and rules differ from the first tick (494C of 2026-11-30, a room's Escort, reached stage 1 before its players loaded).
func recordedCustom(t *testing.T, first map[string]any) Custom {
	t.Helper()
	raw, ok := first["custom"]
	if !ok {
		return Custom{}
	}
	text, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	var c Custom
	if err := json.Unmarshal(text, &c); err != nil {
		t.Fatalf("the recording's custom game: %v", err)
	}
	return c
}

// TestARecordingReplays replays the recording recordingEnv names (skipped without one) and reports how far its replay
// agrees with it. A recording that names no seed (made before the server logged one) cannot be replayed faithfully and is
// skipped, as is one made on another build only noted.
func TestARecordingReplays(t *testing.T) {
	dir := os.Getenv(recordingEnv)
	if dir == "" {
		t.Skipf("no recording: %s (or \"replay_recording\" in private/local.json) names none", recordingEnv)
	}
	rec, err := readRecording(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if rec.seed == 0 {
		t.Skipf("%s names no seed (made before the server logged one): its draws cannot be made again, so it cannot be replayed faithfully", rec.inputs)
	}
	if rec.build != version.Commit {
		t.Logf("recorded on build %q, replayed on %q: the replay plays this build's server", rec.build, version.Commit)
	}
	run := replayRecording(t, rec, nil)
	for _, note := range run.notes {
		t.Log("not replayed: " + note)
	}
	agreed, tick, differs := run.agreement(t, rec)
	if differs == "" {
		t.Logf("the replay agrees with all %d lines of the recording, to tick %d", agreed, tick)
		return
	}
	t.Logf("the replay agrees with %d of %d lines, to tick %d (stage %d at the end); then %s", agreed, len(rec.lines), tick,
		run.a.m.stage(), differs)
}

// tickDigest is what the clients of a bench were sent in a tick and where the bodies and made entities are: a hash and a
// short count, for two runs to be compared tick by tick.
type tickDigest struct {
	tick int
	hash uint64
	text string
}

// digester takes a tickDigest of a bench after each of its ticks.
type digester struct {
	sent    map[*Player][2]int // per player, how many reliable messages and entity updates the last digest saw
	digests []tickDigest
}

func (d *digester) take(a *bench) {
	if d.sent == nil {
		d.sent = map[*Player][2]int{}
	}
	h := fnv.New64a()
	w := bufio.NewWriter(h)
	messages, updates := 0, 0
	for _, p := range a.m.players {
		box := a.boxes[p]
		if box == nil {
			continue
		}
		seen := d.sent[p]
		for _, id := range box.reliable[seen[0]:] {
			fmt.Fprintf(w, "r%X ", id)
		}
		for _, u := range box.entities[seen[1]:] {
			fmt.Fprintf(w, "e%X.%d ", u.Entity, u.Op)
		}
		messages += len(box.reliable) - seen[0]
		updates += len(box.entities) - seen[1]
		d.sent[p] = [2]int{len(box.reliable), len(box.entities)}
		if p.mover != nil {
			fmt.Fprintf(w, "%s %.6f %t ", p.name, p.mover.Position, p.hasBody)
		}
	}
	made := 0
	if a.m.made != nil {
		for e := range a.m.made.Each() {
			fmt.Fprintf(w, "m%X %X %.6f %t ", e.ID, e.Definition, e.Position, e.Died())
			made++
		}
	}
	fmt.Fprintf(w, "s%d", a.m.stage())
	w.Flush()
	d.digests = append(d.digests, tickDigest{a.tick, h.Sum64(),
		fmt.Sprintf("stage %d, %d messages, %d entity updates, %d made entities", a.m.stage(), messages, updates, made)})
}

// TestARecordedMissionReplaysToTheTick records a short driven Uprising headless as a server records a match (no seed given:
// the match draws its own and logs it; a switch set; the players join, load, skip the opening movie, pick and play by
// commands and messages alone), replays the recording, and requires the two to agree to the tick: the replay's own
// recording is the recording line for line, and what every client was sent, where every body and made entity is, and the
// stage are the same after every tick.
func TestARecordedMissionReplaysToTheTick(t *testing.T) {
	recordAndReplayMission(t, 40, nil) // seconds of play past the start: the first units come about 20 s in
}

// TestARecordedMissionReplaysToTheTickAtAnySendRate is that with the runner's ticks between the datagrams changing as the match
// plays (1, 2 and 3 by turns, each from a tick it aligns with, as server.sendPace changes them): the recording's "every" lines
// give the replay the rate of each tick.
func TestARecordedMissionReplaysToTheTickAtAnySendRate(t *testing.T) {
	recordAndReplayMission(t, 10, func(a *bench) {
		next := a.tick + 1
		if want := []int{1, 2, 3}[(next/300)%3]; next%want == 0 {
			a.every = want
		}
	})
}

// recordAndReplayMission plays an Uprising for playFor seconds past its start, recorded, and replays it; pace, when set, runs
// after every tick of the recorded match.
func recordAndReplayMission(t *testing.T, playFor float64, pace func(*bench)) {
	if testing.Short() {
		t.Skip("reads the map's collision and plays the mission twice")
	}
	game, ok := testDeps(t).Maps.Find(guidname.MapKingsRowArchives, guidname.ModeUprising, "Uprising", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Uprising")
	}
	dir := t.TempDir()
	logFile, err := os.Create(filepath.Join(dir, "server-console.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()
	lib := recordedWorld(t, game)
	a := recordedBench(t, game, guidname.CardUprisingStoryNormal, Custom{}, func(d *Deps) {
		d.Collision = lib
		d.Settings.Body = switchLookup(map[string]string{bodyscript.EnvGodMode: "on"})
		d.InputsDir = dir
		d.Log = logx.New(logFile)
	})
	var recorded digester
	a.onTick = func() {
		a.sendFrames(func(*Player) bool { return true }) // as the live runner does, and the replay after it
		recorded.take(a)
		if pace != nil {
			pace(a)
		}
	}
	players := []*Player{a.join(1, "A", 0), a.join(2, "B", 0)}
	for _, p := range players {
		a.spawn(p)
	}
	began := -1.0
	for waited := 0.0; waited < 400 && (began < 0 || a.now-began < playFor); waited += 0.5 {
		if a.m.mode.Comp.Running(archives.MovieGraph) != nil { // the opening movie: every player holds the skip
			for range 30 {
				for _, p := range players {
					p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: skipButton}})
				}
				a.step()
			}
			continue
		}
		a.pickLineup()
		if began < 0 && a.m.stage() >= 2 {
			began = a.now
		}
		for range 31 { // walk on and fire
			for i, p := range players {
				yaw := int(int16((a.tick*40 + i*16384) % 65536))
				p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe,
					Buttons: fireButtonOf(p), Forward: 127, Yaw: yaw}})
			}
			a.step()
		}
	}
	if began < 0 {
		t.Fatalf("the recorded match did not reach play: stage %d", a.m.stage())
	}
	end := a.tick
	t.Logf("recorded %d ticks, play from %.1f s, stage %d", end-1000, began-1000, a.m.stage())

	rec, err := readRecording(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if rec.seed != a.m.seed || rec.seed == 0 {
		t.Fatalf("the recording names the seed %d, the match drew %d", rec.seed, a.m.seed)
	}
	if rec.switches[bodyscript.EnvGodMode] != "on" {
		t.Fatalf("the recording names the switches %v", rec.switches)
	}
	changes := 0
	for _, l := range rec.lines {
		if l["t"] == "every" {
			changes++
		}
	}
	if (pace != nil) != (changes > 0) {
		t.Fatalf("the recording has %d changes of the send rate", changes)
	}
	var replayed digester
	run := replayRecording(t, rec, replayed.take)
	for run.a.tick < end {
		run.a.step()
	}
	for _, note := range run.notes {
		t.Errorf("not replayed: %s", note)
	}
	agreed, tick, differs := run.agreement(t, rec)
	if differs != "" {
		t.Errorf("the replay's recording agrees with %d of %d lines, to tick %d; then %s", agreed, len(rec.lines), tick, differs)
	}
	if len(recorded.digests) != len(replayed.digests) {
		t.Fatalf("%d ticks recorded, %d replayed", len(recorded.digests), len(replayed.digests))
	}
	for i, want := range recorded.digests {
		if got := replayed.digests[i]; got != want {
			t.Fatalf("the replay parts at tick %d: recorded %s, replayed %s", want.tick, want.text, got.text)
		}
	}
	t.Logf("the replay agrees to the tick: %d ticks, %d recorded lines, the stage %d at the end", len(recorded.digests),
		agreed, run.a.m.stage())
}
