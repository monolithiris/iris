// Command gdump prints the nodes of a statescript graph of the parsed graph store (the store the server loads): one line
// per node, "n<pos> s<state> <class> [CO|SO] | <flattened fields path=value>". Expressions in node fields
// (STUConfigVarExpression) are decompiled and printed as path.src=<text> before their raw fields.
//
//	gdump <graph-hex> [--state s1,s2] [--node n1,n2] [--grep TEXT] [--max N] [--compact]
//	gdump --class-index every node of every graph: "<graph-hex> <pos> <state> <class> <CO|SO|->"
//	gdump --insts G:P,G:P [--compact] those nodes, like the one-graph view, prefixed with the graph
//	gdump --state-flags every state node: "<graph-hex> <state> CO|SO|both" (tools/agree.py reads it)
//	gdump --node-flags every one-sided node: "<graph-hex> n<pos> CO|SO" (tools/agree.py reads it)
//	gdump --random-vars variables every writer of which sets them to a random(...) expression
//
// --max N cuts each line's fields to N characters (no cut by default); --compact drops the raw fields under a
// decompiled expression. Run from the repository root: python tools/go.py run ./tools/gdump ARGS. Needs the graph
// store: an install (OW_CLIENT_EXE or OW174_INSTALL) or graph data made earlier in OPENWATCH_CACHE (see tools/internal/gameload).
package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	sgraph "openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/ids"
	"openwatch/internal/game/script/roles"
	"openwatch/tools/internal/gameload"
)

func ints(s string) map[int]bool {
	m := map[int]bool{}
	for _, p := range strings.Split(s, ",") {
		if v, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			m[v] = true
		}
	}
	return m
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: gdump <graph-hex> [--state ..] [--node ..] [--grep T] [--max N] [--compact]")
		os.Exit(2)
	}
	if args[0] == "--class-index" || args[0] == "--insts" {
		classModes(args)
		return
	}
	if args[0] == "--random-vars" {
		randomVars()
		return
	}
	if args[0] == "--state-flags" || args[0] == "--node-flags" {
		nodeFlags = args[0] == "--node-flags"
		stateFlags()
		return
	}
	var rest []string
	for _, a := range args {
		if a == "--compact" {
			compact = true
		} else {
			rest = append(rest, a)
		}
	}
	args = rest
	gv, _ := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(args[0]), "0x"), 16, 64)
	var states, nodes map[int]bool
	grep := ""
	max := 0
	for i := 1; i+1 < len(args); i += 2 {
		switch args[i] {
		case "--state":
			states = ints(args[i+1])
		case "--node":
			nodes = ints(args[i+1])
		case "--grep":
			grep = strings.ToLower(args[i+1])
		case "--max":
			max, _ = strconv.Atoi(args[i+1])
		}
	}
	store, err := gameload.Store()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	g := store.Graph(int(gv & 0xFFFFFFFF))
	if g == nil {
		fmt.Println("no graph")
		return
	}
	for _, n := range g.Nodes {
		if states != nil && !states[n.State] {
			continue
		}
		if nodes != nil && !nodes[n.Pos] {
			continue
		}
		var b strings.Builder
		flat(&b, n.Fields, "")
		body := b.String()
		if grep != "" && !strings.Contains(strings.ToLower(n.Class+body), grep) {
			continue
		}
		fl := ""
		if n.ClientOnly {
			fl += " CO"
		}
		if n.ServerOnly {
			fl += " SO"
		}
		if max > 0 && len(body) > max {
			body = body[:max] + "..."
		}
		fmt.Printf("n%d s%d %s%s |%s\n", n.Pos, n.State, n.Class, fl, body)
	}
}

// Expressions nested in node fields (STUConfigVarExpressionTyped / STUConfigVarExpression) are decompiled with expr.Names.Source and
// printed as path.src=<text> before their raw fields; --compact drops the raw bytecode/dynamic-var fields under them.
var (
	names   *expr.Names
	compact bool
)

func flat(b *strings.Builder, v any, path string) {
	switch x := v.(type) {
	case data.Object:
		if c, _ := x["$"].(string); c == "STUConfigVarExpressionTyped" || c == "STUConfigVarExpression" {
			if names == nil {
				names = expr.NewNames(ids.Default(), roles.Default(), clientconst.Default())
			}
			fmt.Fprintf(b, " %s.src=%s", path, names.Source(x, 0))
			if compact {
				return
			}
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			flat(b, x[k], path+"."+strings.TrimPrefix(k, "m_"))
		}
	case []any:
		for i, e := range x {
			flat(b, e, fmt.Sprintf("%s[%d]", path, i))
		}
	default:
		fmt.Fprintf(b, " %s=%v", path, x)
	}
}

// linkTargets are the node positions a node's plugs link to (every "m_links" pair [pos, plug] in its fields).
func linkTargets(v any, out *[]int) {
	switch x := v.(type) {
	case data.Object:
		for k, e := range x {
			if k == "m_links" || k == "links" {
				if l, ok := e.([]any); ok {
					for _, p := range l {
						if pair, ok := p.([]any); ok && len(pair) > 0 {
							if n, err := strconv.Atoi(fmt.Sprint(pair[0])); err == nil {
								*out = append(*out, n)
							}
						}
					}
				}
				continue
			}
			linkTargets(e, out)
		}
	case []any:
		for _, e := range x {
			linkTargets(e, out)
		}
	}
}

// inherited: pos -> "CO"|"SO" for nodes that run on one side only: flagged themselves, or reached only through
// flagged nodes (children of a ClientOnly state run only where it runs). A node also reached from a root through unflagged
// nodes, or from both a CO and an SO node, stays unflagged.
func inherited(nodes []*sgraph.Node) map[int]string {
	type info struct {
		pos     int
		co, so  bool
		targets []int
	}
	var all []info
	in := map[int]int{}
	for _, n := range nodes {
		i := info{pos: n.Pos, co: n.ClientOnly, so: n.ServerOnly}
		linkTargets(n.Fields, &i.targets)
		for _, t := range i.targets {
			in[t]++
		}
		all = append(all, i)
	}
	byPos := map[int]info{}
	for _, i := range all {
		byPos[i.pos] = i
	}
	walk := func(starts []int, mark map[int]bool, stopFlagged bool) {
		stack := append([]int(nil), starts...)
		for len(stack) > 0 {
			p := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if mark[p] {
				continue
			}
			i, ok := byPos[p]
			if !ok || (stopFlagged && (i.co || i.so)) {
				continue
			}
			mark[p] = true
			stack = append(stack, i.targets...)
		}
	}
	plain, co, so := map[int]bool{}, map[int]bool{}, map[int]bool{}
	var roots, coStarts, soStarts []int
	for _, i := range all {
		if in[i.pos] == 0 {
			roots = append(roots, i.pos)
		}
		if i.co {
			coStarts = append(coStarts, i.pos)
		} else if i.so {
			soStarts = append(soStarts, i.pos)
		}
	}
	walk(roots, plain, true)
	walk(coStarts, co, false)
	walk(soStarts, so, false)
	out := map[int]string{}
	for _, i := range all {
		switch {
		case i.co:
			out[i.pos] = "CO"
		case i.so:
			out[i.pos] = "SO"
		case plain[i.pos]:
		case co[i.pos] && !so[i.pos]:
			out[i.pos] = "CO"
		case so[i.pos] && !co[i.pos]:
			out[i.pos] = "SO"
		}
	}
	return out
}

// nodeFlags (--node-flags): one "<graph-hex> n<pos> CO|SO" line per ClientOnly/ServerOnly node of any class (agree.py:
// a var only a ClientOnly node writes is an expected one-sided difference).
var nodeFlags bool

// stateFlags prints "<graph-hex> <state> CO|SO|both" for every state node of every graph (agree.py reads it), or with
// nodeFlags the one-sided nodes.

func stateFlags() {
	store, err := gameload.Store()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	idx := store.Indexes()
	sort.Ints(idx)
	for _, gi := range idx {
		g := store.Graph(gi)
		if g == nil {
			continue
		}
		side := inherited(g.Nodes)
		if nodeFlags {
			for _, n := range g.Nodes {
				if f := side[n.Pos]; f != "" {
					fmt.Printf("%X n%d %s\n", gi, n.Pos, f)
				}
			}
			continue
		}
		fl := map[int]string{}
		for _, n := range g.Nodes {
			if f := side[n.Pos]; f != "" && n.State >= 0 { // hash-named state classes (STUStatescriptStateSubScript ..) count too
				fl[n.State] = f
				continue
			}
			if n.State < 0 {
				continue
			}
			f := "both"
			if n.ClientOnly {
				f = "CO"
			} else if n.ServerOnly {
				f = "SO"
			}
			fl[n.State] = f
		}
		states := make([]int, 0, len(fl))
		for st := range fl {
			states = append(states, st)
		}
		sort.Ints(states) // a stable order, so two runs diff cleanly
		for _, st := range states {
			fmt.Printf("%X %d %s\n", gi, st, fl[st])
		}
	}
}

// classModes: "--class-index" prints "<graph-hex> <pos> <state> <class> <CO|SO|->" for every node of every graph;
// "--insts G:P,G:P [--compact]" prints those nodes like the one-graph view, prefixed with the graph.
func classModes(args []string) {
	for _, a := range args {
		if a == "--compact" {
			compact = true
		}
	}
	store, err := gameload.Store()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if args[0] == "--class-index" {
		idx := store.Indexes()
		sort.Ints(idx)
		for _, gi := range idx {
			g := store.Graph(gi)
			if g == nil {
				continue
			}
			for _, n := range g.Nodes {
				fl := "-"
				if n.ClientOnly {
					fl = "CO"
				} else if n.ServerOnly {
					fl = "SO"
				}
				fmt.Printf("%X %d %d %s %s\n", gi, n.Pos, n.State, n.Class, fl)
			}
		}
		return
	}
	if len(args) < 2 {
		return
	}
	for _, gp := range strings.Split(args[1], ",") {
		parts := strings.SplitN(gp, ":", 2)
		if len(parts) != 2 {
			continue
		}
		gv, _ := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(parts[0]), "0x"), 16, 64)
		pos, _ := strconv.Atoi(parts[1])
		g := store.Graph(int(gv & 0xFFFFFFFF))
		if g == nil {
			fmt.Printf("%s no graph\n", parts[0])
			continue
		}
		for _, n := range g.Nodes {
			if n.Pos != pos {
				continue
			}
			var b strings.Builder
			flat(&b, n.Fields, "")
			body := b.String()
			if len(body) > 1500 {
				body = body[:1500] + "...(truncated)"
			}
			fmt.Printf("%X n%d s%d %s |%s\n", gv&0xFFFFFFFF, n.Pos, n.State, n.Class, body)
		}
	}
}

// randomVars prints "<id> <writers>" for every variable id whose every writer (a node field m_out_Var naming it) is a
// STUStatescriptActionSetVar whose m_value is an expression calling random (its source has "random("), over every graph of
// the store: such a variable can never agree between two runs (each side seeds its own random draw).
func randomVars() {
	store, err := gameload.Store()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if names == nil {
		names = expr.NewNames(ids.Default(), roles.Default(), clientconst.Default())
	}
	random, other := map[int]int{}, map[int]bool{}
	var walk func(n *sgraph.Node, v any)
	walk = func(n *sgraph.Node, v any) {
		switch x := v.(type) {
		case data.Object:
			for k, e := range x {
				if k == "m_out_Var" {
					if o, ok := e.(data.Object); ok {
						id := int(data.Int(o["m_identifier"]))
						if id != 0 {
							src := ""
							if val, ok := n.Fields["m_value"].(data.Object); ok {
								src = names.Source(val, 0)
							}
							if n.Class == "STUStatescriptActionSetVar" && strings.Contains(src, "random(") {
								random[id]++
							} else {
								other[id] = true
							}
						}
					}
				}
				walk(n, e)
			}
		case []any:
			for _, e := range x {
				walk(n, e)
			}
		}
	}
	for _, gi := range store.Indexes() {
		g := store.Graph(gi)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			walk(n, n.Fields)
		}
	}
	ids := make([]int, 0, len(random))
	for id := range random {
		if !other[id] {
			ids = append(ids, id)
		}
	}
	sort.Ints(ids)
	for _, id := range ids {
		fmt.Println(id, random[id])
	}
}
