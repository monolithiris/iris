// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

// The server half of the client-server agreement harness (OpenWatchClient docs/COVERAGE.md, "Agreement traces"): a hero
// body's graphs run on the server runtime with a scripted command-bit input, a command frame at a time, and a canonical trace
// of what changed each frame, in the line format of the client's half (ow_script::agree): variables, states entered and left,
// instances made and gone. tools/agree.py diffs the two.
//
// TestAgreementTraceFormat pins the format; TestDumpAgreementTrace writes traces when OW_AGREE_IN (input scripts, ';'
// separated) and OW_AGREE_OUT (a folder) are set, else it is skipped.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// agreeHold is a run of frames with command bits and movement throttles (forward and right, -127..127 as the command's).
type agreeHold struct {
	From, To, Buttons, Forward, Right int
}

type agreeScript struct {
	Hero   uint64
	Graph  *uint64
	Frames int
	Inputs []agreeHold
	// Map is the 002 map the own body walks (0: the harness floor) and Spawn its feet there; the enemy stays 12 m ahead of the
	// origin either way.
	Map   uint64
	Spawn [3]float64
}

func agreeHex(v any) (uint64, bool) {
	switch x := v.(type) {
	case string:
		n, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimPrefix(x, "0x"), "0X"), 16, 64)
		return n, err == nil
	case float64:
		return uint64(x), true
	}
	return 0, false
}

func parseAgreeScript(raw []byte) (agreeScript, error) {
	var j struct {
		Hero   any `json:"hero"`
		Graph  any `json:"graph"`
		Frames int `json:"frames"`
		Inputs []struct {
			From    int `json:"from"`
			To      int `json:"to"`
			Buttons int `json:"buttons"`
			Forward int `json:"forward"`
			Right   int `json:"right"`
		} `json:"inputs"`
		Map   any       `json:"map"`
		Spawn []float64 `json:"spawn"`
	}
	if err := json.Unmarshal(raw, &j); err != nil {
		return agreeScript{}, err
	}
	var s agreeScript
	var ok bool
	if s.Hero, ok = agreeHex(j.Hero); !ok {
		return s, fmt.Errorf("no hero")
	}
	if g, ok := agreeHex(j.Graph); ok {
		s.Graph = &g
	}
	s.Frames = j.Frames
	for _, h := range j.Inputs {
		s.Inputs = append(s.Inputs, agreeHold{h.From, h.To, h.Buttons, h.Forward, h.Right})
	}
	s.Map, _ = agreeHex(j.Map)
	copy(s.Spawn[:], j.Spawn)
	return s, nil
}

func (s agreeScript) bits(f int) int {
	b := 0
	for _, h := range s.Inputs {
		if f >= h.From && f <= h.To {
			b |= h.Buttons
		}
	}
	return b
}

// axes are frame f's forward and right throttles: the last hold over the frame that has any (holds of bits alone keep them).
func (s agreeScript) axes(f int) (forward, right int) {
	for _, h := range s.Inputs {
		if f >= h.From && f <= h.To && (h.Forward != 0 || h.Right != 0) {
			forward, right = h.Forward, h.Right
		}
	}
	return forward, right
}

// agreeCanon is a value in the trace's canonical form (see ow_script::agree).
func agreeCanon(v expr.Value, own uint32) any {
	switch x := v.(type) {
	case nil:
		return nil
	case bool, int, float64, string:
		return x
	case expr.Asset:
		return fmt.Sprintf("0x%X", x.GUID)
	case expr.Entity:
		switch {
		case x.ID == 0:
			return 0
		case x.ID == own:
			return "self"
		}
		return "ent"
	case expr.Vec3:
		return []float64{x.X, x.Y, x.Z}
	case expr.Handle:
		return "handle"
	case expr.Array:
		out := []any{}
		for _, e := range x {
			out = append(out, agreeCanon(e, own))
		}
		return out
	case expr.Map:
		out := []any{}
		for _, it := range x.Items {
			out = append(out, []any{agreeCanon(it.Key, own), agreeCanon(it.Value, own)})
		}
		return out
	}
	return fmt.Sprintf("%T", v)
}

type agreeKey struct {
	G string
	O int
}

type agreeInst struct {
	Vars   map[int]string // canonical JSON
	States map[int]string // class
	// Writers is the last writer of each var (runtime.Writer: "0x<graph> n<node pos> <class>" or "engine"); the line's "w".
	Writers map[int]string
}

type agreeView map[agreeKey]agreeInst

func agreeLine(m map[string]any) string {
	raw, err := json.Marshal(m) // map keys come out sorted, as serde_json writes them
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func sortedKeys[V any](m map[int]V) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

// agreeDiff is the lines a frame adds, in the client half's order: by (graph key, occurrence), then instance made/gone, vars
// written, vars gone, states on, states off.
func agreeDiff(frame int, before, now agreeView) []string {
	keys := map[agreeKey]bool{}
	for k := range before {
		keys[k] = true
	}
	for k := range now {
		keys[k] = true
	}
	order := make([]agreeKey, 0, len(keys))
	for k := range keys {
		order = append(order, k)
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].G != order[j].G {
			return order[i].G < order[j].G
		}
		return order[i].O < order[j].O
	})
	var out []string
	for _, k := range order {
		a, hadA := before[k]
		b, hadB := now[k]
		if k.G != "entity" && hadA != hadB {
			kind := "inst+"
			if hadA {
				kind = "inst-"
			}
			out = append(out, agreeLine(map[string]any{"f": frame, "k": kind, "g": k.G, "o": k.O}))
		}
		for _, id := range sortedKeys(b.Vars) {
			if old, ok := a.Vars[id]; !ok || old != b.Vars[id] {
				line := map[string]any{"f": frame, "k": "var", "g": k.G, "o": k.O, "id": id, "v": json.RawMessage(b.Vars[id])}
				if w := b.Writers[id]; w != "" {
					line["w"] = w
				}
				out = append(out, agreeLine(line))
			}
		}
		for _, id := range sortedKeys(a.Vars) {
			if _, ok := b.Vars[id]; !ok {
				out = append(out, agreeLine(map[string]any{"f": frame, "k": "var", "g": k.G, "o": k.O, "id": id, "v": nil}))
			}
		}
		for _, s := range sortedKeys(b.States) {
			if _, ok := a.States[s]; !ok {
				out = append(out, agreeLine(map[string]any{"f": frame, "k": "on", "g": k.G, "o": k.O, "s": s, "c": b.States[s]}))
			}
		}
		for _, s := range sortedKeys(a.States) {
			if _, ok := b.States[s]; !ok {
				out = append(out, agreeLine(map[string]any{"f": frame, "k": "off", "g": k.G, "o": k.O, "s": s, "c": a.States[s]}))
			}
		}
	}
	return out
}

// agreeBegins is, per graph instance, how often each state has begun (State.Counter, u16): the second half of a frame's look.
type agreeBegins map[agreeKey]map[int]int

// agreeHidden is the hidden state cycles of a frame (the client's ow_script::agree::hidden_lines): for every state whose begin
// counter moved more than the on/off diff shows (one that began and ended inside the frame), one on and one off line with
// "h":1 per extra begin.
func agreeHidden(frame int, before, now agreeView, b0, b1 agreeBegins) []string {
	keys := make([]agreeKey, 0, len(b1))
	for k := range b1 {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].G != keys[j].G {
			return keys[i].G < keys[j].G
		}
		return keys[i].O < keys[j].O
	})
	var out []string
	for _, k := range keys {
		for _, s := range sortedKeys(b1[k]) {
			d := (b1[k][s] - b0[k][s]) & 0xFFFF
			if d == 0 {
				continue
			}
			_, a := before[k].States[s]
			_, b := now[k].States[s]
			ai, bi := 0, 0
			if a {
				ai = 1
			}
			if b {
				bi = 1
			}
			begins := d - (1-ai)*bi
			ends := d + ai - bi - ai*(1-bi)
			class := now[k].States[s]
			if class == "" {
				class = before[k].States[s]
			}
			for n := min(begins, ends); n > 0; n-- {
				out = append(out, agreeLine(map[string]any{"f": frame, "k": "on", "g": k.G, "o": k.O, "s": s, "c": class, "h": 1}))
				out = append(out, agreeLine(map[string]any{"f": frame, "k": "off", "g": k.G, "o": k.O, "s": s, "c": class, "h": 1}))
			}
		}
	}
	return out
}

func agreeBeginsOf(b *driver.BodyScript) agreeBegins {
	out := agreeBegins{}
	insts := slices.Clone(b.Comp.Instances())
	sort.SliceStable(insts, func(i, j int) bool { return insts[i].ID < insts[j].ID })
	seen := map[string]int{}
	for _, inst := range insts {
		g := fmt.Sprintf("0x%X", inst.Graph.Index)
		o := seen[g]
		seen[g]++
		m := map[int]int{}
		for _, s := range inst.States() {
			m[s.Index] = s.Counter
		}
		out[agreeKey{g, o}] = m
	}
	return out
}

func agreeJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func agreeViewOf(b *driver.BodyScript, own uint32) agreeView {
	view := agreeView{}
	insts := slices.Clone(b.Comp.Instances())
	sort.SliceStable(insts, func(i, j int) bool { return insts[i].ID < insts[j].ID })
	seen := map[string]int{}
	for _, inst := range insts {
		g := fmt.Sprintf("0x%X", inst.Graph.Index)
		o := seen[g]
		seen[g]++
		vi := agreeInst{Vars: map[int]string{}, States: map[int]string{}, Writers: map[int]string{}}
		for _, v := range inst.Vars() {
			vi.Vars[v.ID] = agreeJSON(agreeCanon(v.Value(), own))
			vi.Writers[v.ID] = string(b.Comp.WriterOf(v))
		}
		for _, s := range inst.States() {
			if s.Active {
				vi.States[s.Index] = s.Node.Class
			}
		}
		view[agreeKey{g, o}] = vi
	}
	ent := agreeInst{Vars: map[int]string{}, States: map[int]string{}, Writers: map[int]string{}}
	for _, v := range b.Comp.EntityVars() {
		ent.Vars[v.ID] = agreeJSON(agreeCanon(v.Value(), own))
		ent.Writers[v.ID] = string(b.Comp.WriterOf(v))
	}
	view[agreeKey{"entity", 0}] = ent
	return view
}

// agreeFilterWord is the own body's filter word both halves use.
const agreeFilterWord = 0x0001_4041 | 0x80_0000

func agreeTrace(t testing.TB, f *fixture, s agreeScript) []string {
	// The client half's own body carries filter word 0x14041 | 0x800000<<team (team 0; ow-script harness add_body); without one the
	// entity-filter evaluator (STUConfigVarGetEntityPassesFilter) does not settle and the switches on the body's own word (0x4B states 12-14) stay false.
	// The enemy 12 m ahead (agree_world_test.go) is in the target searches from the spawn on; the own body's mover (when on) is made
	// once the body's record is known and stands where the body does until then.
	var mv *mover.Mover
	world := agreeWorld{own: entityID, feet: func() [3]float64 {
		if mv == nil {
			return [3]float64{}
		}
		return mv.Position
	}}
	b := f.body(t, s.Hero, entityID, start, func(c *driver.Config) {
		c.Filter = agreeFilterWord
		spawn := s.Spawn
		c.Position = &spawn // the client half's own body stands at the spawn (the origin on the floor; ow-script harness hero_world)
		wire := c.Wire
		c.Wire = func(b *driver.BodyScript) { // writers recorded from the spawn on (frame 0's writes too)
			b.Comp.RecordWriters()
			wireAgreeWorld(b, world)
			if g := os.Getenv("OW_AGREE_DBG"); g != "" { // node begin/run lines containing the text (debugging a trace)
				b.Comp.Trace = func(l string) {
					if strings.Contains(l, g) {
						fmt.Println(l)
					}
				}
			}
			if wire != nil {
				wire(b)
			}
		}
	})
	if agreeMoverOn() {
		mv = agreeMover(t, f, b, s)
	}
	enemy := agreeEnemy(t, f, s.Hero)
	b.World.Auras = func(entity uint32) *runtime.Component {
		if entity == agreeEnemyID {
			return enemy.Comp
		}
		return nil
	}
	var remote map[int]string
	var graph any
	if s.Graph != nil {
		graph = fmt.Sprintf("0x%X", *s.Graph&0xFFFFFFFF)
	}
	lines := []string{agreeLine(map[string]any{"k": "meta", "side": "server", "hero": fmt.Sprintf("0x%X", s.Hero), "graph": graph, "frames": s.Frames})}
	before := agreeView{}
	now := agreeViewOf(b, entityID)
	lines = append(lines, agreeDiff(0, before, now)...)
	b0 := agreeBeginsOf(b)
	lines = append(lines, agreeHidden(0, before, now, agreeBegins{}, b0)...)
	before = now
	var rl []string
	rl, remote = agreeRemote(0, remote, enemy)
	lines = append(lines, rl...)
	var pools string
	rl, pools = agreePools(0, pools, b)
	lines = append(lines, rl...)
	var lastPos [3]float64
	for fr := 1; fr <= s.Frames; fr++ {
		// The client half's own body looks along yaw 0, pitch 0 (ow-script harness add_body: Transform yaw/pitch 0), so every
		// command carries that view; without one STUConfigVarGetEntityFacingVector (the view direction) has no answer here and the Leap's
		// STUConfigVarClampDirectionVectorToAngles (0x10A n85) reads forward for both of its vectors.
		forward, right := s.axes(fr)
		agreeStep(b, mv, start+fr, s.bits(fr), forward, right)
		enemy.Run(driver.Command{Frame: start + fr, View: &driver.View{}})
		if mv != nil { // the own body's movement record as the client hears it (1/1024 m grid): the client half moves its body there
			if p := agreeGrid(mv.Position); p != lastPos {
				lines = append(lines, agreeLine(map[string]any{"f": fr, "k": "pos", "p": p, "v": agreeGrid(mv.Velocity)}))
				lastPos = p
			}
		}
		now = agreeViewOf(b, entityID)
		b1 := agreeBeginsOf(b)
		lines = append(lines, agreeDiff(fr, before, now)...)
		lines = append(lines, agreeHidden(fr, before, now, b0, b1)...)
		before, b0 = now, b1
		rl, remote = agreeRemote(fr, remote, enemy)
		lines = append(lines, rl...)
		rl, pools = agreePools(fr, pools, b)
		lines = append(lines, rl...)
	}
	return lines
}

// agreePools is the "pools" line of a frame when the own body's health component changed: per list (0 health, 1 armour,
// 2 shields) the flagged part and the temporary part on top, [list, most, now, temporary] (driver pools_book.go: the
// HealthPool states make component 51, the client never writes it). The live client hears the component in the frames
// (ow_world Health::from_components); the client half writes it into its own body's component 51 (ow_script::agree ServerFeed).
func agreePools(frame int, last string, b *driver.BodyScript) ([]string, string) {
	parts := [][4]any{}
	if b.World.HasPools {
		p := b.World.Pools
		for k := range 3 {
			if p.FlaggedMost[k] > 0 || p.FlaggedNow[k] > 0 {
				parts = append(parts, [4]any{k, p.FlaggedMost[k], p.FlaggedNow[k], false})
			}
			if most, now := p.Most[k]-p.FlaggedMost[k], p.Now[k]-p.FlaggedNow[k]; most > 0 || now > 0 {
				parts = append(parts, [4]any{k, most, now, true})
			}
		}
	}
	now := agreeJSON(parts)
	if now == last || (last == "" && len(parts) == 0) {
		return nil, now
	}
	return []string{agreeLine(map[string]any{"f": frame, "k": "pools", "e": "own", "parts": json.RawMessage(now)})}, now
}

// agreeEnemy is the harness's enemy body (agree_world_test.go): the same hero on team 1, 12 m ahead, idle. Its script runs so
// the auras the own body's ApplyAura states put on it (Reinhardt's charge: aura 0x04A -> graph 0x058 n6 Stack on its var 2024)
// run there as in the match, and what it synchronises reaches the client half as "rvar" lines (agreeRemote).
func agreeEnemy(t testing.TB, f *fixture, hero uint64) *driver.BodyScript {
	return f.body(t, hero, agreeEnemyID, start, func(c *driver.Config) {
		c.Filter = agreeEnemyWord
		c.Position = &[3]float64{0, 0, agreeEnemyAt}
	})
}

// agreeRemote is the "rvar" lines of a frame: the enemy's entity variables its frames carry to every client (Snapshot, the
// variables a remote H = 0 frame lists) that changed since the last frame, "v" in the typed form agreeTyped (null: gone). The
// client half writes them into its enemy body's records, as the live client's frames do (ow_script::agree ServerFeed).
func agreeRemote(frame int, last map[int]string, enemy *driver.BodyScript) ([]string, map[int]string) {
	now := map[int]string{}
	for _, e := range enemy.Snapshot().Vars.Flat() {
		if e.Key[0] == 0 {
			now[e.Key[1]] = agreeJSON(agreeTyped(e.Value.Value))
		}
	}
	var out []string
	for _, id := range sortedKeys(now) {
		if old, ok := last[id]; !ok || old != now[id] {
			out = append(out, agreeLine(map[string]any{"f": frame, "k": "rvar", "e": "enemy", "id": id, "v": json.RawMessage(now[id])}))
		}
	}
	for _, id := range sortedKeys(last) {
		if _, ok := now[id]; !ok {
			out = append(out, agreeLine(map[string]any{"f": frame, "k": "rvar", "e": "enemy", "id": id, "v": nil}))
		}
	}
	return out, now
}

// agreeTyped is a value of an "rvar" line, typed so the client half can rebuild it: {"i":n}, {"f":x}, {"a":"0x.."},
// {"e":"self"|"own"|"ent"|0} (self: the enemy, own: the own body), {"v":[x,y,z]}, {"s":".."}, {"l":[..]}, {"m":[[k,v]..]};
// bool and null as they are, "handle" for a state handle (not rebuilt).
func agreeTyped(v expr.Value) any {
	switch x := v.(type) {
	case nil, bool:
		return x
	case int:
		return map[string]any{"i": x}
	case float64:
		return map[string]any{"f": x}
	case string:
		return map[string]any{"s": x}
	case expr.Asset:
		return map[string]any{"a": fmt.Sprintf("0x%X", x.GUID)}
	case expr.Entity:
		switch x.ID {
		case 0:
			return map[string]any{"e": 0}
		case agreeEnemyID:
			return map[string]any{"e": "self"}
		case entityID:
			return map[string]any{"e": "own"}
		}
		return map[string]any{"e": "ent"}
	case expr.Vec3:
		return map[string]any{"v": []float64{x.X, x.Y, x.Z}}
	case expr.Array:
		out := []any{}
		for _, e := range x {
			out = append(out, agreeTyped(e))
		}
		return map[string]any{"l": out}
	case expr.Map:
		out := []any{}
		for _, it := range x.Items {
			out = append(out, []any{agreeTyped(it.Key), agreeTyped(it.Value)})
		}
		return map[string]any{"m": out}
	case expr.Handle:
		return "handle"
	}
	return fmt.Sprintf("%T", v)
}

// agreeGrid puts a vector on the movement record's 1/1024 m grid (ow-world movement.rs POSITION_UNITS).
func agreeGrid(v [3]float64) [3]float64 {
	for i := range v {
		v[i] = math.Round(v[i]*1024) / 1024
	}
	return v
}

func TestAgreementTraceFormat(t *testing.T) {
	s, err := parseAgreeScript([]byte(`{"hero":"0x02E000000000006E","graph":"0x0D000000000001A2","frames":5,"inputs":[{"from":1,"to":3,"buttons":1},{"from":2,"to":2,"buttons":8}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Hero != guidname.HeroSoldier76 || s.bits(1) != 1 || s.bits(2) != 9 || s.bits(4) != 0 || *s.Graph&0xFFFFFFFF != 0x1A2 {
		t.Fatalf("parsed %+v", s)
	}
	own := uint32(0x101)
	if agreeCanon(expr.Entity{ID: own}, own) != "self" || agreeCanon(expr.Entity{ID: 7}, own) != "ent" || agreeCanon(expr.Asset{GUID: 0xAB}, own) != "0xAB" {
		t.Fatal("canonical values changed")
	}
	before := agreeView{{"0x1A2", 0}: {Vars: map[int]string{5: "1"}, States: map[int]string{2: "Gone"}}}
	now := agreeView{
		{"0x1A2", 0}: {Vars: map[int]string{5: "2.5", 6: "true"}, States: map[int]string{3: "On"}, Writers: map[int]string{5: "0x1A2 n4 STU_SetVar"}},
		{"0x1B0", 0}: {Vars: map[int]string{}, States: map[int]string{}},
	}
	want := []string{
		`{"f":7,"g":"0x1A2","id":5,"k":"var","o":0,"v":2.5,"w":"0x1A2 n4 STU_SetVar"}`,
		`{"f":7,"g":"0x1A2","id":6,"k":"var","o":0,"v":true}`,
		`{"c":"On","f":7,"g":"0x1A2","k":"on","o":0,"s":3}`,
		`{"c":"Gone","f":7,"g":"0x1A2","k":"off","o":0,"s":2}`,
		`{"f":7,"g":"0x1B0","k":"inst+","o":0}`,
	}
	got := agreeDiff(7, before, now)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("lines\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The enemy's synchronised variables go to the client half typed (agreeTyped), so a float that is whole stays a float and an
// entity names the body it is.
func TestTheEnemysRemoteVariablesAreTyped(t *testing.T) {
	got := agreeJSON(agreeTyped(expr.Array{2.0, 3, true, nil, expr.Entity{ID: agreeEnemyID}, expr.Entity{ID: entityID},
		expr.Entity{ID: 7}, expr.Asset{GUID: 0xAB}, expr.Vec3{X: 1}}))
	want := `{"l":[{"f":2},{"i":3},true,null,{"e":"self"},{"e":"own"},{"e":"ent"},{"a":"0xAB"},{"v":[1,0,0]}]}`
	if got != want {
		t.Fatalf("typed %s want %s", got, want)
	}
	line := agreeLine(map[string]any{"f": 87, "k": "rvar", "e": "enemy", "id": 2024, "v": json.RawMessage(`{"f":1}`)})
	if line != `{"e":"enemy","f":87,"id":2024,"k":"rvar","v":{"f":1}}` {
		t.Fatalf("line %s", line)
	}
}

func TestAStateThatBeginsAndEndsInOneFrameIsTraced(t *testing.T) {
	st := func(on ...int) agreeInst {
		in := agreeInst{Vars: map[int]string{}, States: map[int]string{}}
		for _, s := range on {
			in.States[s] = "Hid"
		}
		return in
	}
	k := agreeKey{"0x1A2", 0}
	before, now := agreeView{k: st(2)}, agreeView{k: st(2)}
	b0, b1 := agreeBegins{k: {2: 1, 5: 3}}, agreeBegins{k: {2: 1, 5: 4}}
	got := agreeHidden(9, before, now, b0, b1)
	want := []string{
		`{"c":"","f":9,"g":"0x1A2","h":1,"k":"on","o":0,"s":5}`,
		`{"c":"","f":9,"g":"0x1A2","h":1,"k":"off","o":0,"s":5}`,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("lines %q want %q", got, want)
	}
	// a state the diff already shows going on is not hidden
	if got := agreeHidden(9, agreeView{k: st()}, agreeView{k: st(5)}, b0, b1); len(got) != 0 {
		t.Fatalf("visible begin traced as hidden: %v", got)
	}
}

func TestDumpAgreementTrace(t *testing.T) {
	in, out := os.Getenv("OW_AGREE_IN"), os.Getenv("OW_AGREE_OUT")
	if in == "" || out == "" {
		t.Skip("OW_AGREE_IN / OW_AGREE_OUT not set")
	}
	f := loadFixture(t)
	for _, path := range strings.Split(in, ";") {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		s, err := parseAgreeScript(raw)
		if err != nil {
			t.Fatal(err)
		}
		lines := agreeTrace(t, f, s)
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		target := filepath.Join(out, name+".server.jsonl")
		if err := os.WriteFile(target, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %d lines", target, len(lines))
	}
}
