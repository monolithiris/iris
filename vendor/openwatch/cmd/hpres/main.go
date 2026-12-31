// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Command hpres resolves the health changes a hero's graphs carry to numbers, straight from the game data: every
// ModifyHealth package (m_modifyHealth, in a ModifyHealth state or a hit definition) with its amount config var
// evaluated against the constants the hero's graphs assign to its dynamic variables (STUStatescriptVarValuePair out_Var/value
// lists), the period and lasting flag of the state that gives it, and the loadout (ability) and logical button it
// names. An amount that depends on runtime state (a variable assigned by an expression of runtime values, or more
// than one constant) is marked dynamic, with the candidate constants listed.
//
//	go run ./cmd/hpres [--hero Name] [--csv out.csv]
//
// Needs OW_CLIENT_EXE, OPENWATCH_CACHE (graph store) and OW_INSTALL (or OW174_INSTALL) for loadout names.
// Kind is left to the reader (the amount has no sign; the row's target picks damage or heal).
package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/casc"
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	sgraph "openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/ids"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/workshop"
	"openwatch/internal/paths"
)

type row struct {
	Hero, Ability, Button, Kind, Amount, Rate, Mode, Source, Expr string
}

// varCtx answers a dynamic variable with the one value the graphs assign it: a constant, or an assigned expression
// resolved the same way (4 levels); anything else is unknown. lenient: unresolved assignments are skipped when one
// resolved value remains (tier "likely").
type varCtx struct {
	expr.BaseContext
	vals    map[int][]any // every assignment over the hero's graphs
	local   map[int][]any // the reading node's own graph's assignments: preferred (a variable is per instance)
	unknown *bool
	lenient bool
	depth   int
}

// playerNatives are the native reads whose answer for a human player's own hero is fixed: STUConfigVarIsEntityAIBot (the entity
// carries component 0x5C, a training bot's AI controller; driver/asked.go) is false, so the graphs' bot-only branch
// "(STUConfigVarIsEntityAIBot() ? STUConfigVarGetAITuningValue() : default)" takes the default; STUConfigVarGetAITuningValue (read only on that bot branch) is
// answered null without making the amount dynamic.
var playerNatives = map[string]expr.Value{stuname.STUConfigVarIsEntityAIBot: false, stuname.STUConfigVarGetAITuningValue: nil}

var nativeRe = regexp.MustCompile(`STU_[0-9A-F]{8}\(`)

// runtimeNative reports whether the source text reads a native other than the fixed player ones.
func runtimeNative(src string) bool {
	for _, m := range nativeRe.FindAllString(src, -1) {
		if _, ok := playerNatives[m[:12]]; !ok {
			return true
		}
	}
	return false
}

func (c varCtx) Native(cfg expr.Config) expr.Value {
	if v, ok := playerNatives[data.Str(cfg["$"])]; ok {
		return v
	}
	*c.unknown = true
	return nil
}

func (c varCtx) Var(scope, id int) expr.Value {
	var got []expr.Value
	unresolved := false
	list := c.local[id]
	if len(list) == 0 {
		list = c.vals[id]
	}
	for _, e := range list {
		o, isExpr := e.(data.Object)
		if !isExpr {
			got = appendDistinct(got, e)
			continue
		}
		if c.depth >= 4 || runtimeNative(c.N.Source(o, 0)) {
			unresolved = true
			continue
		}
		u := false
		sub := c
		sub.unknown, sub.depth = &u, c.depth+1
		v := expr.Evaluate(o, sub)
		if u || !isNumber(v) {
			unresolved = true
			continue
		}
		got = appendDistinct(got, v)
	}
	if len(got) == 1 && (!unresolved || c.lenient) {
		return got[0]
	}
	*c.unknown = true
	return nil
}

func appendDistinct(list []expr.Value, v expr.Value) []expr.Value {
	for _, e := range list {
		if expr.ToFloat(e, 0) == expr.ToFloat(v, -1) {
			return list
		}
	}
	return append(list, v)
}

func isNumber(v expr.Value) bool {
	switch v.(type) {
	case float64, float32, int, int64, int32, uint32, uint64, bool:
		return true
	}
	return false
}

func main() {
	heroF := flag.String("hero", "", "only this hero")
	csvF := flag.String("csv", "", "write rows here")
	flag.Parse()
	dir, err := paths.FindData()
	must(err)
	store, err := gamedata.Load(os.Getenv("OW_CLIENT_EXE"), os.Getenv("OPENWATCH_CACHE"), dir)
	must(err)
	install := os.Getenv("OW_INSTALL")
	if install == "" {
		install = os.Getenv("OW174_INSTALL")
	}
	if install == "" {
		fmt.Fprintln(os.Stderr, "hpres: set OW_INSTALL (or OW174_INSTALL) to the local game install folder (the folder that holds _retail_)")
		os.Exit(2)
	}
	src, err := gamedata.OpenSource(install)
	must(err)
	reg, err := schema.Builtin()
	must(err)
	mapper := graphmap.NewMapper(reg)
	names := expr.NewNames(ids.Default(), roles.Default(), clientconst.Default())
	heroes := map[uint64]string{}
	raw, err := os.ReadFile(dir + "/game_heroes_174.json")
	must(err)
	var hj map[string]map[string]any
	must(json.Unmarshal(raw, &hj))
	for k, v := range hj {
		if g, err := strconv.ParseUint(strings.TrimPrefix(k, "0x"), 16, 64); err == nil {
			heroes[g], _ = v["name"].(string)
		}
	}
	loadouts := map[uint64][2]string{}
	loadoutOf := func(g uint64) [2]string {
		if l, ok := loadouts[g]; ok {
			return l
		}
		l := [2]string{fmt.Sprintf("%016X", g), ""}
		if b, err := src.Open(g); err == nil {
			if doc, err := stu.Decode(b, reg); err == nil {
				js, _ := json.Marshal(mapper.Dump(doc))
				var o map[string]any
				_ = json.Unmarshal(js, &o)
				if s, err := src.Open(data.GUID(o["m_name"])); err == nil {
					l[0] = workshop.ReadString(s)
				}
				l[1] = fmt.Sprintf("%X", data.GUID(o["m_logicalButton"])&0xFFFFFFFF)
			}
		}
		loadouts[g] = l
		return l
	}
	var rows []row
	for _, body := range store.Bodies() {
		hero := heroes[body.Hero]
		if hero == "" || body.NPC || (*heroF != "" && !strings.EqualFold(*heroF, hero)) {
			continue
		}
		graphs := heroGraphs(store, body)
		vals := assignments(store, graphs)
		for _, gi := range graphs {
			g := store.Graph(gi)
			local := assignments(store, []int{gi})
			for _, n := range g.Nodes {
				walkModify(n.Fields, func(mh data.Object) {
					r := row{Hero: hero, Source: fmt.Sprintf("%X n%d s%d %s", gi, n.Pos, n.State, n.Class)}
					if lg := data.GUID(data.Obj(mh["m_loadout"])["m_loadout"]); lg != 0 {
						l := loadoutOf(lg)
						r.Ability, r.Button = l[0], l[1]
					}
					amt, ex, ok := resolve(mh["m_amount"], vals, local, names)
					r.Expr = ex
					if ok {
						r.Amount = strconv.FormatFloat(amt, 'g', 6, 64)
					} else {
						r.Amount = "dynamic"
					}
					r.Kind = kindOf(n.Fields, mh)
					if strings.Contains(n.Class, "ModifyHealth") {
						r.Mode = "once"
						if data.Int(n.Fields[stuname.M_loopModification]) != 0 {
							r.Mode = "lasting"
						}
						if p := n.Fields[stuname.M_overTimeSeconds]; p != nil {
							pv, pex, pok := resolve(p, vals, local, names)
							if pok {
								r.Rate = "period " + strconv.FormatFloat(pv, 'g', 6, 64) + "s"
							} else {
								r.Rate = "period dynamic " + pex
							}
						}
					} else {
						r.Mode = "per-hit"
					}
					rows = append(rows, r)
				})
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Hero != b.Hero {
			return a.Hero < b.Hero
		}
		if a.Ability != b.Ability {
			return a.Ability < b.Ability
		}
		return a.Source < b.Source
	})
	var w *csv.Writer
	if *csvF != "" {
		f, err := os.Create(*csvF)
		must(err)
		defer f.Close()
		w = csv.NewWriter(f)
		defer w.Flush()
		_ = w.Write([]string{"hero", "ability", "button", "kind", "amount", "rate", "mode", "source", "expr"})
	}
	resolved := 0
	for _, r := range rows {
		if r.Amount != "dynamic" {
			resolved++
		}
		if w != nil {
			_ = w.Write([]string{r.Hero, r.Ability, r.Button, r.Kind, r.Amount, r.Rate, r.Mode, r.Source, r.Expr})
		} else {
			fmt.Printf("%s | %s | btn %s | %s %s | %s %s | %s | %s\n", r.Hero, r.Ability, r.Button, r.Kind, r.Amount, r.Mode, r.Rate, r.Source, r.Expr)
		}
	}
	fmt.Fprintf(os.Stderr, "hpres: %d packages, %d resolved, %d dynamic\n", len(rows), resolved, len(rows)-resolved)
}

// heroGraphs are the body's graphs, its weapon scripts, and the graphs (01B) and entity definitions' graphs (003)
// their nodes name, two steps deep (projectiles, deployables, subgraphs).
func heroGraphs(store *sgraph.Store, body sgraph.Body) []int {
	seen := map[int]bool{}
	var order []int
	add := func(i int) {
		if i == sgraph.NoGraph || seen[i] || store.Graph(i) == nil {
			return
		}
		seen[i] = true
		order = append(order, i)
	}
	for _, bg := range body.Graphs {
		add(bg.Graph)
	}
	add(body.Manager)
	for _, w := range body.Weapons {
		add(w)
	}
	for depth := 0; depth < 2; depth++ {
		cur := append([]int(nil), order...)
		for _, gi := range cur {
			for _, n := range store.Graph(gi).Nodes {
				walkGUIDs(n.Fields, func(g uint64) {
					switch casc.AssetType(g) {
					case 0x01B:
						add(int(g & 0xFFFFFFFF))
					case 0x003:
						if e, ok := store.Definition(g); ok {
							for _, bg := range e.Graphs {
								add(bg.Graph)
							}
						}
					}
				})
			}
		}
	}
	return order
}

// assignments are the values the graphs assign each dynamic variable (out_Var/value pairs), deduplicated.
func assignments(store *sgraph.Store, graphs []int) map[int][]any {
	vals := map[int][]any{}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case data.Object:
			if out, ok := x["m_out_Var"]; ok {
				if ref, ok := expr.Dynamic(out); ok {
					if c, ok := expr.Constant(x["m_value"]); ok {
						dup := false
						for _, e := range vals[ref.ID] {
							if fmt.Sprint(e) == fmt.Sprint(c) {
								dup = true
							}
						}
						if !dup {
							vals[ref.ID] = append(vals[ref.ID], c)
						}
					} else if o, ok := x["m_value"].(data.Object); ok {
						vals[ref.ID] = append(vals[ref.ID], o)
					}
				}
			}
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	for _, gi := range graphs {
		for _, n := range store.Graph(gi).Nodes {
			walk(n.Fields)
		}
	}
	return vals
}

// resolve evaluates a config var against the assigned constants; ex is its source text plus the candidates of the
// dynamic variables it reads.
func resolve(cfg any, vals, local map[int][]any, names *expr.Names) (float64, string, bool) {
	if cfg == nil {
		return 0, "none", false
	}
	if c, ok := expr.Constant(cfg); ok {
		return expr.ToFloat(c, 0), "const", true
	}
	ex := ""
	if o, ok := cfg.(data.Object); ok {
		if ref, ok := expr.Dynamic(o); ok {
			ex = fmt.Sprintf("#%d=%s", ref.ID, cands(vals[ref.ID], names))
		} else {
			ex = names.Source(o, 0)
			for _, id := range dynIDs(o) {
				ex += fmt.Sprintf(" #%d=%s", id, cands(vals[id], names))
			}
		}
	}
	if runtimeNative(ex) { // a native read: runtime state
		return 0, ex, false
	}
	base := expr.BaseContext{R: expr.NewRand(1), W: &expr.Warner{}, N: names}
	unknown := false
	v := expr.Evaluate(cfg, varCtx{BaseContext: base, vals: vals, local: local, unknown: &unknown})
	if unknown || v == nil {
		unknown = false
		v = expr.Evaluate(cfg, varCtx{BaseContext: base, vals: vals, local: local, unknown: &unknown, lenient: true})
		ex = "likely: " + ex
	}
	if unknown || v == nil {
		return 0, ex, false
	}
	switch v.(type) {
	case float64, float32, int, int64, int32, uint32, uint64, bool:
		return expr.ToFloat(v, 0), ex, true
	}
	return 0, ex, false
}

// kindOf is "damage" or "heal" when the package names one (the node class or a tag field says so), else "" (the
// amount carries no sign: Biotic Launcher's 30 damage and 20 heal are both positive; the grader takes the row's target).
func kindOf(node, mh data.Object) string {
	js, _ := json.Marshal(mh)
	t := strings.ToLower(string(js))
	switch {
	case strings.Contains(t, "heal"):
		return "heal"
	case strings.Contains(t, "damage"):
		return "damage"
	}
	return ""
}

// cands is the assigned values of a variable as text: constants, and expressions as {source}.
func cands(list []any, names *expr.Names) string {
	parts := make([]string, 0, len(list))
	for _, e := range list {
		if o, ok := e.(data.Object); ok {
			src := names.Source(o, 0)
			if len(src) > 60 {
				src = src[:60] + ".."
			}
			parts = append(parts, "{"+src+"}")
		} else {
			parts = append(parts, fmt.Sprint(e))
		}
	}
	return "[" + strings.Join(parts, " ") + "]"
}

func dynIDs(v any) []int {
	var out []int
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case data.Object:
			if ref, ok := expr.Dynamic(x); ok {
				out = append(out, ref.ID)
			}
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
	return out
}

func walkModify(v any, f func(data.Object)) {
	switch x := v.(type) {
	case data.Object:
		if mh, ok := x["m_modifyHealth"].(data.Object); ok && mh["m_amount"] != nil {
			f(mh)
		}
		for k, e := range x {
			if k != "m_modifyHealth" {
				walkModify(e, f)
			}
		}
	case []any:
		for _, e := range x {
			walkModify(e, f)
		}
	}
}

func walkGUIDs(v any, f func(uint64)) {
	switch x := v.(type) {
	case data.Object:
		for _, e := range x {
			walkGUIDs(e, f)
		}
	case []any:
		for _, e := range x {
			walkGUIDs(e, f)
		}
	case string:
		if len(x) == 18 && strings.HasPrefix(x, "0x") {
			if g, err := strconv.ParseUint(x[2:], 16, 64); err == nil {
				f(g)
			}
		}
	case uint64:
		f(x)
	}
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
