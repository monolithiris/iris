// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"slices"

	"openwatch/internal/jamcodec"
	"openwatch/internal/lobby"
)

const maxIgnoredPlayers = 100

func socialTargetID(sess *lobby.Session, id jamcodec.Message) (uint64, bool) {
	lo := jamcodec.UintAt(id, "+0x0")
	return lo, lo != 0 && lo != sess.Account().ID && jamcodec.UintAt(id, "+0x8") == jamcodec.DefaultHigh
}

func addIgnore(sess *lobby.Session, value jamcodec.Message) {
	id, valid := socialTargetID(sess, jamcodec.MessageAt(value, "+0x78"))
	previous := sess.Profile().Ignored
	if !valid || len(previous) >= maxIgnoredPlayers || slices.Contains(previous, id) {
		return
	}
	if sess.Server.Accounts.KnownID(id) {
		sess.Profile().Ignored = append(previous, id)
		sess.SaveLater()
		refreshIgnoredFriendGame(sess, id)
	}
}

func removeIgnore(sess *lobby.Session, value jamcodec.Message) {
	id, valid := socialTargetID(sess, jamcodec.MessageAt(value, "+0x78"))
	previous := sess.Profile().Ignored
	if valid && slices.Contains(previous, id) {
		sess.Profile().Ignored = slices.DeleteFunc(previous, func(ignored uint64) bool { return ignored == id })
		sess.SaveLater()
		refreshIgnoredFriendGame(sess, id)
	}
}

func refreshIgnoredFriendGame(sess *lobby.Session, id uint64) {
	if other := sess.Server.SessionOf(id); other != nil {
		sess.UpdateFriendGame(other.Account())
		other.UpdateFriendGame(sess.Account())
	}
}

func reportPlayer(sess *lobby.Session, value jamcodec.Message) {
	report := jamcodec.MessageAt(value, "+0x78")
	id, valid := socialTargetID(sess, jamcodec.MessageAt(report, "+0x0"))
	category := jamcodec.IntAt(report, "+0x4C")
	// Valid client player-report categories.
	switch category {
	case 0, 1, 2, 4, 5, 6, 7, 8:
	default:
		return
	}
	registry := sess.Server.Accounts
	if !valid || id == registry.Bot.ID || !registry.KnownID(id) {
		return
	}
	// The native action's reason buffer holds 511 bytes and its terminator.
	const maxTextBytes = 511
	sess.Server.RecordPlayerReport(sess.Account(), lobby.PlayerReport{
		Target:   id,
		Category: int32(category),
		Reason:   truncate(jamcodec.StringAt(report, "+0x80"), maxTextBytes),
		Context:  truncate(jamcodec.StringAt(report, "+0xA8"), maxTextBytes),
	})
}
