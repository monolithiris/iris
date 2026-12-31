// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Command wscov measures how much of a corpus of Workshop text exports the executor runs: for each file it runs ParseText,
// Bind and Compile (workshop.Compile) and counts the scripts that bind fully, the rules bound, and every missing construct
// (event, action, value, flow, parse error), weighted by the number of scripts that need it (docs/WORKSHOP.md 3i).
//
// usage: wscov [-names] [-top N] <dir or files...> (OW_CLIENT_EXE: the install; OPENWATCH_CACHE: the made graph data)
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/casc"
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/ids"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/workshop"
	"openwatch/internal/paths"
)

func main() {
	listNames := flag.Bool("names", false, "print the catalogue's names (events, actions, values) and exit")
	top := flag.Int("top", 60, "missing constructs to list")
	perFile := flag.Bool("files", false, "print one line per file")
	why := flag.String("why", "", "print the rules whose reason holds this text")
	flag.Parse()
	exe := os.Getenv("OW_CLIENT_EXE")
	root, err := casc.GameRoot(exe)
	must(err)
	src, err := gamedata.OpenSource(root)
	must(err)
	dir, err := paths.FindData()
	must(err)
	store, err := gamedata.Load(exe, os.Getenv("OPENWATCH_CACHE"), dir)
	must(err)
	cat, err := workshop.LoadCatalogue(store)
	must(err)
	names, err := cat.LoadNames(src)
	must(err)
	if *listNames {
		printNames(cat, names)
		for n := range names.Members {
			fmt.Println("member", n)
		}
		for n := range workshop.HeroNames(store) {
			fmt.Println("hero", n)
		}
		return
	}
	var files []string
	for _, a := range flag.Args() {
		if st, err := os.Stat(a); err == nil && st.IsDir() {
			m, _ := filepath.Glob(filepath.Join(a, "*.txt"))
			files = append(files, m...)
		} else {
			files = append(files, a)
		}
	}
	vn := expr.NewNames(ids.Default(), roles.Default(), clientconst.Default())
	need := map[string]int{} // construct -> scripts that need it
	full, parsed, rules, bound := 0, 0, 0, 0
	for _, f := range files {
		raw, err := os.ReadFile(f)
		must(err)
		s, err := names.ParseText(string(raw))
		if err != nil {
			need["parse: "+shorten(err.Error())]++
			if *perFile {
				fmt.Printf("%-12s PARSE %v\n", filepath.Base(f), err)
			}
			continue
		}
		parsed++
		_, cov, err := workshop.Compile(cat, store, names, vn, s)
		if cov == nil {
			need["compile: "+shorten(err.Error())]++
			continue
		}
		enabled := len(cov.Bound) + len(cov.NotBound)
		rules += enabled
		bound += len(cov.Bound)
		if err == nil && len(cov.NotBound) == 0 {
			full++
		}
		if err != nil {
			need["compile: "+shorten(err.Error())]++
		}
		for k := range cov.Missing {
			need[k]++
		}
		for r, reason := range cov.NotBound {
			if *why != "" && strings.Contains(reason, *why) {
				fmt.Println(filepath.Base(f), strconv.Quote(r), reason)
			}
		}
		if *perFile {
			fmt.Printf("%-12s rules %d/%d\n", filepath.Base(f), len(cov.Bound), enabled)
		}
	}
	fmt.Printf("scripts %d, parsed %d, bind+compile fully %d; rules bound %d/%d (%.1f%%)\n", len(files), parsed, full, bound, rules,
		100*float64(bound)/float64(max(rules, 1)))
	type kv struct {
		k string
		n int
	}
	var list []kv
	for k, n := range need {
		list = append(list, kv{k, n})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].n > list[j].n || list[i].n == list[j].n && list[i].k < list[j].k })
	for i, e := range list {
		if i >= *top {
			fmt.Printf("... %d more\n", len(list)-i)
			break
		}
		fmt.Printf("%4d  %s\n", e.n, e.k)
	}
}

func shorten(s string) string {
	if len(s) > 100 {
		return s[:100]
	}
	return s
}

func printNames(cat *workshop.Catalogue, n *workshop.Names) {
	byIndex := func(m map[string]int) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		sort.Slice(out, func(i, j int) bool { return m[out[i]] < m[out[j]] })
		return out
	}
	for _, e := range byIndex(n.Events) {
		fmt.Printf("event %d %s\n", n.Events[e], e)
	}
	for _, a := range byIndex(n.Actions) {
		act := cat.Actions[n.Actions[a]]
		fmt.Printf("action %d %s graph %04X params %d\n", act.Index, a, act.Graph, len(act.Params))
	}
	for _, v := range byIndex(n.Values) {
		val := cat.Values[n.Values[v]]
		var ps []string
		for _, p := range val.Params {
			ps = append(ps, fmt.Sprintf("%s:%X", p.Class, p.Type))
		}
		fmt.Printf("value %d %s (%s)\n", val.Index, v, strings.Join(ps, " "))
	}
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "wscov:", err)
		os.Exit(1)
	}
}
