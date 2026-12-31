// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package admin

import (
	"fmt"
	"slices"
	"strings"
)

// ArgDoc tells a client what one argument of an act is for.
type ArgDoc struct {
	Name     string `json:"name"`
	Optional bool   `json:"optional"`
	About    string `json:"about"`
}

// ActDoc tells a client what an act does and which arguments it reads.
type ActDoc struct {
	Name    string   `json:"name"`
	About   string   `json:"about"`
	Audited bool     `json:"audited"` // taken from the registration, whatever the caller of Describe wrote
	Args    []ArgDoc `json:"args"`
}

// Describe gives every registered act its description. The descriptions are a table in the code, so a gap or a double entry
// in it is a programmer's mistake: it panics, which stops the start, and names the act.
func (s *Server) Describe(docs []ActDoc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, doc := range docs {
		h := s.acts[doc.Name]
		switch {
		case h == nil:
			panic(fmt.Sprintf("admin: the act %q is described but not registered", doc.Name))
		case h.doc != nil:
			panic(fmt.Sprintf("admin: the act %q is described twice", doc.Name))
		case doc.About == "":
			panic(fmt.Sprintf("admin: the description of the act %q says nothing about it", doc.Name))
		}
		doc.Audited = h.audited
		doc.Args = append([]ArgDoc{}, doc.Args...) // a copy, and [] in JSON for an act without arguments
		h.doc = &doc
	}
	var bare []string
	for name, h := range s.acts {
		if h.doc == nil {
			bare = append(bare, name)
		}
	}
	if len(bare) > 0 {
		slices.Sort(bare)
		panic("admin: acts without a description: " + strings.Join(bare, ", "))
	}
}

// Acts are the descriptions of all acts, by name. An act that is not described yet has only its name and whether it is audited.
func (s *Server) Acts() []ActDoc {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ActDoc, 0, len(s.acts))
	for name, h := range s.acts {
		doc := ActDoc{Name: name, Audited: h.audited, Args: []ArgDoc{}}
		if h.doc != nil {
			doc = *h.doc
		}
		out = append(out, doc)
	}
	slices.SortFunc(out, func(a, b ActDoc) int { return strings.Compare(a.Name, b.Name) })
	return out
}
