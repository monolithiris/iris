// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Command hookcheck lists the script hooks no world implements: every optional interface the script runtime asks its host or
// world for (a type assertion x.(I) or a type-switch case I, where x is an interface and I an interface with methods) in the
// script packages, and every concrete type of the module that implements x's interface but not I. Such a gap never shows in a
// server log: the node just takes its fallback (a world without nodes.BodyDriver silently does not drive the body).
//
// It reads the module with `go list -export` (no x/tools): the script packages are type-checked from source to find the
// assertions; every type compared is taken from the compiler's export data, so identities match across packages.
//
// Output (CSV on stdout): kind,hook,asked_for,world,sites -- kind is hook-unimplemented (a world of asked_for lacks hook) or
// hook-no-implementer (no type of the module implements hook at all).
//
//	go run ./cmd/hookcheck [-dirs internal/game/script/nodes,...] [-scope ./internal/...]
package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type listed struct {
	ImportPath string
	Dir        string
	Export     string
	GoFiles    []string
	Standard   bool
}

// ask is one hook the script code asks for: the interface asserted to and the interface the value had.
type ask struct {
	hookPkg, hook string // the asserted interface
	basePkg, base string // the static interface of the asserted value
}

func main() {
	dirs := flag.String("dirs", "internal/game/script/nodes,internal/game/script/runtime,internal/game/script/driver,internal/game/script/expr",
		"the script package directories (and their subpackages) whose assertions are hooks")
	scope := flag.String("scope", "./internal/...,./cmd/...", "the packages whose types are the worlds and hosts")
	skip := flag.String("skip-bases", "runtime.Hooks", "asked-for interfaces that are not a world or host (a state class's own optional hooks)")
	flag.Parse()
	skipBases = map[string]bool{}
	for _, b := range strings.Split(*skip, ",") {
		skipBases[strings.TrimSpace(b)] = true
	}
	if err := run(strings.Split(*dirs, ","), strings.Split(*scope, ","), os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "hookcheck:", err)
		os.Exit(1)
	}
}

// skipBases are the asked-for interfaces (pkg.Name) whose assertions are left out.
var skipBases map[string]bool

func run(dirs, scope []string, out io.Writer) error {
	pkgs, err := goList(scope)
	if err != nil {
		return err
	}
	exports := map[string]string{}
	for _, p := range pkgs {
		exports[p.ImportPath] = p.Export
	}
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		f, ok := exports[path]
		if !ok || f == "" {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(f)
	}).(types.ImporterFrom)

	sites := map[ask][]string{}
	wd, _ := os.Getwd()
	// every named non-interface type of the module, unexported ones too (the worlds are mostly unexported), from source
	var worlds []*types.Named
	for _, p := range pkgs {
		if p.Standard || len(p.GoFiles) == 0 || !strings.HasPrefix(p.Dir, wd) {
			continue
		}
		tp, err := checkPkg(fset, imp, p, sites, underAny(p.Dir, wd, dirs))
		if err != nil {
			fmt.Fprintf(os.Stderr, "hookcheck: %s: %v (skipped)\n", p.ImportPath, err)
			continue
		}
		sc := tp.Scope()
		for _, n := range sc.Names() {
			tn, ok := sc.Lookup(n).(*types.TypeName)
			if !ok || tn.IsAlias() {
				continue
			}
			nt, ok := tn.Type().(*types.Named)
			if !ok || types.IsInterface(nt) || nt.TypeParams().Len() > 0 {
				continue
			}
			worlds = append(worlds, nt)
		}
	}

	w := csv.NewWriter(out)
	_ = w.Write([]string{"kind", "hook", "asked_for", "world", "sites"})
	keys := make([]ask, 0, len(sites))
	for k := range sites {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return name(keys[i].hookPkg, keys[i].hook) < name(keys[j].hookPkg, keys[j].hook) })
	seen := map[string]bool{}
	for _, k := range keys {
		hook := lookupIface(imp, k.hookPkg, k.hook)
		base := lookupIface(imp, k.basePkg, k.base)
		if hook == nil || base == nil || skipBases[name(k.basePkg, k.base)] {
			continue
		}
		where := strings.Join(sites[k], " ")
		hn := name(k.hookPkg, k.hook)
		implemented := false
		for _, nt := range worlds {
			if implements(nt, hook) {
				implemented = true
			}
		}
		if !implemented && !seen[hn] {
			seen[hn] = true
			_ = w.Write([]string{"hook-no-implementer", hn, name(k.basePkg, k.base), "", where})
		}
		for _, nt := range worlds {
			if implements(nt, base) && !implements(nt, hook) {
				_ = w.Write([]string{"hook-unimplemented", hn, name(k.basePkg, k.base), typeName(nt), where})
			}
		}
	}
	w.Flush()
	return w.Error()
}

func goList(scope []string) ([]listed, error) {
	args := append([]string{"list", "-export", "-deps", "-json"}, scope...)
	cmd := exec.Command("go", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %v: %s", err, stderr.String())
	}
	var out []listed
	dec := json.NewDecoder(bytes.NewReader(b))
	for dec.More() {
		var p listed
		if err := dec.Decode(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func underAny(dir, wd string, dirs []string) bool {
	rel, err := filepath.Rel(wd, dir)
	if err != nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	for _, d := range dirs {
		d = strings.Trim(strings.TrimSpace(d), "/")
		if rel == d || strings.HasPrefix(rel, d+"/") {
			return true
		}
	}
	return false
}

// checkPkg type-checks one package from source; for a script package (asks) it records its interface-to-interface assertions.
func checkPkg(fset *token.FileSet, imp types.ImporterFrom, p listed, sites map[ask][]string, asks bool) (*types.Package, error) {
	var files []*ast.File
	for _, g := range p.GoFiles {
		f, err := parser.ParseFile(fset, filepath.Join(p.Dir, g), nil, 0)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
	conf := types.Config{Importer: imp, Error: func(error) {}}
	tp, err := conf.Check(p.ImportPath, fset, files, info)
	if err != nil || !asks {
		return tp, err
	}
	record := func(x ast.Expr, target ast.Expr, pos token.Pos) {
		xt, tt := info.Types[x].Type, info.Types[target].Type
		hook, ok1 := named(tt)
		base, ok2 := named(xt)
		if !ok1 || !ok2 || hook == base {
			return
		}
		hi, _ := hook.Underlying().(*types.Interface)
		bi, _ := base.Underlying().(*types.Interface)
		if hi == nil || bi == nil || hi.NumMethods() == 0 || bi.NumMethods() == 0 {
			return
		}
		k := ask{hook.Obj().Pkg().Path(), hook.Obj().Name(), base.Obj().Pkg().Path(), base.Obj().Name()}
		at := fset.Position(pos)
		site := fmt.Sprintf("%s/%s:%d", filepath.Base(p.Dir), filepath.Base(at.Filename), at.Line)
		sites[k] = append(sites[k], site)
	}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.TypeAssertExpr:
				if n.Type != nil {
					record(n.X, n.Type, n.Pos())
				}
			case *ast.TypeSwitchStmt:
				var x ast.Expr
				switch a := n.Assign.(type) {
				case *ast.AssignStmt:
					x = a.Rhs[0].(*ast.TypeAssertExpr).X
				case *ast.ExprStmt:
					x = a.X.(*ast.TypeAssertExpr).X
				}
				for _, c := range n.Body.List {
					for _, e := range c.(*ast.CaseClause).List {
						record(x, e, e.Pos())
					}
				}
			}
			return true
		})
	}
	return tp, nil
}

func named(t types.Type) (*types.Named, bool) {
	if t == nil {
		return nil, false
	}
	n, ok := types.Unalias(t).(*types.Named)
	return n, ok && n.Obj().Pkg() != nil
}

func lookupIface(imp types.ImporterFrom, pkg, n string) *types.Interface {
	p, err := imp.Import(pkg)
	if err != nil {
		return nil
	}
	tn, ok := p.Scope().Lookup(n).(*types.TypeName)
	if !ok {
		return nil
	}
	i, _ := tn.Type().Underlying().(*types.Interface)
	return i
}

func implements(nt *types.Named, i *types.Interface) bool {
	return types.Implements(nt, i) || types.Implements(types.NewPointer(nt), i)
}

func name(pkg, n string) string { return filepath.Base(pkg) + "." + n }

func typeName(nt *types.Named) string {
	return strings.TrimPrefix(nt.Obj().Pkg().Path(), "openwatch/") + "." + nt.Obj().Name()
}
