// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stockcheck

import (
	"fmt"

	"openwatch/internal/jamcodec"
)

// Field rules for messages whose wire values must satisfy protocol invariants.

// guidType is a GUID's raw type bits 48..59 as the server writes them (0x800 = map 008, 0x230 = game mode 023, 0xEE0 =
// voice stimulus 0EE; the 0C7-style display type is these bits reordered).
func guidType(g uint64) uint64 { return g >> 48 & 0xFFF }

// CheckInstance checks a 20300 world-setup message field by field:
// - +0x519 must be false (otherwise error 0x40137).
// - +0x500 must match the command frame length quanta in microseconds (otherwise error 0x4012D).
// - +0x4A8 must be a non-zero map GUID (type 0x008).
// - +0x130 (game struct +0x80/+0x0/+0x0/+0xB0) must be a game mode GUID (type 0x023).
// - +0x4B4 content key and game struct +0x48 index list: CheckWorldSetup.
func CheckInstance(m jamcodec.Message, quanta uint64) error {
	if jamcodec.BoolAt(m, "+0x519") {
		return fmt.Errorf("20300 +0x519 set: must be false (error 0x40137)")
	}
	if q := jamcodec.UintAt(m, "+0x500"); q != quanta {
		return fmt.Errorf("20300 +0x500 = %d, expected command frame length %d (error 0x4012D)", q, quanta)
	}
	if g := jamcodec.UintAt(m, "+0x4A8"); g == 0 || guidType(g) != 0x800 {
		return fmt.Errorf("20300 +0x4A8 = %016X: not a map GUID", g)
	}
	if err := CheckGameStruct(jamcodec.MessageAt(m, "+0x80")); err != nil {
		return fmt.Errorf("20300 %w", err)
	}
	return CheckWorldSetup(m)
}

// CheckGameStruct checks the game struct carried by 20300 (+0x80) and 20301 (+0x78): the GameSetup at +0x0/+0x0
// names the mode at +0xB0, which must be 0 or a game mode GUID (type 0x023).
func CheckGameStruct(gs jamcodec.Message) error {
	if gs == nil {
		return nil
	}
	setup := jamcodec.MessageAt(jamcodec.MessageAt(gs, "+0x0"), "+0x0")
	if g := jamcodec.UintAt(setup, "+0xB0"); g != 0 && guidType(g) != 0x230 {
		return fmt.Errorf("game struct mode +0xB0 = %016X: not a game mode GUID (type 0x023)", g)
	}
	return nil
}

// CheckPlayerCard checks a 20308 player-card message: the 16-byte account id at +0x80/+0x0 must be non-null
// so the player's name is stored in the account table.
func CheckPlayerCard(m jamcodec.Message) error {
	id := jamcodec.MessageAt(jamcodec.MessageAt(m, "+0x80"), "+0x0")
	if jamcodec.UintAt(id, "+0x0") == 0 && jamcodec.UintAt(id, "+0x8") == 0 {
		return fmt.Errorf("20308 card account id is null: account record update skips a null id")
	}
	return nil
}

// CheckVoiceLine checks a 27500 voice-line message:
// - +0x88 must be a non-zero voice stimulus GUID (type 0x0EE).
// - +0x78/+0x0 speaker entity must be non-zero.
// - +0x90 line key must be non-zero.
// - +0x98 and +0xA0 exchange ids must be zero for standalone lines.
func CheckVoiceLine(m jamcodec.Message) error {
	if g := jamcodec.UintAt(m, "+0x88"); guidType(g) != 0xEE0 || g&0xFFFFFFFF == 0 {
		return fmt.Errorf("27500 +0x88 = %016X: not a voice stimulus GUID, asset lookup returns null and drops the line", g)
	}
	if jamcodec.UintAt(jamcodec.MessageAt(m, "+0x78"), "+0x0") == 0 {
		return fmt.Errorf("27500 +0x78 speaker is 0: no entity, the line is dropped")
	}
	if jamcodec.UintAt(m, "+0x90") == 0 {
		return fmt.Errorf("27500 +0x90 line key is 0: not in any voice set, the line is dropped")
	}
	if jamcodec.UintAt(m, "+0x98") != 0 || jamcodec.UintAt(m, "+0xA0") != 0 {
		return fmt.Errorf("27500 +0x98/+0xA0 = %d/%d: unexpected exchange id on standalone voice line",
			jamcodec.UintAt(m, "+0x98"), jamcodec.UintAt(m, "+0xA0"))
	}
	return nil
}
