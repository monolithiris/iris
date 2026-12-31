// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// probeLog keeps the bench's stock checks and records every line, so a probe can read what a window of the match logged.
type probeLog struct {
	parentRuleLog
	mu    sync.Mutex
	lines []string
}

func (l *probeLog) Infof(format string, args ...any) {
	l.mu.Lock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
	l.mu.Unlock()
}

func (l *probeLog) Warnf(format string, args ...any) {
	l.parentRuleLog.Warnf(format, args...)
	l.mu.Lock()
	l.lines = append(l.lines, "WARN "+fmt.Sprintf(format, args...))
	l.mu.Unlock()
}

func (l *probeLog) since(n int) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.lines[n:]...)
}

func (l *probeLog) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.lines)
}

var nullClass = regexp.MustCompile(`reads (STU_[0-9A-F]{8}): the server has no answer`)

// TestProbeThePartnerAsEveryHero (tb16 coverage probe, OW_TB16_CSV=<path>): re-picks the training partner to each roster hero
// through the computer, runs 5 s and writes one row per hero: AI graphs named / running, null reads, failures, and how far she
// moved (0 m: a dummy bot takes none of its hero AI's requests, heroBrainOf, so the probe reads no intent).
func TestProbeThePartnerAsEveryHero(t *testing.T) {
	t.Parallel()
	out := os.Getenv("OW_TB16_CSV")
	if out == "" {
		t.Skip("probe: set OW_TB16_CSV")
	}
	log := &probeLog{parentRuleLog: parentRuleLog{t}}
	s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) { d.Log = log }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.drive(2, actor{p, steady(input{})})
	m := s.a.m
	var computer uint32
	var at [3]float64
	for _, entity := range m.objects.All() {
		if r := m.objects.Runner(entity); r.Comp != nil && r.Comp.Running(0x265F) != nil {
			computer, at = entity, r.Position
		}
	}
	if computer == 0 {
		t.Fatal("no computer")
	}
	// the pick goes to the gallery's section-126 child on the player's entity, and its relay to his section-12 child, which the
	// computer makes for the players at it (runtime.takesEntry)
	p.mover.Relocate([3]float64{at[0] + 0.5, at[1], at[2]})
	s.drive(0.5, actor{p, steady(input{})})
	comp := objectHost{m}.LaunchOn(nil, p.entity)
	var gallery *runtime.Instance
	for _, inst := range comp.Instances() {
		if inst.Graph != nil && inst.Graph.Index == 0x265F && inst.Section == 126 {
			gallery = inst
		}
	}
	if gallery == nil {
		t.Fatal("no gallery child on the player")
	}
	roster, _ := objectHost{m}.RosterHeroes()
	rows := []string{"hero,ai_def,ai_graphs,running_graphs,brain,moved_m,null_reads,warn_lines,panic"}
	for _, v := range roster {
		guid := v.(expr.Asset).GUID
		name := ""
		for _, h := range m.deps.Heroes.All() {
			if h.GUID == guid {
				name = h.Name
			}
		}
		mark := log.count()
		panicked := ""
		func() {
			defer func() {
				if r := recover(); r != nil {
					panicked = strings.ReplaceAll(fmt.Sprint(r), ",", ";")
				}
			}()
			params := &runtime.Params{ByID: map[int]expr.Value{0x8E6: expr.Asset{GUID: guid}, 0x8E7: true}}
			comp.SendMessageTo(gallery, runtime.Delivery{Message: guidname.MessagePartnerPick, Params: params, Sender: p.entity})
			s.drive(0.5, actor{p, steady(input{})})
		}()
		var now *Player
		for _, b := range m.heroBots() {
			if b.bot.dummy && !b.gone {
				now = b
			}
		}
		if now == nil || now.hero.GUID != guid {
			rows = append(rows, fmt.Sprintf("%s,,,,not-made,,,,%s", name, panicked))
			continue
		}
		body := m.deps.Graphs.Bodies()[now.ownBodyGUID()]
		named, _ := m.heroAIGraphs(now)
		start := now.mover.Position
		moved := 0.0
		func() {
			defer func() {
				if r := recover(); r != nil {
					panicked = strings.ReplaceAll(fmt.Sprint(r), ",", ";")
				}
			}()
			for i := 0; i < 20; i++ {
				s.drive(0.25, actor{p, steady(input{})})
				at := now.mover.Position
				moved = math.Max(moved, math.Hypot(at[0]-start[0], at[2]-start[2]))
			}
		}()
		brain, running := "none", map[int]bool{}
		if br := now.bot.brain; br != nil {
			brain = "ok"
			if br.failed {
				brain = "failed"
			}
			if br.script != nil {
				for _, inst := range br.script.Comp.Instances() {
					if inst.Graph != nil {
						running[inst.Graph.Index] = true
					}
				}
			}
		}
		nulls, warns := map[string]bool{}, 0
		for _, l := range log.since(mark) {
			if mm := nullClass.FindStringSubmatch(l); mm != nil {
				nulls[mm[1]] = true
			}
			if strings.HasPrefix(l, "WARN ") || strings.Contains(l, "fail") || strings.Contains(l, "panic") {
				warns++
				if warns <= 6 {
					t.Logf("%s: %s", name, l)
				}
			}
		}
		rows = append(rows, fmt.Sprintf("%s,%X,%s,%s,%s,%.2f,%s,%d,%s", strings.ReplaceAll(name, ",", ""), body.AI,
			hexList(named), hexList(keys(running)), brain, moved, strings.Join(sortedKeys(nulls), " "), warns, panicked))
	}
	if err := os.WriteFile(out, []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d heroes -> %s", len(rows)-1, out)
}

func hexList(xs []int) string {
	sort.Ints(xs)
	var parts []string
	for _, x := range xs {
		parts = append(parts, fmt.Sprintf("%X", x))
	}
	return strings.Join(parts, " ")
}

func keys(m map[int]bool) []int {
	var out []int
	for k := range m {
		out = append(out, k)
	}
	return out
}

func sortedKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
