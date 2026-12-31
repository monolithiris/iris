// Command mapent maps statescript graphs (01B assets, GUID 058...) straight from the install with the graph mapper, so it
// works for graphs the graph store does not hold: per graph one summary line (node count, ClientOnly / ServerOnly / shared
// counts, the record's keys) and the node classes with their CO/SO/shared counts; -v adds one line per node (position,
// state, flag, class).
//
//	mapent [-v] <graph-index-hex>...
//
// Run from the repository root: python tools/go.py run ./tools/mapent ARGS. Needs an install (OW174_INSTALL or
// OW_CLIENT_EXE).
package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
	"openwatch/tools/internal/gameload"
)

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case int:
		return x != 0
	case float64:
		return x != 0
	case int64:
		return x != 0
	case nil:
		return false
	}
	t := fmt.Sprint(v)
	return t != "" && t != "0" && t != "false"
}

func main() {
	src, err := gameload.Source()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	reg, err := schema.Builtin()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	m := graphmap.NewMapper(reg)
	verbose := false
	for _, a := range os.Args[1:] {
		if a == "-v" {
			verbose = true
			continue
		}
		idx, _ := strconv.ParseUint(a, 16, 32)
		raw, err := src.Open(guidname.TypeGraph | idx)
		if err != nil {
			fmt.Println(a, err)
			continue
		}
		doc, err := stu.Decode(raw, reg)
		if err != nil {
			fmt.Println(a, err)
			continue
		}
		rec, _, err := m.Graph(int(idx), doc)
		if err != nil {
			fmt.Println(a, err)
			continue
		}
		nodes, _ := rec["nodes"].([]any)
		co, so, both := 0, 0, 0
		classes := map[string][3]int{}
		var lines []string
		for i, n := range nodes {
			o, _ := n.(graphmap.Object)
			if o == nil {
				if mo, ok := n.(map[string]any); ok {
					o = graphmap.Object(mo)
				}
			}
			if o == nil {
				continue
			}
			c, s := truthy(o["client_only"]), truthy(o["server_only"])
			cls, _ := o["class"].(string)
			if cls == "" {
				cls, _ = o["$"].(string)
			}
			k := classes[cls]
			switch {
			case c:
				co++
				k[0]++
			case s:
				so++
				k[1]++
			default:
				both++
				k[2]++
			}
			classes[cls] = k
			flag := "  "
			if c {
				flag = "CO"
			} else if s {
				flag = "SO"
			}
			lines = append(lines, fmt.Sprintf("  n%d s%v %s %s", i, o["state"], flag, cls))
		}
		fmt.Printf("== graph %s nodes=%d CO=%d SO=%d shared=%d keys=%v\n", a, len(nodes), co, so, both, keys(rec))
		var cs []string
		for c, k := range classes {
			cs = append(cs, fmt.Sprintf("%s co%d/so%d/sh%d", c, k[0], k[1], k[2]))
		}
		sort.Strings(cs)
		fmt.Println("  classes:", strings.Join(cs, "; "))
		if verbose {
			fmt.Println(strings.Join(lines, "\n"))
		}
	}
}

func keys(o graphmap.Object) []string {
	var out []string
	for k := range o {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
