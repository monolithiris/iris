// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package logx

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"regexp"
)

// addressKey makes the tags of hideAddresses. It is never written, so that nobody who has only the log can try every address
// against a tag, and each start has another one.
var addressKey = func() []byte {
	key := make([]byte, 32)
	rand.Read(key) // never fails: crypto/rand ends the process instead
	return key
}()

// dottedNumbers is a whole run of numbers with dots between them, so that a version of five numbers is not read as an address.
var dottedNumbers = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)+`)

// hideAddresses puts a tag, such as ip-3fa9c14b, in the place of each public IPv4 address of a line: the log names players,
// and a window that is streamed or a log file that is sent would tell where each one lives (#758). One address has one tag until
// the process ends, so accounts of one address can still be told. Addresses of this PC and of private networks stay.
// shortcut: IPv4 only, as every listener of the server is; hide IPv6 here too when one listens on it.
func hideAddresses(line []byte) []byte {
	return dottedNumbers.ReplaceAllFunc(line, func(text []byte) []byte {
		ip, err := netip.ParseAddr(string(text))
		if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() {
			return text
		}
		mac := hmac.New(sha256.New, addressKey)
		mac.Write(text)
		return hex.AppendEncode([]byte("ip-"), mac.Sum(nil)[:4])
	})
}
