// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"openwatch/internal/game/bodyscript"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
)

// me5 sweep (probe, ME5_SWEEP=<csv path>, ME5_HEROES=a,b optional): every hero x {primary, secondary, shift, e, ult (filled)},
// pressed for 3 ticks looking down (the primary fire 1 s later confirms a placement), an enemy tank 6 m ahead, 8 s played.
// Per entity made since the press: shown to the clients (not Unshown at its last sight), its graphs begun (any state on),
// a made controller whose pawn it is, the world facts its graphs read as null (log lines naming one of its graphs), the
// enemy's health lost while it stood (from 1.5 s after the press: the hero's own shots are on the floor by then), how long
// it stood and whether it was removed.

type me5Log struct {
	mu    sync.Mutex
	lines []string
}

func (l *me5Log) Infof(format string, args ...any) { l.add(fmt.Sprintf(format, args...)) }
func (l *me5Log) Warnf(format string, args ...any) { l.add(fmt.Sprintf(format, args...)) }
func (l *me5Log) add(s string) {
	l.mu.Lock()
	l.lines = append(l.lines, s)
	l.mu.Unlock()
}

type me5Seen struct {
	def         uint64
	first, last int
	unshown     bool
	leased      bool // its shot was leased: every client makes its copy from the shot record (shown as stock shows it)
	everShown   bool
	graphs      map[int]bool
	begun       bool
	hasComp     bool
	foeLoss     float64
	shots       int
	pawnOf      uint32
}

var me5Null = regexp.MustCompile(`reads (STU_[0-9A-F]+): the server has no answer \(null\).*?(?:entity ([0-9A-F]{8}), )?graph ([0-9A-F]{4})`)

func me5Run(t *testing.T, hero uint64, buttons int, ult bool) []string {
	t.Helper()
	log := &me5Log{}
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) {
		d.Collision = floorLibrary(t, practice(sizes))
		d.Log = log
		if os.Getenv(bodyscript.EnvShotLog) == "on" {
			d.Settings.Body = bodyscript.NewSettings(os.Getenv)
		}
	},
		sceneHero{"Alpha", hero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 6})
	if ult {
		if _, err := s.a.m.FillUltimate(a, 1); err != nil {
			t.Fatalf("fill: %v", err)
		}
	}
	look := input{pitch: 4000, held: true}
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	before := map[uint32]bool{}
	for _, e := range s.madeAll() {
		before[e.ID] = true
	}
	seen := map[uint32]*me5Seen{}
	var order []uint32
	tick := 0
	lastHealth := healthOf(s, foe)
	s.a.onTick = func() {
		tick++
		h := healthOf(s, foe)
		loss := lastHealth - h
		lastHealth = h
		alive := s.madeAll()
		for _, e := range alive {
			if before[e.ID] {
				continue
			}
			r := seen[e.ID]
			if r == nil {
				r = &me5Seen{def: e.Definition, first: tick, graphs: map[int]bool{}}
				seen[e.ID] = r
				order = append(order, e.ID)
			}
			r.last = tick
			r.unshown = e.Unshown()
			r.leased = e.Leased
			if !r.unshown {
				r.everShown = true
			}
			r.pawnOf = e.Pawn
			if c := e.Component(); c != nil {
				r.hasComp = true
				for _, inst := range c.Instances() {
					r.graphs[inst.Graph.Index] = true
					for _, st := range inst.States() {
						if st.Active {
							r.begun = true
							break
						}
					}
				}
			}
			if sc := e.Script(); sc != nil {
				r.shots += len(sc.Comp.Shots)
			}
			if tick > 94 && loss > 0 {
				r.foeLoss += loss
			}
		}
	}
	at := 0.0
	for i := 0; i < 500; i++ {
		in := look
		if i < 3 {
			in.buttons = buttons
		}
		if buttons != btnPrimary && i >= 63 && i < 66 {
			in.buttons = btnPrimary
		}
		s.drive(0.016, actor{a, steady(in)}, actor{foe, steady(input{})})
		at += 0.016
	}
	s.a.onTick = nil
	end := map[uint32]bool{}
	for _, e := range s.madeAll() {
		end[e.ID] = true
	}
	nulls := map[int]map[string]bool{}
	byEntity := map[uint32]map[string]bool{}
	went := map[uint32]string{}
	log.mu.Lock()
	dump := os.Getenv("ME5_DUMP")
	for _, l := range log.lines {
		if dump != "" && regexp.MustCompile(dump).MatchString(l) {
			t.Logf("%d: %s", buttons, l)
		}
		for _, id := range order {
			if strings.Contains(l, fmt.Sprintf("%08X", id)) && strings.Contains(l, " went: ") {
				w := l[strings.Index(l, " went: ")+7:]
				went[id] = strings.NewReplacer(",", ";").Replace(w[:min(len(w), 90)])
			}
		}
		if m := me5Null.FindStringSubmatch(l); m != nil {
			if m[2] != "" {
				var id uint32
				fmt.Sscanf(m[2], "%X", &id)
				if byEntity[id] == nil {
					byEntity[id] = map[string]bool{}
				}
				byEntity[id][m[1]] = true
				continue
			}
			var g int
			fmt.Sscanf(m[3], "%X", &g)
			if nulls[g] == nil {
				nulls[g] = map[string]bool{}
			}
			nulls[g][m[1]] = true
		}
	}
	log.mu.Unlock()
	var rows []string
	for _, id := range order {
		r := seen[id]
		var gs []string
		null := map[string]bool{}
		for g := range r.graphs {
			gs = append(gs, fmt.Sprintf("%04X", g))
			for c := range nulls[g] {
				null[c] = true
			}
		}
		for c := range byEntity[id] {
			null[c] = true
		}
		sort.Strings(gs)
		var ns []string
		for c := range null {
			ns = append(ns, c)
		}
		sort.Strings(ns)
		ctl := "-"
		for oid, o := range seen {
			if o.pawnOf == id && oid != id {
				ctl = fmt.Sprintf("%04X(begun=%v)", o.def&0xFFFF, o.begun)
			}
		}
		shown := "yes"
		if r.unshown {
			shown = "unshown"
			if r.everShown {
				shown = "hidden-later"
			} else if r.leased {
				shown = "leased"
			}
		}
		graphs := "none"
		if r.hasComp && len(r.graphs) > 0 { // a component with no instance: the definition lists no server graph (me8)
			graphs = "idle"
			if r.begun {
				graphs = "begun"
			}
		}
		lived := float64(r.last-r.first+1) * 0.016
		life := fmt.Sprintf("removed@%.2fs", lived)
		if end[id] {
			life = fmt.Sprintf("alive@end(%.2fs)", lived)
		}
		verdict := "ok"
		switch {
		case r.pawnOf != 0 && graphs != "begun":
			verdict = "FAIL-ai-idle"
		case r.pawnOf != 0:
			verdict = "ok-controller"
			if len(ns) > 0 {
				verdict = "WARN-null"
			}
		case (shown == "unshown" || shown == "leased") && graphs == "none":
			verdict = "ok-projectile?"
		case shown == "unshown" && lived > 1:
			verdict = "FAIL-unshown"
		case graphs == "idle":
			verdict = "FAIL-idle"
		case len(ns) > 0:
			verdict = "WARN-null"
		}
		pawn := ""
		if r.pawnOf != 0 {
			pawn = " controller"
		}
		rows = append(rows, fmt.Sprintf("%04X%s,%s,%s,%s,%s,shots=%d foe_loss=%.0f,%s,%s,%s", r.def&0xFFFF, pawn, shown, graphs+"["+strings.Join(gs, " ")+"]",
			ctl, strings.Join(ns, " "), r.shots, r.foeLoss, life, verdict, went[id]))
	}
	return rows
}

func TestMe5MadeSweep(t *testing.T) {
	t.Parallel()
	out := os.Getenv("ME5_SWEEP")
	if out == "" {
		t.Skip("probe")
	}
	only := os.Getenv("ME5_HEROES")
	deps := testDeps(t)
	buttons := []struct {
		name    string
		buttons int
		ult     bool
	}{{"primary", btnPrimary, false}, {"secondary", 0x02, false}, {"shift", btnShift, false}, {"e", zBtnE, false}, {"ult", btnUltimate, true}}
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
				for _, b := range buttons {
					for _, r := range me5Run(t, h.GUID, b.buttons, b.ult) {
						mu.Lock()
						rows = append(rows, h.Name+","+b.name+","+r)
						mu.Unlock()
					}
				}
			})
		}
	})
	sort.Strings(rows)
	body := "hero,ability,entity,shown,graphs,ai,null_reads,shoots,lifetime,verdict,went\n" + strings.Join(rows, "\n") + "\n"
	if err := os.WriteFile(out, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
