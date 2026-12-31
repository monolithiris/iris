// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package guidname

import (
	"strconv"
	"strings"
	"sync/atomic"
)

// graphNamer is the namer SetGraphNamer gave Label.
var graphNamer atomic.Pointer[func(index int) (string, bool)]

// SetGraphNamer gives Label the server's names of the graphs, by index, from the game data it loaded (the names are the
// install's, so the table holds none); nil takes them away. The namer is called from the log's writer, any number of
// times, so it must be safe for concurrent use.
func SetGraphNamer(name func(index int) (string, bool)) {
	if name == nil {
		graphNamer.Store(nil)
		return
	}
	graphNamer.Store(&name)
}

// Label is line with the table's name after each asset GUID it holds that the table names. After "message " a hex
// number is a game message, its index when it has eight digits or fewer ("game message 1361 (PickHero)"); after "hero "
// one is a hero the same way ("hero 2E000000000006E (Soldier76)"); after "graph " one is a graph, named by
// SetGraphNamer or the table ("graph 0B92 (Shooter)"); any other number of 15 or 16 hex digits is a whole GUID
// ("0240000000001361 (MessagePickHero)"). The number stays, so a search for it still finds the line. A line with no
// named GUID comes back as it is.
func Label(line []byte) []byte {
	var out []byte
	last := 0
	for i := 0; i < len(line); i++ {
		if i > 0 && word(line[i-1]) {
			continue
		}
		digits := i
		if i+2 < len(line) && line[i] == '0' && (line[i+1] == 'x' || line[i+1] == 'X') {
			digits = i + 2
		}
		end := digits
		for end < len(line) && end-digits < 17 && hexDigit(line[end]) {
			end++
		}
		if end == digits || end-digits > 16 || end < len(line) && word(line[end]) {
			continue
		}
		name := nameAt(line[:i], string(line[digits:end]))
		if name == "" {
			continue
		}
		out = append(append(append(append(out, line[last:end]...), " ("...), name...), ')')
		last = end
		i = end - 1
	}
	if out == nil {
		return line
	}
	return append(out, line[last:]...)
}

// nameAt is the name of the GUID a hex number stands for, the words before it giving its kind, or "".
func nameAt(before []byte, digits string) string {
	v, err := strconv.ParseUint(digits, 16, 64)
	if err != nil {
		return ""
	}
	for _, k := range [...]struct {
		word, prefix string
		base         uint64
	}{{"message ", "Message", TypeMessage}, {"hero ", "Hero", TypeHero}, {"graph ", "Graph", TypeGraph}} {
		if !after(before, k.word) {
			continue
		}
		if len(digits) <= 8 {
			v |= k.base
		}
		if namer := graphNamer.Load(); namer != nil && k.base == TypeGraph && v&^0xFFFFFFFF == TypeGraph {
			if name, ok := (*namer)(int(v & 0xFFFFFFFF)); ok {
				return name
			}
		}
		if name, ok := Name(v); ok && strings.HasPrefix(name, k.prefix) && name != "Type"+k.prefix {
			return strings.TrimPrefix(name, k.prefix)
		}
		return ""
	}
	if len(digits) < 15 {
		return ""
	}
	name, _ := Name(v)
	return name
}

// after says whether text ends with the word w (w ends with its space).
func after(text []byte, w string) bool {
	n := len(text) - len(w)
	return n >= 0 && string(text[n:]) == w && (n == 0 || !word(text[n-1]))
}

func hexDigit(c byte) bool {
	return '0' <= c && c <= '9' || 'A' <= c && c <= 'F' || 'a' <= c && c <= 'f'
}

func word(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}
