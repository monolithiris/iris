// Command classdump prints the instances of a node class in the parsed graph store (the store the server loads): one line
// per node, "<graph-hex> n<pos> co=<bool> so=<bool> <fields as JSON>" without the plug fields; the JSON is cut at 900
// characters unless CLASSDUMP_FULL is set. A class that is an item box of a graph prints a "container@<pos>" line.
//
//	classdump <class e.g. STUStatescriptStateForceSyncVars or STUStatescriptStateWeaponVolley> [max instances, default 8]
//
// tools/classdump_fields.py and tools/classdump_values.py read its output. Run from the repository root:
// python tools/go.py run ./tools/classdump ARGS. Needs the graph store (see tools/internal/gameload).
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"

	"openwatch/tools/internal/gameload"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: classdump <class> [max]")
		os.Exit(2)
	}
	class := os.Args[1]
	max := 8
	if len(os.Args) > 2 {
		max, _ = strconv.Atoi(os.Args[2])
	}
	store, err := gameload.Store()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	idx := store.Indexes()
	sort.Ints(idx)
	n := 0
	for _, gi := range idx {
		g := store.Graph(gi)
		if g == nil {
			continue
		}
		for pos, c := range g.Containers {
			if c == class {
				fmt.Printf("%04X container@%d (an item box, not a node; no fields here)\n", gi, pos)
				n++
			}
		}
		for _, nd := range g.Nodes {
			if nd.Class != class {
				continue
			}
			f := map[string]any{}
			for k, v := range nd.Fields {
				switch k {
				case "m_beginPlug", "m_onBeginPlug", "m_onEndPlug", "m_subgraphPlug", "m_transitionPlug", "m_stateGroup", "m_inPlug", "m_outPlug":
					continue
				}
				f[k] = v
			}
			b, _ := json.Marshal(f)
			s := string(b)
			if lim := os.Getenv("CLASSDUMP_FULL"); lim == "" && len(s) > 900 {
				s = s[:900] + "..."
			}
			fmt.Printf("%04X n%d co=%v so=%v %s\n", gi, nd.Pos, nd.ClientOnly, nd.ServerOnly, s)
			n++
			if n >= max {
				return
			}
		}
	}
	if n == 0 {
		fmt.Fprintf(os.Stderr, "classdump: 0 instances of %s in the graph store\n", class)
	}
}
