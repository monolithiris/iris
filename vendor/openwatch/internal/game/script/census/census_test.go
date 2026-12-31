// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package census_test is the world census: every class the runtime models that asks its world for an interface, against every
// kind of world that runs a graph holding it. A world that lacks the interface makes the class do nothing, silently: the fault
// nt_freeze found (filter state STUStatescriptStateFilterArray in a body's and a made entity's world). Each such pair that the data holds has
// to be answered in lacks (reasons_test.go) or the test fails.
package census_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/modescript"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/paths"
)

// worldTypes are the kinds of world a graph runs in.
var worldTypes = map[string]reflect.Type{
	"body": reflect.TypeOf((*driver.BodyWorld)(nil)),
	"made": entities.WorldType(),
	"mode": reflect.TypeOf((*modescript.World)(nil)),
	"map":  mapobjs.WorldType(),
}

// source is what the nodes package's source says: the functions each registered class reaches and the interfaces those ask.
type source struct {
	interfaces map[string][]string // "nodes.X" -> method names
	asks       map[string][]string // function -> the interfaces it asserts its world to
	refs       map[string][]string // function -> functions it names
	entries    map[string][]string // class -> entry functions
	unresolved []string
}

func parseDir(fset *token.FileSet, dir string) ([]*ast.File, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	var files []*ast.File
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, nil
}

func typeName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.StarExpr:
		return typeName(x.X)
	case *ast.IndexExpr:
		return typeName(x.X)
	case *ast.SelectorExpr:
		if p, ok := x.X.(*ast.Ident); ok {
			return p.Name + "." + x.Sel.Name
		}
	}
	return ""
}

// worldAsked says whether a type assertion's operand is a world: the pattern every class uses.
func worldAsked(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.SelectorExpr:
		return x.Sel.Name == "World"
	case *ast.Ident:
		return x.Name == "world" || x.Name == "w"
	}
	return false
}

// hookNames are methods many types have: a call of one by name says nothing of which class it belongs to.
var hookNames = map[string]bool{"OnBegin": true, "OnEnd": true, "OnTimer": true, "OnExit": true, "Field": true, "Evaluate": true,
	"Value": true, "String": true, "Get": true, "Set": true, "Len": true, "DependencyChanged": true, "Tick": true}

func readSource(t *testing.T) *source {
	t.Helper()
	fset := token.NewFileSet()
	s := &source{interfaces: map[string][]string{}, asks: map[string][]string{}, refs: map[string][]string{}, entries: map[string][]string{}}
	consts := map[string]string{}
	methodsOf := map[string][]string{} // type -> its method functions
	byMethod := map[string][]string{}  // method name -> functions
	funcs := map[string]*ast.FuncDecl{}
	receivers := map[string]string{} // method -> its receiver's name
	var nodeFiles []*ast.File
	embeds := map[string][]string{}
	for _, pkg := range []string{"nodes", "runtime", "expr"} {
		files, err := parseDir(fset, filepath.Join("..", pkg))
		if err != nil {
			t.Fatal(err)
		}
		if pkg == "nodes" {
			nodeFiles = files
		}
		for _, f := range files {
			for _, d := range f.Decls {
				g, ok := d.(*ast.GenDecl)
				if !ok {
					continue
				}
				for _, sp := range g.Specs {
					switch x := sp.(type) {
					case *ast.TypeSpec:
						it, isIface := x.Type.(*ast.InterfaceType)
						if !isIface {
							continue
						}
						name := pkg + "." + x.Name.Name
						s.interfaces[name] = []string{}
						for _, m := range it.Methods.List {
							if len(m.Names) > 0 {
								s.interfaces[name] = append(s.interfaces[name], m.Names[0].Name)
							} else if e := typeName(m.Type); e != "" {
								if !strings.Contains(e, ".") {
									e = pkg + "." + e
								}
								embeds[name] = append(embeds[name], e)
							}
						}
					case *ast.ValueSpec:
						if g.Tok != token.CONST {
							continue
						}
						for i, n := range x.Names {
							if i < len(x.Values) {
								if lit, isLit := x.Values[i].(*ast.BasicLit); isLit && lit.Kind == token.STRING {
									v, _ := strconv.Unquote(lit.Value)
									consts[pkg+"."+n.Name] = v
									if pkg == "nodes" {
										consts[n.Name] = v
									}
								}
							}
						}
					}
				}
			}
		}
	}
	for name, more := range embeds {
		for _, e := range more {
			s.interfaces[name] = append(s.interfaces[name], s.interfaces[e]...)
		}
	}
	key := func(f *ast.FuncDecl) string {
		if f.Recv != nil && len(f.Recv.List) > 0 {
			return typeName(f.Recv.List[0].Type) + "." + f.Name.Name
		}
		return f.Name.Name
	}
	for _, f := range nodeFiles {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok {
				k := key(fd)
				funcs[k] = fd
				if fd.Recv != nil && len(fd.Recv.List) > 0 {
					ty := typeName(fd.Recv.List[0].Type)
					if names := fd.Recv.List[0].Names; len(names) > 0 {
						receivers[k] = names[0].Name
					}
					methodsOf[ty] = append(methodsOf[ty], k)
					byMethod[fd.Name.Name] = append(byMethod[fd.Name.Name], k)
				}
			}
		}
	}
	scan := func(owner string, body ast.Node) {
		ast.Inspect(body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.TypeAssertExpr:
				if x.Type != nil && worldAsked(x.X) {
					name := typeName(x.Type)
					if name != "" {
						if !strings.Contains(name, ".") {
							name = "nodes." + name
						}
						if _, known := s.interfaces[name]; known {
							s.asks[owner] = append(s.asks[owner], name)
						}
					}
				}
			case *ast.Ident:
				if _, isFunc := funcs[x.Name]; isFunc {
					s.refs[owner] = append(s.refs[owner], x.Name)
				}
				if ms, isType := methodsOf[x.Name]; isType {
					s.refs[owner] = append(s.refs[owner], ms...)
				}
			case *ast.SelectorExpr:
				// a method called on the function's own receiver is its type's; another by name, when few types have it
				if own, isOwn := x.X.(*ast.Ident); isOwn && receivers[owner] != "" && own.Name == receivers[owner] {
					if ty, _, hasDot := strings.Cut(owner, "."); hasDot {
						if _, found := funcs[ty+"."+x.Sel.Name]; found {
							s.refs[owner] = append(s.refs[owner], ty+"."+x.Sel.Name)
							break
						}
					}
				}
				if !hookNames[x.Sel.Name] && len(byMethod[x.Sel.Name]) <= 2 {
					s.refs[owner] = append(s.refs[owner], byMethod[x.Sel.Name]...)
				}
			}
			return true
		})
	}
	for k, fd := range funcs {
		if fd.Body != nil {
			scan(k, fd.Body)
		}
	}
	// registrations: r.State(factory, classes...), r.Handler(handler, classes...), r.Replace(factory, classes...)
	entry := 0
	for _, f := range nodeFiles {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) < 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "State" && sel.Sel.Name != "Handler" && sel.Sel.Name != "Replace") {
				return true
			}
			if recv, isIdent := sel.X.(*ast.Ident); !isIdent || recv.Name != "r" {
				return true
			}
			entry++
			name := fmt.Sprintf("entry%d", entry)
			scan(name, call.Args[0])
			for _, arg := range call.Args[1:] {
				if c, isLit := arg.(*ast.BasicLit); isLit {
					v, _ := strconv.Unquote(c.Value)
					s.entries[v] = append(s.entries[v], name)
					continue
				}
				n := strings.TrimPrefix(typeName(arg), "nodes.")
				if v, found := consts[n]; found {
					s.entries[v] = append(s.entries[v], name)
				} else {
					s.unresolved = append(s.unresolved, fset.Position(arg.Pos()).String()+" "+n)
				}
			}
			return true
		})
	}
	return s
}

// asked is what the class's code asks of its world, by name reachability from its registration.
func (s *source) asked(class string) []string {
	seen := map[string]bool{}
	var out []string
	var visit func(string)
	visit = func(f string) {
		if seen[f] {
			return
		}
		seen[f] = true
		out = append(out, s.asks[f]...)
		for _, r := range s.refs[f] {
			visit(r)
		}
	}
	for _, e := range s.entries[class] {
		visit(e)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// implements says whether a world has every method of the interface.
func implements(w reflect.Type, methods []string) bool {
	for _, m := range methods {
		if _, ok := w.MethodByName(m); !ok {
			return false
		}
	}
	return true
}

func loadStore(t *testing.T) *graph.Store {
	t.Helper()
	dir, err := paths.FindData()
	if err != nil {
		t.Skip("no data: ", err)
	}
	st, err := gamedata.Load(os.Getenv("OW_CLIENT_EXE"), os.Getenv("OPENWATCH_CACHE"), dir)
	if err != nil {
		t.Skip("no game data: ", err)
	}
	return st
}

// launchTargets are the graphs a node names, with whether a made entity runs it (a volley's projectile graph, m_projectileSpawn)
// rather than the world of the node itself.
func launchTargets(v any, under string, f func(graphIndex int, made bool)) {
	switch x := v.(type) {
	case data.Object:
		for k, e := range x {
			if k == "m_graph" {
				if guid := data.GUID(e); guid != 0 {
					f(int(guid&0xFFFFFFFF), strings.Contains(under, stuname.M_projectileSpawn))
				}
				continue
			}
			launchTargets(e, under+"."+k, f)
		}
	case []any:
		for _, e := range x {
			launchTargets(e, under, f)
		}
	}
}

// definitionsNamed calls f with every GUID under v.
func definitionsNamed(v any, f func(uint64)) {
	switch x := v.(type) {
	case data.Object:
		for _, e := range x {
			definitionsNamed(e, f)
		}
	case []any:
		for _, e := range x {
			definitionsNamed(e, f)
		}
	case string:
		if strings.HasPrefix(x, "0x") {
			if guid, err := strconv.ParseUint(x[2:], 16, 64); err == nil {
				f(guid)
			}
		}
	}
}

// graphWorlds are the kinds of world each graph runs in: from the bodies, the auras, the entity definitions, the modes and
// the maps' placed entities, along the graphs their nodes name.
func graphWorlds(st *graph.Store) map[int]map[string]bool {
	worlds := map[int]map[string]bool{}
	var mark func(g int, kind string)
	mark = func(g int, kind string) {
		if g == graph.NoGraph {
			return
		}
		if worlds[g] == nil {
			worlds[g] = map[string]bool{}
		}
		if worlds[g][kind] {
			return
		}
		worlds[g][kind] = true
		gr := st.Graph(g)
		if gr == nil {
			return
		}
		for _, n := range gr.Nodes {
			if n.ClientOnly {
				continue
			}
			launchTargets(n.Fields, "", func(target int, made bool) {
				if made {
					mark(target, "made")
				} else {
					mark(target, kind)
				}
			})
		}
	}
	bodies := st.Bodies()
	for _, b := range bodies {
		for _, g := range b.Graphs {
			mark(g.Graph, "body")
		}
		mark(b.Manager, "body")
		for _, g := range b.Weapons {
			mark(g, "body")
		}
	}
	for _, a := range st.Auras() {
		mark(a.Graph, "body")
	}
	// a made entity: a definition some node names (a map's own placed definitions are not made by a graph). A body's definition
	// is made a body (entities.Set.MakeEntity sets Entity.Body where the host steps bodies, as the match does), whose graphs run
	// in a body world (entities.Entity.startBody, driver.New), so it is a body's here: the arrival 0x0F68 and the Sniper's 0x142C
	// of the mission units' bodies, the tutorial guide 0x350B's 0x001A.
	entities := st.Entities()
	for _, gi := range st.Indexes() {
		gr := st.Graph(gi)
		if gr == nil {
			continue
		}
		for _, n := range gr.Nodes {
			definitionsNamed(n.Fields, func(guid uint64) {
				e, ok := entities[guid]
				if !ok {
					return
				}
				kind := "made"
				if _, isBody := bodies[guid]; isBody {
					kind = "body"
				}
				for _, g := range e.Graphs {
					mark(g.Graph, kind)
				}
			})
		}
	}
	for _, mode := range st.Modes() {
		mark(mode.Graph, "mode")
		for _, team := range mode.Teams {
			mark(team.Controller, "body")
			mark(team.Body, "body")
		}
	}
	for _, m := range st.AllPlaced() {
		for _, g := range st.GraphsOf(m) {
			mark(g.Graph, "map")
		}
	}
	return worlds
}

// TestEveryClassWorksOrHasAReasonInEveryWorld is the census.
func TestEveryClassWorksOrHasAReasonInEveryWorld(t *testing.T) {
	st := loadStore(t)
	src := readSource(t)
	if len(src.unresolved) > 0 {
		// a note, not a failure: these registrations (a class named through stuname or another constant, a list, a loop) are
		// not censused. Naming them, by reading stuname's constants and the lists, brings about 280 more pairs without a
		// reason, most through the name reachability: not done yet.
		t.Logf("%d registrations whose class the source reader cannot name: %v", len(src.unresolved), src.unresolved)
	}
	worlds := graphWorlds(st)
	type pair struct{ class, world, iface string }
	counts := map[pair]int{}
	samples := map[pair][]string{}
	idx := st.Indexes()
	sort.Ints(idx)
	askedOf := map[string][]string{}
	for _, gi := range idx {
		g := st.Graph(gi)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n.ClientOnly {
				continue
			}
			asks, known := askedOf[n.Class]
			if !known {
				asks = src.asked(n.Class)
				askedOf[n.Class] = asks
			}
			for _, iface := range asks {
				if _, isOptional := optional[iface]; isOptional {
					continue
				}
				for world := range worlds[gi] {
					if implements(worldTypes[world], src.interfaces[iface]) {
						continue
					}
					p := pair{n.Class, world, iface}
					counts[p]++
					if len(samples[p]) < 4 {
						samples[p] = append(samples[p], fmt.Sprintf("%04X n%d", gi, n.Pos))
					}
				}
			}
		}
	}
	keys := make([]pair, 0, len(counts))
	for p := range counts {
		keys = append(keys, p)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		return a.iface+a.world+a.class < b.iface+b.world+b.class
	})
	if path := os.Getenv("CENSUS_OUT"); path != "" {
		var out strings.Builder
		for _, p := range keys {
			fmt.Fprintf(&out, "%s\t%s\t%s\t%d\t%s\n", p.iface, p.world, p.class, counts[p], strings.Join(samples[p], ", "))
		}
		if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	missing := 0
	for _, p := range keys {
		if _, ok := lacks[p.iface+" "+p.world]; !ok {
			missing++
			t.Errorf("%s in a %s world asks %s, which that world lacks, %d nodes (%s): no written reason", p.class, p.world, p.iface, counts[p], strings.Join(samples[p], ", "))
		}
	}
	t.Logf("%d class/world/interface pairs in the data, %d without a reason", len(keys), missing)
	// a reason for a world that has the interface now is stale: the world no longer lacks it
	for _, key := range slices.Sorted(maps.Keys(lacks)) {
		iface, world, _ := strings.Cut(key, " ")
		if methods := src.interfaces[iface]; len(methods) > 0 && worldTypes[world] != nil && implements(worldTypes[world], methods) {
			t.Errorf("a %s world is a %s now: the reason %q is stale", world, iface, lacks[key])
		}
	}
}
