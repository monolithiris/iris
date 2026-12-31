// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stockcheck

// Runs Refs (asset + entity rules incl. statescript vars and message fields) over golden.sh recordings (raw/<game>.tsv). GR1_GOLDEN=dir1,dir2 (raw dirs).

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/game/gamedata"
)

var (
	compPath = regexp.MustCompile(`^(?:Create\.Components|Update)\[(\d+)\]\[(\d+)\]$`)
	varPath  = regexp.MustCompile(`^v\d\.([0-9A-F]+)`)
	hashIdx  = regexp.MustCompile(`\[#\d+\]`)
)

func TestGoldenRefsScan(t *testing.T) {
	dirs := os.Getenv("GR1_GOLDEN")
	if dirs == "" {
		t.Skip("GR1_GOLDEN unset")
	}
	src, err := gamedata.OpenSource(os.Getenv("OW174_INSTALL"))
	if err != nil {
		t.Fatal(err)
	}
	files := FileTypes(src.All())
	for _, dir := range strings.Split(dirs, ",") {
		tsvs, _ := filepath.Glob(filepath.Join(dir, "*.tsv"))
		for _, file := range tsvs {
			r := NewRefs(src.Has)
			r.Files = files
			r.Context = Match // golden scenes are matches
			type line struct {
				tick int
				f    []string
			}
			var lines []line
			fh, err := os.Open(file)
			if err != nil {
				t.Fatal(err)
			}
			sc := bufio.NewScanner(fh)
			sc.Buffer(make([]byte, 1<<20), 1<<24)
			for sc.Scan() {
				f := strings.Split(sc.Text(), "\t")
				if len(f) < 3 {
					continue
				}
				for len(f) < 6 {
					f = append(f, "")
				}
				tick, _ := strconv.Atoi(f[0])
				lines = append(lines, line{tick, f})
			}
			fh.Close()
			sort.SliceStable(lines, func(i, j int) bool { return lines[i].tick < lines[j].tick })
			for i := 0; i < len(lines); {
				j := i
				for j < len(lines) && lines[j].tick == lines[i].tick {
					j++
				}
				group := lines[i:j]
				for _, l := range group {
					if l.f[1] == "NEW" {
						id, _ := strconv.ParseUint(l.f[2], 16, 32)
						r.Created(uint32(id))
					}
				}
				for _, l := range group {
					f := l.f
					where := "tick " + f[0] + " " + f[1] + " " + f[2] + " " + f[3]
					n, nerr := strconv.ParseUint(f[5], 10, 64)
					switch f[1] {
					case "CREATE", "UPD":
						m := compPath.FindStringSubmatch(f[3])
						if m == nil {
							continue
						}
						index, _ := strconv.Atoi(m[1])
						number, _ := strconv.Atoi(m[2])
						if f[4] == "float32" {
							if x, ferr := strconv.ParseFloat(f[5], 32); ferr == nil {
								r.Components(where, map[int]map[int]any{index: {number: float32(x)}})
							}
							continue
						}
						if nerr != nil {
							continue
						}
						r.Components(where, map[int]map[int]any{index: {number: n}})
					case "VAR":
						m := varPath.FindStringSubmatch(f[3])
						if m == nil || nerr != nil {
							continue
						}
						switch {
						case strings.HasSuffix(f[3], ".GUID"):
							r.Asset("var "+m[1]+" (asset)", where, n)
						case strings.HasSuffix(f[3], ".ID") && f[4] == "uint32":
							r.Entity("var "+m[1]+" (entity)", where, uint32(n))
						case f[4] == "uint64" && IsGUID(n):
							r.Asset("var "+m[1]+" (u64)", where, n)
						}
					case "MSG":
						if nerr == nil && f[4] == "uint64" && IsGUID(n) {
							r.Asset("message "+hashIdx.ReplaceAllString(f[3], "[]")+" (u64)", where, n)
						}
					}
				}
				for _, l := range group {
					if l.f[1] == "DESTROY" {
						id, _ := strconv.ParseUint(l.f[2], 16, 32)
						r.Destroyed(uint32(id))
					}
				}
				i = j
			}
			t.Logf("== %s\n%s", file, r.Summary())
			for i, v := range r.HeroOnly {
				if i == 5 {
					t.Logf("   hero-only: %d in all", len(r.HeroOnly))
					break
				}
				t.Logf("   hero-only %v", v)
			}
		}
	}
}
