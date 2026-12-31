// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// guardedReaders are the state classes (their Go types in script/nodes) whose Output or payload, read by a snapshot, reaches
// past the body (the VM, a cast into the world, a write): each has its guard in parallel.go, which builds the body after the
// others, on the match's thread, while such a state is on.
var guardedReaders = map[string]string{
	"wallSweep":   "STUStatescriptStateValidateWidth (lazyOutputs)",
	"groundProbe": "STUStatescriptStateValidateColumnHeight (lazyOutputs)",
	"leapState":   "STUStatescriptStateLaunchVelocity (lazyOutputs)",
	"viewLock":    "STUStatescriptStateLimitAim (lazyOutputs)",
	"anim":        "STUStatescriptStateAnim with an evaluated m_animAlias (riskOf)",
}

// pastTheBody are the calls that reach past a body's own state: the VM, the world's casts, writes to variables, the warner, the
// graph's flow.
var pastTheBody = []string{"Evaluate", "EvalField", "Cast", "Native", "Warn", "Write", "SetBase", "Unlink", "Follow", "ExitSubgraph", "RequestFinish", "Rand"}

// snapshotReaders are the methods a snapshot calls on a state (runtime.Hooks Output, PayloadList, RemotePayloader).
var snapshotReaders = []string{"Output", "Payload", "PayloadItems", "RemotePayload", "JoinItems"}

// TestEveryStateReaderThatReachesPastTheBodyIsGuarded: a parallel snapshot (OW174_PARALLEL_SNAPSHOT) reads states' outputs and
// payloads on helper threads, so a reader that runs the VM, casts or writes must be built apart from the others (parallel.go). It reads the
// nodes package's source: a reader that calls past the body, itself or through its own type's methods or the package's functions,
// must be one of guardedReaders, and every guarded one must still do so. Catches: a new class with a lazy output or payload that
// would race silently, or a guard kept for a class that no longer needs it.
func TestEveryStateReaderThatReachesPastTheBodyIsGuarded(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	sources, err := filepath.Glob("../script/nodes/*.go")
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, name := range sources {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	methods := map[string]map[string]*ast.FuncDecl{} // receiver type -> method name -> decl
	funcs := map[string]*ast.FuncDecl{}
	embeds := map[string][]string{} // struct type -> the types it embeds, whose methods it has
	for _, f := range files {
		for _, d := range f.Decls {
			if gd, ok := d.(*ast.GenDecl); ok {
				for _, spec := range gd.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					if st, ok := ts.Type.(*ast.StructType); ok {
						for _, field := range st.Fields.List {
							if len(field.Names) == 0 {
								embeds[ts.Name.Name] = append(embeds[ts.Name.Name], typeName(field.Type))
							}
						}
					}
				}
			}
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			if fd.Recv == nil {
				funcs[fd.Name.Name] = fd
				continue
			}
			recv := receiverType(fd)
			if methods[recv] == nil {
				methods[recv] = map[string]*ast.FuncDecl{}
			}
			methods[recv][fd.Name.Name] = fd
		}
	}
	// method is the method name of type recv, or of a type it embeds (as Go promotes it), and the type that declares it.
	var method func(recv, name string) (*ast.FuncDecl, string)
	method = func(recv, name string) (*ast.FuncDecl, string) {
		if fd := methods[recv][name]; fd != nil {
			return fd, recv
		}
		for _, inner := range embeds[recv] {
			if fd, at := method(inner, name); fd != nil {
				return fd, at
			}
		}
		return nil, ""
	}
	// reaches reports the first call past the body fd makes, itself or through its receiver's methods and the package's functions.
	var reaches func(fd *ast.FuncDecl, recv string, seen map[*ast.FuncDecl]bool) string
	reaches = func(fd *ast.FuncDecl, recv string, seen map[*ast.FuncDecl]bool) string {
		if seen[fd] {
			return ""
		}
		seen[fd] = true
		self := ""
		if fd.Recv != nil && len(fd.Recv.List[0].Names) > 0 {
			self = fd.Recv.List[0].Names[0].Name
		}
		found := ""
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || found != "" {
				return found == ""
			}
			switch fn := call.Fun.(type) {
			case *ast.SelectorExpr:
				if slices.Contains(pastTheBody, fn.Sel.Name) {
					found = fn.Sel.Name
				} else if x, ok := fn.X.(*ast.Ident); ok && x.Name == self {
					if m, at := method(recv, fn.Sel.Name); m != nil {
						found = reaches(m, at, seen)
					}
				}
			case *ast.Ident:
				if slices.Contains(pastTheBody, fn.Name) {
					found = fn.Name
				} else if f := funcs[fn.Name]; f != nil {
					found = reaches(f, "", seen)
				}
			}
			return found == ""
		})
		return found
	}
	reaching := map[string]string{}
	for recv, ms := range methods {
		for _, name := range snapshotReaders {
			if fd := ms[name]; fd != nil {
				if call := reaches(fd, recv, map[*ast.FuncDecl]bool{}); call != "" && reaching[recv] == "" {
					reaching[recv] = name + " calls " + call
				}
			}
		}
	}
	var unguarded, stale []string
	for recv, why := range reaching {
		if _, ok := guardedReaders[recv]; !ok {
			unguarded = append(unguarded, recv+" ("+why+")")
		}
	}
	for recv := range guardedReaders {
		if reaching[recv] == "" {
			stale = append(stale, recv)
		}
	}
	sort.Strings(unguarded)
	sort.Strings(stale)
	if len(unguarded) > 0 {
		t.Errorf("state readers that reach past the body with no parallel guard: %v; build the body apart while such a state is on (lazyOutputs or riskOf in parallel.go), then add it to guardedReaders", unguarded)
	}
	if len(stale) > 0 {
		t.Errorf("guarded readers that no longer reach past the body: %v; drop them from the guard and from guardedReaders", stale)
	}
}

func receiverType(fd *ast.FuncDecl) string { return typeName(fd.Recv.List[0].Type) }

// typeName is the name of a type expression of this package (T or *T), "" for another.
func typeName(t ast.Expr) string {
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}
