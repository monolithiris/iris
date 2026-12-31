// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/game/workshop"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/services"
	"openwatch/internal/zstd"
)

// The client's own Workshop rules (MEASURED, captures of 2026-11-08: a rule pasted in the editor, then Start). The editor
// keeps the whole Workshop text export, settings and rules, in the room's Workshop part at +0xF0 as base64 of a zstd frame
// ("KLUv/Q" is the frame's magic): 24013 sends it in two parts, kind +0x190 0 with the part's lists at +0x78 and no text,
// then kind 1 with the text at +0x168 and empty lists; +0x191 is more follows. Each edit sends 24008 (its Workshop part
// with no text), 24009, 24010, 24012 (the edited rule as the 120-byte rule-tree rule, docs/WORKSHOP.md 3h), then the two
// 24013. The room's settings' rule tree (+0x30) and each mode entry's compact text (+0x110) stay empty.

// Workshop part kinds of 24013 +0x190 (and 23317, 40906).
const (
	workshopListsPart = 0
	workshopTextPart  = 1
)

// decodeWorkshopText reads the text export in a Workshop part's +0xF0.
func decodeWorkshopText(field string) (string, error) {
	field = strings.TrimSpace(field)
	if len(field) > base64.StdEncoding.EncodedLen(workshop.MaxTextBytes+(16<<10)) {
		return "", errors.New("the Workshop export exceeds its size limit")
	}
	raw, err := base64.StdEncoding.DecodeString(field)
	if err != nil {
		return "", err
	}
	if len(raw) == 0 {
		return "", nil
	}
	text, err := io.ReadAll(io.LimitReader(zstd.NewReader(bytes.NewReader(raw)), workshop.MaxTextBytes+1))
	if err != nil {
		return "", err
	}
	if len(text) > workshop.MaxTextBytes {
		return "", errors.New("the Workshop export exceeds its size limit")
	}
	return string(text), nil
}

// encodeWorkshopText is a text export in the Workshop part's form.
func encodeWorkshopText(text string) string {
	return base64.StdEncoding.EncodeToString(zstd.EncodeRaw([]byte(text)))
}

// setRoomWorkshop updates the editor part and reads a new export when it changes.
func setRoomWorkshop(room *services.CustomRoom, part jamcodec.Message) bool {
	packed := jamcodec.StringAt(part, "+0xF0")
	changed := packed != jamcodec.StringAt(room.Workshop(), "+0xF0")
	room.SetWorkshopPart(part)
	if changed {
		text, err := decodeWorkshopText(packed)
		room.SetWorkshopExport(text, workshop.HasTextRules(text), err)
	}
	return changed
}

func prepareRoomWorkshop(sess *lobby.Session, room *services.CustomRoom, rules []jamcodec.Message, nativeErr error, useExport bool, stored *accounts.SavedWorkshop) {
	room.WorkshopEditing, room.WorkshopEditRules, room.WorkshopEditText = false, false, false
	var native json.RawMessage
	if nativeErr == nil && len(rules) > 0 {
		native, nativeErr = encodeNativeWorkshop(rules)
	}
	var text string
	var exportErr error
	if useExport {
		text, exportErr = room.WorkshopExport()
	}
	hasTextRules := text != "" && room.WorkshopScript() != ""
	if nativeErr != nil && !hasTextRules {
		room.SetPreparedWorkshop([2][32]byte{}, nil, fmt.Errorf("cannot prepare Workshop rules: %w", nativeErr))
		return
	}
	if exportErr != nil && len(native) == 0 {
		room.SetPreparedWorkshop([2][32]byte{}, nil, fmt.Errorf("cannot read the Workshop export: %w", exportErr))
		return
	}
	key := workshopInputKey(native, text)
	if room.PreparedWorkshopFor(key) {
		return
	}
	if stored != nil && stored.Input == key && len(stored.Prepared) > 0 && len(stored.Prepared) <= accounts.MaxSavedWorkshopBytes {
		room.SetPreparedWorkshop(key, stored.Prepared, nil)
		tellSkippedWorkshop(sess, stored.Prepared)
		return
	}
	if nativeErr != nil {
		sess.Warnf("[custom] Native Workshop rules unavailable: %v. Preparing the Workshop export.", nativeErr)
	}
	data := findSavedWorkshop(sess, key)
	var err error
	if data == nil {
		data, err = prepareWorkshop(sess.Server, native, text, hasTextRules)
	}
	if err != nil {
		err = fmt.Errorf("cannot prepare Workshop rules: %w", err)
		sess.Warnf("[custom] %v", err)
	}
	room.SetPreparedWorkshop(key, data, err)
	tellSkippedWorkshop(sess, data)
}

// tellSkippedWorkshop tells the room's owner in the lobby chat, as a failed Start is told, the rules of a prepared text
// import that the server cannot run (workshop.PreparedProgram.Skipped): the mode starts without them.
func tellSkippedWorkshop(sess *lobby.Session, data json.RawMessage) {
	var script struct {
		Prepared struct {
			Skipped map[string]string `json:"skipped"`
		} `json:"prepared"`
	}
	if len(data) == 0 || json.Unmarshal(data, &script) != nil || len(script.Prepared.Skipped) == 0 {
		return
	}
	names := slices.Sorted(maps.Keys(script.Prepared.Skipped))
	const shown, longest = 5, 40 // rules named, and runes of each name
	short := make([]string, 0, shown)
	for _, name := range names[:min(len(names), shown)] {
		if r := []rune(name); len(r) > longest {
			name = string(r[:longest-1]) + "…"
		}
		short = append(short, name)
	}
	list := strings.Join(short, ", ")
	if len(names) > shown {
		list += fmt.Sprintf(" and %d more", len(names)-shown)
	}
	rules := "rules"
	if len(names) == 1 {
		rules = "rule"
	}
	sess.Send(jamgroups.ChatIn, 20400, services.ServerLine(fmt.Sprintf("Workshop: %d %s skipped (the server cannot run them): %s", len(names), rules, list)))
}

// prepareRevision goes into the key of a saved program: raise it when an export prepares to something else than before, so
// the programs in the profiles are made again. 2: the Workshop Extensions.
const prepareRevision = "2\x00"

func workshopInputKey(native json.RawMessage, text string) [2][32]byte {
	return [2][32]byte{sha256.Sum256(native), workshopExportKey(text)}
}

func workshopExportKey(text string) [32]byte { return sha256.Sum256([]byte(prepareRevision + text)) }

func prepareWorkshop(s *lobby.Server, native json.RawMessage, text string, hasRules bool) (json.RawMessage, error) {
	if len(text) > workshop.MaxTextBytes {
		return nil, errors.New("the Workshop export exceeds its size limit")
	}
	if len(native) == 0 && !hasRules {
		return nil, nil
	}
	if s.PrepareWorkshop == nil {
		if len(native) != 0 {
			return native, nil
		}
		return nil, errors.New("the server cannot prepare Workshop text")
	}
	data, err := s.PrepareWorkshop(native, text)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("the upload contains Workshop rules without an executable script")
	}
	return data, nil
}

func encodeNativeWorkshop(rules []jamcodec.Message) (json.RawMessage, error) {
	tree, err := workshop.DecodeNativeRules(rules)
	if err != nil {
		return nil, err
	}
	script, err := workshop.NativeScriptFromParts(tree, rules)
	if err != nil {
		return nil, err
	}
	if len(tree.Rules) == 0 {
		return nil, nil
	}
	return json.Marshal(script)
}

// putWorkshopPart applies the lists or text a 24013 part supplies.
func putWorkshopPart(room *services.CustomRoom, value jamcodec.Message) {
	setRoomWorkshop(room, mergeWorkshopPart(maps.Clone(room.Workshop()), value))
}

// mergeWorkshopPart replaces only the field this part carries.
func mergeWorkshopPart(part, value jamcodec.Message) jamcodec.Message {
	if part == nil {
		part = jamcodec.Message{}
	}
	switch jamcodec.UintAt(value, "+0x190") {
	case workshopListsPart:
		part["+0x0"] = jamcodec.Clone(value["+0x78"])
	case workshopTextPart:
		part["+0xF0"] = jamcodec.StringAt(value, "+0x168")
	}
	return part
}

// keepWorkshopText puts the room's text back into a Workshop part that came without it (24008's has none).
func keepWorkshopText(room *services.CustomRoom, part jamcodec.Message) jamcodec.Message {
	if part == nil {
		part = jamcodec.Message{}
	}
	if jamcodec.StringAt(part, "+0xF0") == "" && room.Workshop() != nil {
		part["+0xF0"] = room.Workshop()["+0xF0"]
	}
	return part
}

// workshopParts are a Workshop part as the client sends it, in two messages of the layout of 23317, 24013 and 40906: the
// lists, then the text; more is the last one's "more follows".
func workshopParts(part jamcodec.Message, more any) []jamcodec.Message {
	if more == nil {
		more = false
	}
	return []jamcodec.Message{
		{"+0x78": jamcodec.Clone(part["+0x0"]), "+0x168": "", "+0x190": uint64(workshopListsPart), "+0x191": true},
		{"+0x78": jamcodec.Message{}, "+0x168": jamcodec.StringAt(part, "+0xF0"), "+0x190": uint64(workshopTextPart), "+0x191": more},
	}
}
