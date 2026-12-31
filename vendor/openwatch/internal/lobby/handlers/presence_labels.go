// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"encoding/binary"
	"strings"

	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
)

const (
	presenceLabelsRequest = 27003
	presenceLabelsReply   = 27114
)

// friendPresenceLabels answers 27003 (program, stream, locale) with a 27114 content handle so the client fetches the
// activity localization XML table.
func friendPresenceLabels(sess *lobby.Session, value jamcodec.Message) {
	if !sess.LoggedIn() || sess.Server.PresenceRoot == nil ||
		jamcodec.UintAt(value, "+0x80") != 0x50726f || jamcodec.UintAt(value, "+0x84") != content.PresenceLabelStream {
		return
	}
	locale := string(binary.BigEndian.AppendUint32(nil, uint32(jamcodec.UintAt(value, "+0x88"))))
	xml := content.PresenceLabels(locale)
	root := sess.Server.PresenceRoot(sess.SignIn())
	if len(xml) == 0 || root == "" {
		return
	}
	url := strings.TrimRight(root, "/") + content.PresenceLabelsPath + locale
	sess.Send(jamgroups.Friends, presenceLabelsReply, content.Message{
		"+0x78": int32(0), "+0x80": jamcodec.UintAt(value, "+0x78"),
		"+0x88": content.PresenceLabelHandle(url, xml),
	})
}
