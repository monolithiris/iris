// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Command listeners inventories the listeners of a game mode: every node that waits on something another part of the game
// must produce (a game message entry or state, a condition switch or polled switch over variables, a search, a chase, a button
// wait), who produces what it waits on, and whether a headless run of the mode fired it.
//
// Our checks (census, goldens) catch values the server cannot compute, never a listener whose event the server never sends;
// this is the method of the Tutorial inventory (p110_tutintro) as a tool for every mode.
//
//	listeners -mode control -fired DIR/fired_control.tsv -out DIR/listeners_control.md [-roots 0xCBB,..] [-src internal] [-names openwatch.names]
//	listeners -summary DIR (reads DIR/listeners_*.tsv, writes DIR/listeners_summary.md)
//
// The fired file is what match's TestTheListenerInventorysHeadlessRun writes (OW_LISTENERS_OUT): the graphs that ran and the
// nodes that ran, took a message or began. The graphs inventoried are those that ran plus the graphs their nodes name, two levels
// down (a graph a node makes or starts that the run never reached).
//
// Producers come from every graph of the store: a message's senders are the nodes naming it that do not wait for it (send,
// apply while on, send if, and a value naming it that a send by variable sends: sentMessages); a variable's writers are the dynamic variables under output fields (any field whose name holds
// "out", a search's output list, the in-area, entity-list and count outputs, a HUD's root, a list a node adds to, a share), the
// held values of "Hold a value" and the params of message entries (params[i].out_Var). The server's own writers are the
// identifiers table (data/statescript_ids_174.json), the ruleset keys (GetGameRulesetValue; the bodies hold them) and, with -src,
// every hex literal of the server's non-test Go code (a message GUID whole). A presenter output the client's UI fills
// (clientOutputs) is a client-only writer. A variable nobody writes that a held graph syncs is marked "(synced)": the frames
// carry it, so one side's engine is to give it.
//
// The graphs of the install the server's store does not hold (it never loads them: the client's UI and screen graphs, such as
// the screen stack 0B7A) are read too, with -install; their nodes count as client-only producers (":UH" in the reports; a
// client-only node is ":CO", a presenter output ":UI").
//
// Verdicts: CLIENT-ONLY (the node is client-only or only reachable through one, or what it waits on only client-only nodes
// produce), NOT FILLED (a message with no sender, or a variable with no writer), NEVER REACHED (filled, but the run never
// fired it), FILLED (filled and fired).
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"openwatch/internal/casc"
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/ids"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/paths"
)

func main() {
	mode := flag.String("mode", "", "mode name (the report's title and file names)")
	fired := flag.String("fired", "", "fired_<mode>.tsv of the headless run")
	roots := flag.String("roots", "", "more root graphs (hex, comma separated)")
	src := flag.String("src", "", "server Go source folder whose hex literals count as server writers (e.g. internal)")
	namesFile := flag.String("names", "", "scriptedit openwatch.names for variable and message names (optional)")
	install := flag.String("install", os.Getenv("OW174_INSTALL"), "the game install, whose graphs the store does not hold count as client-only producers (default $OW174_INSTALL)")
	listUnheld := flag.Bool("list-unheld", false, "print the install's graphs the store does not hold")
	out := flag.String("out", "", "report (.md); a .tsv of the rows is written next to it")
	summary := flag.String("summary", "", "folder of listeners_*.tsv to summarise")
	flag.Parse()
	if *summary != "" {
		must(writeSummary(*summary))
		return
	}
	if *mode == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	start := time.Now()
	dir, err := paths.FindData()
	must(err)
	store, err := gamedata.Load(os.Getenv("OW_CLIENT_EXE"), os.Getenv("OPENWATCH_CACHE"), dir)
	must(err)
	run := readFired(*fired)
	for _, r := range strings.Split(*roots, ",") {
		if r = strings.TrimSpace(r); r != "" {
			v, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(r), "0x"), 16, 32)
			must(err)
			run.graphs[int(v)] = true
		}
	}
	inv := &inventory{store: store, names: readNames(*namesFile), xn: expr.NewNames(ids.Default(), roles.Default(), clientconst.Default())}
	if *install != "" {
		unheld, n, err := unheldGraphs(store, *install)
		must(err)
		inv.unheld = unheld
		fmt.Printf("%d graphs of the install the store does not hold\n", n)
		if *listUnheld {
			for _, gi := range unheld.Indexes() {
				fmt.Printf("unheld %X\n", gi)
			}
		}
	}
	inv.index()
	inv.serverIDs(ids.Default())
	if *src != "" {
		must(inv.goLiterals(*src))
	}
	rows := inv.listeners(reach(store, run.graphs, 2), run)
	must(writeReport(*mode, *out, rows, *fired != ""))
	fmt.Printf("%s: %d listeners, %s (%s)\n", *mode, len(rows), countLine(rows), time.Since(start).Round(time.Millisecond))
}

// fired is the headless run: graphs that ran and per (graph, pos) how often a node ran.
type fired struct {
	graphs map[int]bool
	nodes  map[[2]int]int
}

func readFired(path string) fired {
	f := fired{graphs: map[int]bool{}, nodes: map[[2]int]int{}}
	if path == "" {
		return f
	}
	file, err := os.Open(path)
	must(err)
	defer file.Close()
	sc := bufio.NewScanner(file)
	for sc.Scan() {
		p := strings.Split(sc.Text(), "\t")
		if len(p) == 2 && p[0] == "graph" {
			g, err := strconv.ParseInt(p[1], 16, 64)
			if err == nil {
				f.graphs[int(g)] = true
			}
		} else if len(p) == 3 {
			g, e1 := strconv.ParseInt(p[0], 16, 64)
			pos, e2 := strconv.Atoi(p[1])
			c, e3 := strconv.Atoi(p[2])
			if e1 == nil && e2 == nil && e3 == nil {
				f.nodes[[2]int{int(g), pos}] += c
			}
		}
	}
	return f
}

// reach is the graphs that ran and those their nodes name, up to depth levels down: graph index -> depth (0 ran).
func reach(store *graph.Store, roots map[int]bool, depth int) map[int]int {
	out := map[int]int{}
	var level []int
	for g := range roots {
		if store.Graph(g) != nil {
			out[g] = 0
			level = append(level, g)
		}
	}
	for d := 1; d <= depth; d++ {
		var next []int
		for _, gi := range level {
			for _, node := range store.Graph(gi).Nodes {
				for _, child := range graphRefs(node.Fields) {
					if _, ok := out[child]; !ok && store.Graph(child) != nil {
						out[child] = d
						next = append(next, child)
					}
				}
			}
		}
		level = next
	}
	return out
}

// graphRefs are the 01B graphs a node's fields name.
func graphRefs(v any) []int {
	var out []int
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			if data.IsGUIDText(x) {
				if id := data.GUID(x); casc.AssetType(id) == 0x01B {
					out = append(out, int(id&0xFFFFFFFF))
				}
			}
		case data.Object:
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	walk(v)
	return out
}

// producer is one node that produces a message or a variable.
type producer struct {
	graph, pos int
	client     bool // the node is client-only, or its graph is one the store does not hold
	unheld     bool // its graph is one the store does not hold (the server never loads it)
	ui         bool // the client's UI fills it (clientOutputs)
}

// tag marks a client-only producer in the reports: ":UH" in a graph the store does not hold, ":CO" a client-only node.
func (p producer) tag() string {
	if p.unheld {
		return ":UH"
	}
	if p.ui {
		return ":UI"
	}
	return ":CO"
}

type inventory struct {
	store   *graph.Store
	unheld  *graph.Store // the install's graphs the store does not hold (the server never runs them)
	names   map[uint64]string
	xn      *expr.Names
	senders map[uint64][]producer // message GUID -> sending nodes
	writers map[int][]producer    // variable id -> writing nodes
	search  map[int]bool          // variables a search writes (the server's TrackTargets)
	synced  map[int]bool          // variables a held graph syncs to the clients (m_syncVars): the server is to give their values
	ruleset map[int]bool          // the ruleset keys (GetGameRulesetValue answers them; the server holds them on the bodies)
	server  map[uint64]bool       // identifiers the server names: message GUIDs and variable ids
}

// The message waiting classes, and the output fields that are not named "out...": a search's output list (TrackTargets
// m_out_Targets, its count m_out_CountOnly), the in-area state's flag m_out_IsInArea, the entity list m_out_array, the HUD root a "Show the
// in-world HUD" writes m_out_ViewModelHandle, the list "Add to a list" puts into m_out_Array and the variables "Share a value" shares
// m_sharedVars (scriptedit's roles: these fields are the nodes' "sets"/"holds").
var (
	messageListeners = map[string]string{"STUStatescriptEntryGameMessage": "message entry", "STUStatescriptStateGameMessageEntry": "message state"}
	outputFields     = map[string]bool{stuname.M_out_Targets: true, stuname.M_out_CountOnly: true, stuname.M_out_IsInArea: true, stuname.M_out_array: true, stuname.M_out_ViewModelHandle: true, stuname.M_out_Array: true, stuname.M_sharedVars: true}
	searchClasses    = map[string]bool{"STUStatescriptStateTrackTargets": true}
	syncFields       = map[string]bool{stuname.M_remoteSyncVars_Dynamic: true, stuname.M_remoteSyncVars_Prereqs: true}
	holdClass        = stuname.STUStatescriptStateForCodeSynced
	// clientOutputs are the presenter fields whose variable the client's UI fills: the off-screen indicator STUStatescriptStateUXScreenSpacePosition
	// (0x1196 n9, n10) puts whether its end is off the screen into m_out_isOffScreen (0x2F8C IsSrcOffscreen, 0x2F8D
	// IsDestOffscreen, read by n13; nothing else names them). Only the client knows its screen.
	clientOutputs = map[string]bool{stuname.M_out_isOffScreen: true}
)

func isOutputField(key string) bool {
	return outputFields[key] || strings.Contains(strings.ToLower(key), "out") && !strings.HasSuffix(key, "Plug")
}

// varUses walks a node's fields: fn(id, written) for each dynamic variable, written when it sits under an output field.
func varUses(v any, written bool, fn func(id int, written bool)) {
	switch x := v.(type) {
	case data.Object:
		if graph.IsPlug(x) {
			return
		}
		if data.Str(x["$"]) == "STUConfigVarDynamic" {
			fn(varID(x["m_identifier"]), written)
			return
		}
		for k, c := range x {
			if syncFields[k] {
				continue
			}
			varUses(c, written || isOutputField(k), fn)
		}
	case []any:
		for _, c := range x {
			varUses(c, written, fn)
		}
	}
}

func varID(v any) int {
	if s, ok := v.(string); ok && data.IsGUIDText(s) {
		return int(data.GUID(s) & 0xFFFFFFFF)
	}
	return data.Int(v)
}

// index reads every graph of the store for the producers.
func (inv *inventory) index() {
	inv.senders, inv.writers, inv.search, inv.server = map[uint64][]producer{}, map[int][]producer{}, map[int]bool{}, map[uint64]bool{}
	inv.ruleset, inv.synced = map[int]bool{}, map[int]bool{}
	for _, key := range inv.store.Rulesets().Keys() {
		inv.ruleset[key] = true
	}
	stores := []*graph.Store{inv.store}
	if inv.unheld != nil {
		stores = append(stores, inv.unheld)
	}
	for si, store := range stores {
		inv.indexStore(store, si > 0)
	}
}

// indexStore indexes one store's graphs; every node of an unheld store is a client-only producer.
func (inv *inventory) indexStore(store *graph.Store, unheld bool) {
	for _, gi := range store.Indexes() {
		g := store.Graph(gi)
		if g == nil {
			continue
		}
		co := clientOnlyNodes(g)
		if !unheld {
			for _, sv := range g.SyncVars {
				if sv.Var != graph.NoVar {
					inv.synced[sv.Var] = true
				}
			}
		}
		for _, node := range g.Nodes {
			p := producer{graph: gi, pos: node.Pos, client: unheld || co[node.Pos], unheld: unheld}
			for _, m := range sentMessages(node) {
				inv.senders[m] = append(inv.senders[m], p)
			}
			seen := map[int]bool{}
			varUses(node.Fields, false, func(id int, written bool) {
				if written && !seen[id] {
					seen[id] = true
					inv.writers[id] = append(inv.writers[id], p)
					if searchClasses[node.Class] {
						inv.search[id] = true
					}
				}
			})
			for key, v := range node.Fields {
				if clientOutputs[key] {
					varUses(v, true, func(id int, _ bool) {
						ui := p
						ui.client, ui.ui = true, true
						inv.writers[id] = append(inv.writers[id], ui)
					})
				}
			}
			if node.Class == holdClass {
				for _, v := range data.Lst(node.Fields["m_values"]) {
					if id := varID(data.Obj(v)["m_identifier"]); id != 0 && !seen[id] {
						seen[id] = true
						inv.writers[id] = append(inv.writers[id], p)
					}
				}
			}
		}
	}
}

// sentMessages are the game messages a node sends or hands on: every message value in its fields (a send's own message, the
// messages of a list or map a "Set a value" holds for a send by variable: 0x5AD n240's option -> message map, sent by n183
// as #29859[option]), but a listener's own wait.
func sentMessages(node *graph.Node) []uint64 {
	var out []uint64
	seen := map[uint64]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case data.Object:
			if graph.IsPlug(x) {
				return
			}
			if data.Str(x["$"]) == "STUConfigVarGameMessage" {
				if m := data.GUID(x["m_gameMessage"]); m != 0 && !seen[m] {
					seen[m] = true
					out = append(out, m)
				}
				return
			}
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	for k, v := range node.Fields {
		if k == "m_gameMessage" && messageListeners[node.Class] != "" {
			continue
		}
		walk(v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// serverIDs counts the identifiers table's messages and variables as the server's.
func (inv *inventory) serverIDs(t *ids.Table) {
	for _, name := range t.Names() {
		e, _ := t.Entry(name)
		switch e.Kind {
		case ids.KindMessage:
			inv.server[e.Number()] = true
		case ids.KindVar:
			inv.server[e.Number()&0xFFFFFFFF] = true
		}
	}
}

var hexLiteral = regexp.MustCompile(`0x[0-9A-Fa-f]{2,16}\b`)

// goLiterals counts every hex literal of the non-test Go files under dir as an identifier the server names (a message GUID
// whole, anything else by its low 32 bits: a variable id).
func (inv *inventory) goLiterals(dir string) error {
	return filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, lit := range hexLiteral.FindAll(raw, -1) {
			v, err := strconv.ParseUint(string(lit[2:]), 16, 64)
			if err != nil {
				continue
			}
			if v>>52 == 0x024 { // a game message GUID (type bits 0x024)
				inv.server[v] = true
			} else {
				inv.server[v&0xFFFFFFFF] = true
			}
		}
		return nil
	})
}

// row is one listener.
type row struct {
	Graph, Pos, Depth int
	Kind, Waits       string
	Producers         string
	Static            string // FILLED, NOT FILLED (...), CLIENT-ONLY
	Missing           string // what has no producer (message or variables)
	Ran               int
	Verdict           string
}

func (inv *inventory) vname(id int) string {
	if n := inv.names[guidname.TypeIdentifier|uint64(id)]; n != "" {
		return fmt.Sprintf("0x%X %s", id, n)
	}
	return fmt.Sprintf("0x%X", id)
}

func (inv *inventory) listeners(graphs map[int]int, run fired) []row {
	idx := make([]int, 0, len(graphs))
	for g := range graphs {
		idx = append(idx, g)
	}
	sort.Ints(idx)
	var rows []row
	for _, gi := range idx {
		g := inv.store.Graph(gi)
		co := clientOnlyNodes(g)
		for _, node := range g.Nodes {
			kind := messageListeners[node.Class]
			_, hasCond := node.Fields["m_condition"]
			switch {
			case kind != "":
			case searchClasses[node.Class]:
				kind = "search gate"
			case node.Class == "STUStatescriptStateChaseVar":
				kind = "chase var"
			case node.Class == stuname.STUStatescriptStateSwitch:
				kind = "polled switch"
			case strings.Contains(node.Class, "Button") && node.IsState():
				kind = "button wait"
			case hasCond && node.IsState():
				kind = "condition switch"
			default:
				continue
			}
			r := row{Graph: gi, Pos: node.Pos, Depth: graphs[gi], Kind: kind, Ran: run.nodes[[2]int{gi, node.Pos}]}
			inv.judge(&r, node)
			if node.ClientOnly || co[node.Pos] {
				r.Static = "CLIENT-ONLY"
			}
			switch {
			case strings.HasPrefix(r.Static, "CLIENT-ONLY"):
				r.Verdict = "CLIENT-ONLY"
			case strings.HasPrefix(r.Static, "NOT FILLED"):
				r.Verdict = "NOT FILLED"
			case r.Ran == 0 && len(run.nodes) > 0:
				r.Verdict = "NEVER REACHED"
			default:
				r.Verdict = "FILLED"
			}
			rows = append(rows, r)
		}
	}
	return rows
}

// judge fills what the listener waits on, its producers and the static verdict.
func (inv *inventory) judge(r *row, node *graph.Node) {
	if m := node.MessageID(); m != 0 && (r.Kind == "message entry" || r.Kind == "message state") {
		r.Waits = "message 0x" + strconv.FormatUint(m&0xFFFFFFFF, 16)
		if n := inv.names[m]; n != "" {
			r.Waits += " " + n
		}
		var srv, cli []string
		for _, p := range inv.senders[m] {
			s := fmt.Sprintf("%X/n%d", p.graph, p.pos)
			if p.client {
				cli = append(cli, s+p.tag())
			} else {
				srv = append(srv, s)
			}
		}
		parts := append(append([]string{}, srv...), cli...)
		if inv.server[m] {
			parts = append(parts, "server code")
		}
		r.Producers = clip(strings.Join(parts, " "), 160)
		switch {
		case len(srv) > 0 || inv.server[m]:
			r.Static = "FILLED"
		case len(cli) > 0:
			r.Static, r.Missing = "CLIENT-ONLY (client-only senders)", r.Waits
		default:
			r.Static, r.Missing = "NOT FILLED (no sender)", r.Waits
		}
		return
	}
	var read []int
	seen := map[int]bool{}
	varUses(node.Fields, false, func(id int, written bool) {
		if !written && !seen[id] {
			seen[id] = true
			read = append(read, id)
		}
	})
	sort.Ints(read)
	if c, ok := node.Fields["m_condition"]; ok {
		r.Waits = clip(inv.xn.Source(c, 0), 120)
	}
	if r.Waits == "" {
		var ns []string
		for _, id := range read {
			ns = append(ns, inv.vname(id))
		}
		r.Waits = strings.Join(ns, ", ")
	}
	if r.Kind == "search gate" {
		r.Producers, r.Static = "the server's search", "FILLED"
		return
	}
	if r.Kind == "button wait" {
		r.Producers, r.Static = "the player's input", "FILLED"
		return
	}
	var parts, missing, client []string
	for _, id := range read {
		ws := inv.writers[id]
		var gs []string
		served := inv.search[id] || inv.server[uint64(id)] || inv.ruleset[id]
		for _, p := range ws {
			if p.client {
				gs = append(gs, fmt.Sprintf("%X", p.graph)+p.tag())
			} else {
				gs = append(gs, fmt.Sprintf("%X", p.graph))
				served = true
			}
		}
		gs = uniq(gs)
		if inv.ruleset[id] {
			gs = append(gs, "ruleset")
		}
		if inv.search[id] {
			gs = append(gs, "search")
		}
		if inv.server[uint64(id)] {
			gs = append(gs, "server code")
		}
		switch {
		case len(gs) == 0 && inv.synced[id]:
			missing = append(missing, inv.vname(id)+" (synced)")
		case len(gs) == 0:
			missing = append(missing, inv.vname(id))
		case !served:
			client = append(client, inv.vname(id))
		}
		parts = append(parts, fmt.Sprintf("%s <- %s", inv.vname(id), clip(strings.Join(gs, " "), 60)))
	}
	if len(read) == 0 {
		r.Producers, r.Static = "no variable (world functions only)", "FILLED"
		return
	}
	r.Producers = clip(strings.Join(parts, "; "), 220)
	switch {
	case len(missing) > 0:
		r.Static, r.Missing = "NOT FILLED (no writer)", strings.Join(missing, ", ")
	case len(client) > 0:
		r.Static, r.Missing = "CLIENT-ONLY (client-only writers)", strings.Join(client, ", ")
	default:
		r.Static = "FILLED"
	}
}

// unheldGraphs maps every 01B graph of the install that the store does not hold into a store of its own.
func unheldGraphs(store *graph.Store, install string) (*graph.Store, int, error) {
	src, err := gamedata.OpenSource(install)
	if err != nil {
		return nil, 0, err
	}
	reg, err := schema.Builtin()
	if err != nil {
		return nil, 0, err
	}
	held := map[int]bool{}
	for _, gi := range store.Indexes() {
		held[gi] = true
	}
	m := graphmap.NewMapper(reg)
	var recs []any
	for _, guid := range src.OfType(graphmap.TypeGraph) {
		index := int(guid & 0xFFFFFFFF)
		if held[index] {
			continue
		}
		raw, err := src.Open(guid)
		if err != nil {
			continue
		}
		doc, err := stu.Decode(raw, reg)
		if err != nil {
			continue
		}
		rec, _, err := m.Graph(index, doc)
		if err != nil {
			continue
		}
		recs = append(recs, rec)
	}
	raw, err := json.Marshal(map[string]any{"version": 1, "missing": []int{}, "graphs": recs})
	if err != nil {
		return nil, 0, err
	}
	out, err := graph.Parse(raw)
	return out, len(recs), err
}

// clientOnlyNodes are the graph's nodes the server never runs: flagged client-only, or reached from the entries only through
// a flagged node (cmd/statecov's rule).
func clientOnlyNodes(g *graph.Graph) map[int]bool {
	edges := map[int][]int{}
	flagged := map[int]bool{}
	for _, node := range g.Nodes {
		var t []int
		collectLinks(node.Fields, &t)
		edges[node.Pos] = t
		if node.ClientOnly {
			flagged[node.Pos] = true
		}
	}
	bfs := func(through func(int) bool) map[int]bool {
		seen := map[int]bool{}
		var queue []int
		for _, e := range g.Entries {
			if e != nil && !seen[e.Pos] && through(e.Pos) {
				seen[e.Pos] = true
				queue = append(queue, e.Pos)
			}
		}
		for len(queue) > 0 {
			p := queue[0]
			queue = queue[1:]
			for _, t := range edges[p] {
				if !seen[t] && through(t) {
					seen[t] = true
					queue = append(queue, t)
				}
			}
		}
		return seen
	}
	all := bfs(func(int) bool { return true })
	server := bfs(func(p int) bool { return !flagged[p] })
	out := map[int]bool{}
	for p := range flagged {
		out[p] = true
	}
	for p := range all {
		if !server[p] {
			out[p] = true
		}
	}
	return out
}

func collectLinks(v any, out *[]int) {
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
			collectLinks(c, out)
		}
	case []any:
		for _, c := range x {
			collectLinks(c, out)
		}
	}
}

var nameLine = regexp.MustCompile(`"guid:(0[0-9A-F]{15})": "([^"]*)"`)

// readNames reads the scriptedit names' plain "guid": "name" lines (variables, messages).
func readNames(path string) map[uint64]string {
	out := map[uint64]string{}
	if path == "" {
		return out
	}
	raw, err := os.ReadFile(path)
	must(err)
	for _, m := range nameLine.FindAllSubmatch(raw, -1) {
		if v, err := strconv.ParseUint(string(m[1]), 16, 64); err == nil {
			out[v] = string(m[2])
		}
	}
	return out
}

func countLine(rows []row) string {
	c := map[string]int{}
	for _, r := range rows {
		c[r.Verdict]++
	}
	return fmt.Sprintf("FILLED %d, NOT FILLED %d, CLIENT-ONLY %d, NEVER REACHED %d", c["FILLED"], c["NOT FILLED"], c["CLIENT-ONLY"], c["NEVER REACHED"])
}

func writeReport(mode, path string, rows []row, haveRun bool) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# Listener inventory: %s\n\nMade by cmd/listeners (%s). %d listeners: %s.\n", mode, time.Now().Format("2006-01-02"), len(rows), countLine(rows))
	if !haveRun {
		b.WriteString("No headless run given: NEVER REACHED is not judged.\n")
	}
	b.WriteString("\nDepth: 0 the graph ran in the headless run, 1-2 named by a graph that ran (not reached).\n\n")
	b.WriteString("## NOT FILLED\n| graph | node | kind | waits on | missing | ran |\n|---|---|---|---|---|---|\n")
	for _, r := range rows {
		if r.Verdict == "NOT FILLED" {
			fmt.Fprintf(&b, "| %X | n%d | %s | %s | %s | %d |\n", r.Graph, r.Pos, r.Kind, esc(r.Waits), esc(r.Missing), r.Ran)
		}
	}
	b.WriteString("\n## All listeners\n| graph | depth | node | kind | waits on | produced by | static | ran | verdict |\n|---|---|---|---|---|---|---|---|---|\n")
	var tsv strings.Builder
	tsv.WriteString("mode\tgraph\tnode\tkind\twaits\tmissing\tstatic\tran\tverdict\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "| %X | %d | n%d | %s | %s | %s | %s | %d | %s |\n", r.Graph, r.Depth, r.Pos, r.Kind, esc(r.Waits), esc(r.Producers), r.Static, r.Ran, r.Verdict)
		fmt.Fprintf(&tsv, "%s\t%X\t%d\t%s\t%s\t%s\t%s\t%d\t%s\n", mode, r.Graph, r.Pos, r.Kind, tabless(r.Waits), tabless(r.Missing), r.Static, r.Ran, r.Verdict)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return err
	}
	return os.WriteFile(strings.TrimSuffix(path, filepath.Ext(path))+".tsv", []byte(tsv.String()), 0o644)
}

// writeSummary counts the verdicts per mode and ranks the NOT FILLED listeners by how many modes share them.
func writeSummary(dir string) error {
	files, err := filepath.Glob(filepath.Join(dir, "listeners_*.tsv"))
	if err != nil {
		return err
	}
	type key struct{ graph, node string }
	counts := map[string]map[string]int{}
	var modes []string
	shared := map[key]map[string]bool{}
	info := map[key][3]string{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			p := strings.Split(line, "\t")
			if i == 0 || len(p) < 9 {
				continue
			}
			mode := p[0]
			if counts[mode] == nil {
				counts[mode] = map[string]int{}
				modes = append(modes, mode)
			}
			counts[mode][p[8]]++
			counts[mode]["total"]++
			if p[8] == "NOT FILLED" {
				k := key{p[1], p[2]}
				if shared[k] == nil {
					shared[k] = map[string]bool{}
				}
				shared[k][mode] = true
				info[k] = [3]string{p[3], p[4], p[5]}
			}
		}
	}
	sort.Strings(modes)
	var b strings.Builder
	b.WriteString("# Listener inventory summary\n\nMade by `listeners -summary`. Per mode: listeners by verdict.\n\n| mode | listeners | FILLED | NOT FILLED | CLIENT-ONLY | NEVER REACHED |\n|---|---|---|---|---|---|\n")
	for _, m := range modes {
		c := counts[m]
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d |\n", m, c["total"], c["FILLED"], c["NOT FILLED"], c["CLIENT-ONLY"], c["NEVER REACHED"])
	}
	keys := make([]key, 0, len(shared))
	for k := range shared {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(shared[keys[i]]) != len(shared[keys[j]]) {
			return len(shared[keys[i]]) > len(shared[keys[j]])
		}
		return keys[i].graph+"/"+keys[i].node < keys[j].graph+"/"+keys[j].node
	})
	b.WriteString("\n## NOT FILLED, ranked by the modes that share them\n| modes | graph | node | kind | waits on | missing | in |\n|---|---|---|---|---|---|---|\n")
	for _, k := range keys {
		var ms []string
		for m := range shared[k] {
			ms = append(ms, m)
		}
		sort.Strings(ms)
		in := info[k]
		fmt.Fprintf(&b, "| %d | %s | n%s | %s | %s | %s | %s |\n", len(ms), k.graph, k.node, in[0], esc(in[1]), esc(in[2]), strings.Join(ms, " "))
	}
	return os.WriteFile(filepath.Join(dir, "listeners_summary.md"), []byte(b.String()), 0o644)
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

func esc(s string) string     { return strings.ReplaceAll(s, "|", "/") }
func tabless(s string) string { return strings.NewReplacer("\t", " ", "\n", " ").Replace(s) }

func uniq(s []string) []string {
	sort.Strings(s)
	out := s[:0]
	for i, v := range s {
		if i == 0 || v != s[i-1] {
			out = append(out, v)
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
