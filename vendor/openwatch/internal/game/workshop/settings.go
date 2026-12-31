// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var errSettingsLimit = errors.New("workshop settings limit exceeded")

// SettingsBlock is a block of a text export's `settings` (ParseText skips it): its name ("main", "lobby", "Elimination",
// "disabled maps", "Team 1"), its lines in order (an option "Key: Value", or a bare map or hero name), and the blocks
// inside it. The top block is named "settings"; a top-level `extensions` block of the export is one of its blocks.
type SettingsBlock struct {
	Name   string
	Lines  []string
	Blocks []*SettingsBlock
}

// SettingsOption is a line split at its first colon, the value unquoted; false for a line with none.
func SettingsOption(line string) (key, value string, ok bool) {
	key, value, ok = strings.Cut(line, ":")
	if !ok {
		return "", "", false
	}
	value = strings.TrimSpace(value)
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		if s, err := strconv.Unquote(value); err == nil {
			value = s
		} else {
			value = value[1 : len(value)-1]
		}
	}
	return strings.TrimSpace(key), value, true
}

// Block is the block of that name inside b (case does not count); nil for none.
func (b *SettingsBlock) Block(name string) *SettingsBlock {
	if b == nil {
		return nil
	}
	for _, c := range b.Blocks {
		if strings.EqualFold(c.Name, name) {
			return c
		}
	}
	return nil
}

// ParseSettings reads the top-level settings and extensions of an English export.
func ParseSettings(src string) (*SettingsBlock, error) {
	return parseSettings(src, &textLocale{grammar: englishTextGrammar})
}

// ParseSettings reads the top-level settings and extensions using the install's language assets.
func (n *Names) ParseSettings(src string) (*SettingsBlock, error) {
	settings, err := parseSettings(src, &textLocale{grammar: n.textGrammar()})
	return settings, n.textError(err)
}

func parseSettings(src string, locale *textLocale) (*SettingsBlock, error) {
	var top *SettingsBlock
	budget := &settingsBudget{}
	topBlocks := 0
	sc := &scanner{s: strings.TrimPrefix(src, "\ufeff"), locale: locale}
	for {
		sc.skip()
		if sc.pos >= len(sc.s) {
			return top, nil
		}
		start := sc.pos
		w := sc.keyword()
		if w == "rule" { // a rule's ("name") and its block: never settings, whatever its strings hold
			sc.skip()
			if sc.pos < len(sc.s) && sc.s[sc.pos] == '(' {
				sc.balanced('(', ')')
			}
			continue
		}
		sc.skip()
		if sc.pos >= len(sc.s) || sc.s[sc.pos] != '{' {
			if sc.pos == start {
				sc.pos++ // not a word: a stray character
			}
			continue
		}
		body, err := sc.block()
		if err != nil {
			return nil, err
		}
		if w != "settings" && w != "extensions" { // variables, subroutines, a rule's body
			continue
		}
		topBlocks++
		if topBlocks > maxTopSettingsBlocks {
			return nil, fmt.Errorf("%w: more than %d top-level settings/extensions blocks", errSettingsLimit, maxTopSettingsBlocks)
		}
		b, err := parseSettingsBody(w, body, locale, budget)
		if err != nil {
			return nil, err
		}
		if w == "settings" && top == nil {
			top = b
		} else {
			if top == nil {
				top = &SettingsBlock{Name: "settings"}
			}
			top.Blocks = append(top.Blocks, b)
		}
	}
}

const (
	maxSettingsDepth     = 32
	maxSettingsBlocks    = 4096
	maxSettingsLines     = 65536
	maxTopSettingsBlocks = 4
)

type settingsBudget struct {
	blocks int
	lines  int
}

// parseSettingsBody reads a block's inside: lines end at a newline, and a "{" opens a block named by the text before it
// on its line, or by the line before when it stands alone (the editor writes the name and the brace on two lines).
func parseSettingsBody(name, body string, locale *textLocale, budget *settingsBudget) (*SettingsBlock, error) {
	budget.blocks++
	if budget.blocks > maxSettingsBlocks {
		return nil, fmt.Errorf("%w: more than %d blocks in %s", errSettingsLimit, maxSettingsBlocks, name)
	}
	stack := []*SettingsBlock{{Name: name}}
	var cur strings.Builder
	inStr := false
	flush := func() error {
		if line := strings.TrimSpace(cur.String()); line != "" {
			budget.lines++
			if budget.lines > maxSettingsLines {
				return fmt.Errorf("%w: more than %d lines in %s", errSettingsLimit, maxSettingsLines, name)
			}
			top := stack[len(stack)-1]
			top.Lines = append(top.Lines, line)
		}
		cur.Reset()
		return nil
	}
	for i := 0; i < len(body); i++ {
		c := body[i]
		switch {
		case inStr:
			cur.WriteByte(c)
			if c == '\\' && i+1 < len(body) {
				i++
				cur.WriteByte(body[i])
			} else if c == '"' {
				inStr = false
			}
		case c == '"':
			inStr = true
			cur.WriteByte(c)
		case c == '\n':
			if err := flush(); err != nil {
				return nil, err
			}
		case c == '{':
			if len(stack) >= maxSettingsDepth {
				return nil, fmt.Errorf("%w: nesting deeper than %d in %s", errSettingsLimit, maxSettingsDepth, name)
			}
			budget.blocks++
			if budget.blocks > maxSettingsBlocks {
				return nil, fmt.Errorf("%w: more than %d blocks in %s", errSettingsLimit, maxSettingsBlocks, name)
			}
			parent := stack[len(stack)-1]
			blockName := strings.TrimSpace(cur.String())
			cur.Reset()
			if blockName == "" && len(parent.Lines) > 0 {
				blockName = parent.Lines[len(parent.Lines)-1]
				parent.Lines = parent.Lines[:len(parent.Lines)-1]
			}
			if len(stack) == 1 && name == "settings" {
				switch key := locale.keyword(blockName); key {
				case "workshop", "main", "lobby", "modes", "heroes":
					blockName = key
				}
			}
			child := &SettingsBlock{Name: blockName}
			parent.Blocks = append(parent.Blocks, child)
			stack = append(stack, child)
		case c == '}':
			if err := flush(); err != nil {
				return nil, err
			}
			if len(stack) == 1 {
				return nil, fmt.Errorf("workshop settings: unbalanced '}' in %s", name)
			}
			stack = stack[:len(stack)-1]
		default:
			cur.WriteByte(c)
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	if len(stack) != 1 {
		return nil, fmt.Errorf("workshop settings: %q not closed", stack[len(stack)-1].Name)
	}
	return stack[0], nil
}
