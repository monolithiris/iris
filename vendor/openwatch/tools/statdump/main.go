// Command statdump prints a stat asset (STUStat, GUID type 0x086, file type 0x062): m_updateType and m_timeFrame first, then
// every field of its root object, flattened (path=value; fields with no known name are m_HASH). --list prints one line per
// stat of the install: update type, time frame, primary event, derived stat.
//
//	statdump <guid-hex e.g. 0x086000000000031D> | --list
//
// Run from the repository root: python tools/go.py run ./tools/statdump ARGS. Needs an install (OW174_INSTALL or
// OW_CLIENT_EXE).
package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
	"openwatch/tools/internal/gameload"
)

func flat(b *[]string, v any, path string) {
	switch x := v.(type) {
	case map[string]any:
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
		*b = append(*b, fmt.Sprintf("%s=%v", path, x))
	}
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: statdump <guid-hex> | --list")
		os.Exit(2)
	}
	src, err := gameload.Source()
	if err == nil {
		var reg *schema.Registry
		reg, err = schema.Builtin()
		if err == nil {
			err = run(src, reg, os.Args[1])
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func load(src *gamedata.Source, reg *schema.Registry, g uint64) (map[string]any, error) {
	raw, err := src.Open(g)
	if err != nil {
		return nil, err
	}
	doc, err := stu.Decode(raw, reg)
	if err != nil {
		return nil, err
	}
	m, _ := graphmap.NewMapper(reg).Dump(doc).(map[string]any)
	return m, nil
}

func run(src *gamedata.Source, reg *schema.Registry, arg string) error {
	if arg == "--list" {
		for _, g := range src.OfType(graphmap.TypeStat) {
			m, err := load(src, reg, g)
			if err != nil {
				fmt.Printf("0x%016X error %v\n", g, err)
				continue
			}
			fmt.Printf("0x%016X update=%v frame=%v event=%v derived=%v\n", g, m["m_updateType"], m["m_timeframe"], m["m_primaryEvent"], m["m_derivedStat"])
		}
		return nil
	}
	g, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(arg), "0x"), 16, 64)
	if err != nil {
		return err
	}
	m, err := load(src, reg, g)
	if err != nil {
		return err
	}
	fmt.Printf("0x%016X STUStat: m_updateType=%v m_timeFrame=%v\n", g, m["m_updateType"], m["m_timeframe"])
	var lines []string
	flat(&lines, m, "")
	for _, l := range lines {
		fmt.Println(" ", l)
	}
	return nil
}
