// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/game/script/roles"
)

// goPackage is the non-test sources of one package directory.
type goPackage struct {
	name  string
	files []*ast.File
}

func parsePackage(t *testing.T, dir string) goPackage {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var p goPackage
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, n), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		p.name = f.Name.Name
		p.files = append(p.files, f)
	}
	return p
}

// stringConsts are the string constants of the packages by "package.Name", a constant naming another one resolved.
func stringConsts(pkgs []goPackage) map[string]string {
	raw := map[string]ast.Expr{}
	home := map[string]string{}
	for _, p := range pkgs {
		for _, f := range p.files {
			for _, d := range f.Decls {
				g, ok := d.(*ast.GenDecl)
				if !ok || g.Tok != token.CONST {
					continue
				}
				for _, s := range g.Specs {
					v := s.(*ast.ValueSpec)
					for i, n := range v.Names {
						if i < len(v.Values) {
							raw[p.name+"."+n.Name] = v.Values[i]
							home[p.name+"."+n.Name] = p.name
						}
					}
				}
			}
		}
	}
	out := map[string]string{}
	var get func(key string, depth int) (string, bool)
	get = func(key string, depth int) (string, bool) {
		if v, ok := out[key]; ok {
			return v, true
		}
		e, ok := raw[key]
		if !ok || depth > 8 {
			return "", false
		}
		v, ok := resolveWith(e, home[key], func(k string) (string, bool) { return get(k, depth+1) })
		if ok {
			out[key] = v
		}
		return v, ok
	}
	for k := range raw {
		get(k, 0)
	}
	return out
}

func resolveWith(e ast.Expr, pkg string, lookup func(string) (string, bool)) (string, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(x.Value)
		return s, err == nil
	case *ast.Ident:
		return lookup(pkg + "." + x.Name)
	case *ast.SelectorExpr:
		if id, ok := x.X.(*ast.Ident); ok {
			return lookup(id.Name + "." + x.Sel.Name)
		}
	}
	return "", false
}

// classOf is a case value or map key as a class name; false for anything that is no class (a role-named field of Names).
func classOf(e ast.Expr, pkg string, consts map[string]string) (string, bool) {
	v, ok := resolveWith(e, pkg, func(k string) (string, bool) { v, ok := consts[k]; return v, ok })
	return v, ok && strings.HasPrefix(v, "STU")
}

// switchClasses are the classes of every `switch class` in the functions (or methods) named fn.
func switchClasses(p goPackage, fn string, consts map[string]string) map[string]bool {
	out := map[string]bool{}
	for _, f := range p.files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Name.Name != fn || fd.Body == nil {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				sw, ok := n.(*ast.SwitchStmt)
				if !ok {
					return true
				}
				if id, ok := sw.Tag.(*ast.Ident); !ok || id.Name != "class" {
					return true
				}
				for _, c := range sw.Body.List {
					for _, e := range c.(*ast.CaseClause).List {
						if class, ok := classOf(e, p.name, consts); ok {
							out[class] = true
						}
					}
				}
				return true
			})
		}
	}
	return out
}

// mapKeys are the class keys of the package-level map literal named name.
func mapKeys(p goPackage, name string, consts map[string]string) map[string]bool {
	out := map[string]bool{}
	for _, f := range p.files {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.VAR {
				continue
			}
			for _, s := range g.Specs {
				v := s.(*ast.ValueSpec)
				for i, n := range v.Names {
					if n.Name != name || i >= len(v.Values) {
						continue
					}
					lit, ok := v.Values[i].(*ast.CompositeLit)
					if !ok {
						continue
					}
					for _, el := range lit.Elts {
						if kv, ok := el.(*ast.KeyValueExpr); ok {
							if class, ok := classOf(kv.Key, p.name, consts); ok {
								out[class] = true
							}
						}
					}
				}
			}
		}
	}
	return out
}

// worldDirs are the packages of the worlds whose Fact and Native methods answer what the evaluator leaves to its context.
var worldDirs = []string{"../driver", "../runtime", "../../modescript", "../../entities", "../../mapobjs", "../../heroselect",
	"../../workshop", "../../match", "../../comms", "../../query"}

// namedClasses are the classes the packages' code names (a string literal, or a constant of the expr package it selects),
// comments left out.
func namedClasses(pkgs []goPackage, consts map[string]string) map[string]bool {
	out := map[string]bool{}
	for _, p := range pkgs {
		for _, f := range p.files {
			ast.Inspect(f, func(n ast.Node) bool {
				var e ast.Expr
				switch x := n.(type) {
				case *ast.BasicLit:
					e = x
				case *ast.SelectorExpr:
					e = x
				default:
					return true
				}
				if class, ok := classOf(e, p.name, consts); ok {
					out[class] = true
				}
				return true
			})
		}
	}
	return out
}

// roleRefs are the roles the sources name through the role table: Class("role") a role, Members("family") and
// classSet(r, "family") a family.
func roleRefs(pkgs []goPackage) (single, family map[string]bool) {
	single, family = map[string]bool{}, map[string]bool{}
	for _, p := range pkgs {
		for _, f := range p.files {
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) == 0 {
					return true
				}
				name, arg := "", call.Args[0]
				switch fn := call.Fun.(type) {
				case *ast.SelectorExpr:
					name = fn.Sel.Name
				case *ast.Ident:
					name = fn.Name
					if name == "classSet" && len(call.Args) > 1 {
						arg = call.Args[1]
					}
				}
				lit, ok := arg.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				s, _ := strconv.Unquote(lit.Value)
				switch name {
				case "Class":
					single[s] = true
				case "Members", "classSet":
					family[s] = true
				}
				return true
			})
		}
	}
	return single, family
}

// Catches: a config var class the evaluator starts (or stops) answering at one of its dispatch sites without its row in
// ConfigAnswers (or a row it no longer answers), a role-named config var without its row, and an entity fact whose status
// disagrees with the worlds' code (implemented when a world package names the class, else partial), so the client's implementation
// list (covdump -cvars) would report it wrongly.
func TestConfigAnswerTableMatchesDispatch(t *testing.T) {
	t.Parallel()
	self := parsePackage(t, ".")
	var worlds []goPackage
	for _, dir := range worldDirs {
		worlds = append(worlds, parsePackage(t, dir))
	}
	consts := stringConsts(append([]goPackage{self, parsePackage(t, "../../stu/stuname")}, worlds...))

	want := map[string]map[string]bool{
		SiteConstant:   switchClasses(self, "constantValue", consts),
		SiteIntLiteral: mapKeys(self, "intLiterals", consts),
		SiteResource:   mapKeys(self, "resourceFields", consts),
		SiteSpecial:    switchClasses(self, "evaluateSpecial", consts),
		SiteAsked:      switchClasses(self, "evaluateAsked", consts),
		SiteEntityFact: mapKeys(self, "entityFacts", consts),
	}
	gated := mapKeys(self, "gatedLiteralClasses", consts)
	for c := range mapKeys(self, "ungatedResourceClasses", consts) {
		gated[c] = true
	}
	want[SiteGated] = gated
	answered := namedClasses(worlds, consts)

	// the role rows: every family the sources name with a config var member, and every config var role named alone
	// outside such a family
	var all []goPackage
	root := "../.."
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && path != root {
			if n := d.Name(); n == "testdata" || n == "stu" {
				return filepath.SkipDir
			}
			if m, _ := filepath.Glob(filepath.Join(path, "*.go")); len(m) > 0 {
				all = append(all, parsePackage(t, path))
			}
		}
		return nil
	})
	rt := roles.Default()
	single, family := roleRefs(all)
	wantRoles := map[string]bool{}
	for f := range family {
		for _, m := range rt.Members(f) {
			if rt.Roles[m.Role].Kind == configVarKind {
				wantRoles[f] = true
			}
		}
	}
	for r := range single {
		if rt.Roles[r].Kind != configVarKind {
			continue
		}
		if i := strings.LastIndex(r, "."); i > 0 && wantRoles[r[:i]] {
			continue
		}
		wantRoles[r] = true
	}

	got := map[string]map[string]bool{}
	gotRoles := map[string]bool{}
	for _, a := range ConfigAnswers {
		switch a.Status {
		case "implemented", "partial", "stub", "missing":
		default:
			t.Errorf("%s %s%s: status %q", a.Site, a.Class, a.Role, a.Status)
		}
		if a.Site == SiteRole {
			if gotRoles[a.Role] {
				t.Errorf("role %s twice", a.Role)
			}
			gotRoles[a.Role] = true
			if _, ok := rt.Roles[a.Role]; !ok && len(rt.Members(a.Role)) == 0 {
				t.Errorf("role row %s: no such role or family", a.Role)
			}
			continue
		}
		if got[a.Site] == nil {
			got[a.Site] = map[string]bool{}
		}
		if got[a.Site][a.Class] {
			t.Errorf("%s %s twice", a.Site, a.Class)
		}
		got[a.Site][a.Class] = true
		if a.Site == SiteEntityFact {
			if wantStatus := map[bool]string{true: "implemented", false: "partial"}[answered[a.Class]]; a.Status != wantStatus {
				t.Errorf("entity fact %s: status %s, the worlds' code says %s", a.Class, a.Status, wantStatus)
			}
		}
	}
	var missing []string
	for site, set := range want {
		if got[site] == nil {
			got[site] = map[string]bool{}
		}
		for c := range set {
			if !got[site][c] {
				st := "implemented"
				if site == SiteEntityFact && !answered[c] {
					st = "partial"
				}
				missing = append(missing, fmt.Sprintf("{Class: %q, Site: %s, Status: %q},", c, siteConst[site], st))
			}
		}
		for c := range got[site] {
			if !set[c] {
				t.Errorf("row %s %s: the site does not answer it", site, c)
			}
		}
	}
	for r := range wantRoles {
		if !gotRoles[r] {
			missing = append(missing, fmt.Sprintf("{Role: %q, Site: SiteRole, Status: \"implemented\"},", r))
		}
	}
	for r := range gotRoles {
		if !wantRoles[r] {
			t.Errorf("role row %s: no source names it as a config var role", r)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("ConfigAnswers lacks %d rows:\n%s", len(missing), strings.Join(missing, "\n"))
	}
}

var siteConst = map[string]string{SiteConstant: "SiteConstant", SiteIntLiteral: "SiteIntLiteral", SiteResource: "SiteResource",
	SiteGated: "SiteGated", SiteSpecial: "SiteSpecial", SiteAsked: "SiteAsked", SiteEntityFact: "SiteEntityFact"}
