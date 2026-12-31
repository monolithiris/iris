// Command msgsend lists every node of every graph of the parsed graph store that names a game message (a 024 GUID), as
// tab-separated rows "msg role graph node state class flag path types": role recv for a node that waits on it
// (STUStatescriptStateGameMessageEntry), send for any other node naming it; flag CO, SO or -; types are the top-level STU
// types of the node's fields (the target class of a send). tools/msgsend.py joins it with the server code.
//
//	msgsend [<024 id hex>|all]
//
// Run from the repository root: python tools/go.py run ./tools/msgsend ARGS. Needs the graph store (see tools/internal/gameload).
package main

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/tools/internal/gameload"
)

var guidRe = regexp.MustCompile(`^0x0240[0-9A-Fa-f]{12}$`)

type hit struct{ path, val string }

func walk(v any, path string, hits *[]hit, types *[]string, depth int) {
	switch x := v.(type) {
	case data.Object:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			p := path + "." + strings.TrimPrefix(k, "m_")
			if k == "$" && depth == 1 {
				*types = append(*types, strings.TrimPrefix(path, ".")+"="+fmt.Sprint(x[k]))
			}
			walk(x[k], p, hits, types, depth+1)
		}
	case []any:
		for i, e := range x {
			walk(e, fmt.Sprintf("%s[%d]", path, i), hits, types, depth)
		}
	default:
		s := fmt.Sprint(x)
		if guidRe.MatchString(s) {
			*hits = append(*hits, hit{path, strings.ToUpper(s[2:])})
			return
		}
		if u, ok := x.(uint64); ok && u>>48 == 0x0240 {
			*hits = append(*hits, hit{path, fmt.Sprintf("%016X", u)})
		}
	}
}

func main() {
	want := ""
	if len(os.Args) > 1 && os.Args[1] != "all" {
		v, _ := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(os.Args[1]), "0x"), 16, 64)
		want = fmt.Sprintf("%016X", guidname.TypeMessage|(v&0xFFFFFFFFFFFF))
	}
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
		for _, n := range g.Nodes {
			var hits []hit
			var types []string
			walk(n.Fields, "", &hits, &types, 0)
			fl := "-"
			if n.ClientOnly {
				fl = "CO"
			} else if n.ServerOnly {
				fl = "SO"
			}
			role := "send"
			if strings.Contains(n.Class, "GameMessageEntry") {
				role = "recv"
			}
			for _, h := range hits {
				if want != "" && h.val != want {
					continue
				}
				fmt.Printf("%s\t%s\t%X\t%d\t%d\t%s\t%s\t%s\t%s\n", h.val, role, gi, n.Pos, n.State, n.Class, fl, h.path, strings.Join(types, ";"))
			}
		}
	}
}
