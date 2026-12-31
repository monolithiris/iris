// Command launchers lists the launch sites of statescript graphs in the parsed graph store: every node that names a graph
// (an m_graph anywhere in its fields: sub-scripts, play-script nodes, auras, for-each bodies ...), one line each:
// "<target> <- graph <graph> node <pos> <class> ClientOnly|ServerOnly|both state=<state> via <field path>", then a count.
// With "foreach" first it lists the for-each nodes (STUStatescriptStateForEachValue) instead: their plug targets, list and element variable.
//
//	launchers [foreach] [<graph-index-hex|guid-hex> ...] (no graph: every launch site of the store)
//
// tools/agree.py reads the full output of both modes. Run from the repository root:
// python tools/go.py run ./tools/launchers ARGS. Needs the graph store (see tools/internal/gameload).
package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/tools/internal/gameload"
)

func main() {
	want := map[int]bool{}
	args := os.Args[1:]
	forEach := len(args) > 0 && args[0] == "foreach"
	if forEach {
		args = args[1:]
	}
	for _, a := range args {
		v, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(a), "0x"), 16, 64)
		if err != nil {
			fmt.Fprintln(os.Stderr, "bad graph:", a)
			os.Exit(2)
		}
		want[int(v&0xFFFFFFFF)] = true
	}
	store, err := gameload.Store()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	idx := store.Indexes()
	sort.Ints(idx)
	count := 0
	for _, gi := range idx {
		g := store.Graph(gi)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if forEach {
				if n.Class != "STUStatescriptStateForEachValue" || (len(want) > 0 && !want[gi]) {
					continue
				}
				var targets []string
				for _, l := range graph.LinksOf(data.Obj(n.Fields["m_doByProxyPlug"])) {
					if t := g.Node(l.Pos); t != nil {
						targets = append(targets, fmt.Sprintf("%d:%s co=%v", t.Pos, t.Class, t.ClientOnly))
					}
				}
				fmt.Printf("foreach graph %04X node %d co=%v so=%v state=%d plug-> %v list=%v var=%v\n", gi, n.Pos, n.ClientOnly, n.ServerOnly, n.State, targets, n.Fields["m_array"], n.Fields["m_out_Value"])
				count++
				continue
			}
			walk(n.Fields, "", func(path string, guid uint64) {
				target := int(guid & 0xFFFFFFFF)
				if len(want) > 0 && !want[target] {
					return
				}
				flags := ""
				if n.ClientOnly {
					flags += " ClientOnly"
				}
				if n.ServerOnly {
					flags += " ServerOnly"
				}
				if flags == "" {
					flags = " both"
				}
				fmt.Printf("%04X <- graph %04X node %d %s%s state=%d via %s\n", target, gi, n.Pos, n.Class, flags, n.State, path)
				count++
			})
		}
	}
	fmt.Printf("%d launch sites\n", count)
}

// walk calls f for every m_graph value under v.
func walk(v any, path string, f func(string, uint64)) {
	switch x := v.(type) {
	case data.Object:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if k == "m_graph" {
				if guid := data.GUID(x[k]); guid != 0 {
					f(path+".m_graph", guid)
				}
				continue
			}
			walk(x[k], path+"."+k, f)
		}
	case []any:
		for i, e := range x {
			walk(e, fmt.Sprintf("%s[%d]", path, i), f)
		}
	}
}
