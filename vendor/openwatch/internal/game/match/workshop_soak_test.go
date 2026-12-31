// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/workshop"
	"openwatch/internal/game/world"
)

// TestWorkshopCorpusSoak plays every Workshop text export of OW_WS_CORPUS (a folder of .txt; other people's scripts, kept
// outside the repository) on the Eichenwalde Hybrid bench with two players for OW_WS_SOAK seconds (default 30), pressing
// buttons as a player does, and writes one line per script to OW_WS_SOAK_OUT (default: the test log): what does not parse or
// bind, a rule set that stopped (a panic in a graph), rules that wait for ever on an action graph or go on without its frame,
// rules that run out of their one-frame step budget, the slowest tick and the mode entity's chunk traffic. It fails only on a
// panic outside the rule set (the match itself). Not a unit test: run it by hand (docs/WORKSHOP.md 3i).
func TestWorkshopCorpusSoak(t *testing.T) {
	dir := os.Getenv("OW_WS_CORPUS")
	if dir == "" {
		t.Skip("OW_WS_CORPUS names no corpus")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.txt"))
	if only := os.Getenv("OW_WS_ONLY"); only != "" {
		files = slices2(files, func(f string) bool { return strings.Contains(filepath.Base(f), only) })
	}
	seconds := 30.0
	if v, err := strconv.ParseFloat(os.Getenv("OW_WS_SOAK"), 64); err == nil && v > 0 {
		seconds = v
	}
	deps := testDeps(t)
	mapGUID, modeGUID, modeName := uint64(0x080000000000068D), uint64(0x0230000000000016), "Hybrid"
	if f := strings.Split(os.Getenv("OW_WS_MAP"), ","); len(f) == 3 { // OW_WS_MAP=0x0800000000000165,0x0230000000000014,Assault
		m, _ := strconv.ParseUint(f[0], 0, 64)
		g, _ := strconv.ParseUint(f[1], 0, 64)
		mapGUID, modeGUID, modeName = m, g, f[2]
	}
	game, ok := deps.Maps.Find(mapGUID, modeGUID, modeName, false, []int{6, 6})
	if !ok {
		t.Skip("no Eichenwalde Hybrid data")
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var lines []string
	report := func(s string) {
		mu.Lock()
		lines = append(lines, s)
		mu.Unlock()
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".txt")
		t.Run(name, func(t *testing.T) {
			text, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			report(soakOne(t, name, string(text), seconds, game, cat, names))
		})
	}
	sort.Strings(lines)
	out := "script | rules bound | result | stopped | goes-on | budget | aborts | actions run | in last 10 s | lasting | tick ms mean / max | mode kbit/s max / mean / last 10 s\n" +
		strings.Join(lines, "\n") + "\n"
	if path := os.Getenv("OW_WS_SOAK_OUT"); path != "" {
		if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Log("\n" + out)
}

func slices2(in []string, keep func(string) bool) []string {
	var out []string
	for _, s := range in {
		if keep(s) {
			out = append(out, s)
		}
	}
	return out
}

// soakLog counts the match's and the executor's lines a soak judges.
type soakLog struct {
	mu         sync.Mutex
	counts     map[string]int
	first      map[string]string
	unanswered map[string]bool // "a graph reads X: the server has no answer" lines, as "X graph G"
}

var unansweredRe = regexp.MustCompile(`a graph reads (\S+): the server has no answer.*graph ([0-9A-F]+)`)

var soakKinds = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"stopped", regexp.MustCompile(`workshop: stopped`)},
	{"waits", regexp.MustCompile(`still runs after|has waited`)},
	{"goes-on", regexp.MustCompile(`goes on without`)},
	{"budget", regexp.MustCompile(`actions in one frame`)},
	{"aborts", regexp.MustCompile(`aborts for`)},
	{"panic", regexp.MustCompile(`panic:|panicked`)},
	{"cmp", regexp.MustCompile(`workshop: compare .*: direct`)},
}

func (l *soakLog) note(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if m := unansweredRe.FindStringSubmatch(line); m != nil {
		l.unanswered[m[1]+" graph "+m[2]] = true
	}
	for _, k := range soakKinds {
		if k.re.MatchString(line) {
			l.counts[k.kind]++
			if _, ok := l.first[k.kind]; !ok {
				l.first[k.kind] = line
			}
		}
	}
}

func (l *soakLog) Infof(format string, args ...any) { l.note(fmt.Sprintf(format, args...)) }
func (l *soakLog) Warnf(format string, args ...any) { l.note(fmt.Sprintf(format, args...)) }

// soakPresses is a player's buttons through the soak: each held for a moment in turn, as someone trying a script does.
var soakPresses = []int{0, btnInteract, 0, btnShift, 0, btnAbility2, 0, btnJump, 0, commands.Crouch, 0, btnPrimary, 0,
	btnSecondary, 0, btnUltimate, 0, btnInteract | btnJump, 0, btnReload, 0, btnMelee}

func soakOne(t *testing.T, name, text string, seconds float64, game catalog.GameMap, cat *workshop.Catalogue,
	names *workshop.Names) (line string) {
	s, err := workshop.ParseText(text)
	if err != nil {
		return fmt.Sprintf("%s | - | parse: %.80s", name, err)
	}
	deps := testDeps(t)
	x, cov, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		return fmt.Sprintf("%s | - | compile: %.80s", name, err)
	}
	bound := fmt.Sprintf("%d/%d", len(cov.Bound), len(cov.Bound)+len(cov.NotBound))
	log := &soakLog{counts: map[string]int{}, first: map[string]string{}, unanswered: map[string]bool{}}
	x.Logf = log.Infof
	var clock *float64
	if os.Getenv("OW_WS_VERBOSE") != "" {
		x.Logf = func(f string, args ...any) {
			if l := fmt.Sprintf(f, args...); !strings.Contains(l, "action graph") && clock != nil {
				t.Logf("%.2f %s", *clock, l)
			}
			log.Infof(f, args...)
		}
	}
	defer func() {
		if r := recover(); r != nil {
			line = fmt.Sprintf("%s | %s | MATCH PANIC: %.120v", name, bound, r)
			t.Errorf("%s: the match panicked: %v", name, r)
		}
	}()
	var lib *collision.Library
	if os.Getenv("OW_WS_COLLISION") != "" { // the map's own collision, not the flat floor (slow: it loads the map)
		lib = gameModels(t)
		mode := game.ModeGUID
		lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
		lib.Wait()
	}
	a := newBenchWith(t, game, func(d *Deps) {
		d.Log = log
		if lib != nil {
			d.Collision = lib
		}
	})
	clock = &a.now
	a.m.custom.On = true // a Workshop script plays in a custom game (STUConfigVarIsCustomGame)
	a.m.RunWorkshop(x, names)
	if os.Getenv("OW_WS_JOINLATE") != "" { // the global rules run 1.5 s before anyone joins, as a room's start does live
		for i := 0; i < 94; i++ {
			a.step()
		}
	}
	p1, p2 := a.join(1, "A", 0), a.join(2, "B", 1)
	a.spawn(p1)
	a.spawn(p2)
	hero := uint64(strikeHero)
	if h, err := strconv.ParseUint(os.Getenv("OW_WS_HERO"), 0, 64); err == nil {
		hero = h // the hero p1 plays (OW_WS_HERO=0x02E000000000012F: Doomfist)
	}
	pickLate, teleported := os.Getenv("OW_WS_PICKLATE") != "", false // p1 picks 3 s after it joins, as someone at the hero select does
	if !pickLate {
		a.pick(p1, hero)
	}
	a.pick(p2, strikeHero)
	seen := map[*Player]int{}
	slowest, total, ticks := time.Duration(0), time.Duration(0), 0
	ran := func() int {
		n := 0
		for _, v := range x.Ran {
			n += v
		}
		return n
	}
	lateFrom := -1
	idle := os.Getenv("OW_WS_IDLE") != "" // no presses: where a player who only joins ends
	maxBits, windowBits, windowStart, allBits, lateBits, began := 0, 0, a.now, 0, 0, a.now
	// OW_WS_READ: p1's client reads every chunk of the mode entity as the client does (package decode, e2e frame_readable)
	var client *decode.ClientBody
	read, readErrs := os.Getenv("OW_WS_READ") != "", 0
	if read {
		client = (&decode.Decoder{Codecs: deps.Encoder.Codecs, Graphs: deps.Graphs}).NewClientBody(nil)
	}
	madeChunks := map[uint32]int{}
	madeBodies := map[uint32]*decode.ClientBody{} // OW_WS_READ: p1's client's copy of each made entity (0xA004xxxx)
	modeBits := func() int {
		n := 0
		if read {
			for _, u := range a.boxes[p1].entities[seen[p1]:] {
				if u.Entity&0xFFFF0000 != 0xA0040000 {
					continue
				}
				if u.Op == world.OpCreate {
					madeBodies[u.Entity] = (&decode.Decoder{Codecs: deps.Encoder.Codecs, Graphs: deps.Graphs}).NewClientBody(nil)
				}
				if u.Chunk != nil {
					madeChunks[u.Entity]++
				}
				if b := madeBodies[u.Entity]; b != nil && u.Chunk != nil {
					if raw, err := u.Chunk.Bytes(); err == nil {
						if _, err := b.Apply(raw, u.Chunk.Len()); err != nil {
							t.Logf("made %08X: cannot read: %v", u.Entity, err)
						}
					}
				}
			}
		}
		for _, p := range []*Player{p1, p2} {
			for _, u := range a.boxes[p].entities[seen[p]:] {
				if u.Entity == GameModeEntity && u.Chunk != nil {
					n += u.Chunk.Len()
					if read && p == p1 {
						raw, err := u.Chunk.Bytes()
						if err == nil {
							_, err = client.Apply(raw, u.Chunk.Len())
						}
						if err != nil {
							if readErrs++; readErrs <= 3 {
								t.Logf("%.2f p1's client cannot read a mode chunk (%d bits): %v", a.now-began, u.Chunk.Len(), err)
							}
						}
					}
				}
			}
		}
		return n
	}
	replay := soakReplay(t) // OW_WS_REPLAY: a live input recording's commands for p1 from its body's first frame on
	for end := a.now + seconds; a.now < end; {
		if replay != nil && p1.hasBody {
			c := replay[0]
			if len(replay) > 1 {
				replay = replay[1:]
			}
			c.Frame, c.Subframe = uint32(a.tick+1), commands.NoSubframe
			p1.TakeCommands([]commands.Command{c})
			a.step()
			if a.tick%30 == 0 {
				t.Logf("%.2f p1 at %.1f", a.now-began, p1.mover.Position)
			}
			ackAll(a, seen, p1, p2)
			continue
		}
		buttons := soakPresses[int(a.now*2)%len(soakPresses)]
		if idle {
			buttons = 0
		}
		if tp := os.Getenv("OW_WS_TELEPORT"); tp != "" && !teleported { // "secs,x,y,z": put p1 there once (a test teleport)
			f := strings.Split(tp, ",")
			at, _ := strconv.ParseFloat(f[0], 64)
			if len(f) == 4 && a.now-began >= at && p1.hasBody {
				x, _ := strconv.ParseFloat(f[1], 64)
				y, _ := strconv.ParseFloat(f[2], 64)
				z, _ := strconv.ParseFloat(f[3], 64)
				if err := a.m.Teleport(p1, [3]float64{x, y, z}); err != nil {
					t.Logf("teleport: %v", err)
				}
				teleported = true
			}
		}
		if pickLate && a.now-began >= 3 {
			a.pick(p1, hero)
			pickLate = false
		}
		p1.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: buttons, Forward: 127 * (a.tick / 120 % 2),
			Subframe: commands.NoSubframe}})
		start := time.Now()
		a.step()
		took := time.Since(start)
		slowest, total, ticks = max(slowest, took), total+took, ticks+1
		if lateFrom < 0 && end-a.now <= 10 {
			lateFrom = ran()
		}
		bitsNow := modeBits()
		windowBits, allBits = windowBits+bitsNow, allBits+bitsNow
		if end-a.now <= 10 {
			lateBits += bitsNow
		}
		ackAll(a, seen, p1, p2)
		if a.now-windowStart >= 1 {
			maxBits = max(maxBits, windowBits)
			windowBits, windowStart = 0, a.now
		}
	}
	if read {
		created := map[uint32]bool{}
		for _, u := range a.boxes[p1].entities {
			if u.Op == world.OpCreate && u.Entity&0xF0000000 != 0xA0000000 {
				created[u.Entity] = true
			}
		}
		t.Logf("%s: p1's client was sent %d entities' creates (not players')", name, len(created))
		chunked := map[uint32]int{}
		for _, u := range a.boxes[p1].entities {
			if u.Chunk != nil {
				chunked[u.Entity&0xFFFF0000]++
			}
		}
		t.Logf("%s: chunks p1 got by entity range: %v", name, chunked)
		t.Logf("%s: %d mode chunks p1's client cannot read", name, readErrs)
		byGraph := map[int]int{}
		for _, g := range client.Instances {
			byGraph[g]++
		}
		on := 0
		for _, v := range client.States {
			if v {
				on++
			}
		}
		t.Logf("%s: p1's client holds instances by graph %v, %d states on", name, byGraph, on)
		for e, b := range madeBodies {
			var vs []string
			for key, v := range b.Vars {
				if key[1] == 20641 || key[1] == 20640 || key[1] == 1629 || key[1] == 20176 {
					vs = append(vs, fmt.Sprintf("i%d #%d=%#v", key[0], key[1], v))
				}
			}
			sort.Strings(vs)
			t.Logf("made %08X: %d chunks; instances %v; %v", e, madeChunks[e], b.Instances, vs)
		}
		if g := os.Getenv("OW_WS_VARS"); g != "" { // OW_WS_VARS=7400: every variable p1's client holds of that graph's instances
			want, _ := strconv.Atoi(g)
			for key, v := range client.Vars {
				if client.Instances[key[0]] == want {
					t.Logf("  inst %d var %d = %.200v", key[0], key[1], v)
				}
			}
		}
	}
	if g := a.m.WorkshopGlobals(); g != nil && (strings.HasPrefix(name, "stress_") || os.Getenv("OW_WS_DUMP") != "") {
		var vals []string
		which := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
		if d := os.Getenv("OW_WS_DUMP"); d != "" {
			which = nil
			for _, f := range strings.Split(d, ",") {
				if n, err := strconv.Atoi(f); err == nil {
					which = append(which, n)
				}
			}
		}
		for _, i := range which {
			v := g.EntityVar(g.Entity, int(expr.EntityVarKey(i)))
			if arr, ok := v.(expr.Array); ok && len(arr) > 8 {
				vals = append(vals, fmt.Sprintf("%d:[%d items: %v %v ... %v]", i, len(arr), arr[0], arr[1], arr[len(arr)-1]))
				continue
			}
			vals = append(vals, fmt.Sprintf("%d:%v", i, v))
		}
		t.Logf("%s globals: %s", name, strings.Join(vals, " "))
		if os.Getenv("OW_WS_ROOTS") != "" && a.m.modePlay.mode != nil { // each Create Effect root's visible-to on the server
			for _, inst := range a.m.modePlay.mode.Comp.Instances() {
				if inst.Graph.Index != 0x1CE8 {
					continue
				}
				for _, v := range inst.Vars() {
					if arr, ok := v.Base().(expr.Array); ok && v.ID == workshop.ArgsVar && len(arr) == 6 {
						cur, _ := v.Value().(expr.Array)
						t.Logf("root %d visible-to base %v value %v below %d", inst.ID, arr[0], firstItem(cur), len(inst.Below))
						for _, sec := range inst.Below {
							if v := sec.FindVar(expr.InstanceScope, 20176, false); v != nil {
								t.Logf("  child %d on %08X held %v orphaned %v told %v: #20176 %v", sec.ID, sec.Comp.Entity, sec.Held(), sec.Orphaned, sec.Told, v.Value())
							}
						}
					}
				}
			}
		}
		if pv := os.Getenv("OW_WS_PVAR"); pv != "" { // a player variable of p1 and of the bots (index)
			i, _ := strconv.Atoi(pv)
			for _, e := range []uint32{p1.entity, 0xA0006500} {
				t.Logf("player %08X var %d = %#v", e, i, g.EntityVar(e, int(expr.EntityVarKey(i))))
			}
		}
		if p1.mover != nil {
			t.Logf("%s p1 at %v", name, p1.mover.Position)
		}
	}
	if len(log.unanswered) > 0 {
		var u []string
		for k := range log.unanswered {
			u = append(u, k)
		}
		sort.Strings(u)
		t.Logf("%s unanswered: %s", name, strings.Join(u, ", "))
	}
	result := "ok"
	c := log.counts
	if c["stopped"] > 0 || c["panic"] > 0 {
		result = "STOPPED: " + strings.ReplaceAll(cmp.Or(log.first["stopped"], log.first["panic"]), "|", "/")
	} else if len(cov.NotBound) > 0 {
		result = "partly bound"
	}
	for _, k := range []string{"goes-on", "budget", "cmp"} {
		if r := log.first[k]; r != "" {
			t.Logf("%s first %s: %s", name, k, r)
		}
	}
	return fmt.Sprintf("%s | %s | %s | %d | %d | %d | %d | %d | %d | %d | %.1f / %.0f | %.1f / %.1f / %.1f", name, bound, result, c["stopped"],
		c["goes-on"], c["budget"], c["aborts"], ran(), ran()-lateFrom, x.Lasting(), float64(total.Microseconds())/1000/float64(max(ticks, 1)),
		float64(slowest.Microseconds())/1000, float64(maxBits)/1000, float64(allBits)/1000/(a.now-began), float64(lateBits)/1000/10)
}

// soakReplay is OW_WS_REPLAY's commands: the first human's command lines of an input recording (inputrec.go) from frame
// OW_WS_REPLAY_FROM on; nil without one.
func soakReplay(t *testing.T) []commands.Command {
	path := os.Getenv("OW_WS_REPLAY")
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	from, _ := strconv.Atoi(os.Getenv("OW_WS_REPLAY_FROM"))
	var out []commands.Command
	for _, line := range strings.Split(string(data), "\n") {
		var l struct {
			T                     string
			F, B, Fw, R, Y, Pi, A int
		}
		if json.Unmarshal([]byte(line), &l) != nil || l.T != "c" || l.F < from {
			continue
		}
		out = append(out, commands.Command{Buttons: l.B, Forward: l.Fw, Right: l.R, Yaw: l.Y, Pitch: l.Pi, Action: l.A})
	}
	return out
}

// ackAll acknowledges every chunk the players were sent, as their clients do (ackMode does the mode entity's only).
func ackAll(a *bench, seen map[*Player]int, players ...*Player) {
	for _, p := range players {
		box := a.boxes[p]
		for ; seen[p] < len(box.entities); seen[p]++ {
			if ack, ok := box.entities[seen[p]].Stream.(interface{ Arrived(int) }); ok {
				ack.Arrived(box.entities[seen[p]].ChunkLast)
			}
		}
	}
}

func firstItem(a expr.Array) expr.Value {
	if len(a) == 0 {
		return nil
	}
	return a[0]
}
