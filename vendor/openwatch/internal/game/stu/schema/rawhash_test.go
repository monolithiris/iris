// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package schema

import (
	"fmt"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// rawFieldHash is a field written by its hash, as the decoder names a field the type table does not name.
var rawFieldHash = regexp.MustCompile(`\bm_([0-9A-Fa-f]{8})\b`)

// literal is one string literal of the module's Go source.
type literal struct {
	at   string // file:line, relative to the module root
	text string
}

// moduleLiterals are the string literals of every .go file of the module, tests included (testdata, local and dot
// directories skipped).
func moduleLiterals(t *testing.T) []literal {
	t.Helper()
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("no module root at %s: %v", root, err)
	}
	var out []literal
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "local") {
				return filepath.SkipDir
			}
			return nil
		}
		// stuhash keeps the hash form for the casc packages, and the label tests feed hashes to Label
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "label_test.go") || filepath.Base(filepath.Dir(path)) == "stuhash" {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		fset := token.NewFileSet()
		file := fset.AddFile(path, -1, len(src))
		var s scanner.Scanner
		s.Init(file, src, nil, 0)
		for {
			pos, tok, lit := s.Scan()
			if tok == token.EOF {
				break
			}
			if tok != token.STRING {
				continue
			}
			text, err := strconv.Unquote(lit)
			if err != nil {
				text = lit
			}
			out = append(out, literal{fmt.Sprintf("%s:%d", rel, fset.Position(pos).Line), text})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// fieldForms are, per field hash, the name the type table gives it in the classes that name it, and the classes that keep it
// raw (m_<hash>).
func fieldForms(r *Registry) (named map[uint32]string, rawIn map[uint32][]string) {
	named = map[uint32]string{}
	rawIn = map[uint32][]string{}
	for _, c := range r.Classes {
		for _, f := range c.Fields {
			if f.Name == fmt.Sprintf("m_%08X", f.Hash) {
				rawIn[f.Hash] = append(rawIn[f.Hash], c.Name)
			} else {
				named[f.Hash] = f.Name
			}
		}
	}
	return named, rawIn
}

// Catches (p110_hashsweep): a read of a field by its hash ("m_out_Var", "m_spread", "m_nodes") when every class that
// declares the field names it (m_out_Var, m_spread, m_nodes): the decoder keys a field by the name the type table gives it in
// its class (graphmap writes f.Name), so the read can never hit. Baptiste's chase never re-entered, every burst's spread was 0
// and every blend-set expression condition lost its nodes. Every string literal of every .go file of the module is checked, tests included
// (a fixture keyed by the hash tests data that cannot occur).
func TestNoFieldIsReadByAHashTheTypeTableNames(t *testing.T) {
	t.Parallel()
	r, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	named, rawIn := fieldForms(r)
	var bad []string
	for _, l := range moduleLiterals(t) {
		if !strings.Contains(l.text, "m_") {
			continue
		}
		for _, m := range rawFieldHash.FindAllStringSubmatch(l.text, -1) {
			h, _ := strconv.ParseUint(m[1], 16, 32)
			if name, ok := named[uint32(h)]; ok && len(rawIn[uint32(h)]) == 0 {
				bad = append(bad, fmt.Sprintf("%s: m_%s is %s in every class that declares it", l.at, m[1], name))
			}
		}
	}
	if len(bad) > 0 {
		t.Fatalf("%d field reads by a hash the data never carries (read the name instead):\n%s", len(bad), strings.Join(bad, "\n"))
	}
}

// Catches (p110_hashsweep2): a field hash named in some classes and kept raw (or named otherwise) in others. The decoder keys a
// field by the name its class gives it, so code that reads o["m_entity"] of a class keeping the hash raw can never hit.
// Earlier schema definitions had inconsistent labels (m_entity raw in STUConfigVarGetEntityTeleportIndex, m_targets in
// STUStatescriptActionSchedulePhysicsRelaxation, m_text in STUStatescriptActionPrintChatError); each field hash must map to
// a single consistent name across all classes.
func TestEveryFieldHashHasOneName(t *testing.T) {
	t.Parallel()
	r, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	names := map[uint32]map[string][]string{} // hash -> name -> classes
	for _, c := range r.Classes {
		for _, f := range c.Fields {
			if names[f.Hash] == nil {
				names[f.Hash] = map[string][]string{}
			}
			names[f.Hash][f.Name] = append(names[f.Hash][f.Name], c.Name)
		}
	}
	var bad []string
	for h, by := range names {
		if len(by) > 1 {
			bad = append(bad, fmt.Sprintf("%08X: %v", h, by))
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Fatalf("%d field hashes with more than one name:\n%s", len(bad), strings.Join(bad, "\n"))
	}
}
