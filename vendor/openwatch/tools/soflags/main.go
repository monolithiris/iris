// Command soflags counts, per node class of the parsed graph store, the instances and how many carry the ClientOnly flag,
// the ServerOnly flag, or neither (both sides run them), with the field keys the instances carry. CSV on standard output:
// class,instances,client_only,server_only,both,fields ("key:count" separated by spaces).
//
//	soflags > soflags.csv
//
// Run from the repository root: python tools/go.py run ./tools/soflags. Needs the graph store (see tools/internal/gameload).
package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"openwatch/tools/internal/gameload"
)

type agg struct {
	n, co, so, both int
	fields          map[string]int
}

func main() {
	store, err := gameload.Store()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	m := map[string]*agg{}
	for _, gi := range store.Indexes() {
		g := store.Graph(gi)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			a := m[n.Class]
			if a == nil {
				a = &agg{fields: map[string]int{}}
				m[n.Class] = a
			}
			a.n++
			switch {
			case n.ClientOnly && n.ServerOnly:
				a.co++
				a.so++
			case n.ClientOnly:
				a.co++
			case n.ServerOnly:
				a.so++
			default:
				a.both++
			}
			for k := range n.Fields {
				a.fields[k]++
			}
		}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Println("class,instances,client_only,server_only,both,fields")
	for _, k := range keys {
		a := m[k]
		fs := make([]string, 0, len(a.fields))
		for f, c := range a.fields {
			fs = append(fs, fmt.Sprintf("%s:%d", f, c))
		}
		sort.Strings(fs)
		fmt.Printf("%s,%d,%d,%d,%d,\"%s\"\n", k, a.n, a.co, a.so, a.both, strings.Join(fs, " "))
	}
}
