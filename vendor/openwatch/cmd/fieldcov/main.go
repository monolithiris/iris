// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Command fieldcov lists, per STU class and field, how many data instances a hero reaches hold a non-default value
// (field-level data presence). It walks from each hero's body entity over references to entity definitions (003),
// statescript graphs (058) and statuses (04A), decodes every asset it reaches and counts every field of every instance,
// hash-map values (entity component maps) included. Reads by the server are joined later by tools/fieldcov.py, which
// also writes the roots file from data/game_heroes_174.json.
//
// Columns: class, field (name|m_HASH@offset), present (instances with a non-zero value), total, heroes, example, nondefault
// (instances whose value differs from the schema default, constant config vars unwrapped), distinct (distinct non-default
// values, "+" at the cap), values (the most common of them).
//
// usage: fieldcov <roots.tsv: hero<TAB>guidhex per line> <out.tsv> (OW_INSTALL or OW174_INSTALL names the install)
package main

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/casc"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
)

var walkTypes = map[uint64]bool{0x003: true, 0x01B: true, 0x053: true, 0x075: true}

type key struct{ class, field string }

type stat struct {
	present, total int
	nondefault     int
	heroes         map[string]bool
	example        string
	values         map[string]int // distinct non-default values (capped)
}

func main() {
	install := os.Getenv("OW_INSTALL")
	if install == "" {
		install = os.Getenv("OW174_INSTALL")
	}
	if install == "" || len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: fieldcov <roots.tsv> <out.tsv>, with OW_INSTALL (or OW174_INSTALL) naming the install")
		os.Exit(2)
	}
	src, err := gamedata.OpenSource(install)
	must(err)
	reg, err := schema.Builtin()
	must(err)
	regG = reg
	m := graphmap.NewMapper(reg)
	roots := readRoots(os.Args[1])
	stats := map[key]*stat{}
	docs := map[uint64]*stu.Doc{}
	decode := func(g uint64) *stu.Doc {
		if d, ok := docs[g]; ok {
			return d
		}
		var d *stu.Doc
		if raw, err := src.Open(g); err == nil {
			d, _ = stu.Decode(raw, reg)
		}
		docs[g] = d
		return d
	}
	rootSet := map[uint64]string{}
	for _, r := range roots {
		rootSet[r.guid] = r.hero
	}
	for _, r := range roots {
		seen := map[uint64]bool{}
		// another hero's body or hero asset is a wall: Echo's copy, hero lists and the like must not give every hero
		// every other hero's data.
		for g, h := range rootSet {
			if h != r.hero {
				seen[g] = true
			}
		}
		queue := []uint64{r.guid}
		for len(queue) > 0 {
			g := queue[0]
			queue = queue[1:]
			if seen[g] {
				continue
			}
			seen[g] = true
			d := decode(g)
			if d == nil {
				continue
			}
			for _, inst := range d.Instances {
				walk(reg, inst, stats, r.hero, fmt.Sprintf("%03X:%X", casc.AssetType(g), g&0xFFFFFFFF))
			}
			for _, ref := range m.AllRefs(d) {
				if walkTypes[uint64(casc.AssetType(ref))] && !seen[ref] {
					queue = append(queue, ref)
				}
			}
		}
	}
	f, err := os.Create(os.Args[2])
	must(err)
	w := bufio.NewWriter(f)
	keys := make([]key, 0, len(stats))
	for k := range stats {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].class != keys[j].class {
			return keys[i].class < keys[j].class
		}
		return keys[i].field < keys[j].field
	})
	fmt.Fprintln(w, "class\tfield\tpresent\ttotal\theroes\texample\tnondefault\tdistinct\tvalues")
	for _, k := range keys {
		s := stats[k]
		hs := make([]string, 0, len(s.heroes))
		for h := range s.heroes {
			hs = append(hs, h)
		}
		sort.Strings(hs)
		vs := make([]string, 0, len(s.values))
		for v := range s.values {
			vs = append(vs, v)
		}
		sort.Slice(vs, func(i, j int) bool {
			return s.values[vs[i]] > s.values[vs[j]] || s.values[vs[i]] == s.values[vs[j]] && vs[i] < vs[j]
		})
		if len(vs) > 6 {
			vs = vs[:6]
		}
		dist := strconv.Itoa(len(s.values))
		if len(s.values) >= maxDistinct {
			dist += "+"
		}
		fmt.Fprintf(w, "%s\t%s\t%d\t%d\t%s\t%s\t%d\t%s\t%s\n", k.class, k.field, s.present, s.total, strings.Join(hs, ";"), s.example, s.nondefault, dist, strings.Join(vs, " "))
	}
	must(w.Flush())
	must(f.Close())
}

// walk counts the fields of one instance and recurses into inline instances, arrays and hash-map values.
func walk(reg *schema.Registry, inst *stu.Instance, stats map[key]*stat, hero, asset string) {
	if inst == nil {
		return
	}
	cls := fmt.Sprintf("STU_%08X", inst.Hash)
	if inst.Class != nil && inst.Class.Name != "" {
		cls = inst.Class.Name
	}
	for h, v := range inst.Fields {
		name := fmt.Sprintf("m_%08X", h)
		if inst.Class != nil {
			if f, ok := reg.Field(inst.Class, h); ok && f.Name != "" {
				name = f.Name + "|" + name
			}
			if f, ok := reg.Field(inst.Class, h); ok {
				name += fmt.Sprintf("@%X", f.Offset)
			}
		}
		k := key{cls, name}
		s := stats[k]
		if s == nil {
			s = &stat{heroes: map[string]bool{}, values: map[string]int{}}
			stats[k] = s
		}
		s.total++
		if present(v) {
			s.present++
		}
		var def any
		if inst.Class != nil {
			if f, ok := reg.Field(inst.Class, h); ok {
				def = f.Default
			}
		}
		if nonDefault(v, def) {
			s.nondefault++
			s.heroes[hero] = true
			if s.example == "" {
				s.example = asset
			}
			vk := valueKey(v)
			if _, ok := s.values[vk]; ok || len(s.values) < maxDistinct {
				s.values[vk]++
			}
		}
		nested(reg, v, stats, hero, asset)
	}
}

func nested(reg *schema.Registry, v any, stats map[key]*stat, hero, asset string) {
	switch x := v.(type) {
	case *stu.Instance:
		if x != nil && x.Index < 0 {
			walk(reg, x, stats, hero, asset)
		}
	case stu.HashMap:
		for _, e := range x {
			if e.Value != nil && e.Value.Index < 0 {
				walk(reg, e.Value, stats, hero, asset)
			}
		}
	case []any:
		for _, e := range x {
			nested(reg, e, stats, hero, asset)
		}
	}
}

// present is a value other than the zero/empty one.
func present(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float32:
		return x != 0 && !math.IsNaN(float64(x))
	case float64:
		return x != 0
	case int8, int16, int32, int64, int, uint8, uint16, uint32, uint64, uint:
		return fmt.Sprint(x) != "0"
	case string:
		return x != ""
	case stu.AssetRef:
		return x.GUID != 0
	case stu.EnumValue:
		return x.Value != 0
	case stu.Struct:
		for _, b := range x.Raw {
			if b != 0 {
				return true
			}
		}
		return false
	case stu.HashMap:
		return len(x) > 0
	case []any:
		return len(x) > 0
	case *stu.Instance:
		return x != nil
	}
	return true
}

const maxDistinct = 200

// constVar: an inline constant config var (STUConfigVarBool/Float/Int...: class with an m_value field); its value is
// its fields, so it is default when every field is default (ModifyHealth bools = STUConfigVarBool{m_value:0}).
func constVar(x *stu.Instance) bool {
	if x == nil || x.Class == nil || !strings.HasPrefix(x.Class.Name, "STUConfigVar") {
		return false
	}
	for _, f := range x.Class.Fields {
		if f.Name == "m_value" {
			return true
		}
	}
	return false
}

func instNonDefault(x *stu.Instance) bool {
	for h, v := range x.Fields {
		var def any
		if f, ok := regG.Field(x.Class, h); ok {
			def = f.Default
		}
		if nonDefault(v, def) {
			return true
		}
	}
	return false
}

// nonDefault: the value differs from the schema default (def, JSON) or, without one, from the type's zero value.
func nonDefault(v any, def any) bool {
	if x, ok := v.(*stu.Instance); ok && constVar(x) {
		return instNonDefault(x)
	}
	if def == nil {
		return present(v)
	}
	num := func(a any) (float64, bool) {
		switch y := a.(type) {
		case bool:
			if y {
				return 1, true
			}
			return 0, true
		case float32:
			return float64(y), true
		case float64:
			return y, true
		case int8, int16, int32, int64, int, uint8, uint16, uint32, uint64, uint:
			f, err := strconv.ParseFloat(fmt.Sprint(y), 64)
			return f, err == nil
		case stu.EnumValue:
			return float64(y.Value), true
		}
		return 0, false
	}
	if a, ok := num(v); ok {
		if b, ok := num(def); ok {
			return a != b && !math.IsNaN(a)
		}
	}
	if r, ok := v.(stu.AssetRef); ok {
		if s, ok := def.(string); ok {
			g, err := strconv.ParseUint(strings.TrimPrefix(s, "0x"), 16, 64)
			return err != nil || g != r.GUID
		}
	}
	if st, ok := v.(stu.Struct); ok {
		if l, ok := def.([]any); ok && len(st.Raw) == 4*len(l) {
			for i, e := range l {
				b, _ := num(e)
				u := uint32(st.Raw[4*i]) | uint32(st.Raw[4*i+1])<<8 | uint32(st.Raw[4*i+2])<<16 | uint32(st.Raw[4*i+3])<<24
				if float64(math.Float32frombits(u)) != b {
					return true
				}
			}
			return false
		}
	}
	return present(v)
}

// valueKey is a short canonical text of a value for the distinct-values count.
func valueKey(v any) string {
	switch x := v.(type) {
	case *stu.Instance:
		if x == nil {
			return "nil"
		}
		n := fmt.Sprintf("STU_%08X", x.Hash)
		if x.Class != nil && x.Class.Name != "" {
			n = x.Class.Name
		}
		if constVar(x) {
			for h, fv := range x.Fields {
				if f, ok := regG.Field(x.Class, h); ok && f.Name == "m_value" {
					return valueKey(fv)
				}
			}
			return "0"
		}
		if x.Index >= 0 {
			return fmt.Sprintf("%s#%d", n, x.Index)
		}
		return n
	case stu.AssetRef:
		return fmt.Sprintf("%X", x.GUID)
	case stu.EnumValue:
		return fmt.Sprint(x.Value)
	case stu.Struct:
		if len(x.Raw)%4 == 0 && len(x.Raw) <= 16 {
			p := make([]string, 0, 4)
			for i := 0; i < len(x.Raw); i += 4 {
				u := uint32(x.Raw[i]) | uint32(x.Raw[i+1])<<8 | uint32(x.Raw[i+2])<<16 | uint32(x.Raw[i+3])<<24
				p = append(p, strconv.FormatFloat(float64(math.Float32frombits(u)), 'g', 4, 32))
			}
			return "(" + strings.Join(p, ",") + ")"
		}
		return fmt.Sprintf("%x", x.Raw)
	case stu.HashMap:
		return fmt.Sprintf("map[%d]", len(x))
	case []any:
		return fmt.Sprintf("arr[%d]", len(x))
	case float32:
		return strconv.FormatFloat(float64(x), 'g', 5, 32)
	}
	s := fmt.Sprint(v)
	if len(s) > 24 {
		s = s[:24]
	}
	return strings.ReplaceAll(s, " ", "_")
}

var regG *schema.Registry

type root struct {
	hero string
	guid uint64
}

func readRoots(path string) []root {
	f, err := os.Open(path)
	must(err)
	defer f.Close()
	var out []root
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parts := strings.Split(strings.TrimSpace(sc.Text()), "\t")
		if len(parts) != 2 {
			continue
		}
		g, err := strconv.ParseUint(strings.TrimPrefix(parts[1], "0x"), 16, 64)
		if err == nil {
			out = append(out, root{parts[0], g})
		}
	}
	return out
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
