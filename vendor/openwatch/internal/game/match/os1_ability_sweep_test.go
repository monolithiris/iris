// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
	"openwatch/internal/vec"
)

// os1 ability outcome sweep (probe, OS1_SWEEP=<csv path>, OS1_HEROES=a,b optional): every hero x {primary, secondary, shift,
// e, ult (filled)} x {an enemy tank 6 m ahead, a hurt teammate 6 m ahead}, the button held 2 s (primary/secondary) or pressed
// 3 ticks (the rest; the ult gets a primary press 1 s later to confirm a placement). Per run: the enemy's health lost, the
// teammate's health gained, the hero's own health change, how far the hero and the target moved, the entities made (defs),
// the graphs begun on the hero / target that were not running before the press (statuses), and the log's null reads and
// errors.

var os1Err = regexp.MustCompile(`(?i)\b(error|panic|failed|refus)`)

func os1Graphs(p *Player) map[int]bool {
	out := map[int]bool{}
	if p == nil {
		return out
	}
	// fx10: the graphs of what the controls act on (a driven pet's: D.Va's mech runs Defense Matrix, not the parked pilot)
	_, bs := p.steered()
	if bs == nil || bs.Comp == nil {
		return out
	}
	for _, inst := range bs.Comp.Instances() {
		for i, st := range inst.States() {
			if st.Active {
				out[inst.Graph.Index<<16|i] = true
			}
		}
	}
	return out
}

func os1New(before, after map[int]bool) string {
	seen := map[int]bool{}
	var gs []string
	for g := range after {
		if os.Getenv("OS1_STATES") == "1" && !before[g] { // graph:state of every newly active state
			gs = append(gs, fmt.Sprintf("%04X:%d", g>>16, g&0xFFFF))
			continue
		}
		if !before[g] && !seen[g>>16] {
			seen[g>>16] = true
			gs = append(gs, fmt.Sprintf("%04X", g>>16))
		}
	}
	sort.Strings(gs)
	return strings.Join(gs, " ")
}

// os1Run returns the row and the outcome on the target (the foe's loss or the ally's gain). pitch < 0 aims at the
// target's feet (atan of the eye height over the distance): placed and arcing abilities land there.
func os1Run(t *testing.T, hero uint64, logical, buttons int, held, ult, allyAhead bool, pitch int) (string, float64) {
	t.Helper()
	return os1RunWith(t, hero, logical, buttons, held, ult, allyAhead, pitch, os1Variant{})
}

// os1Variant is a run's setup beyond its button (hk16): Action is an action byte sent once, 1 s before the hurt and
// the press (2 = logical 16, the weapon manager 0x15 n5's "weapon 2" button: Torbjörn's Forge Hammer, weapon[2]);
// Chord are command bits held with the button for the whole press (the secondary: Brigitte's Shield Bash 0EE3 runs
// under the held barrier).
// os1ChordLead is how many ticks a chord is held alone before the press (the knock survey's 20: barrier up).
const os1ChordLead = 20

type os1Variant struct {
	Action, Chord int
}

func os1RunWith(t *testing.T, hero uint64, logical, buttons int, held, ult, allyAhead bool, pitch int, v os1Variant) (string, float64) {
	t.Helper()
	log := &me5Log{}
	sizes := [2]int{2, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) {
		d.Collision = floorLibrary(t, practice(sizes))
		d.Log = log
	}, sceneHero{"Alpha", hero, 0}, sceneHero{"Bravo", tankHero, 1}, sceneHero{"Charlie", tankHero, 0})
	a, foe, ally := s.order[0], s.order[1], s.order[2]
	s.acked = map[*Player]int{} // the clients acknowledge what they are sent: a pet's controls (D.Va's mech) need it
	idle0 := []actor{{a, steady(input{})}, {foe, steady(input{})}, {ally, steady(input{})}}
	for i := 0; i < 20 && a.handingOver(); i++ { // the hero's pet takes the controls once the client has it
		s.drive(0.1, idle0...)
	}
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	// OS1_DIST (m, default 6), OS1_SECS (default 2), OS1_SELFDMG (hp taken off the hero before the press, default 0) and
	// OS1_HOLD=1 (hold every button the whole run) make fair setups for reach, slow abilities and self heals. OS1_PITCH (the
	// aim's pitch, 65536 a turn, down positive) aims a placed ability at the floor: level, Sigma's Gravitic Flux goes to its
	// 35 m reach (the placement aim STUStatescriptStateFindGround's m_searchDistMax) and lifts nobody 6 m ahead.
	// os2: the window is 5 s by default (Meteor Strike, Gravitic Flux, Self-Destruct and the ults that place first need
	// more than 2 s) and the hero is hurt by 100 so that self heals show.
	dist, secs, selfDmg := os1Env("OS1_DIST", 6), os1Env("OS1_SECS", 5), os1Env("OS1_SELFDMG", 100)
	if pitch < 0 {
		pitch = int(math.Round(math.Atan2(eyeHeight(a), dist) / (2 * math.Pi) * 65536))
	}
	if _, ok := os.LookupEnv("OS1_PITCH"); ok {
		pitch = int(os1Env("OS1_PITCH", 0))
	}
	held = held || os.Getenv("OS1_HOLD") == "1"
	if allyAhead {
		s.placeFrom(ally, a, [3]float64{0, 0, dist})
		s.placeFrom(foe, a, [3]float64{8, 0, -6})
	} else {
		s.placeFrom(foe, a, [3]float64{0, 0, dist})
		s.placeFrom(ally, a, [3]float64{-8, 0, -6})
	}
	if ult {
		if _, err := s.a.m.FillUltimate(a, 1); err != nil {
			t.Fatalf("fill: %v", err)
		}
	}
	idle := []actor{{foe, steady(input{})}, {ally, steady(input{})}}
	s.drive(0.3, append([]actor{{a, steady(input{})}}, idle...)...)
	if v.Action != 0 {
		s.drive(1, append([]actor{{a, steady(input{action: v.Action})}}, idle...)...)
	}
	s.a.m.combat.VitalsOf(ally).Damage(250)
	if selfDmg > 0 {
		s.a.m.combat.VitalsOf(a).Damage(selfDmg)
	}
	target := foe
	if allyAhead {
		target = ally
	}
	madeBefore := map[uint32]bool{}
	for _, e := range s.madeAll() {
		madeBefore[e.ID] = true
	}
	gSelf, gTarget := os1Graphs(a), os1Graphs(target)
	lingerBase := os1Instances(s, a, foe, ally) // ba1: what runs before the press
	if os.Getenv("OS1_LINGER_ENTVARS") != "" {
		foe.bodyScript.Comp.RecordWriters()
		ally.bodyScript.Comp.RecordWriters()
	}
	h0, f0, al0 := healthOf(s, a), healthOf(s, foe), healthOf(s, ally)
	selfAt := func() [3]float64 { mv, _ := a.steered(); return mv.Position } // a driven pet's place: what the controls move
	p0, t0 := selfAt(), target.mover.Position
	log.mu.Lock()
	logFrom := len(log.lines)
	log.mu.Unlock()
	made := map[uint32]uint64{}
	var madeOrder []uint32
	newSelf, newTarget := map[int]bool{}, map[int]bool{}
	// hk12: how long each graph the press drives stays driven (first to last tick with a state on that was off before the
	// press) and, at its first such tick, the data values its instance holds for the os1SpanVars keys (set from the graph's
	// overrides: a duration, a pool's amount).
	spanFirst, spanLast, spanVars := map[int]int{}, map[int]int{}, map[int]string{}
	// hk13: the span of each graph's Duration countdown (a ChaseVar state whose out var is Duration, chased from DurationMax):
	// the effect's own length, without the cast before it and the graph's on-stop tail (Storm Arrows' 1 s Wait on the ability's
	// stop plug m_onAbilityStop) after it.
	cdFirst, cdLast := map[int]int{}, map[int]int{}
	foeLoss, allyGain, selfGain := 0.0, 0.0, 0.0
	// hk15: the self total's highest rise over its value at the press: a pool that ends before the run does (Overload's
	// 1721 n9 HealthPool 100) leaves selfGain at 0.
	selfPeak := 0.0
	lf, la, ls := f0, al0, h0
	var maxSelfMove, maxTargetMove float64
	// os3: each tick's foe loss and ally gain as tick:amount (the per-hit numbers graded against the data).
	var foeEv, allyEv []string
	// hk14: at the first foe hit, the begun graphs' os1SpanVars values (a falloff's Dist, radii and damage ends are set when the
	// hit is measured, not at the graph's first tick) and how far the player's position is from the target's.
	var hitVars []string
	hitCentre := -1.0
	tick := 0
	s.a.onTick = func() {
		tick++
		for _, e := range s.madeAll() {
			if !madeBefore[e.ID] {
				if _, ok := made[e.ID]; !ok {
					madeOrder = append(madeOrder, e.ID)
				}
				made[e.ID] = e.Definition
			}
		}
		for g := range os1Graphs(a) {
			if !gSelf[g] {
				newSelf[g] = true
			}
			if gi := g >> 16; !gSelf[g] { // a state of gi that was not on before the press
				if _, ok := spanFirst[gi]; !ok {
					spanFirst[gi] = tick
					spanVars[gi] = os1SpanVarsOf(a, gi)
				}
				spanLast[gi] = tick
			}
		}
		for g := range os1Countdowns(a) {
			if gi := g >> 16; !gSelf[g] {
				if _, ok := cdFirst[gi]; !ok {
					cdFirst[gi] = tick
				}
				cdLast[gi] = tick
			}
		}
		for g := range os1Graphs(target) {
			if !gTarget[g] {
				newTarget[g] = true
			}
		}
		f, al, h := healthOf(s, foe), healthOf(s, ally), healthOf(s, a)
		if f < lf {
			foeLoss += lf - f
			foeEv = append(foeEv, fmt.Sprintf("%d:%.1f", tick, lf-f))
			if hitCentre < 0 {
				hitCentre = vec.Length(vec.Sub(selfAt(), target.mover.Position))
				for gi := range spanFirst {
					if v := os1SpanVarsOf(a, gi); v != "" {
						hitVars = append(hitVars, v)
					}
				}
				sort.Strings(hitVars)
			}
		}
		if al > la {
			allyGain += al - la
			allyEv = append(allyEv, fmt.Sprintf("%d:%.1f", tick, al-la))
		}
		selfGain += h - ls
		selfPeak = max(selfPeak, h-h0)
		lf, la, ls = f, al, h
		maxSelfMove = max(maxSelfMove, vec.Length(vec.Sub(selfAt(), p0)))
		maxTargetMove = max(maxTargetMove, vec.Length(vec.Sub(target.mover.Position, t0)))
	}
	// OS1_AFTER (s, default 0): the button released, the run watches this much longer (a lingering heal's tail; fx8).
	press := int(secs * 62.5)
	// hk17: a chord comes up before the button goes down. Shield Bash waits under the barrier for logical button 20 going
	// down (0EE3 n45 Ability -> n72 -> n78 #14118 true -> n22 onGoingDown -> n98 !#13062 -> n21 dash): pressed in the same
	// tick as the barrier, the primary is already down when n22 begins and no edge ever comes (0 damage, 0 movement).
	for i := 0; v.Chord != 0 && i < os1ChordLead; i++ {
		s.drive(0.016, append([]actor{{a, steady(input{held: true, pitch: pitch, buttons: v.Chord})}}, idle...)...)
	}
	drivingBefore, petPressed := a.driving, -1
	for i := 0; i < press+int(os1Env("OS1_AFTER", 0)*62.5); i++ {
		in := input{held: true, pitch: pitch}
		switch {
		case logical == 12: // the crouch abilities (Piledriver, Exo Boots) are taken in the air: a jump, then the crouch
			if i < 3 {
				in.buttons = btnJump
			} else if i >= 25 && i < press {
				in.buttons = buttons
			}
		case (held && i < press) || i < 3:
			in.buttons = buttons
		}
		if i < press {
			in.buttons |= v.Chord
		}
		if ult && i >= 63 && i < 66 {
			in.buttons |= btnPrimary
		}
		// fx15: a pet the ult hands the controls to (the RIP-Tire) arms its own primary later (0233 n73 Wait 1.4 s -> n79 #699
		// -> n25 Wait 0.2 s -> n20 LogicalButton 20 detonates): once such a state is on in the pet's script, press it once.
		if ult && petPressed < 0 && i >= 66 && a.driving != nil && a.driving != drivingBefore && os1PetArmed(a, 20) {
			petPressed = i
		}
		if petPressed >= 0 && i < petPressed+3 {
			in.buttons |= btnPrimary
		}
		s.drive(0.016, append([]actor{{a, steady(in)}}, idle...)...)
	}
	s.a.onTick = nil
	// ba1: OS1_LINGER (s): the press is over, everyone idle; the instances still running that were not before the press (a
	// graph of an ability or effect that never ends: Brigitte's Inspire heal 0x11B9 stayed 25 s).
	linger := ""
	if secs := os1Env("OS1_LINGER", 0); secs > 0 {
		s.drive(secs, append([]actor{{a, steady(input{})}}, idle...)...)
		linger = os1Linger(lingerBase, os1Instances(s, a, foe, ally))
		if os.Getenv("OS1_LINGER_ENTVARS") != "" { // ba3: the entity variables set on the foe and the ally, with their last writer
			for name, pl := range map[string]*Player{"foe": foe, "ally": ally} {
				for _, v := range pl.bodyScript.Comp.EntityVars() {
					t.Logf("ENTVAR %s %d=%v w=%s", name, v.ID, v.Base(), pl.bodyScript.Comp.WriterOf(v))
				}
			}
		}
		if g := os.Getenv("OS1_LINGER_VARS"); g != "" { // ba2: the variables of that graph's instances on the foe and the ally
			for _, pl := range []*Player{foe, ally, a} {
				for _, inst := range pl.bodyScript.Comp.Instances() {
					if !strings.Contains(","+g+",", ","+fmt.Sprintf("%04X", inst.Graph.Index)+",") {
						continue
					}
					for _, st := range inst.States() {
						if !st.Active {
							continue
						}
						var wv []string
						for _, v := range st.Watched() {
							wv = append(wv, fmt.Sprintf("%d(%v)", v.ID, v.Base()))
						}
						t.Logf("LINGERSTATE %04X st%d node%d %s watch=%s", inst.Graph.Index, st.Index, st.Node.Pos, st.Node.Class, strings.Join(wv, " "))
						if rd, ok := pl.bodyScript.Comp.World.(nodes.PoolReader); ok {
							if now, _, held := rd.PoolNow(st); held {
								t.Logf("LINGERSTATE   pool now=%v", now)
							}
						}
						if hs, ok := st.H.(interface{ Payload() runtime.Payload }); ok {
							t.Logf("LINGERSTATE   payload %v", hs.Payload())
						}
					}
					var vs []string
					for _, v := range inst.Vars() {
						vs = append(vs, fmt.Sprintf("%d=%v", v.ID, v.Base()))
					}
					sort.Strings(vs)
					t.Logf("LINGERVARS %s/%s %s %s", g, strings.Join(vs, " "), "", "")
				}
			}
		}
	}
	nulls, errs := map[string]bool{}, 0
	log.mu.Lock()
	for _, l := range log.lines[logFrom:] {
		if m := me5Null.FindStringSubmatch(l); m != nil {
			if !nulls[m[1]] && os.Getenv("OS1_NULLS") == "1" { // OS1_NULLS=1 prints each null's first line (entity, graph, node)
				t.Log(l)
			}
			nulls[m[1]] = true
		} else if os1Err.MatchString(l) {
			errs++
		}
	}
	log.mu.Unlock()
	var defs []string
	for _, id := range madeOrder {
		defs = append(defs, fmt.Sprintf("%04X", made[id]&0xFFFF))
	}
	var ns []string
	for n := range nulls {
		ns = append(ns, n)
	}
	sort.Strings(ns)
	tgt := "foe"
	if allyAhead {
		tgt = "ally"
	}
	outcome := foeLoss
	if allyAhead {
		outcome = allyGain
	}
	var spans, svars []string
	for gi, f := range spanFirst {
		end := ""
		if spanLast[gi] == tick {
			end = "+" // still on when the run ended
		}
		spans = append(spans, fmt.Sprintf("%04X:%.2f%s", gi, float64(spanLast[gi]-f+1)*0.016, end))
		if spanVars[gi] != "" {
			svars = append(svars, spanVars[gi])
		}
	}
	var cds []string
	for gi, f := range cdFirst {
		end := ""
		if cdLast[gi] == tick {
			end = "+"
		}
		cds = append(cds, fmt.Sprintf("%04X:%.2f%s", gi, float64(cdLast[gi]-f+1)*0.016, end))
	}
	sort.Strings(spans)
	sort.Strings(svars)
	sort.Strings(cds)
	hc := ""
	if hitCentre >= 0 {
		hc = fmt.Sprintf("%.2f", hitCentre)
	}
	return fmt.Sprintf("%s,%d,%.0f,%.0f,%.0f,%.2f,%.2f,%s,%s,%s,%s,%d,%s,%s,%s,%s,%s,%s,%s,%.0f,%s", tgt, pitch, foeLoss, allyGain, selfGain, maxSelfMove,
		maxTargetMove, strings.Join(defs, " "), os1New(gSelf, newSelf), os1New(gTarget, newTarget), strings.Join(ns, " "), errs,
		strings.Join(foeEv, " "), strings.Join(allyEv, " "), strings.Join(spans, " "), strings.Join(svars, " "), strings.Join(cds, " "),
		strings.Join(hitVars, " "), hc, selfPeak, linger), outcome
}

// os1Countdowns are the active Duration countdown states (graph<<16|state) of what the controls act on: ChaseVar states whose
// m_out_Var is the Duration variable (0D8 id 215).
func os1Countdowns(p *Player) map[int]bool {
	out := map[int]bool{}
	_, bs := p.steered()
	if bs == nil || bs.Comp == nil {
		return out
	}
	for _, inst := range bs.Comp.Instances() {
		for i, st := range inst.States() {
			if st.Active && st.Node != nil && st.Node.Class == "STUStatescriptStateChaseVar" &&
				data.Int(data.Obj(st.Node.Fields["m_out_Var"])["m_identifier"]) == 215 {
				out[inst.Graph.Index<<16|i] = true
			}
		}
	}
	return out
}

// os1SpanVars are the variables (0D8 identifier low bits, openwatch.names) whose data value a begun graph's instance shows in
// the sweep: Duration, DurationMax, CastTime, Amount, AmountTotal, Health, HealthMax, Damage, HealAmount, Heal, ShieldsPerTarget.
var os1SpanVars = map[int]string{215: "Duration", 567: "DurationMax", 670: "CastTime", 499: "Amount", 1951: "AmountTotal",
	199: "Health", 469: "HealthMax", 476: "Damage", 6578: "HealAmount", 420: "Heal", 15253: "ShieldsPerTarget",
	3633: "DamagePrimary", 2577: "DamageImpact", 11863: "DamageExplosion",
	// hk14: a distance falloff's inputs (Meteor Strike 0C51 n6: Dist <= InnerRadius ? DamageImpact : DamageMin + (DamageMax -
	// DamageMin) * (OuterRadius - Dist) / (OuterRadius - InnerRadius)).
	680: "Dist", 1657: "InnerRadius", 6252: "OuterRadius", 2305: "DamageMin", 2306: "DamageMax",
	// hk15: a lasting ModifyHealth's rate (Focusing Beam 1FBD n22, Coalescence 0F76 n50/n51 amount #11984) and a pool's
	// amount (Rally 12C1 n6 HealthPool amount #6581).
	11984: "DamagePerSecond", 6581: "PreModAmount"}

// os1SpanVarsOf lists graph gi's instance values of os1SpanVars on what the controls act on, as GGGG.Name=value.
func os1SpanVarsOf(p *Player, gi int) string {
	_, bs := p.steered()
	if bs == nil || bs.Comp == nil {
		return ""
	}
	var out []string
	for _, inst := range bs.Comp.Instances() {
		if inst.Graph.Index != gi {
			continue
		}
		for _, v := range inst.Vars() {
			if name, ok := os1SpanVars[v.ID]; ok && v.Base() != nil {
				if f := expr.ToFloat(v.Base(), math.NaN()); !math.IsNaN(f) {
					out = append(out, fmt.Sprintf("%04X.%s=%g", gi, name, f))
				}
			}
		}
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

// os1PetArmed is whether the script of the pet the player drives has a LogicalButton state on that waits for the logical
// button (its m_logicalButton config var).
func os1PetArmed(p *Player, logical int) bool {
	_, bs := p.steered()
	if bs == nil || bs.Comp == nil {
		return false
	}
	for _, inst := range bs.Comp.Instances() {
		for _, st := range inst.States() {
			if st.Active && st.Node != nil && st.Node.Class == "STUStatescriptStateLogicalButton" &&
				data.Int(data.Obj(st.Node.Fields["m_logicalButton"])["m_logicalButton"]) == logical {
				return true
			}
		}
	}
	return false
}

// btnJump is the jump bit of a command (logical button 11).
const btnJump = 0x40

// os1Bits are the command bits of the logical buttons a loadout binds (the client's edge table,
// driver.edgeBits) and the sweep's name for each.
var os1Bits = map[int]struct {
	bits int
	name string
	held bool
}{11: {btnJump, "jump", true}, 12: {0x80, "crouch", true}, 20: {btnPrimary, "primary", true}, 29: {0x02, "secondary", true},
	35: {btnShift, "shift", false}, 36: {zBtnE, "e", false}, 37: {btnUltimate, "ult", false}}

// os1Binding is a hero's loadout (STUHero.m_heroLoadout -> STULoadout): its English name and the logical button of its
// m_logicalButton asset (0A9 m_logicalButton; -1 for a passive with none).
type os1Binding struct {
	name    string
	logical int
}

// os1Bindings reads the hero's loadouts from the install: the abilities and the buttons 1.74 binds them to (Bastion's
// Self-Repair is the secondary, Sigma's Kinetic Grasp the shift).
func os1Bindings(t *testing.T, hero uint64) []os1Binding {
	src := gamedatatest.Source(t)
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	m := graphmap.NewMapper(reg)
	dump := func(g uint64) map[string]any {
		raw, err := src.Open(g)
		if err != nil {
			return nil
		}
		doc, err := stu.Decode(raw, reg)
		if err != nil {
			return nil
		}
		d, _ := m.Dump(doc).(map[string]any)
		return d
	}
	guid := func(v any) uint64 {
		g, _ := strconv.ParseUint(strings.TrimPrefix(fmt.Sprint(v), "0x"), 16, 64)
		return g
	}
	text := func(v any) string {
		raw, err := src.Open(guid(v))
		if err != nil || len(raw) < 3 {
			return ""
		}
		return strings.TrimSpace(strings.TrimRight(string(raw[2:]), "\x00"))
	}
	var out []os1Binding
	ls, _ := dump(hero)["m_heroLoadout"].([]any)
	for _, l := range ls {
		ld := dump(guid(l))
		if ld == nil {
			continue
		}
		b := os1Binding{text(ld["m_name"]), -1}
		if btn := dump(guid(ld["m_logicalButton"])); btn != nil && btn["m_logicalButton"] != nil {
			b.logical, _ = strconv.Atoi(fmt.Sprint(btn["m_logicalButton"]))
		}
		out = append(out, b)
	}
	return out
}

func os1Env(name string, def float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(name), 64); err == nil {
		return v
	}
	return def
}

func TestOs1AbilitySweep(t *testing.T) {
	t.Parallel()
	out := os.Getenv("OS1_SWEEP")
	if out == "" {
		t.Skip("probe")
	}
	only := os.Getenv("OS1_HEROES")
	deps := testDeps(t)
	var mu sync.Mutex
	var rows []string
	t.Run("all", func(t *testing.T) {
		for _, h := range deps.Heroes.All() {
			h := h
			if only != "" && !strings.Contains(","+only+",", ","+h.Name+",") {
				continue
			}
			t.Run(h.Name, func(t *testing.T) {
				t.Parallel()
				// One run per bound logical button and target, the abilities on that button named in the row; a passive
				// (no button) gets a row with no run. A target outcome of 0 at a level aim is run again aimed at the
				// target's feet.
				names := map[int][]string{}
				var order []int
				for _, bd := range os1Bindings(t, h.GUID) {
					if _, ok := names[bd.logical]; !ok {
						order = append(order, bd.logical)
					}
					names[bd.logical] = append(names[bd.logical], strings.NewReplacer(",", ";", " ", "_").Replace(bd.name))
				}
				sort.Ints(order)
				hero := strings.ReplaceAll(h.Name, ",", ";")
				for _, lg := range order {
					abil := strings.Join(names[lg], "|")
					b, ok := os1Bits[lg]
					if !ok {
						mu.Lock()
						rows = append(rows, fmt.Sprintf("%s,%s,%d,none,,,,,,,,,,,,,,,,", hero, abil, lg))
						mu.Unlock()
						continue
					}
					if bs := os.Getenv("OS1_BUTTONS"); bs != "" && !strings.Contains(","+bs+",", ","+b.name+",") {
						continue
					}
					for _, ally := range []bool{false, true} {
						r, outcome := os1Run(t, h.GUID, lg, b.bits, b.held, lg == 37, ally, 0)
						if outcome == 0 && os.Getenv("OS1_PITCH") == "" {
							r, _ = os1Run(t, h.GUID, lg, b.bits, b.held, lg == 37, ally, -1)
						}
						mu.Lock()
						rows = append(rows, fmt.Sprintf("%s,%s,%d,%s,%s", hero, abil, lg, b.name, r))
						mu.Unlock()
					}
					// hk16: a primary that binds more than one ability (the loadout's second weapon, an ability under a held
					// button) is run again with weapon 2 selected and with the secondary held.
					if lg == 20 && len(names[lg]) > 1 {
						for _, vr := range []struct {
							name string
							v    os1Variant
						}{{"primary+w2", os1Variant{Action: 2}}, {"primary+secondary", os1Variant{Chord: os1Bits[29].bits}}} {
							r, _ := os1RunWith(t, h.GUID, lg, b.bits, b.held, false, false, 0, vr.v)
							mu.Lock()
							rows = append(rows, fmt.Sprintf("%s,%s,%d,%s,%s", hero, abil, lg, vr.name, r))
							mu.Unlock()
						}
					}
					// hk18: OS1_CHORDS ("primary+e,..") runs a button again with another button held first (os1ChordLead
					// ticks): a debuff on the target is measured by the damage of the button it changes (Orb of Discord's
					// damage taken modifier, 0x0178 n12).
					for _, c := range strings.Split(os.Getenv("OS1_CHORDS"), ",") {
						first, second, ok := strings.Cut(c, "+")
						if !ok || first != b.name {
							continue
						}
						for _, ob := range os1Bits {
							if ob.name != second {
								continue
							}
							r, _ := os1RunWith(t, h.GUID, lg, b.bits, b.held, false, false, 0, os1Variant{Chord: ob.bits})
							mu.Lock()
							rows = append(rows, fmt.Sprintf("%s,%s,%d,%s,%s", hero, abil, lg, c, r))
							mu.Unlock()
						}
					}
				}
			})
		}
	})
	sort.Strings(rows)
	body := "hero,abilities,logical,button,target,pitch,foe_loss,ally_gain,self_hp_change,self_move_m,target_move_m,made,self_graphs_new_states,target_graphs_new_states,null_reads,log_errors,foe_events,ally_events,self_spans,self_vars,self_countdowns,hit_vars,hit_centre_m,self_peak\n" +
		strings.Join(rows, "\n") + "\n"
	if err := os.WriteFile(out, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// os1Instances are the running graph instances (an instance with a state on) of the three players' bodies and of every made
// entity, as "<owner>/<graph>" with the owner the player's name or the entity definition: ba1's census of what stays.
func os1Instances(s *scene, ps ...*Player) map[string]int {
	out := map[string]int{}
	add := func(owner string, c *runtime.Component) {
		if c == nil {
			return
		}
		for _, inst := range c.Instances() {
			var on []string // ba2: OS1_LINGER_STATES=1 names the active states, to see which part of a graph lingers
			for _, st := range inst.States() {
				if st.Active {
					on = append(on, strconv.Itoa(st.Index)) // the node's state number, not its place among those made
				}
			}
			if len(on) > 0 {
				key := fmt.Sprintf("%s/%04X", owner, inst.Graph.Index)
				if os.Getenv("OS1_LINGER_STATES") == "1" {
					key += "[" + strings.Join(on, ",") + "]"
				}
				out[key]++
			}
		}
	}
	for i, p := range ps {
		add(fmt.Sprintf("p%d", i), p.bodyScript.Comp)
		if _, bs := p.steered(); bs != nil && bs != p.bodyScript {
			add(fmt.Sprintf("p%dpet", i), bs.Comp)
		}
	}
	for _, e := range s.madeAll() {
		add(fmt.Sprintf("made%04X", e.Definition&0xFFFF), e.Component())
	}
	return out
}

// os1Linger is what runs in after and did not in before.
func os1Linger(before, after map[string]int) string {
	var out []string
	for k, n := range after {
		if n > before[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}
