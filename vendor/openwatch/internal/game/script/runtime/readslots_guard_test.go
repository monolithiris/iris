// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// fieldReads is every Evaluate / EvaluateRef of a literal field (x["m_..."]) written inside a switch case on class names in
// the Go files of dir: (class, field) -> the reads (by reference or not) and where.
func caseReads(t *testing.T, dir string) map[[2]string][]caseRead {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[[2]string][]caseRead{}
	fs := token.NewFileSet()
	var parsed []*ast.File
	consts := map[string]string{} // the package's string constants: a case may name its class by one (IdentifierIndexClass)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fs, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, file)
		for _, d := range file.Decls {
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.CONST {
				for _, sp := range g.Specs {
					vs := sp.(*ast.ValueSpec)
					for i, n := range vs.Names {
						if i < len(vs.Values) {
							if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
								consts[n.Name], _ = strconv.Unquote(lit.Value)
							}
						}
					}
				}
			}
		}
	}
	for _, file := range parsed {
		ast.Inspect(file, func(n ast.Node) bool {
			cc, ok := n.(*ast.CaseClause)
			if !ok {
				return true
			}
			var classes []string
			for _, e := range cc.List {
				s := ""
				if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					s, _ = strconv.Unquote(lit.Value)
				} else if id, ok := e.(*ast.Ident); ok {
					s = consts[id.Name]
				}
				if strings.HasPrefix(s, "STU") {
					classes = append(classes, s)
				}
			}
			if len(classes) == 0 {
				return true
			}
			for _, st := range cc.Body {
				ast.Inspect(st, func(n ast.Node) bool {
					if _, nested := n.(*ast.CaseClause); nested {
						return false // an inner switch's case reads for its own classes
					}
					call, ok := n.(*ast.CallExpr)
					if !ok || len(call.Args) == 0 {
						return true
					}
					var name string
					switch fn := call.Fun.(type) {
					case *ast.Ident:
						name = fn.Name
					case *ast.SelectorExpr:
						name = fn.Sel.Name
					}
					if name != "Evaluate" && name != "EvaluateRef" {
						return true
					}
					ix, ok := call.Args[0].(*ast.IndexExpr)
					if !ok {
						return true
					}
					lit, ok := ix.Index.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						return true
					}
					field, _ := strconv.Unquote(lit.Value)
					for _, c := range classes {
						k := [2]string{c, field}
						out[k] = append(out[k], caseRead{name == "EvaluateRef", fs.Position(call.Pos()).String()})
					}
					return true
				})
			}
			return true
		})
	}
	return out
}

type caseRead struct {
	byRef bool
	at    string
}

// TestClassCaseFieldReadsUseTheStockSlot: a config var class answered in expr or modescript reads each of its fields with
// the slot the stock class reads it with (read_slots.csv): Evaluate where stock calls +0x20, EvaluateRef where it
// calls +0x28. A new case that reads a field the other way fails here.
func TestClassCaseFieldReadsUseTheStockSlot(t *testing.T) {
	var bad []string
	checked := 0
	for _, dir := range []string{"../expr", "../../modescript", "../nodes"} {
		for k, reads := range caseReads(t, dir) {
			stock, known := StockReadsRef(k[0], k[1])
			if !known {
				continue
			}
			for _, r := range reads {
				checked++
				if r.byRef != stock {
					bad = append(bad, k[0]+" "+k[1]+" at "+r.at)
				}
			}
		}
	}
	sort.Strings(bad)
	t.Logf("%d reads checked", checked)
	if len(bad) > 0 {
		t.Errorf("%d field reads use the other slot than stock:\n%s", len(bad), strings.Join(bad, "\n"))
	}
}
