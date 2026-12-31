// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"encoding/json"
	"slices"

	"openwatch/internal/accounts"
	"openwatch/internal/game/workshop"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/services"
)

// Custom game presets saved in the player's profile.
//
// Login sends the preset list (40900). Save picks the lowest unused ID below 200, uploads settings via 40802 (kind 0)
// and parts, and sets the name via 40808. Start uploads last-played settings as kind 1. Delete sends 40801.
// Opening presets fetches each ID with 40800 {id, false} and last-played settings with {-1, true}, answered by
// 40901 and parts 40902-40906 (kind 0 for saved presets, kind 1 for last settings, kind 2 for shared codes).
const (
	presetFetchID  = 40800 // {+0x78 id, +0x7C last}
	presetDeleteID = 40801 // {+0x78 id}
	presetNameID   = 40808 // {+0x78 id, +0x80 name}
	presetID       = 40901
	presetMapID    = 40902 // {map entry, more}
	presetModeID   = 40903 // {mode entry, more}
	presetHeroID   = 40904 // {hero item, entry index, team index, more}
	presetLastID   = 40906 // {Workshop part, text, u8, more}: the last part, as 23317 is the editor's
	// The kinds of 40802 and 40901.
	presetUpload = 0
	launchUpload = 1
	// maxPresets is how many presets the client keeps: Save picks an id below it.
	maxPresets             = 200 // HYPOTHESIS: a server bound
	maxPresetNameRunes     = 64
	maxStoredPresetBytes   = 512 << 10
	maxProfilePresetsBytes = 8 << 20
	// lastSettings is the id 40800 asks for the last settings with, and Start's upload names: -1 in their s32 field.
	lastSettings = -1
)

func savedWorkshopBytes(w *accounts.SavedWorkshop) int {
	if w == nil {
		return 0
	}
	return len(w.Prepared)
}

func presetPayloadBytes(data []byte, rules [][]byte) int {
	n := len(data)
	for _, r := range rules {
		n += len(r)
	}
	return n
}

func profileCustomBytes(p *accounts.Profile) int {
	n := presetPayloadBytes(p.LastCustom, p.LastCustomRules) + savedWorkshopBytes(p.LastCustomWorkshop)
	for _, c := range p.CustomPresets {
		n += presetPayloadBytes(c.Data, c.Rules) + savedWorkshopBytes(c.Workshop)
	}
	for _, c := range p.SettingsCodes {
		n += presetPayloadBytes(c.Data, c.Rules) + savedWorkshopBytes(c.Workshop)
	}
	return n
}

func clampPresetName(name string) string {
	r := []rune(name)
	if len(r) > maxPresetNameRunes {
		return string(r[:maxPresetNameRunes])
	}
	return name
}

// presetOf is the player's preset of that id, added when the player has none.
func presetOf(p *accounts.Profile, id uint32) *accounts.CustomPreset {
	if i := slices.IndexFunc(p.CustomPresets, func(c accounts.CustomPreset) bool { return c.ID == id }); i >= 0 {
		return &p.CustomPresets[i]
	}
	p.CustomPresets = append(p.CustomPresets, accounts.CustomPreset{ID: id})
	return &p.CustomPresets[len(p.CustomPresets)-1]
}

// encodePreset is a 40901 of that kind, id and time with the settings and the upload's Workshop part, as the profile
// keeps it; code is a Game Settings Code's (+0x80, "" for none).
func encodePreset(sess *lobby.Session, upload, settings jamcodec.Message, kind uint64, id int64, code string) ([]byte, bool) {
	data, err := sess.Server.Schemas.Encode(jamgroups.CustomPresets, presetID, jamcodec.Message{
		"+0x78": kind, "+0x80": code, "+0xA8": id, "+0xB0": upload["+0x80"], "+0xB8": settings, "+0x2F8": upload["+0x2F0"],
	})
	if err != nil {
		sess.Warnf("[custom] Cannot keep the settings: %v", err)
		return nil, false
	}
	return data, true
}

func findSavedWorkshop(sess *lobby.Session, key [2][32]byte) json.RawMessage {
	use := func(header []byte, rules [][]byte, saved *accounts.SavedWorkshop) json.RawMessage {
		if saved != nil && saved.Input == key && len(saved.Prepared) > 0 && len(saved.Prepared) <= accounts.MaxSavedWorkshopBytes && saved.ValidFor(header, rules) {
			return saved.Prepared
		}
		return nil
	}
	p := sess.Profile()
	if data := use(p.LastCustom, p.LastCustomRules, p.LastCustomWorkshop); data != nil {
		return data
	}
	for _, preset := range p.CustomPresets {
		if data := use(preset.Data, preset.Rules, preset.Workshop); data != nil {
			return data
		}
	}
	for _, code := range p.SettingsCodes {
		if data := use(code.Data, code.Rules, code.Workshop); data != nil {
			return data
		}
	}
	return nil
}

func saveWorkshop(sess *lobby.Session, room *services.CustomRoom, header []byte, rules [][]byte, upload jamcodec.Message, rows []jamcodec.Message, prepare bool) *accounts.SavedWorkshop {
	part := jamcodec.MessageAt(upload, "+0x2F0")
	text, err := decodeWorkshopText(jamcodec.StringAt(part, "+0xF0"))
	var native json.RawMessage
	if len(rows) > 0 {
		decoded, nativeErr := encodeNativeWorkshop(rows)
		if nativeErr == nil && len(decoded) > 0 {
			native, err = decoded, nil
		} else if nativeErr != nil && !workshop.HasTextRules(text) {
			err = nativeErr
		}
	}
	saved := &accounts.SavedWorkshop{Input: workshopInputKey(native, text)}
	if err == nil {
		switch {
		case !room.WorkshopEditing && room.PreparedWorkshopFor(saved.Input):
			saved.Prepared, err = room.PreparedWorkshop()
		default:
			saved.Prepared = findSavedWorkshop(sess, saved.Input)
			if len(saved.Prepared) == 0 && prepare {
				var kept bool
				if saved.Prepared, err, kept = sess.Server.PresetPrepares.Get(saved.Input); !kept {
					saved.Prepared, err = prepareWorkshop(sess.Server, native, text, workshop.HasTextRules(text))
					sess.Server.PresetPrepares.Put(saved.Input, saved.Prepared, err)
				}
			}
		}
	}
	if err != nil {
		sess.Warnf("[custom] Could not prepare the saved Workshop rules: %v", err)
		saved.Prepared = nil
	}
	if len(saved.Prepared) > accounts.MaxSavedWorkshopBytes {
		saved.Prepared = nil
	}
	if len(rules) == 0 && len(saved.Prepared) == 0 {
		return nil
	}
	saved.Prepared = slices.Clone(saved.Prepared)
	saved.Digest = saved.DigestFor(header, rules)
	return saved
}

// savePreset keeps a complete upload of kind 0 as the player's preset of its id.
func savePreset(sess *lobby.Session, room *services.CustomRoom, upload, settings jamcodec.Message, rules [][]byte, rows []jamcodec.Message) {
	if len(rules) == 0 {
		keepUploadWorkshopText(room, upload)
	}
	id := jamcodec.UintAt(upload, "+0x7C")
	if id >= maxPresets {
		sess.Logf("[custom] Preset save refused: id %d out of range", id)
		return
	}
	data, ok := encodePreset(sess, upload, settings, presetUpload, int64(id), "")
	if !ok {
		return
	}
	size := presetPayloadBytes(data, rules)
	p := sess.Profile()
	var oldSize int
	if i := slices.IndexFunc(p.CustomPresets, func(c accounts.CustomPreset) bool { return uint64(c.ID) == id }); i >= 0 {
		oldSize = presetPayloadBytes(p.CustomPresets[i].Data, p.CustomPresets[i].Rules) + savedWorkshopBytes(p.CustomPresets[i].Workshop)
	}
	if size > maxStoredPresetBytes || profileCustomBytes(p)-oldSize+size > maxProfilePresetsBytes {
		sess.Warnf("[custom] Preset %d save refused: %d bytes exceeds storage cap", id, size)
		return
	}
	savedWS := saveWorkshop(sess, room, data, rules, upload, rows, true)
	if profileCustomBytes(p)-oldSize+size+savedWorkshopBytes(savedWS) > maxProfilePresetsBytes {
		sess.Warnf("[custom] Preset %d save refused: %d bytes (including prepared Workshop) exceeds storage cap", id, size+savedWorkshopBytes(savedWS))
		return
	}
	preset := presetOf(p, uint32(id))
	preset.Data, preset.Rules = data, rules
	preset.Workshop = savedWS
	sess.SaveLater()
	sess.Logf("[custom] Preset %d saved (%d bytes)", id, len(data))
}

func fitsLastCustom(p *accounts.Profile, data []byte, rules [][]byte) bool {
	return fitsLastCustomWithWorkshop(p, data, rules, nil)
}

func fitsLastCustomWithWorkshop(p *accounts.Profile, data []byte, rules [][]byte, saved *accounts.SavedWorkshop) bool {
	size := presetPayloadBytes(data, rules)
	previous := presetPayloadBytes(p.LastCustom, p.LastCustomRules) + savedWorkshopBytes(p.LastCustomWorkshop)
	return size <= maxStoredPresetBytes && profileCustomBytes(p)-previous+size+savedWorkshopBytes(saved) <= maxProfilePresetsBytes
}

// saveLastCustom keeps Start's upload as the player's last settings.
func saveLastCustom(sess *lobby.Session, room *services.CustomRoom, upload, settings jamcodec.Message, rules [][]byte, rows []jamcodec.Message) {
	if len(rules) == 0 {
		keepUploadWorkshopText(room, upload)
	}
	if data, ok := encodePreset(sess, upload, settings, launchUpload, lastSettings, ""); ok {
		p := sess.Profile()
		if !fitsLastCustom(p, data, rules) {
			sess.Warnf("[custom] Last settings save refused: storage cap exceeded")
			return
		}
		savedWS := saveWorkshop(sess, room, data, rules, upload, rows, false)
		if !fitsLastCustomWithWorkshop(p, data, rules, savedWS) {
			sess.Warnf("[custom] Last settings save refused: storage cap exceeded")
			return
		}
		p.LastCustomWorkshop = savedWS
		p.LastCustom, p.LastCustomRules, p.LastCustomQueue = data, rules, true
		sess.SaveLater()
	}
}

// keepUploadWorkshopText puts the room's export into an upload's Workshop part that came without text, when the room's
// prepared script was made from that export (WorkshopSourceMatchesExport): a stale or unfinished edit is not kept.
func keepUploadWorkshopText(room *services.CustomRoom, upload jamcodec.Message) {
	part := jamcodec.MessageAt(upload, "+0x2F0")
	if _, hasText := part["+0xF0"]; !hasText {
		text, err := room.WorkshopExport()
		if err == nil && room.WorkshopSourceMatchesExport(workshopExportKey(text)) {
			upload["+0x2F0"] = keepWorkshopText(room, part)
		}
	}
}

// namePreset is 40808: the name Save gives its preset, or a rename. A name for a preset the server kept no settings of
// (its save was refused) is refused too: the preset would show in the list (40900) with nothing to fetch.
func namePreset(sess *lobby.Session, value jamcodec.Message) {
	id := jamcodec.UintAt(value, "+0x78")
	p := sess.Profile()
	if id >= maxPresets || !slices.ContainsFunc(p.CustomPresets, func(c accounts.CustomPreset) bool { return uint64(c.ID) == id && c.Data != nil }) {
		sess.Logf("[custom] Preset name refused: id %d (out of range, or no settings kept)", id)
		return
	}
	presetOf(p, uint32(id)).Name = clampPresetName(jamcodec.StringAt(value, "+0x80"))
	sess.SaveLater()
}

// deletePreset is 40801.
func deletePreset(sess *lobby.Session, value jamcodec.Message) {
	id := uint32(jamcodec.UintAt(value, "+0x78"))
	p := sess.Profile()
	p.CustomPresets = slices.DeleteFunc(p.CustomPresets, func(c accounts.CustomPreset) bool { return c.ID == id })
	sess.SaveLater()
}

// fetchPreset is 40800: it sends the preset of the id, or the last settings for {-1, true}; nothing for one the
// player has no settings of.
func fetchPreset(sess *lobby.Session, value jamcodec.Message) {
	p := sess.Profile()
	data, rules := p.LastCustom, p.LastCustomRules
	id := jamcodec.IntAt(value, "+0x78")
	if id != lastSettings {
		i := slices.IndexFunc(p.CustomPresets, func(c accounts.CustomPreset) bool { return int64(c.ID) == id })
		if i < 0 {
			return
		}
		data, rules = p.CustomPresets[i].Data, p.CustomPresets[i].Rules
	}
	if data == nil {
		return
	}
	header, err := sess.Server.Schemas.Decode(jamgroups.CustomPresets, presetID, data, true)
	if err != nil {
		sess.Warnf("[custom] Cannot read a kept preset: %v", err)
		return
	}
	if id == lastSettings && !p.LastCustomQueue {
		jamcodec.MessageAt(header, "+0xB8")[allowQueuedField] = true // Create sends these back for a new room: an old off was no choice
	}
	sendPreset(sess, header, rules)
}

// sendPreset sends a 40901 in its parts, in the order of the editor's snapshot (sendSettingsSnapshot): the header,
// each map, each mode, each hero item, each rule, then the Workshop part, which ends it. It returns the rules it sent.
func sendPreset(sess *lobby.Session, header jamcodec.Message, rules [][]byte) []jamcodec.Message {
	settings := jamcodec.MessageAt(header, "+0xB8")
	anyDataCenter(settings) // a preset saved before the room's name left the data center
	maps, modes := jamcodec.ListAt(settings, roomMapList), jamcodec.ListAt(settings, roomModeList)
	settings[roomMapList], settings[roomModeList] = []any{}, []any{}
	header["+0x410"] = true
	sess.Send(jamgroups.CustomPresets, presetID, header)
	for _, entry := range maps {
		sess.Send(jamgroups.CustomPresets, presetMapID, jamcodec.Message{"+0x78": entry, "+0x1B8": true})
	}
	modes, items := heroItemParts(modes)
	for _, entry := range modes {
		sess.Send(jamgroups.CustomPresets, presetModeID, jamcodec.Message{"+0x78": entry, "+0x1B0": true})
	}
	for _, item := range items {
		item["+0xA0"] = true
		sess.Send(jamgroups.CustomPresets, presetHeroID, item)
	}
	// the rules, in the order the upload brought them (customLaunchRuleHandler), before the Workshop part that ends it
	var sent []jamcodec.Message
	for _, data := range rules {
		rule, err := sess.Server.Schemas.Decode(jamgroups.CustomPresets, presetRuleID, data, true)
		if err != nil {
			sess.Warnf("[custom] Cannot read a kept Workshop rule: %v", err)
			continue
		}
		rule["+0x1D1"] = true
		sess.Send(jamgroups.CustomPresets, presetRuleID, rule)
		sent = append(sent, rule)
	}
	for _, part := range workshopParts(jamcodec.MessageAt(header, "+0x2F8"), false) {
		sess.Send(jamgroups.CustomPresets, presetLastID, part)
	}
	return sent
}
