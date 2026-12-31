// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"crypto/sha256"
	"encoding/binary"
	"strconv"
	"strings"
)

// PresenceActivity selects a label in the client's rich-presence localization table.
type PresenceActivity uint64

const (
	PresenceNone PresenceActivity = iota
	PresenceInMenus
	PresenceInGroup
	PresenceInMatch
	PresencePracticeRange
	PresenceTutorial
	PresenceQuickPlay
	PresenceCompetitive
	PresenceVersusAI
	PresenceArcade
	PresenceCustomLobby
	PresenceCustomMatch
	PresenceSpectating
	PresenceSkirmish
)

// PresenceLabelStream identifies the table version in the client cache.
const PresenceLabelStream = 0x6f777033 // owp3

const PresenceLabelsPath = "/presence/"

// presenceActivityValue encodes a RichPresenceLocalizationKey protobuf (program, stream, localization_id) inside
// Variant.message_value.
func presenceActivityValue(activity PresenceActivity) []byte {
	b := appendFixed32Field(nil, 1, programPro)
	b = appendFixed32Field(b, 2, PresenceLabelStream)
	return messageValue(appendVarintField(b, 3, uint64(activity)))
}

func appendFixed32Field(b []byte, field int, value uint32) []byte {
	return binary.LittleEndian.AppendUint32(appendVarint(b, uint64(field)<<3|5), value)
}

// PresenceLabels is the XML table requested through the client's content-handle service.
// The client compares the four-character locale with its request before reading the entries.
func PresenceLabels(locale string) []byte {
	if len(locale) != 4 {
		return nil
	}
	for _, c := range locale {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return nil
		}
	}
	labels := [...]string{"", "In Main Menu", "In Group", "In Match", "Practice Range", "Tutorial",
		"Quick Play: In Game", "Competitive: In Game", "Play vs AI: In Game", "Arcade: In Game",
		"Custom Game: In Lobby", "Custom Game: In Game", "Spectating", "Skirmish"}
	if strings.EqualFold(locale, "ruRU") {
		labels = [...]string{"", "В главном меню", "В группе", "В матче", "Тренировочный полигон", "Обучение",
			"Быстрая игра: в матче", "Соревновательная игра: в матче", "Игра против ИИ: в матче", "Аркада: в матче",
			"Своя игра: в лобби", "Своя игра: в матче", "Наблюдает", "Разминка"}
	}
	var xml strings.Builder
	xml.WriteString("<locale locale=\"" + locale + "\">")
	for i := 1; i < len(labels); i++ {
		xml.WriteString("<e id=\"" + strconv.Itoa(i) + "\">" + labels[i] + "</e>")
	}
	xml.WriteString("</locale>")
	return []byte(xml.String())
}

// PresenceLabelHandle builds bgs.protocol.ContentHandle for the presence table (27114 +0x88).
func PresenceLabelHandle(url string, xml []byte) []byte {
	digest := sha256.Sum256(xml)
	b := appendFixed32Field(nil, 1, 0x5553) // US; a literal proto_url does not interpolate it
	b = appendFixed32Field(b, 2, PresenceLabelStream)
	b = appendBytesField(b, 3, digest[:])
	return appendBytesField(b, 4, []byte(url))
}
