// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"fmt"
	"slices"
	"strings"

	"openwatch/internal/game/stu/stuname"
)

// TypeStat is the stored GUID type of the stat assets (STUStat, file type 0x062, GUIDs 0x086...): the board's numbers and the
// counters they total. It is StoredType(0x062).
const TypeStat = 0x860

// Stats are the install's stat assets, by GUID: {"event": m_primaryEvent, "derived": m_derivedStat, "of": m_numeratorStat, "with":
// m_denominatorStat, "op": m_valueType, "update": m_updateType, "frame": m_timeframe}, each field the asset leaves out at its schema
// default and a reference it leaves out absent. The update type and the time frame say how the career keeps a stored stat
// (MEASURED, tools/statdump --list over the 1089 stats of build 104319): update 0 a sum, 1 the highest, 2 the lowest (3 to 5 the
// derived stats' own); frame 3 the lifetime, 2 one game, 1 one life, 6 one run (an arcade event's), 5 the derived stats'. A
// counter (derived 0) counts the stat event its m_primaryEvent names (a STUStatEvent: 44 the seconds on an objective, 46 an
// objective kill); a derived stat is m_valueType over the stats it names (0 over one counter: the board's per-match total, the
// Objective Time 0x.327 of the counter 0x.31D). MEASURED: 0x.31D event 44, 0x.31C event 46, 0x.1F
// event 1, each derived 0; 0x...327 and 0x...25 derived 1, op 0 over 0x...31D and 0x...1F. What the engine makes of an event is
// the match's (Match.statEvent). A stored best of a total has "best_of", the total's GUID (bestSources).
func (m *Mapper) Stats(src Source) (Object, []string) {
	out := Object{}
	var issues []string
	var named []namedStat
	for _, g := range src.OfType(TypeStat) {
		doc, err := m.decode(src, g)
		if err == nil && (len(doc.Instances) == 0 || doc.Instances[0].Class == nil || doc.Instances[0].Class.Name != "STUStat") {
			err = fmt.Errorf("not a stat")
		}
		if err != nil {
			issues = append(issues, fmt.Sprintf("stat %016X: %v", g, err))
			continue
		}
		v := m.newView(doc)
		root := doc.Instances[0]
		st := namedStat{guid: g, event: word(v.fieldValue(root, "m_primaryEvent")), derived: word(v.fieldValue(root, "m_derivedStat")),
			op: word(v.fieldValue(root, stuname.M_valueType)), update: word(v.fieldValue(root, "m_updateType")),
			frame: word(v.fieldValue(root, "m_timeframe")), name: statName(text(src, v.ref(root, "m_name"))), heroes: v.refList(root, "m_heroes")}
		named = append(named, st)
		rec := Object{"event": st.event, "derived": st.derived, "op": st.op, "update": st.update, "frame": st.frame}
		if of := v.ref(root, stuname.M_numeratorStat); of != 0 {
			rec["of"] = guidText(of)
		}
		if with := v.ref(root, stuname.M_denominatorStat); with != 0 {
			rec["with"] = guidText(with)
		}
		out[guidText(g)] = rec
	}
	for best, total := range bestSources(named) {
		out[guidText(best)].(Object)["best_of"] = guidText(total)
	}
	return out, issues
}

// namedStat is what bestSources reads of a stat asset: its kind, its English name (statName) and the heroes it lists (m_heroes).
type namedStat struct {
	guid, event, derived, op, update, frame uint64
	name                                    string
	heroes                                  []uint64
}

// bestSuffixes end the names of the stored bests of a total (MEASURED, the enUS m_name texts of build 104319's 185 stored bests
// of update 1: 133 " - Most in Game", 9 " - Best in Game", 5 " - Most in Life", 5 " - Best", and one "Most Players Saved in a
// Game" of the total "Players Saved"; the other 32 name no total, an arcade's "Best Halloween Score", "Total Medals Earned").
var bestSuffixes = []string{" - Most in Game", " - Best in Game", " - Most in Life", " - Best"}

// bestStem is the name of the total a best's name is the best of ("" for none): the name without its suffix, or "Players Saved"
// of "Most Players Saved in a Game".
func bestStem(name string) string {
	for _, suffix := range bestSuffixes {
		if stem, ok := strings.CutSuffix(name, suffix); ok {
			return stem
		}
	}
	if stem, ok := strings.CutPrefix(name, "Most "); ok {
		if stem, ok := strings.CutSuffix(stem, " in a Game"); ok {
			return stem
		}
	}
	return ""
}

// bestSources pairs each stored best (derived 0, operator 0, update 1) with the total it is the best of: the stored lifetime total
// (derived 0, operator 0, update 0, frame 3) whose name is the best's without its suffix (bestStem). Of several such totals it
// keeps, in turn, the ones of the best's event (a best of event 67, the graphs' TrackStat, has no event to share), the ones that list
// the same heroes, then the ones that list every hero the best lists; a best left with none or several has no pair. MEASURED (build
// 104319): 139 of the 145 bests so named pair, 0x...36B Solo Kills - Most in Game (event 0, the final blow's) on 0x...2D Solo Kills
// (event 2); the 6 left are Kill Streak - Best and Multikill - Best (two each, no total of the name), 0x...654 Turret Damage Done -
// Most in Game (its total is named Turret Damage) and 0x...277 Melee Kills - Most in Game (two alike totals, 0x...276 and 0x...5ED).
// For event 67 the graphs link them too: MEASURED (d103 graph cache), 152 TrackStat nodes name a best and its total together, and
// 3 a best alone (0x...23B Transcendence Healing - Best with an amount of its own), so the career keeps those bests from the
// graphs and the pair from an event (stats.NewTable).
func bestSources(stats []namedStat) map[uint64]uint64 {
	totals := map[string][]namedStat{}
	for _, s := range stats {
		if s.derived == 0 && s.op == 0 && s.update == 0 && s.frame == 3 && s.name != "" {
			totals[s.name] = append(totals[s.name], s)
		}
	}
	out := map[uint64]uint64{}
	for _, b := range stats {
		if b.derived != 0 || b.op != 0 || b.update != 1 {
			continue
		}
		stem := bestStem(b.name)
		found := totals[stem]
		for _, keep := range []func(namedStat) bool{
			func(t namedStat) bool { return b.event == 67 || t.event == b.event },
			func(t namedStat) bool { return sameSet(t.heroes, b.heroes) },
			func(t namedStat) bool { return subset(b.heroes, t.heroes) },
		} {
			if len(found) <= 1 {
				break
			}
			if kept := slices.DeleteFunc(slices.Clone(found), func(t namedStat) bool { return !keep(t) }); len(kept) > 0 {
				found = kept
			}
		}
		if stem != "" && len(found) == 1 {
			out[b.guid] = found[0].guid
		}
	}
	return out
}

func subset(some, all []uint64) bool {
	for _, x := range some {
		if !slices.Contains(all, x) {
			return false
		}
	}
	return true
}

func sameSet(a, b []uint64) bool { return subset(a, b) && subset(b, a) }

// statName is a stat's name text as the career shows it: each plural choice ("|Rpl %1$s:Elimination:Eliminations;") its plural.
// MEASURED: the kb's stat-names-174-all.tsv renders the same texts so (make_stat_names.py render).
func statName(s string) string {
	var b strings.Builder
	for {
		at := strings.Index(s, "|Rpl ")
		if at < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:at])
		s = s[at+len("|Rpl "):]
		choice := s
		if end := strings.IndexByte(s, ';'); end >= 0 {
			choice, s = s[:end], s[end+1:]
		} else {
			s = ""
		}
		if k := strings.LastIndexByte(choice, ':'); k >= 0 {
			choice = choice[k+1:]
		}
		b.WriteString(choice)
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(b.String(), "%1$s", "")), " ")
}
