// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Command statecov joins the hero sweep's state begins (OPENWATCH_STATECOV, e2e TestSweepHeroes) with every state node of
// the graphs each hero reaches (walk from the hero's roots over 003/01B/053/075 refs, other heroes' roots are walls, as
// cmd/fieldcov) and writes, per hero, which states the sweep never began, with a static reachability note: the classes on
// the shortest plug path from a graph entry to the state; a path through a target/enemy/hit/damage... class is NEEDS-TARGET.
//
// usage: statecov <roots.tsv> <begun.tsv> <names.json> <out.csv> [sweep heroes.csv]
package main

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/casc"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
	"openwatch/internal/paths"
)

var walkTypes = map[uint64]bool{0x003: true, 0x01B: true, 0x053: true, 0x075: true}

// needsTarget are class titles whose run depends on another entity (an enemy, ally, hit or contact) the lone hero of the
// sweep does not have.
var needsTarget = regexp.MustCompile(`(?i)target|enem|\bhit|damag|kill|death|\bdie|died|heal|contact|collid|collision|touch|teammate|\bally|allies|nearby|pick ?up|health pack|impact|deflect|absorb|player`)

// sharedAt is the number of heroes from which a graph counts as shared (generic hero logic), not the hero's own.
const sharedAt = 4

func main() {
	if len(os.Args) < 5 {
		fmt.Fprintln(os.Stderr, "usage: statecov <roots.tsv> <begun.tsv> <names.json> <out.csv> [heroes.csv]")
		os.Exit(2)
	}
	install := os.Getenv("OW_INSTALL")
	if install == "" {
		install = os.Getenv("OW174_INSTALL")
	}
	if install == "" {
		fmt.Fprintln(os.Stderr, "statecov: set OW_INSTALL (or OW174_INSTALL) to the local game install folder (the folder that holds _retail_)")
		os.Exit(2)
	}
	src, err := gamedata.OpenSource(install)
	must(err)
	reg, err := schema.Builtin()
	must(err)
	m := graphmap.NewMapper(reg)
	dir, err := paths.FindData()
	must(err)
	store, err := gamedata.Load(os.Getenv("OW_CLIENT_EXE"), os.Getenv("OPENWATCH_CACHE"), dir)
	must(err)
	titles := readTitles(os.Args[3])
	begun := readBegun(os.Args[2])
	swept := map[string]bool{}
	if len(os.Args) > 5 {
		swept = readSwept(os.Args[5])
	}

	// hero -> graphs
	type root struct {
		hero string
		guid uint64
	}
	var roots []root
	rootSet := map[uint64]string{}
	var heroOrder []string
	f, err := os.Open(os.Args[1])
	must(err)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parts := strings.Split(strings.TrimSpace(sc.Text()), "\t")
		if len(parts) < 2 {
			continue
		}
		g, err := strconv.ParseUint(strings.TrimPrefix(parts[1], "0x"), 16, 64)
		if err != nil {
			continue
		}
		if len(swept) > 0 && !swept[parts[0]] {
			continue
		}
		if _, ok := rootSet[g]; !ok {
			roots = append(roots, root{parts[0], g})
			rootSet[g] = parts[0]
		}
	}
	f.Close()
	docs := map[uint64]*stu.Doc{}
	decode := func(g uint64) *stu.Doc {
		if d, ok := docs[g]; ok {
			return d
		}
		var d *stu.Doc
		if raw, err := src.Open(g); err == nil {
			d, _ = stu.Decode(raw, reg)
		}
		docs[g] = d
		return d
	}
	heroGraphs := map[string]map[int]bool{}
	graphHeroes := map[int]map[string]bool{}
	// The AI definition's bot graphs are left out unless STATECOV_AI=1 (the old denominator).
	skipAI := os.Getenv("STATECOV_AI") != "1"
	aiDefs := map[string][]uint64{}
	parents := map[uint64][]uint64{}
	for _, r := range roots {
		if heroGraphs[r.hero] == nil {
			heroGraphs[r.hero] = map[int]bool{}
			heroOrder = append(heroOrder, r.hero)
		}
		walls := map[uint64]bool{}
		for g, h := range rootSet {
			if h != r.hero {
				walls[g] = true
			}
		}
		graphs, ai := walkHero(r.guid, walls, decode, m.AllRefs, skipAI, parents)
		aiDefs[r.hero] = append(aiDefs[r.hero], ai...)
		for idx := range graphs {
			heroGraphs[r.hero][idx] = true
			if graphHeroes[idx] == nil {
				graphHeroes[idx] = map[string]bool{}
			}
			graphHeroes[idx][r.hero] = true
		}
	}

	// The client-only rule (clientonly.go): client-only subtrees and graphs launched only from client-only nodes.
	clientNodes := map[int]map[int]bool{}
	clientNodesOf := func(idx int) map[int]bool {
		if c, ok := clientNodes[idx]; ok {
			return c
		}
		var c map[int]bool
		if g := store.Graph(idx); g != nil {
			c = clientOnlyNodes(g)
		}
		clientNodes[idx] = c
		return c
	}
	launches := map[int][]launch{}
	for child, ps := range parents {
		ci := int(child & 0xFFFFFFFF)
		met := map[uint64]bool{}
		for _, p := range ps {
			if met[p] {
				continue
			}
			met[p] = true
			if casc.AssetType(p) != 0x01B {
				launches[ci] = append(launches[ci], launch{parent: -1})
				continue
			}
			pi := int(p & 0xFFFFFFFF)
			l := launch{parent: pi}
			if g := store.Graph(pi); g != nil {
				l.nodes = nodesNaming(g, ci)
				clientNodesOf(pi)
			}
			launches[ci] = append(launches[ci], l)
		}
	}
	run := serverRun(launches, clientNodes)

	out, err := os.Create(os.Args[4])
	must(err)
	w := csv.NewWriter(out)
	must(w.Write([]string{"hero", "graph", "graph_heroes", "node", "class", "title", "reached", "begins", "reach", "path"}))
	type sum struct{ own, ownReach, ownPlaus, ownPlausReach, shared, sharedReach, oldPlaus, oldPlausReach int }
	sums := map[string]*sum{}
	notes := map[int]map[int][2]string{}    // per graph: node -> (reach, path), computed once
	oldNotes := map[int]map[int][2]string{} // the same without the client-only rule (the pre-sc6 basis)
	for _, hero := range heroOrder {
		s := &sum{}
		sums[hero] = s
		idxs := make([]int, 0, len(heroGraphs[hero]))
		for i := range heroGraphs[hero] {
			idxs = append(idxs, i)
		}
		sort.Ints(idxs)
		for _, idx := range idxs {
			g := store.Graph(idx)
			if g == nil {
				continue
			}
			if notes[idx] == nil {
				notes[idx] = reachability(g, titles, clientNodesOf(idx), launches[idx] != nil && !run[idx])
				oldNotes[idx] = reachability(g, titles, nil, false)
			}
			n := len(graphHeroes[idx])
			for _, node := range g.Nodes {
				if !node.IsState() {
					continue
				}
				c := begun[[2]int{idx, node.Pos}]
				note := notes[idx][node.Pos]
				reached := "no"
				if c > 0 {
					reached = "yes"
				}
				if n < sharedAt && oldNotes[idx][node.Pos][0] == "PLAUSIBLE" {
					s.oldPlaus++
					if c > 0 {
						s.oldPlausReach++
					}
				}
				if n >= sharedAt && note[0] == "CLIENT-ONLY" {
					// a shared state the server never runs is neither reached nor missed (sc6)
				} else if n >= sharedAt {
					s.shared++
					if c > 0 {
						s.sharedReach++
					}
				} else if note[0] != "CLIENT-ONLY" {
					s.own++
					if c > 0 {
						s.ownReach++
					}
					if note[0] == "PLAUSIBLE" {
						s.ownPlaus++
						if c > 0 {
							s.ownPlausReach++
						}
					}
				}
				must(w.Write([]string{hero, fmt.Sprintf("01B:%X", idx), strconv.Itoa(n), strconv.Itoa(node.Pos), node.Class,
					titles[node.Class], reached, strconv.Itoa(c), note[0], note[1]}))
			}
		}
	}
	w.Flush()
	must(w.Error())
	out.Close()
	pct := func(a, b int) string {
		if b == 0 {
			return "-"
		}
		return fmt.Sprintf("%.1f%%", 100*float64(a)/float64(b))
	}
	fmt.Println("hero\town_states\town_reached\tplausible\tplausible_reached\tpct_plausible\tshared_reached\tai_defs_left_out\tpct_plausible_pre_sc6")
	sort.Strings(heroOrder)
	for _, h := range heroOrder {
		s := sums[h]
		var ai []string
		met := map[uint64]bool{}
		for _, a := range aiDefs[h] {
			if !met[a] {
				met[a] = true
				ai = append(ai, fmt.Sprintf("003:%X", a&0xFFFFFFFF))
			}
		}
		fmt.Printf("%s\t%d\t%d\t%d\t%d\t%s\t%d/%d\t%s\t%s\n", h, s.own, s.ownReach, s.ownPlaus, s.ownPlausReach, pct(s.ownPlausReach, s.ownPlaus), s.sharedReach, s.shared, strings.Join(ai, " "), pct(s.oldPlausReach, s.oldPlaus))
	}
}

// reachability notes every state of a graph: CLIENT-ONLY, NO-PATH (no plug path from an entry), NEEDS-TARGET (a class on the
// shortest path from an entry, the state included, depends on another entity) or PLAUSIBLE; and that path's titles.
// clientNodes are the graph's client-only nodes (flagged or under a flagged node, clientonly.go); clientGraph means every
// launcher of the graph is client-only, so all its states are CLIENT-ONLY.
func reachability(g *graph.Graph, titles map[string]string, clientNodes map[int]bool, clientGraph bool) map[int][2]string {
	edges := map[int][]int{}
	for _, node := range g.Nodes {
		var targets []int
		collect(node.Fields, &targets)
		sort.Ints(targets) // fields are a map: unsorted, the shortest path's ties (and so NEEDS-TARGET) changed per run
		edges[node.Pos] = targets
	}
	prev := map[int]int{}
	var queue []int
	for _, e := range g.Entries {
		if e == nil {
			continue
		}
		if _, ok := prev[e.Pos]; !ok {
			prev[e.Pos] = -1
			queue = append(queue, e.Pos)
		}
	}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, t := range edges[p] {
			if _, ok := prev[t]; !ok {
				prev[t] = p
				queue = append(queue, t)
			}
		}
	}
	title := func(n *graph.Node) string {
		if t := titles[n.Class]; t != "" {
			return t
		}
		return n.Class
	}
	out := map[int][2]string{}
	for _, node := range g.Nodes {
		if !node.IsState() {
			continue
		}
		if node.ClientOnly {
			out[node.Pos] = [2]string{"CLIENT-ONLY", ""}
			continue
		}
		if clientGraph {
			out[node.Pos] = [2]string{"CLIENT-ONLY", "launched only by client-only nodes"}
			continue
		}
		if clientNodes[node.Pos] {
			out[node.Pos] = [2]string{"CLIENT-ONLY", "under a client-only node"}
			continue
		}
		if _, ok := prev[node.Pos]; !ok {
			out[node.Pos] = [2]string{"NO-PATH", ""}
			continue
		}
		var path []string
		reach := "PLAUSIBLE"
		for p, hops := node.Pos, 0; p >= 0 && hops < 64; p, hops = prev[p], hops+1 {
			n := g.Node(p)
			if n == nil {
				break
			}
			t := title(n)
			if needsTarget.MatchString(t) {
				reach = "NEEDS-TARGET"
			}
			path = append(path, fmt.Sprintf("n%d %s", p, t))
		}
		for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
			path[i], path[j] = path[j], path[i]
		}
		if len(path) > 8 {
			path = append(path[:3], append([]string{"..."}, path[len(path)-4:]...)...)
		}
		out[node.Pos] = [2]string{reach, strings.Join(path, " > ")}
	}
	return out
}

// collect appends the node positions every plug under v links to.
func collect(v any, out *[]int) {
	switch x := v.(type) {
	case data.Object:
		if graph.IsPlug(x) {
			for _, l := range graph.LinksOf(x) {
				if l.Pos >= 0 {
					*out = append(*out, l.Pos)
				}
			}
			return
		}
		for _, c := range x {
			collect(c, out)
		}
	case []any:
		for _, c := range x {
			collect(c, out)
		}
	}
}

func readTitles(path string) map[string]string {
	raw, err := os.ReadFile(path)
	must(err)
	var doc struct {
		Steps []struct{ Class, Title string } `json:"steps"`
	}
	must(json.Unmarshal(raw, &doc))
	out := map[string]string{}
	for _, s := range doc.Steps {
		if s.Title != "" {
			out[s.Class] = s.Title
		}
	}
	return out
}

func readBegun(path string) map[[2]int]int {
	f, err := os.Open(path)
	must(err)
	defer f.Close()
	out := map[[2]int]int{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		p := strings.Split(sc.Text(), "\t")
		if len(p) < 4 {
			continue
		}
		g, err1 := strconv.ParseInt(p[0], 16, 64)
		pos, err2 := strconv.Atoi(p[1])
		c, err3 := strconv.Atoi(p[3])
		if err1 == nil && err2 == nil && err3 == nil {
			out[[2]int{int(g), pos}] += c
		}
	}
	return out
}

// readSwept reads the hero names of the sweep's heroes.csv (first column).
func readSwept(path string) map[string]bool {
	f, err := os.Open(path)
	must(err)
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	must(err)
	out := map[string]bool{}
	for i, r := range rows {
		if i > 0 && len(r) > 0 {
			out[r[0]] = true
		}
	}
	return out
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
