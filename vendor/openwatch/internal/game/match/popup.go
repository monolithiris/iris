// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	hexenc "encoding/hex"
	"fmt"
	"openwatch/internal/game/bodyscript"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/jamcodec"
)

// The popup bench, the switch OW174_POPUP, is a test tool for the packets that put lines near the crosshair (25000 to
// 25010): when the switch's text changes the server sends one packet to the named player(s) and logs it, so a packet and its
// fields can be tried with a running match, no relaunch. The line is
//
//	<player|all> <message> [+0xOFFSET=value ...]
//
// with the offsets of the message's schema (data/game_schemas_174.json), a dot for a field inside a struct, and a value that is
// decimal, 0x hex or true/false (or raw=<hex> for the message's bytes as they are, to try other encodings): "player2 25007 +0x78=50 +0x80=0x0DE0000000001C5D". The setting lower-cases the text, so the
// player's name is matched without case. Not for play: nothing is sent for the text the switch has when the match starts.

const (
	firstPopupMessage = 25000
	lastPopupMessage  = 25010
)

// popupCommand is one parsed line of the file.
type popupCommand struct {
	to      string
	message uint32
	fields  jamcodec.Message
	raw     []byte // raw=<hex>: the message's bytes as they are, not encoded from the fields
	hasRaw  bool
}

func parsePopup(text string) (popupCommand, error) {
	words := strings.Fields(text)
	if len(words) < 2 {
		return popupCommand{}, fmt.Errorf("want <player|all> <message> [+0xOFFSET=value ...], got %q", text)
	}
	id, err := strconv.ParseUint(words[1], 10, 32)
	if err != nil || id < firstPopupMessage || id > lastPopupMessage {
		return popupCommand{}, fmt.Errorf("the message %q is not one of %d to %d", words[1], firstPopupMessage, lastPopupMessage)
	}
	cmd := popupCommand{to: words[0], message: uint32(id), fields: jamcodec.Message{}}
	for _, word := range words[2:] {
		if hexText, ok := strings.CutPrefix(word, "raw="); ok {
			raw, err := hexenc.DecodeString(hexText)
			if err != nil {
				return popupCommand{}, fmt.Errorf("%q: %w", word, err)
			}
			cmd.raw, cmd.hasRaw = raw, true
			continue
		}
		path, text, ok := strings.Cut(word, "=")
		if !ok || path == "" {
			return popupCommand{}, fmt.Errorf("%q is not offset=value", word)
		}
		value, err := popupValue(text)
		if err != nil {
			return popupCommand{}, fmt.Errorf("%q: %w", word, err)
		}
		fields := cmd.fields
		keys := strings.Split(path, ".")
		for i, key := range keys {
			if !strings.HasPrefix(key, "+0x") {
				return popupCommand{}, fmt.Errorf("%q: %q is not an offset like +0x78", word, key)
			}
			if i == len(keys)-1 {
				fields[key] = value
				break
			}
			inner, ok := fields[key].(jamcodec.Message)
			if !ok {
				inner = jamcodec.Message{}
				fields[key] = inner
			}
			fields = inner
		}
	}
	return cmd, nil
}

func popupValue(text string) (any, error) {
	switch text {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	if hex, ok := strings.CutPrefix(text, "0x"); ok {
		return strconv.ParseUint(hex, 16, 64)
	}
	return strconv.ParseUint(text, 10, 64)
}

// popupBench sends the packet of OW174_POPUP when its text has changed since the last look.
func (m *Match) popupBench() {
	text := strings.TrimSpace(m.deps.Settings.Body.Get(bodyscript.EnvPopup, ""))
	if !m.popupSeen {
		m.popupSeen, m.popupLast = true, text // what is in the file at the start is not sent
		return
	}
	if text == m.popupLast {
		return
	}
	m.popupLast = text
	if text == "" {
		return
	}
	cmd, err := parsePopup(text)
	if err != nil {
		m.warnf("[popup] %v", err)
		return
	}
	sent := 0
	for _, p := range m.players {
		if p.out != nil && (cmd.to == "all" || strings.EqualFold(p.name, cmd.to)) {
			if cmd.hasRaw {
				raw, ok := p.out.(interface{ QueueReliableRaw(uint32, []byte) })
				if !ok {
					m.warnf("[popup] this client cannot take raw bytes")
					continue
				}
				raw.QueueReliableRaw(cmd.message, cmd.raw)
				m.logf("[popup] sent %d to %s: %d raw bytes %x", cmd.message, p.name, len(cmd.raw), cmd.raw)
			} else {
				p.QueueReliable(cmd.message, cmd.fields)
				m.logf("[popup] sent %d to %s: %s", cmd.message, p.name, describeFields(cmd.fields))
			}
			sent++
		}
	}
	if sent == 0 {
		m.warnf("[popup] no player named %q is in the match", cmd.to)
	}
}

// describeFields is a message's fields as text, in offset order, for the log.
func describeFields(fields jamcodec.Message) string {
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		switch v := fields[key].(type) {
		case jamcodec.Message:
			parts = append(parts, key+"{"+describeFields(v)+"}")
		case uint64:
			parts = append(parts, fmt.Sprintf("%s=%#x", key, v))
		default:
			parts = append(parts, fmt.Sprintf("%s=%v", key, v))
		}
	}
	return strings.Join(parts, " ")
}
