// Command guidrefactor writes internal/game/guidname from data/guid_names_174.csv, the names of the asset GUIDs the code
// uses (one row per GUID: guid, name, note). With -rewrite it then moves the code onto those names:
//
// - a constant whose value is a GUID with a row (a literal, a guidname constant, or a conversion of one) goes, and its
// uses take the guidname constant: the table is the one name of a GUID. A use whose type would change once the
// constant is untyped keeps its type with a conversion (x := uint64(guidname.HeroTracer));
// - a constant's line comment, and its doc when the doc starts with its name, move to the row's note (what the note
// lacks of them), so the table keeps what the code said of the GUID; any other doc (a group's, a section's) stays
// in the code, and so does a test file's constant whose comment the note lacks;
// - a GUID literal written inline whose value has a row takes the name.
//
// -n prints what -rewrite would do and writes nothing. Rerun after adding a row; code already on the names is left
// alone.
//
// shortcut: comments that name a constant that goes, and a doc that stays where its whole declaration goes, are left as
// they are; move them by hand after a rewrite, or teach the rewrite comments if reruns make many.
//
//	python tools/go.py run ./tools/guidrefactor [-rewrite [-n]]
package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"math/bits"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const (
	tablePath = "data/guid_names_174.csv"
	outDir    = "internal/game/guidname"
	outPath   = "openwatch/internal/game/guidname"
	outName   = "guidname"
)

// assetType is a GUID's asset type, as casc.AssetType gives it. A copy: the generator must build while the code it
// rewrites names constants the package does not have yet.
func assetType(guid uint64) uint16 { return uint16(bits.Reverse16(uint16(guid>>48&0xFFF))>>4) + 1 }

// kinds is the word a name starts with for each asset type.
func kinds() map[uint16]string {
	return map[uint16]string{
		0x002: "Map", 0x003: "Entity", 0x004: "Texture", 0x006: "Clip", 0x00C: "Model", 0x012: "Bone", 0x014: "Anim",
		0x015: "AnimCategory", 0x01B: "Graph", 0x01C: "Identifier",
		0x021: "Set", 0x025: "Message", 0x039: "MapCatalog", 0x03C: "HardPoint", 0x045: "UXIDLookup", 0x053: "Aura", 0x054: "Data", 0x05A: "Screen", 0x05C: "HitPart", 0x05F: "VoiceSet",
		0x062: "Stat", 0x06C: "Tag", 0x06F: "VoiceLine", 0x075: "Hero", 0x077: "Package", 0x078: "Voice", 0x07C: "Text",
		0x090: "ResourceKey", 0x096: "Slot", 0x097: "Filter", 0x098: "Receiver", 0x09C: "Bundle", 0x09E: "Loadout", 0x09F: "MapHeader",
		0x0A5: "Unlock", 0x0A6: "SkinTheme", 0x0BC: "MapChunk", 0x0C0: "Ruleset", 0x0C2: "Potg", 0x0C3: "Celebration", 0x0C5: "Mode", 0x0C7: "Card",
		0x0CE: "TeamColor", 0x0D9: "QueueGroup", 0x114: "SettingsTable", 0x116: "UXScreen", 0x130: "GameValue",
	}
}

var guidLiteral = regexp.MustCompile(`^0[xX][0-9A-Fa-f]{16}$`)

type row struct {
	guid       uint64
	name, note string
}

func main() {
	rewrite := flag.Bool("rewrite", false, "move the code's GUID constants and literals onto the names")
	dry := flag.Bool("n", false, "with -rewrite: print the changes, write nothing")
	flag.Parse()
	rows, err := readTable(tablePath)
	if err == nil {
		err = writePackage(rows)
	}
	if err == nil && *rewrite {
		err = refactor(rows, *dry)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "guidrefactor:", err)
		os.Exit(1)
	}
}

func readTable(path string) ([]row, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if strings.Join(head, ",") != "guid,name,note" {
		return nil, fmt.Errorf("%s: header %q, want guid,name,note", path, head)
	}
	kind := kinds()
	var rows []row
	names := map[string]bool{}
	guids := map[uint64]bool{}
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if !guidLiteral.MatchString(rec[0]) {
			return nil, fmt.Errorf("%s: guid %q is not 0x and 16 hex digits", path, rec[0])
		}
		g, _ := strconv.ParseUint(rec[0][2:], 16, 64)
		if _, ok := kind[assetType(g)]; !ok {
			return nil, fmt.Errorf("%s: %s has asset type %03X, which has no kind word", path, rec[0], assetType(g))
		}
		if !token.IsIdentifier(rec[1]) || !token.IsExported(rec[1]) {
			return nil, fmt.Errorf("%s: name %q is not an exported Go name", path, rec[1])
		}
		if names[rec[1]] || guids[g] {
			return nil, fmt.Errorf("%s: %s %s is named twice", path, rec[0], rec[1])
		}
		names[rec[1]], guids[g] = true, true
		rows = append(rows, row{g, rec[1], rec[2]})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].guid < rows[j].guid })
	return rows, nil
}

func writePackage(rows []row) error {
	var b bytes.Buffer
	b.WriteString("// Code generated by tools/guidrefactor from " + tablePath + "; DO NOT EDIT.\n\n")
	b.WriteString(wrap("Package guidname names the asset GUIDs the code uses, one constant per row of "+tablePath+
		". A name starts with the asset's kind (HeroTracer, MessagePickHero, StatEliminations); TypeHero and the other "+
		"Type names are the GUID of the type with index 0, the base the code adds an index to. The constants are "+
		"untyped, so they fit uint64 and the code's GUID types alike.", ""))
	b.WriteString("package guidname\n")
	kind := kinds()
	for i := 0; i < len(rows); {
		t := assetType(rows[i].guid)
		fmt.Fprintf(&b, "\n// %s (%03X)\nconst (\n", kind[t], t)
		for ; i < len(rows) && assetType(rows[i].guid) == t; i++ {
			if n := rows[i].note; n != "" {
				if !strings.HasPrefix(n, rows[i].name+" ") {
					n = rows[i].name + ": " + n
				}
				b.WriteString(wrap(n, "\t"))
			}
			fmt.Fprintf(&b, "\t%s = 0x%016X\n", rows[i].name, rows[i].guid)
		}
		b.WriteString(")\n")
	}
	b.WriteString("\n// Name returns the name of a GUID the table holds.\nfunc Name(guid uint64) (string, bool) {\n\tswitch guid {\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "\tcase %s:\n\t\treturn %q, true\n", r.name, r.name)
	}
	b.WriteString("\t}\n\treturn \"\", false\n}\n")
	src, err := format.Source(b.Bytes())
	if err != nil {
		return fmt.Errorf("generated package: %w", err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(outDir, "guidname_gen.go"), src, 0o644)
}

// wrap makes a line comment of text, broken before column 120.
func wrap(text, indent string) string {
	var b strings.Builder
	line := indent + "//"
	for _, w := range strings.Fields(text) {
		if len(line)+1+len(w) > 120 && line != indent+"//" {
			b.WriteString(line + "\n")
			line = indent + "//"
		}
		line += " " + w
	}
	return b.String() + line + "\n"
}

// goPackage is what go list says of a package of the module.
type goPackage struct {
	ImportPath, Dir, Name              string
	GoFiles, TestGoFiles, XTestGoFiles []string
}

// world is one type-check of the whole module. The two checks share the parsed files, so a node of one is a node of
// the other.
type world struct {
	l        *loader
	plain    map[string]*types.Package
	info     *types.Info
	errs     []error
	testErrs []error
}

type loader struct {
	fset  *token.FileSet
	pkgs  map[string]*goPackage
	files map[string]*ast.File
	std   types.Importer
}

func (l *loader) parse(p *goPackage, names []string) ([]*ast.File, error) {
	var out []*ast.File
	for _, n := range names {
		path := filepath.Join(p.Dir, n)
		f, ok := l.files[path]
		if !ok {
			var err error
			if f, err = parser.ParseFile(l.fset, path, nil, parser.ParseComments); err != nil {
				return nil, err
			}
			l.files[path] = f
		}
		out = append(out, f)
	}
	return out, nil
}

func newWorld(l *loader) *world {
	return &world{l: l, plain: map[string]*types.Package{}, info: &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
		Implicits: map[ast.Node]types.Object{},
	}}
}

type importFunc func(string) (*types.Package, error)

func (f importFunc) Import(path string) (*types.Package, error) { return f(path) }

// check type-checks a package. An error of a test's check is kept apart: a test sees its package with the tests
// beside the plain package its dependencies import (go test builds those dependencies again; this does not), so the
// two disagree on types where the test passes one's value to the other.
func (w *world) check(path string, files []*ast.File, imp types.Importer, test bool) *types.Package {
	conf := types.Config{Importer: imp, Error: func(err error) {
		if test {
			w.testErrs = append(w.testErrs, err)
		} else {
			w.errs = append(w.errs, err)
		}
	}}
	pkg, _ := conf.Check(path, w.l.fset, files, w.info)
	return pkg
}

func (w *world) importPlain(path string) (*types.Package, error) {
	if pkg, ok := w.plain[path]; ok {
		return pkg, nil
	}
	p, ok := w.l.pkgs[path]
	if !ok {
		return w.l.std.Import(path)
	}
	if len(p.GoFiles) == 0 { // a folder of tests only
		pkg := types.NewPackage(path, p.Name)
		w.plain[path] = pkg
		return pkg, nil
	}
	files, err := w.l.parse(p, p.GoFiles)
	if err != nil {
		return nil, err
	}
	pkg := w.check(path, files, importFunc(w.importPlain), false)
	w.plain[path] = pkg
	return pkg, nil
}

// checkAll checks every package of the module, its in-package tests and its external tests.
func (w *world) checkAll() error {
	paths := make([]string, 0, len(w.l.pkgs))
	for path := range w.l.pkgs {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		p := w.l.pkgs[path]
		if _, err := w.importPlain(path); err != nil {
			return err
		}
		withTests := w.plain[path]
		if len(p.TestGoFiles) > 0 {
			files, err := w.l.parse(p, append(append([]string{}, p.GoFiles...), p.TestGoFiles...))
			if err != nil {
				return err
			}
			withTests = w.check(path, files, importFunc(w.importPlain), true)
		}
		if len(p.XTestGoFiles) > 0 {
			files, err := w.l.parse(p, p.XTestGoFiles)
			if err != nil {
				return err
			}
			w.check(path+"_test", files, importFunc(func(ip string) (*types.Package, error) {
				if ip == path {
					return withTests, nil
				}
				return w.importPlain(ip)
			}), true)
		}
	}
	return nil
}

// constant is a GUID constant of the code that has a row.
type constant struct {
	key      string // package path and name
	name     string
	spec     *ast.ValueSpec
	decl     *ast.GenDecl
	file     string
	row      row
	comments []*ast.CommentGroup // the comments that go to its row: its line comment, and its doc when docGoes
	docGoes  bool                // its doc starts with its name: the doc is the GUID's and goes to the row
	inner    ast.Expr            // the guidname constant a conversion value converts, nil for any other value
	typ      types.Type          // nil: untyped
	remove   bool                // it goes and its uses take the row's name
}

// use is a use of a constant that goes: the identifier, or the selector pkg.Name.
type use struct {
	expr ast.Expr
	file string
	c    *constant
	pkg  *types.Package // the package the use is in
}

type edit struct {
	start, end int
	text       string
}

func refactor(rows []row, dry bool) error {
	byGUID := map[uint64]row{}
	for _, r := range rows {
		byGUID[r.guid] = r
	}
	l, err := load()
	if err != nil {
		return err
	}
	w1 := newWorld(l)
	if err := w1.checkAll(); err != nil {
		return err
	}
	if len(w1.errs) > 0 {
		for i, e := range w1.errs {
			if i < 10 {
				fmt.Fprintln(os.Stderr, e)
			}
		}
		return fmt.Errorf("the module does not type-check (%d errors)", len(w1.errs))
	}
	fmt.Printf("type-check errors of tests (their package seen twice): %d\n", len(w1.testErrs))
	files := make([]string, 0, len(l.files))
	for path := range l.files {
		if rewritable(path) {
			files = append(files, path)
		}
	}
	sort.Strings(files)

	// The GUID constants with a row (a literal, a guidname constant or a conversion of one as their value), and the
	// literals that are their values.
	byName := map[string]int{}
	for i, r := range rows {
		byName[r.name] = i
	}
	consts := map[string]*constant{}
	valueLits := map[*ast.BasicLit]bool{}
	for _, path := range files {
		f := l.files[path]
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				continue
			}
			for _, s := range g.Specs {
				v := s.(*ast.ValueSpec)
				if len(v.Names) != 1 || len(v.Values) != 1 {
					continue
				}
				r, lit, inner, ok := rowOf(w1.info, v.Values[0], byGUID, byName, rows)
				obj, _ := w1.info.Defs[v.Names[0]].(*types.Const)
				if !ok || obj == nil || obj.Parent() != obj.Pkg().Scope() {
					continue
				}
				// The comments of the GUID go to its row: its line comment, and a doc that starts with its name. Any other
				// doc (a section's, a group's) is the code's and stays where it is.
				doc := v.Doc
				if !g.Lparen.IsValid() {
					doc = g.Doc
				}
				comments := []*ast.CommentGroup{v.Comment}
				docGoes := doc != nil && namesFirst(doc, obj.Name(), r)
				if docGoes {
					comments = append(comments, doc)
				}
				c := &constant{key: obj.Pkg().Path() + "." + obj.Name(), name: obj.Name(), spec: v, decl: g, file: path, row: r,
					comments: comments, docGoes: docGoes, inner: inner, remove: true}
				if b, untyped := obj.Type().(*types.Basic); !untyped || b.Info()&types.IsUntyped == 0 {
					c.typ = obj.Type()
				}
				consts[c.key] = c
				if lit != nil {
					valueLits[lit] = true
				}
			}
		}
	}

	// Every constant goes, its name and its comments with it: a comment its row's note lacks is added to the note, so the
	// table keeps what the code said of the GUID. A test's constant with such a comment stays: the comment is about the
	// test (chargeHero: the hero whose charge the test presses), not the GUID.
	notes := 0
	for _, k := range sortedKeys(consts) {
		c := consts[k]
		i := byName[c.row.name]
		missing := missingFromNote(c.comments, c.name, rows[i])
		if strings.HasSuffix(c.file, "_test.go") && len(missing) > 0 {
			c.remove = false
			continue
		}
		for _, text := range missing {
			if rows[i].note != "" {
				rows[i].note += "; "
			}
			rows[i].note += text
			notes++
			if dry {
				fmt.Printf("  note %s += %q (%s)\n", c.row.name, text, filepath.ToSlash(c.file))
			}
		}
		c.row = rows[i]
	}
	if notes > 0 && !dry {
		if err := writeTable(tablePath, rows); err != nil {
			return err
		}
		if err := writePackage(rows); err != nil {
			return err
		}
	}

	// The uses of the constants that go.
	goingSpecs := map[*ast.ValueSpec]bool{}
	for _, c := range consts {
		goingSpecs[c.spec] = c.remove
	}
	var uses []use
	usedImports := map[string]map[*types.PkgName]int{} // file -> import -> uses of it the rewrite keeps
	all := make([]string, 0, len(l.files))
	for path := range l.files {
		all = append(all, path)
	}
	sort.Strings(all)
	for _, path := range all {
		f := l.files[path]
		counts := map[*types.PkgName]int{}
		usedImports[path] = counts
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.ValueSpec:
				if goingSpecs[x] {
					return false // a constant that goes: its value's import uses go with it
				}
			case *ast.SelectorExpr:
				id, ok := x.X.(*ast.Ident)
				if !ok {
					return true
				}
				pn, ok := w1.info.Uses[id].(*types.PkgName)
				if !ok {
					return true
				}
				if c := removed(consts, w1.info.Uses[x.Sel]); c != nil {
					uses = append(uses, use{x, path, c, pn.Pkg()})
					return false
				}
				counts[pn]++
				return false
			case *ast.Ident:
				if c := removed(consts, w1.info.Uses[x]); c != nil {
					obj := w1.info.Uses[x]
					uses = append(uses, use{x, path, c, obj.Pkg()})
				}
			}
			return true
		})
	}

	for _, u := range uses {
		if !rewritable(u.file) {
			return fmt.Errorf("%s uses %s, and the rewrite does not touch that file", u.file, u.c.key)
		}
	}

	// The second check: the constants that go are untyped, as the guidname constants are. A use whose type differs
	// from the first check's keeps it with a conversion.
	types0 := map[*constant]ast.Expr{}
	values0 := map[*constant]ast.Expr{}
	for _, c := range consts {
		if c.remove {
			types0[c], values0[c] = c.spec.Type, c.spec.Values[0]
			c.spec.Type = nil
			if c.inner != nil {
				c.spec.Values[0] = c.inner
			}
		}
	}
	w2 := newWorld(l)
	err = w2.checkAll()
	for c, t := range types0 { // the edits below take the specs' places from the source as written
		c.spec.Type, c.spec.Values[0] = t, values0[c]
	}
	if err != nil {
		return err
	}
	parents := map[ast.Node]ast.Node{}
	for _, path := range files {
		var stack []ast.Node
		ast.Inspect(l.files[path], func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			if len(stack) > 0 {
				parents[n] = stack[len(stack)-1]
			}
			stack = append(stack, n)
			return true
		})
	}

	edits := map[string][]edit{}
	needImport := map[string]bool{}
	extraImports := map[string]map[string]bool{} // file -> import paths a conversion needs
	add := func(path string, n ast.Node, text string) {
		edits[path] = append(edits[path], edit{l.fset.Position(n.Pos()).Offset, l.fset.Position(n.End()).Offset, text})
	}
	wraps := 0
	for _, u := range uses {
		text := outName + "." + u.c.row.name
		if u.c.typ != nil && !sameType(w2.info.Types[u.expr].Type, u.c.typ) && !isConversion(w1.info, parents[u.expr]) {
			typeText := types.TypeString(u.c.typ, func(p *types.Package) string {
				if p.Path() == u.pkg.Path() {
					return ""
				}
				if extraImports[u.file] == nil {
					extraImports[u.file] = map[string]bool{}
				}
				extraImports[u.file][p.Path()] = true
				if name := importName(l.files[u.file], p); name != "" {
					return name
				}
				return p.Name()
			})
			text = typeText + "(" + text + ")"
			wraps++
		}
		add(u.file, u.expr, text)
		needImport[u.file] = true
	}
	inline := map[string]int{}
	for _, path := range files {
		ast.Inspect(l.files[path], func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.INT || !guidLiteral.MatchString(lit.Value) {
				return true
			}
			gv, _ := strconv.ParseUint(lit.Value[2:], 16, 64)
			r, ok := byGUID[gv]
			if !ok {
				return true
			}
			if valueLits[lit] {
				if c := constOfLiteral(consts, lit); c != nil && c.remove {
					return true
				}
			} else {
				inline[r.name]++
			}
			add(path, lit, outName+"."+r.name)
			needImport[path] = true
			return true
		})
	}
	removedCount := 0
	goneByDecl := map[*ast.GenDecl][]*constant{}
	for _, c := range consts {
		if c.remove {
			removedCount++
			goneByDecl[c.decl] = append(goneByDecl[c.decl], c)
		}
	}
	for g, cs := range goneByDecl {
		if len(cs) == len(g.Specs) {
			e, err := removeDecl(l, g, cs)
			if err != nil {
				return err
			}
			edits[cs[0].file] = append(edits[cs[0].file], e)
			continue
		}
		for _, c := range cs {
			edits[c.file] = append(edits[c.file], removeSpec(l, c))
		}
	}
	kept := len(consts) - removedCount

	keys := make([]string, 0, len(consts))
	for k := range consts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Printf("GUID constants with a row: %d (%d go, %d stay with the row's name as value); uses moved: %d (%d with a "+
		"conversion); inline literals named: %d\n", len(consts), removedCount, kept, len(uses), wraps, sum(inline))
	if dry {
		for _, k := range keys {
			c := consts[k]
			verb := "stays ="
			if c.remove {
				verb = "goes ->"
			}
			fmt.Printf("  %s %s %s\n", k, verb, c.row.name)
		}
		names := make([]string, 0, len(inline))
		for n := range inline {
			names = append(names, n)
		}
		sort.Strings(names)
		fmt.Println("inline literals named:")
		for _, n := range names {
			fmt.Printf("  %s %d\n", n, inline[n])
		}
		fmt.Printf("type-check errors with the constants untyped: %d (tests %d)\n", len(w2.errs), len(w2.testErrs))
		for _, e := range w2.errs {
			fmt.Println("  ", e)
		}
		return nil
	}

	changed := 0
	for _, path := range files {
		es := edits[path]
		if len(es) == 0 {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		f := l.files[path]
		es = append(es, importEdits(l, f, w1.info, usedImports[path], uses, path, needImport[path], extraImports[path])...)
		out, err := apply(src, es)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		formatted, err := format.Source(out)
		if err != nil {
			return fmt.Errorf("%s: rewritten file does not parse: %w", path, err)
		}
		if err := os.WriteFile(path, formatted, 0o644); err != nil {
			return err
		}
		changed++
	}
	fmt.Printf("files rewritten: %d\n", changed)
	return nil
}

// sameType compares types of the two checks by their names, package paths and all: the checks make their own packages.
func sameType(a, b types.Type) bool {
	if a == nil || b == nil {
		return false
	}
	path := func(p *types.Package) string { return p.Path() }
	return types.TypeString(a, path) == types.TypeString(b, path)
}

func sum(m map[string]int) int {
	t := 0
	for _, n := range m {
		t += n
	}
	return t
}

func load() (*loader, error) {
	out, err := exec.Command("go", "list", "-json", "./...").Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	l := &loader{fset: token.NewFileSet(), pkgs: map[string]*goPackage{}, files: map[string]*ast.File{}}
	l.std = importer.ForCompiler(l.fset, "source", nil)
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p goPackage
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		l.pkgs[p.ImportPath] = &p
	}
	return l, nil
}

// rewritable says whether the rewrite may touch a file: not generated code and not the names package.
func rewritable(path string) bool {
	slash := filepath.ToSlash(path)
	return !strings.HasSuffix(slash, "_gen.go") && !strings.Contains(slash, "/"+outDir+"/") &&
		!strings.Contains(slash, "/internal/game/stu/stuname/") && !strings.Contains(slash, "/tools/guidrefactor/")
}

// rowOf is the row a constant's value names: a GUID literal with a row, a guidname constant, or a conversion of one
// (inner, the converted constant). lit is the value when it is a literal.
func rowOf(info *types.Info, value ast.Expr, byGUID map[uint64]row, byName map[string]int, rows []row) (r row, lit *ast.BasicLit, inner ast.Expr, ok bool) {
	if x, isLit := value.(*ast.BasicLit); isLit {
		if !guidLiteral.MatchString(x.Value) {
			return row{}, nil, nil, false
		}
		gv, _ := strconv.ParseUint(x.Value[2:], 16, 64)
		r, ok = byGUID[gv]
		return r, x, nil, ok
	}
	if call, isCall := value.(*ast.CallExpr); isCall && len(call.Args) == 1 && isConversion(info, call) {
		r, _, _, ok = rowOf(info, call.Args[0], byGUID, byName, rows)
		_, named := call.Args[0].(*ast.SelectorExpr)
		return r, nil, call.Args[0], ok && named
	}
	sel, isSel := value.(*ast.SelectorExpr)
	if !isSel {
		return row{}, nil, nil, false
	}
	id, isIdent := sel.X.(*ast.Ident)
	if !isIdent {
		return row{}, nil, nil, false
	}
	pn, isPkg := info.Uses[id].(*types.PkgName)
	if !isPkg || pn.Imported().Path() != outPath {
		return row{}, nil, nil, false
	}
	i, known := byName[sel.Sel.Name]
	if !known {
		return row{}, nil, nil, false
	}
	return rows[i], nil, nil, true
}

// missingFromNote are the comments of a constant its row's note lacks, the constant's name read as the row's (the table
// takes a doc that starts with the constant's name as the note), each as one line of text.
func missingFromNote(comments []*ast.CommentGroup, name string, r row) []string {
	note := strings.Join(strings.Fields(r.note), " ")
	var out []string
	for _, c := range comments {
		if c == nil {
			continue
		}
		text := strings.Join(strings.Fields(c.Text()), " ")
		if rest, ok := strings.CutPrefix(text, name); ok && (rest == "" || !isIdentByte(rest[0])) {
			text = r.name + rest
		}
		if text != "" && !strings.Contains(note, text) && !slices.Contains(out, text) {
			out = append(out, text)
			note += " " + text
		}
	}
	return out
}

func sortedKeys(m map[string]*constant) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// writeTable writes the table back with the notes the rewrite added.
func writeTable(path string, rows []row) error {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.Write([]string{"guid", "name", "note"})
	for _, r := range rows {
		w.Write([]string{fmt.Sprintf("0x%016X", r.guid), r.name, r.note})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}

func isIdentByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func removed(consts map[string]*constant, obj types.Object) *constant {
	c, ok := obj.(*types.Const)
	if !ok || c.Pkg() == nil || c.Parent() != c.Pkg().Scope() {
		return nil
	}
	if k, ok := consts[c.Pkg().Path()+"."+c.Name()]; ok && k.remove {
		return k
	}
	return nil
}

func constOfLiteral(consts map[string]*constant, lit *ast.BasicLit) *constant {
	for _, c := range consts {
		if c.spec.Values[0] == lit {
			return c
		}
	}
	return nil
}

// isConversion says whether a node is a conversion T(x), which gives the use its type whatever it was.
func isConversion(info *types.Info, n ast.Node) bool {
	call, ok := n.(*ast.CallExpr)
	return ok && len(call.Args) == 1 && info.Types[call.Fun].IsType()
}

// importName is the name a file imports a package under, or "" when it does not import it.
func importName(f *ast.File, p *types.Package) string {
	for _, s := range f.Imports {
		path, _ := strconv.Unquote(s.Path.Value)
		if path != p.Path() {
			continue
		}
		if s.Name != nil {
			return s.Name.Name
		}
		return p.Name()
	}
	return ""
}

// removeSpec deletes a constant's spec with its comments.
func removeSpec(l *loader, c *constant) edit {
	start, end := c.spec.Pos(), c.spec.End()
	if c.spec.Doc != nil && c.docGoes {
		start = c.spec.Doc.Pos()
	}
	if c.spec.Comment != nil {
		end = c.spec.Comment.End()
	}
	return edit{l.fset.Position(start).Offset, l.fset.Position(end).Offset, ""}
}

// removeDecl deletes a declaration whose every constant goes (cs), with its line comment. The docs that stay (not the
// GUIDs', so the code's: the declaration's own, unless it went to the row, and its specs') stay in the code where the
// declaration was.
func removeDecl(l *loader, g *ast.GenDecl, cs []*constant) (edit, error) {
	start, end := g.Pos(), g.End()
	if g.Doc != nil && !g.Lparen.IsValid() && cs[0].docGoes {
		start = g.Doc.Pos()
	}
	if last := g.Specs[len(g.Specs)-1].(*ast.ValueSpec); !g.Lparen.IsValid() && last.Comment != nil {
		end = last.Comment.End()
	}
	var kept []string
	if g.Lparen.IsValid() {
		src, err := os.ReadFile(cs[0].file)
		if err != nil {
			return edit{}, err
		}
		for _, c := range cs {
			if d := c.spec.Doc; d != nil && !c.docGoes {
				kept = append(kept, string(src[l.fset.Position(d.Pos()).Offset:l.fset.Position(d.End()).Offset]))
			}
		}
	}
	return edit{l.fset.Position(start).Offset, l.fset.Position(end).Offset, strings.Join(kept, "\n")}, nil
}

// namesFirst says whether a doc is the GUID's: it starts with the constant's name or the row's.
func namesFirst(doc *ast.CommentGroup, name string, r row) bool {
	text := strings.TrimSpace(doc.Text())
	for _, n := range []string{name, r.name} {
		if rest, ok := strings.CutPrefix(text, n); ok && (rest == "" || !isIdentByte(rest[0])) {
			return true
		}
	}
	return false
}

// importEdits drops the imports whose every use the rewrite moves to guidname and adds the guidname import and the
// imports a conversion needs.
func importEdits(l *loader, f *ast.File, info *types.Info, kept map[*types.PkgName]int, uses []use, path string,
	need bool, extra map[string]bool) []edit {
	var es []edit
	moved := map[*types.PkgName]int{}
	for _, u := range uses {
		if u.file != path {
			continue
		}
		if sel, ok := u.expr.(*ast.SelectorExpr); ok {
			if pn, ok := info.Uses[sel.X.(*ast.Ident)].(*types.PkgName); ok {
				moved[pn]++
			}
		}
	}
	var dropped []*ast.ImportSpec
	for _, s := range f.Imports {
		var pn *types.PkgName
		if s.Name != nil {
			pn, _ = info.Defs[s.Name].(*types.PkgName)
		} else {
			pn, _ = info.Implicits[s].(*types.PkgName)
		}
		if pn == nil {
			// Implicits is not recorded: find the PkgName by the uses that were moved.
			ip, _ := strconv.Unquote(s.Path.Value)
			for p := range moved {
				if p.Imported().Path() == ip {
					pn = p
				}
			}
		}
		if pn == nil || moved[pn] == 0 || kept[pn] > 0 || extra[pn.Imported().Path()] {
			continue
		}
		dropped = append(dropped, s)
		es = append(es, edit{l.fset.Position(s.Pos()).Offset, l.fset.Position(s.End()).Offset, ""})
	}
	have := map[string]bool{}
	for _, s := range f.Imports {
		ip, _ := strconv.Unquote(s.Path.Value)
		have[ip] = true
	}
	var add []string
	if need && !have[outPath] {
		add = append(add, outPath)
	}
	for ip := range extra {
		if !have[ip] {
			add = append(add, ip)
		}
	}
	sort.Strings(add)
	if len(add) == 0 {
		return es
	}
	var lines strings.Builder
	for _, ip := range add {
		lines.WriteString("\t" + strconv.Quote(ip) + "\n")
	}
	var block *ast.GenDecl
	for _, d := range f.Decls {
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.IMPORT && g.Lparen.IsValid() {
			block = g
		}
	}
	if block == nil {
		// A file of one unparenthesized import gets a block: that import, then the new ones (a group of their own after
		// the standard library); when that import goes, the new ones take its place.
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.IMPORT {
				s := g.Specs[0].(*ast.ImportSpec)
				from, to := l.fset.Position(s.Pos()).Offset, l.fset.Position(s.End()).Offset
				if isDropped(dropped, s) {
					for i := range es {
						if es[i].start == from && es[i].end == to {
							es[i].text = "(\n" + lines.String() + ")"
						}
					}
					return es
				}
				ip, _ := strconv.Unquote(s.Path.Value)
				sep := "\n"
				if strings.HasPrefix(ip, "openwatch/") {
					sep = ""
				}
				return append(es, edit{from, from, "(\n\t"}, edit{to, to, "\n" + sep + lines.String() + ")"})
			}
		}
		at := l.fset.Position(f.Name.End()).Offset
		return append(es, edit{at, at, "\n\nimport (\n" + lines.String() + ")\n"})
	}
	at := l.fset.Position(block.Rparen).Offset
	// The import joins the last group when that group is the module's; else it makes a group of its own.
	last := block.Specs[len(block.Specs)-1].(*ast.ImportSpec)
	lastPath, _ := strconv.Unquote(last.Path.Value)
	if !strings.HasPrefix(lastPath, "openwatch/") || isDropped(dropped, last) && !moduleGroup(block, dropped) {
		return append(es, edit{at, at, "\n" + lines.String()})
	}
	return append(es, edit{at, at, lines.String()})
}

// lineEnd is the offset after the newline that ends the line starting at i, or i at the end of src.
func lineEnd(src []byte, i int) int {
	if j := bytes.IndexByte(src[i:], '\n'); j >= 0 {
		return i + j + 1
	}
	return i
}

// blankBefore says whether the line before the one starting at s is blank.
func blankBefore(src []byte, s int) bool {
	if s < 2 {
		return false
	}
	k := bytes.LastIndexByte(src[:s-1], '\n')
	return len(bytes.TrimSpace(src[k+1:s-1])) == 0
}

func isDropped(dropped []*ast.ImportSpec, s *ast.ImportSpec) bool {
	for _, d := range dropped {
		if d == s {
			return true
		}
	}
	return false
}

// moduleGroup says whether the block keeps an import of the module after the drops.
func moduleGroup(block *ast.GenDecl, dropped []*ast.ImportSpec) bool {
	for _, s := range block.Specs {
		is := s.(*ast.ImportSpec)
		p, _ := strconv.Unquote(is.Path.Value)
		if strings.HasPrefix(p, "openwatch/") && !isDropped(dropped, is) {
			return true
		}
	}
	return false
}

// apply makes the edits, widening a deletion to its whole lines when nothing else is on them.
func apply(src []byte, es []edit) ([]byte, error) {
	for i, e := range es {
		if e.text != "" || e.start == e.end {
			continue
		}
		s, t := e.start, e.end
		for s > 0 && (src[s-1] == ' ' || src[s-1] == '\t') {
			s--
		}
		for t < len(src) && (src[t] == ' ' || src[t] == '\t' || src[t] == '\r') {
			t++
		}
		if (s == 0 || src[s-1] == '\n') && t < len(src) && src[t] == '\n' {
			t++
			// A blank line after the deletion goes too when the line before is blank or opens a block.
			before := bytes.TrimRight(src[:s], " \t\r")
			next := lineEnd(src, t)
			opens := len(before) == 0 || before[len(before)-1] == '(' || before[len(before)-1] == '{'
			if next > t && len(bytes.TrimSpace(src[t:next])) == 0 && (opens || blankBefore(src, s)) {
				t = next
			}
			es[i].start, es[i].end = s, t
		}
	}
	sort.Slice(es, func(i, j int) bool { return es[i].start < es[j].start })
	var b bytes.Buffer
	at := 0
	for _, e := range es {
		if e.start < at {
			return nil, fmt.Errorf("edits overlap at byte %d", e.start)
		}
		b.Write(src[at:e.start])
		b.WriteString(e.text)
		at = e.end
	}
	b.Write(src[at:])
	return b.Bytes(), nil
}
