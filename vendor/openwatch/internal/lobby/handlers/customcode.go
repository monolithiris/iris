// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"crypto/rand"
	"errors"
	"slices"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/services"
)

// Game Settings Codes (Share Code, Import Code). Share uploads room settings as 40802 (kind 2) with parts and gets
// 40913 {code, uploaded again, error, seconds}. Import sends 40809 {code, flag} and receives 40901 (kind 2) with parts,
// or 40912 {code} on failure. Report sends 40812 {code, reason} and receives 40915 {code, error}. Codes are stored in
// their creator's profile.
const (
	importCodeID = 40809 // {+0x78 code, +0xA0 flag}
	reportCodeID = 40812 // {+0x78 code, +0xA0 reason}
	importFailID = 40912 // {+0x78 code}
	sharedCodeID = 40913 // {+0x78 code, +0xA0 uploaded again, +0xA1 error, +0xA8 seconds}
	reportedID   = 40915 // {+0x78 code, +0xA0 error}
	shareUpload  = 2
	// codeAlphabet and codeLength make a code: five letters and digits, without the ones read alike.
	codeAlphabet = "ABCDEFGHJKMNPQRSTVWXYZ0123456789"
	codeLength   = 5 // HYPOTHESIS (main's value)
	// ownMark is in every code this server makes: Blizzard's codes never have a U (a community suggestion, 2026-11-09), so a
	// code with one is ours and is never looked for on workshop.codes, and ours never shadow a retail code.
	ownMark = 'U'
	// maxCodes is how many codes one player keeps; a share past it replaces the oldest.
	maxCodes = 100 // HYPOTHESIS: a server bound
)

// newCode is a code no saved profile has.
func newCode(s *lobby.Server) string {
	for {
		b := make([]byte, codeLength)
		_, _ = rand.Read(b)
		for i := range b {
			b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
		}
		b[int(b[0])%codeLength] = ownMark
		if code := string(b); findCode(s, code) == nil {
			return code
		}
	}
}

// findCode is the shared code's settings (an encoded 40901), nil when no profile has the code.
func findCode(s *lobby.Server, code string) []byte {
	if c := findSharedCode(s, code); c != nil {
		return c.Data
	}
	return nil
}

// ensureSharedCodeIndex populates s.SharedCodes once from saved profiles so importCode stays O(1) under stateMu.
func ensureSharedCodeIndex(s *lobby.Server) {
	if s.SharedCodesLoaded {
		return
	}
	if s.SharedCodes == nil {
		s.SharedCodes = map[string]string{}
	}
	for _, name := range s.Accounts.AllSaved() {
		a, err := s.Accounts.Get(name)
		if err != nil {
			continue
		}
		for _, c := range a.Profile.SettingsCodes {
			s.SharedCodes[c.Code] = name
		}
	}
	s.SharedCodesLoaded = true
}

// findSharedCode is the shared code (its settings and the room's script), nil when no profile has the code.
func findSharedCode(s *lobby.Server, code string) *accounts.SettingsCode {
	ensureSharedCodeIndex(s)
	owner, ok := s.SharedCodes[code]
	if !ok {
		return nil
	}
	if !s.Accounts.KnownID(accounts.ID(owner)) {
		delete(s.SharedCodes, code)
		return nil
	}
	a, err := s.Accounts.Get(owner)
	if err != nil {
		delete(s.SharedCodes, code)
		return nil
	}
	if i := slices.IndexFunc(a.Profile.SettingsCodes, func(c accounts.SettingsCode) bool { return c.Code == code }); i >= 0 {
		c := a.Profile.SettingsCodes[i]
		return &c
	}
	delete(s.SharedCodes, code)
	return nil
}

// shareSettings keeps a complete upload of kind 2 under a new code, or under the code it names when the player made it
// (Upload to Existing Code), puts the code in the room's link identity and tells the player.
func shareSettings(sess *lobby.Session, party *services.Party, upload, settings jamcodec.Message, rules [][]byte, rows []jamcodec.Message, complete bool) {
	p := sess.Profile()
	code := strings.ToUpper(strings.TrimSpace(jamcodec.StringAt(upload, "+0x88")))
	again := slices.ContainsFunc(p.SettingsCodes, func(c accounts.SettingsCode) bool { return c.Code == code })
	if !again {
		code = newCode(sess.Server)
	}
	if !complete {
		sess.Send(jamgroups.CustomPresets, sharedCodeID, jamcodec.Message{"+0x78": code, "+0xA0": again, "+0xA1": uint64(1), "+0xA8": uint64(0)})
		return
	}
	link := jamcodec.MessageAt(party.Custom.Settings, "+0x128")
	if link != nil {
		link["+0x70"] = code // the room's identity, which the import carries as well, names the code
		settings["+0x128"] = jamcodec.Clone(link)
	}
	// The code keeps the editor's text with its rules too, zstd'd in its Data as main kept it (not as plain text).
	keepUploadWorkshopText(party.Custom, upload)
	data, ok := encodePreset(sess, upload, settings, shareUpload, lastSettings, code)
	if !ok {
		sess.Send(jamgroups.CustomPresets, sharedCodeID, jamcodec.Message{"+0x78": code, "+0xA0": again, "+0xA1": uint64(1), "+0xA8": uint64(0)})
		return
	}
	size := presetPayloadBytes(data, rules)
	var oldSize int
	if i := slices.IndexFunc(p.SettingsCodes, func(c accounts.SettingsCode) bool { return c.Code == code }); i >= 0 {
		oldSize = presetPayloadBytes(p.SettingsCodes[i].Data, p.SettingsCodes[i].Rules) + savedWorkshopBytes(p.SettingsCodes[i].Workshop)
	}
	if size > maxStoredPresetBytes || profileCustomBytes(p)-oldSize+size > maxProfilePresetsBytes {
		sess.Warnf("[custom] Shared code %s refused: %d bytes exceeds storage cap", code, size)
		sess.Send(jamgroups.CustomPresets, sharedCodeID, jamcodec.Message{"+0x78": code, "+0xA0": again, "+0xA1": uint64(1), "+0xA8": uint64(0)})
		return
	}
	savedWS := saveWorkshop(sess, party.Custom, data, rules, upload, rows, true)
	if profileCustomBytes(p)-oldSize+size+savedWorkshopBytes(savedWS) > maxProfilePresetsBytes {
		sess.Warnf("[custom] Shared code %s refused: %d bytes (including prepared Workshop) exceeds storage cap", code, size+savedWorkshopBytes(savedWS))
		sess.Send(jamgroups.CustomPresets, sharedCodeID, jamcodec.Message{"+0x78": code, "+0xA0": again, "+0xA1": uint64(1), "+0xA8": uint64(0)})
		return
	}
	ensureSharedCodeIndex(sess.Server)
	p.SettingsCodes = slices.DeleteFunc(p.SettingsCodes, func(c accounts.SettingsCode) bool { return c.Code == code })
	if len(p.SettingsCodes) >= maxCodes {
		evicted := p.SettingsCodes[0].Code
		p.SettingsCodes = p.SettingsCodes[1:]
		if accounts.SameName(sess.Server.SharedCodes[evicted], sess.Account().Name) {
			delete(sess.Server.SharedCodes, evicted)
		}
	}
	shared := accounts.SettingsCode{
		Code: code, Data: data, Rules: rules,
		Workshop: savedWS,
	}
	p.SettingsCodes = append(p.SettingsCodes, shared)
	sess.Server.SharedCodes[code] = sess.Account().Name
	sess.SaveLater()
	if link != nil {
		publishRoom(sess.Server, party)
	}
	sess.Send(jamgroups.CustomPresets, sharedCodeID, jamcodec.Message{"+0x78": code, "+0xA0": again, "+0xA1": uint64(0), "+0xA8": uint64(0)})
	sess.Logf("[custom] Shared the room's settings as code %s", code)
}

// importCode is 40809: the settings of a code a player shared (and its room's script), else a retail code's from its
// Workshop export (customimport.go: kept under local\workshop-codes, else fetched); 40912 when neither has it.
func (q *queueHandlers) importCode(sess *lobby.Session, value jamcodec.Message) {
	code := strings.ToUpper(strings.TrimSpace(jamcodec.StringAt(value, "+0x78")))
	shared := findSharedCode(sess.Server, code)
	if shared == nil && strings.ContainsRune(code, ownMark) {
		sess.Imports++
		sess.Logf("[custom] Code %s is one of this server's and no profile has it", code)
		sess.Send(jamgroups.CustomPresets, importFailID, jamcodec.Message{"+0x78": code})
		return
	}
	if shared == nil {
		q.importRetailCode(sess, code)
		return
	}
	sess.Imports++
	header, err := sess.Server.Schemas.Decode(jamgroups.CustomPresets, presetID, shared.Data, true)
	if err != nil {
		sess.Warnf("[custom] Cannot read the settings of code %s: %v", code, err)
		sess.Send(jamgroups.CustomPresets, importFailID, jamcodec.Message{"+0x78": code})
		return
	}
	// The code's rules go to the editor through the Workshop part's text (customrules.go), the code's script when the part
	// has none (a code shared before the editor kept rules, or a retail code's).
	part, _ := jamcodec.Clone(header["+0x2F8"]).(jamcodec.Message)
	if part == nil {
		part = jamcodec.Message{}
	}
	inlineExport := jamcodec.StringAt(part, "+0xF0") != ""
	if !inlineExport && shared.Script != "" {
		part["+0xF0"] = encodeWorkshopText(shared.Script)
	}
	header["+0x2F8"] = part
	settings, _ := jamcodec.Clone(header["+0xB8"]).(jamcodec.Message) // sendPreset sends the lists as parts and empties them
	rules := sendPreset(sess, header, shared.Rules)
	if party := editableRoom(sess); party != nil && settings != nil {
		var nativeErr error
		stored := shared.Workshop
		useExport := inlineExport || stored == nil || len(shared.Rules) == 0
		switch {
		case stored != nil && !stored.ValidFor(shared.Data, shared.Rules):
			nativeErr = errors.New("could not verify the saved Workshop upload")
			stored, useExport = nil, false
		case len(rules) != len(shared.Rules):
			nativeErr = errors.New("could not verify the saved rule upload")
		}
		importIntoRoom(sess, party, code, settings, part, rules, nativeErr, useExport, stored)
	}
	playedCode(sess, code)
	sess.Logf("[custom] Imported code %s", code)
}

// reportSettings is 40812: the report is logged and thanked for.
func reportSettings(sess *lobby.Session, value jamcodec.Message) {
	code := jamcodec.StringAt(value, "+0x78")
	sess.Logf("[custom] Report of code %q: %q", code, jamcodec.StringAt(value, "+0xA0"))
	sess.Send(jamgroups.CustomPresets, reportedID, jamcodec.Message{"+0x78": code, "+0xA0": false})
}
