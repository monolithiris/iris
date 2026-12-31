// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
	"openwatch/internal/tasks"
)

// s104Scene is a practice floor with one player on the named hero, his client acknowledging what it is sent, and the match's
// crash records taken by the test.
func s104Scene(t *testing.T, name string) (*scene, *Player, func(float64, *input), *[]crashRecord) {
	t.Helper()
	deps := testDeps(t)
	var guid uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == name {
			guid = h.GUID
		}
	}
	if guid == 0 {
		t.Fatalf("no hero %s", name)
	}
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	records := &[]crashRecord{}
	s.a.m.crashSink = func(r crashRecord) { *records = append(*records, r) }
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, guid)
	drive := ackedDrive(s, p)
	drive(3, nil)
	if p.bodyScript == nil {
		t.Fatalf("%s has no body statescript", name)
	}
	return s, p, drive, records
}

// numbers are the body's numeric entity variables.
func numbers(p *Player) map[int]float64 {
	out := map[int]float64{}
	for _, v := range p.bodyScript.Comp.EntityVars() {
		if value := v.Value(); nodes.IsPlainNumber(value) {
			out[v.ID] = expr.Float(value)
		}
	}
	return out
}

// s104Hold presses buttons for seconds of ticks.
func s104Hold(drive func(float64, *input), buttons int, seconds float64) {
	for i := 0; i < int(seconds/0.016); i++ {
		drive(0.016, &input{buttons: buttons})
	}
}

// cooldownOf is the cooldown left on the body's Ability started by the logical button (-1: none active).
func cooldownOf(p *Player, button int) float64 {
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, st := range inst.States() {
			if a, ok := st.H.(*nodes.Ability); ok && st.Active && a.StartButton() == button {
				return expr.Float(a.Output(0))
			}
		}
	}
	return -1
}

// A panic in a node of Tracer's weapon graph while she fires (a test hook on the state begins of her body's component) is
// contained: the crash record names the node, her body is made again where she stood with what it held (the Recall's cooldown,
// the ultimate's charge, the clip, the pools), her client is sent the old body's destroy (its copy of the old script ends there),
// and the new body fires, reloads and blinks.
func TestS104APanicDuringFireRebuildsTheBodyWithWhatItHeld(t *testing.T) {
	t.Parallel()
	s, p, drive, records := s104Scene(t, "Tracer")
	m := s.a.m

	// the nodes that begin when she fires and not while she stands: the weapon's
	idle := map[[2]int]bool{}
	firing := map[[2]int]bool{}
	var into map[[2]int]bool
	hook := func(inst *runtime.Instance, node *graph.Node) {
		if into != nil {
			into[[2]int{inst.Graph.Index, node.Pos}] = true
		}
	}
	p.bodyScript.Comp.Ran = chainRan(p.bodyScript.Comp.Ran, hook)
	into = idle
	drive(0.5, nil)
	before := numbers(p)
	into = firing
	s104Hold(drive, btnPrimary, 0.4)
	into = nil
	drive(0.3, nil)
	fired := numbers(p)
	var clip []int // the variables firing lowered: the ammunition
	for id, v := range before {
		if f, ok := fired[id]; ok && f < v && v-f >= 1 {
			clip = append(clip, id)
		}
	}
	if len(clip) == 0 {
		t.Fatalf("firing lowered no numeric entity variable: before %v after %v", before, fired)
	}
	var chosen [2]int
	for k := range firing {
		if !idle[k] && (chosen == [2]int{} || k[0] < chosen[0] || k[0] == chosen[0] && k[1] < chosen[1]) {
			chosen = k
		}
	}
	if chosen == [2]int{} {
		t.Fatal("no node began only while firing")
	}

	// what the body holds: the Recall's cooldown (ability 2, logical button 36), half the ultimate, half the pools
	s104Hold(drive, btnAbility2, 0.05)
	drive(1.2, nil)
	recall := cooldownOf(p, 36)
	if recall <= 1 {
		t.Fatalf("Recall's cooldown %v after its use, want it running", recall)
	}
	p.bodyScript.Comp.Set(342, 50.0)
	m.combat.LowerTo(p.body, 0.5)
	drive(0.1, nil)
	pools, _, _ := m.combat.PoolsOf(p.body)
	held := numbers(p)

	// the panic, armed on the chosen node, once
	armed := true
	p.bodyScript.Comp.Ran = chainRan(p.bodyScript.Comp.Ran, func(inst *runtime.Instance, node *graph.Node) {
		if armed && inst.Graph.Index == chosen[0] && node.Pos == chosen[1] {
			armed = false
			held = numbers(p)
			pools, _, _ = m.combat.PoolsOf(p.body)
			panic("s104 test: a weapon node fails")
		}
	})
	oldBody, at := p.body, p.mover.Position
	box := s.a.boxes[p]
	sent := len(box.entities)
	for i := 0; i < 40 && armed; i++ {
		drive(0.016, &input{buttons: btnPrimary})
	}
	if armed {
		t.Fatalf("the chosen node %X n%d did not begin again under fire", chosen[0], chosen[1])
	}
	for i := 0; i < 125 && (p.body == oldBody || p.scriptCarry != nil || p.bodyScript == nil); i++ {
		drive(0.016, nil) // until the new body has what the old one held (read at once: the spawn room heals)
	}
	poolsNow, _, _ := m.combat.PoolsOf(p.body)
	clipNow := numbers(p)
	drive(0.5, nil)

	if len(*records) != 1 {
		t.Fatalf("%d crash records, want 1: %+v", len(*records), *records)
	}
	r := (*records)[0]
	t.Logf("crash record: kind %s graph %s inst %d node %s action %q panic %q", r.Kind, r.Graph, r.Instance, r.Node, r.Action, r.Panic)
	if r.Kind != "body" || r.Player != p.name || r.Hero != "Tracer" || r.Panic == "" || r.Stack == "" || r.Node == "" {
		t.Fatalf("crash record %+v", r)
	}
	if want := hex(uint64(chosen[0])); r.Graph != leftPad4(want) {
		t.Errorf("crash record graph %s, want %04X", r.Graph, chosen[0])
	}
	if p.bodyScript == nil || p.body == oldBody || p.scriptDown {
		t.Fatalf("after the panic: script %v body %08X (was %08X) down %v", p.bodyScript != nil, p.body, oldBody, p.scriptDown)
	}
	if d := dist(p.mover.Position, at); d > 0.5 {
		t.Errorf("the new body stands %.2f m from the old one", d)
	}
	// the client's view: the old body's destroy, and no frame of the old script after it (which would keep the client's
	// predicted copy of it going)
	destroyed, stale := false, 0
	for _, u := range box.entities[sent:] {
		switch {
		case u.Entity == oldBody && u.Op == world.OpDestroy:
			destroyed = true
		case u.Entity == oldBody && destroyed:
			stale++
		}
	}
	if !destroyed || stale > 0 {
		t.Errorf("the client's view of the old body: destroy sent %v, %d updates after it", destroyed, stale)
	}

	// what it held came back
	if c := cooldownOf(p, 36); c < recall-2.5 || c <= 0 {
		t.Errorf("Recall's cooldown %v after the rebuild, want about %v less the time since", c, recall)
	}
	if u := ultCharge(p.bodyScript); u < 49 {
		t.Errorf("the ultimate's charge %v after the rebuild, want 50", u)
	}
	if now := poolsNow; now[0]+now[1]+now[2] > pools[0]+pools[1]+pools[2]+5 {
		t.Errorf("pools %v after the rebuild, want %v", now, pools)
	}
	for _, id := range clip {
		if after := clipNow; after[id] != held[id] {
			t.Errorf("clip variable #%d is %v after the rebuild, want %v", id, after[id], held[id])
		}
	}

	// and the new body plays: fire lowers the clip, reload fills it, blink runs
	shot := numbers(p)
	s104Hold(drive, btnPrimary, 0.4)
	drive(0.3, nil)
	lowered := false
	for _, id := range clip {
		if numbers(p)[id] < shot[id] {
			lowered = true
		}
	}
	if !lowered {
		t.Errorf("firing after the rebuild lowered no clip variable %v: %v -> %v", clip, shot, numbers(p))
	}
	s104Hold(drive, btnReload, 0.05)
	drive(2.5, nil)
	full := true
	for _, id := range clip {
		if numbers(p)[id] < before[id] {
			full = false
		}
	}
	if !full {
		t.Errorf("reload after the rebuild: clip %v, want back to %v", numbers(p), before)
	}
	blinked := 0
	for i := 0; i < 30; i++ {
		in := input{}
		if i < 3 {
			in.buttons = btnShift
		}
		drive(0.016, &in)
		if abilityRunning(p, 35) {
			blinked++
		}
	}
	if blinked < 2 {
		t.Errorf("Blink ran %d ticks after the rebuild, want it to run", blinked)
	}
	if len(*records) != 1 {
		t.Errorf("%d crash records after play, want 1", len(*records))
	}
}

// A body whose script fails again and again is never left without one: three rebuilds in place, then, after a back-off, a
// fresh respawn at the spawn point with nothing carried (where the fourth failure used to leave a scriptless body for good).
func TestS104RepeatedPanicsNeverLeaveAScriptlessBody(t *testing.T) {
	t.Parallel()
	s, p, drive, records := s104Scene(t, "Tracer")
	m := s.a.m
	for i := 0; i < restartsPerWindow+1; i++ {
		if p.bodyScript == nil {
			t.Fatalf("failure %d: no body script to fail", i+1)
		}
		m.bodyFailed(p, "body", &testPanic)
		drive(0.1, nil)
	}
	if !p.scriptDown || p.scriptWait == 0 {
		t.Fatalf("after %d failures: down %v wait %d, want the back-off", restartsPerWindow+1, p.scriptDown, p.scriptWait)
	}
	wait := p.scriptWait - m.tick
	drive(float64(wait+20)*0.016, nil)
	if p.bodyScript == nil || p.scriptDown || p.scriptFresh != 1 {
		t.Fatalf("after the back-off: script %v down %v fresh %d, want a fresh body", p.bodyScript != nil, p.scriptDown, p.scriptFresh)
	}
	if p.scriptCarry != nil {
		t.Error("the fresh respawn carries what the failing bodies held")
	}
	if len(*records) != restartsPerWindow+1 {
		t.Errorf("%d crash records, want %d", len(*records), restartsPerWindow+1)
	}
	s104Hold(drive, btnPrimary, 0.3)
	if p.bodyScript == nil {
		t.Fatal("the fresh body lost its script under fire")
	}
}

var testPanic = struct{ s string }{"s104 test"}

// A panic in the player's controller script (a hook on its state begins, armed for the next one) is contained: the step that
// faulted ends, the controller goes on in its states with what it holds, and the hero select goes on (a pick after it is made).
// A controller that keeps failing (controllerContained panics in the window) is made again from its graph, with its variables,
// its frames numbered past the old one's.
func TestS104AControllerPanicKeepsTheHeroSelect(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := newBenchWith(t, game, nil)
	var records []crashRecord
	a.m.crashSink = func(r crashRecord) { records = append(records, r) }
	p, q := a.join(1, "blue", 0), a.join(2, "red", 1)
	a.spawn(q)
	a.pick(q, chargeHero)
	a.spawn(p)
	for i := 0; i < 10*62 && p.controller == nil; i++ {
		a.step()
	}
	if p.controller == nil {
		t.Fatal("the player's controller did not run from its graph")
	}
	a.m.SwitchHero(p, chargeHero)
	for i := 0; i < 60*62 && (!p.hasBody || p.hero.GUID != chargeHero); i++ {
		a.step()
	}
	if !p.hasBody || p.hero.GUID != chargeHero {
		t.Fatalf("the first pick: body %v hero %X", p.hasBody, p.hero.GUID)
	}
	a.run(1)
	old := p.controller
	//lint:ignore SA4006 the test keeps the assignment as the walk's state; the value is not read after it
	last := old.Stream.Last()
	armed := true
	old.Comp.Ran = chainRan(old.Comp.Ran, func(*runtime.Instance, *graph.Node) {
		if armed {
			armed = false
			panic("s104 test: a controller node fails")
		}
	})
	a.m.SwitchHero(p, strikeHero) // the pick's message runs the controller's states
	for i := 0; i < 5*62 && armed; i++ {
		a.step()
	}
	if armed {
		t.Fatal("the controller ran no state after the pick")
	}
	a.run(0.2)
	if len(records) != 1 || records[0].Kind != "controller" || records[0].Node == "" {
		t.Fatalf("crash records %+v, want the controller's", records)
	}
	if p.controller != old {
		t.Fatal("a first panic remade the controller, want it contained")
	}
	a.m.SwitchHero(p, tankHero)
	for i := 0; i < 20*62 && p.hero.GUID != tankHero; i++ {
		a.step()
	}
	if p.hero.GUID != tankHero || !p.hasBody {
		t.Fatalf("the pick after the controller's panic: hero %X body %v, want %X", p.hero.GUID, p.hasBody, tankHero)
	}

	// one more in the window: remade from its graph, numbered past the old one's frames
	last = old.Stream.Last()
	for range controllerContained + 1 { // the first ones in a new window are contained
		a.m.controllerFailed(p, &tasks.Panic{Value: "s104 test: again", Stack: "test"})
	}
	a.run(0.2)
	if p.controller == nil || p.controller == old {
		t.Fatalf("the failing controller was not made again (controller %v)", p.controller != nil)
	}
	if p.controller.NumberAfter < last {
		t.Errorf("the new controller's frames come after %d, want past the old one's %d", p.controller.NumberAfter, last)
	}
	if n := len(records); n < 2 || records[n-1].Action != "controller stopped; made again with its variables" {
		t.Errorf("crash records %+v, want the remake's", records)
	}
}

// A panic in the script of a made entity (Ashe's B.O.B.) when it is told something ends the entity cleanly, where it used to
// stay in the world with a script that was told nothing more.
func TestS104AMadeEntityPanicEndsIt(t *testing.T) {
	t.Parallel()
	s, _ := deployRun(t, "Ashe", btnUltimate, false, true, 3)
	var records []crashRecord
	s.a.m.crashSink = func(r crashRecord) { records = append(records, r) }
	var target uint32
	for _, e := range s.madeAll() {
		if e.Script() != nil && e.Master != 0 {
			target = e.ID
			s.a.m.bodyTold(e.Script(), func() { panic("s104 test: a pet's node fails") })
			break
		}
	}
	if target == 0 {
		t.Skip("Ashe's ultimate made no scripted pet")
	}
	for _, e := range s.madeAll() {
		if e.ID == target {
			t.Fatalf("the pet %08X is still in the world after its script failed", target)
		}
	}
	if len(records) != 1 || records[0].Kind != "pet" || records[0].Action != "entity removed" {
		t.Fatalf("crash records %+v, want the pet's removal", records)
	}
}

// chainRan runs the component's own Ran hook, then the test's.
func chainRan(own, test func(*runtime.Instance, *graph.Node)) func(*runtime.Instance, *graph.Node) {
	return func(inst *runtime.Instance, node *graph.Node) {
		if own != nil {
			own(inst, node)
		}
		test(inst, node)
	}
}

func leftPad4(s string) string {
	for len(s) < 4 {
		s = "0" + s
	}
	return s
}

// The crash log takes one JSON line per recovered panic, with the version, the match and the script, up to maxCrashRecords
// for a match; the rest are counted.
func TestS104TheCrashLogIsBoundedJSONLines(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) { d.Bots = &bots.Table{} })
	dir := os.Getenv("GOTMPDIR")
	if dir == "" {
		dir = t.TempDir()
	}
	f, err := os.CreateTemp(dir, "s104-crashes-*.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	f.Close()
	defer os.Remove(path)
	deps := *a.m.deps
	deps.CrashLogPath = path
	a.m.deps = &deps
	for i := range maxCrashRecords + 8 {
		a.m.noteCrash("body", nil, nil, &tasks.Panic{Value: fmt.Sprintf("s104 test %d", i), Stack: "here"}, "test")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != maxCrashRecords || a.m.crashes != maxCrashRecords+8 {
		t.Fatalf("%d lines, %d counted; want %d lines, %d counted", len(lines), a.m.crashes, maxCrashRecords, maxCrashRecords+8)
	}
	var r crashRecord
	if err := json.Unmarshal([]byte(lines[0]), &r); err != nil {
		t.Fatal(err)
	}
	if r.Version == "" || r.Match != a.m.Label() || r.Kind != "body" || r.Panic != "panic: s104 test 0" || r.Stack != "here" || r.Time == "" {
		t.Fatalf("record %+v", r)
	}
}
