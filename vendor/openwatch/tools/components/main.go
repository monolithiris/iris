// Command components lists the component map of every entity definition (003 asset) of the install: one line per
// entity, its GUID then "<component key>:<component class hash>" for each entry, with the class name in brackets when
// the schema knows one.
//
//	components [<entity guid-hex or index-hex> ...] (no argument: every entity definition)
//
// Run from the repository root: python tools/go.py run ./tools/components ARGS. Needs an install (OW174_INSTALL or
// OW_CLIENT_EXE).
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"openwatch/internal/casc"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/schema"
	"openwatch/tools/internal/gameload"
)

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
	want := map[uint64]bool{}
	for _, a := range os.Args[1:] {
		g, _ := strconv.ParseUint(a, 16, 64)
		want[g&0xFFFFFFFF] = true
	}
	for _, g := range src.All() {
		if casc.AssetType(g) != 3 || (len(want) > 0 && !want[g&0xFFFFFFFF]) {
			continue
		}
		raw, err := src.Open(g)
		if err != nil {
			continue
		}
		doc, err := stu.Decode(raw, reg)
		if err != nil || len(doc.Instances) == 0 {
			continue
		}
		root := doc.Instances[0]
		line := fmt.Sprintf("%016X", g)
		for _, v := range root.Fields {
			hm, ok := v.(stu.HashMap)
			if !ok {
				continue
			}
			for _, e := range hm {
				h := uint32(0)
				n := ""
				if e.Value != nil {
					h = e.Value.Hash
					if e.Value.Class != nil {
						n = e.Value.Class.Name
					}
				}
				name := ""
				if n != "" && !strings.HasPrefix(n, "STU_") { // a hash-only class is named STU_<hash>: nothing to add
					name = "(" + n + ")"
				}
				line += fmt.Sprintf(" %08X:%08X%s", e.Key, h, name)
			}
		}
		fmt.Println(line)
	}
}
