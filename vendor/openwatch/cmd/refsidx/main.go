// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Command refsidx builds a "who references this GUID" index over the whole install: every asset is scanned for raw
// 8-byte values equal to the GUID of a statescript graph (01B) or an entity definition (003), and each hit is written
// as one "target,source" line (both as 16-digit hex GUIDs) to <out>/refs.csv. With -unheld it then classifies the 01B
// graphs that graphmap's held set (the store gamedata.Load builds) does not hold, by the types of the assets that name
// them, into -unheld's CSV.
//
//	go run ./cmd/refsidx [-install INSTALL] -out DIR [-unheld CSV]
//
// -install defaults to OW174_INSTALL; tools/refs.py --build runs it with the tools' cache folder as -out.
package main

import (
	"bufio"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"openwatch/internal/casc"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
	"openwatch/internal/paths"
)

// skipped are the bulk payload types (textures, sounds, models, animations) that hold no record references.
// Bundles (09C) are not scanned either: the assets they hold are, one by one.
var skipped = map[uint16]bool{0x004: true, 0x04D: true, 0x03F: true, 0x043: true, 0x0BB: true, 0x00C: true, 0x006: true, 0x0B2: true}

func main() {
	install := flag.String("install", os.Getenv("OW174_INSTALL"), "install root (the folder that holds _retail_; default OW174_INSTALL)")
	out := flag.String("out", "", "index folder (required)")
	unheld := flag.String("unheld", "", "classification CSV of the graphs the held set lacks")
	rebuild := flag.Bool("rebuild", false, "rebuild the index even when refs.csv exists")
	flag.Parse()
	if *install == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "refsidx: -out is required, and -install or OW174_INSTALL")
		flag.Usage()
		os.Exit(2)
	}
	idx := filepath.Join(*out, "refs.csv")
	if _, err := os.Stat(idx); err != nil || *rebuild {
		if err := build(*install, *out); err != nil {
			panic(err)
		}
	}
	if *unheld != "" {
		if err := classify(*install, idx, *unheld); err != nil {
			panic(err)
		}
	}
}

func build(install, out string) error {
	start := time.Now()
	src, err := gamedata.OpenSource(install)
	if err != nil {
		return err
	}
	all := src.All()
	targets := map[uint64]bool{}
	prefixes := map[uint16]bool{}
	for _, g := range all {
		if t := casc.AssetType(g); t == 0x01B || t == 0x003 {
			targets[g] = true
			prefixes[uint16(g>>48)] = true
		}
	}
	var pre [65536]bool
	for p := range prefixes {
		pre[p] = true
	}
	// each worker reads through a Source of its own: a Source holds one lock around every read
	const workers = 8
	srcs := []*gamedata.Source{src}
	for len(srcs) < workers {
		s, err := gamedata.OpenSource(install)
		if err != nil {
			return err
		}
		srcs = append(srcs, s)
	}
	fmt.Fprintf(os.Stderr, "opened %d sources in %s\n", workers, time.Since(start).Round(time.Second))
	// kind: stu = a decoded STU reference, a8 = raw u64 at an 8-byte aligned offset, raw = unaligned raw u64 only
	// (unaligned raw hits in multi-MB blobs such as map nav chunks 0DD00012 are coincidences).
	type hit struct {
		target, source uint64
		kind           string
	}
	jobs := make(chan uint64, 256)
	results := make(chan []hit, 256)
	var scanned, bytes, failed int64
	var mu sync.Mutex
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		src := srcs[w]
		reg, err := schema.Builtin()
		if err != nil {
			return err
		}
		m := graphmap.NewMapper(reg)
		go func() {
			defer wg.Done()
			for g := range jobs {
				raw, err := src.Open(g)
				mu.Lock()
				if err != nil {
					failed++
					mu.Unlock()
					continue
				}
				scanned++
				bytes += int64(len(raw))
				if scanned%50000 == 0 {
					fmt.Fprintf(os.Stderr, "%d assets %d MB %s\n", scanned, bytes>>20, time.Since(start).Round(time.Second))
				}
				mu.Unlock()
				rank := map[string]int{"raw": 1, "a8": 2, "stu": 3}
				best := map[uint64]string{}
				note := func(v uint64, k string) {
					if v != g && targets[v] && rank[k] > rank[best[v]] {
						best[v] = k
					}
				}
				for i := 0; i+8 <= len(raw); i++ {
					if !pre[binary.LittleEndian.Uint16(raw[i+6:])] {
						continue
					}
					k := "raw"
					if i%8 == 0 {
						k = "a8"
					}
					note(binary.LittleEndian.Uint64(raw[i:]), k)
				}
				// a structured asset's references are mangled in its bytes: decode it and read them
				if doc, err := stu.Decode(raw, reg); err == nil {
					for _, v := range m.AllRefs(doc) {
						note(v, "stu")
					}
				}
				var hs []hit
				for v, k := range best {
					hs = append(hs, hit{v, g, k})
				}
				results <- hs
			}
		}()
	}
	go func() {
		fmt.Fprintf(os.Stderr, "to scan: %d of %d\n", func() (n int) {
			for _, g := range all {
				if !skipped[casc.AssetType(g)] {
					n++
				}
			}
			return
		}(), len(all))
		for _, g := range all {
			if !skipped[casc.AssetType(g)] && casc.AssetType(g) != 0x09C {
				jobs <- g
			}
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()
	var lines []string
	for hs := range results {
		for _, h := range hs {
			lines = append(lines, fmt.Sprintf("%016X,%016X,%s", h.target, h.source, h.kind))
		}
	}
	sort.Strings(lines)
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "refs.csv"), []byte("target,source,kind\n"+strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	var skip []string
	for t := range skipped {
		skip = append(skip, fmt.Sprintf("%03X", t))
	}
	sort.Strings(skip)
	meta := fmt.Sprintf("built %s in %s\nassets %d scanned %d unreadable %d bytes %d\ntargets (01B+003) %d, refs %d\nskipped types %s\nscan: every byte offset, raw little-endian u64 equal to a target GUID, plus every asset reference of a decodable STU asset (graphmap AllRefs); self and bundles (09C) excluded; kind = stu|a8 (aligned raw)|raw (unaligned raw only)\n",
		time.Now().Format(time.RFC3339), time.Since(start).Round(time.Second), len(all), scanned, failed, bytes, len(targets), len(lines), strings.Join(skip, " "))
	fmt.Print(meta)
	return os.WriteFile(filepath.Join(out, "meta.txt"), []byte(meta), 0o644)
}

func classify(install, idx, outCSV string) error {
	dir, err := paths.FindData()
	if err != nil {
		return err
	}
	store, err := gamedata.Load(os.Getenv("OW_CLIENT_EXE"), os.Getenv("OPENWATCH_CACHE"), dir)
	if err != nil {
		return err
	}
	held := map[uint64]bool{}
	for _, i := range store.Indexes() {
		held[casc.AssetGUID(0x01B, uint64(i))] = true
	}
	src, err := gamedata.OpenSource(install)
	if err != nil {
		return err
	}
	by := map[uint64][]uint64{} // target -> sources
	f, err := os.Open(idx)
	if err != nil {
		return err
	}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		a, b, ok := strings.Cut(sc.Text(), ",")
		b, kind, _ := strings.Cut(b, ",")
		if kind == "raw" { // unaligned raw u64 only: coincidence, not a reference
			continue
		}
		t, e1 := strconv.ParseUint(a, 16, 64)
		s, e2 := strconv.ParseUint(b, 16, 64)
		if ok && e1 == nil && e2 == nil {
			by[t] = append(by[t], s)
		}
	}
	f.Close()
	typ := func(g uint64) string { return fmt.Sprintf("%03X", casc.AssetType(g)) }
	var rows []string
	count := map[string]int{}
	for _, g := range src.OfType(0x580) {
		if held[g] {
			continue
		}
		direct := map[string]int{}
		for _, s := range by[g] {
			direct[typ(s)]++
		}
		// walk up through the graphs (and entity definitions) that name it to the first other asset types
		roots := map[string][]uint64{}
		heldAnc := false
		seen := map[uint64]bool{g: true}
		queue := []uint64{g}
		for len(queue) > 0 {
			c := queue[0]
			queue = queue[1:]
			for _, s := range by[c] {
				if seen[s] {
					continue
				}
				seen[s] = true
				switch casc.AssetType(s) {
				case 0x01B:
					if held[s] {
						heldAnc = true
					}
					queue = append(queue, s)
				case 0x003:
					roots["003"] = append(roots["003"], s)
					queue = append(queue, s)
				default:
					roots[typ(s)] = append(roots[typ(s)], s)
				}
			}
		}
		var rk []string
		for k, v := range roots {
			rk = append(rk, fmt.Sprintf("%s:%d", k, len(v)))
		}
		sort.Strings(rk)
		var dk []string
		for k, v := range direct {
			dk = append(dk, fmt.Sprintf("%s:%d", k, v))
		}
		sort.Strings(dk)
		class := "none"
		if len(by[g]) > 0 {
			class = strings.Join(rk, " ")
			if class == "" {
				class = "01B-only"
			}
		}
		var ex []string
		for _, k := range []string{"075", "0C5", "053", "09F", "003"} {
			if v := roots[k]; len(v) > 0 {
				ex = append(ex, fmt.Sprintf("%016X", v[0]))
			}
		}
		for k, v := range roots {
			if len(ex) < 3 && !strings.Contains("075 0C5 053 09F 003", k) {
				ex = append(ex, fmt.Sprintf("%016X", v[0]))
			}
		}
		count[firstKey(rk, len(by[g]))]++
		rows = append(rows, fmt.Sprintf("%016X,%04X,%d,%s,%s,%v,%s", g, g&0xFFFFFFFFFFFF, len(by[g]), strings.Join(dk, " "), class, heldAnc, strings.Join(ex, " ")))
	}
	sort.Strings(rows)
	if err := os.WriteFile(outCSV, []byte("graph,index,direct_refs,direct_types,root_types,held_graph_ancestor,examples\n"+strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Println("held", len(held), "unheld", len(rows))
	var ck []string
	for k := range count {
		ck = append(ck, k)
	}
	sort.Slice(ck, func(i, j int) bool { return count[ck[i]] > count[ck[j]] })
	for _, k := range ck {
		fmt.Printf("  %-30s %d\n", k, count[k])
	}
	return nil
}

// firstKey is the summary bucket of a graph: its root types, or "none" when nothing names it.
func firstKey(rk []string, direct int) string {
	if direct == 0 {
		return "none"
	}
	var t []string
	for _, r := range rk {
		k, _, _ := strings.Cut(r, ":")
		t = append(t, k)
	}
	if len(t) == 0 {
		return "01B-only"
	}
	return strings.Join(t, "+")
}
