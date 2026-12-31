// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package protocol

import "testing"

// Catches: a wrong service hash, with which nothing answers the game's login service calls and the sign-in stops.
// Oracle: the published FNV-1a values ("" is the offset basis 0x811C9DC5, "a" is 0xE40C292C) and the service names in the client.
func TestServiceHashes(t *testing.T) {
	for name, want := range map[string]uint32{
		"bnet.protocol.connection.ConnectionService":           ConnectionService,
		"bnet.protocol.authentication.AuthenticationServer":    AuthenticationServer,
		"bnet.protocol.account.AccountService":                 AccountService,
		"bnet.protocol.game_utilities.v2.client.GameUtilities": GameUtilities,
		"bnet.protocol.authentication.AuthenticationClient":    AuthenticationClient,
		"bnet.protocol.challenge.ChallengeNotify":              ChallengeNotify,
		"bnet.protocol.account.AccountNotify":                  AccountNotify,
		"":                                                     0x811C9DC5,
		"a":                                                    0xE40C292C,
	} {
		if got := FNV1a32(name); got != want {
			t.Errorf("FNV1a32(%q) = %08x, want %08x", name, got, want)
		}
	}
}

// Logon refusal labels for each error code: account status codes, disconnect codes, and BN-(N+42) fallback.
func TestShownLogonError(t *testing.T) {
	for code, want := range map[uint32]string{
		0:                     "account not found",
		ErrorAccountBanned:    "account banned",
		ErrorAccountSuspended: "account suspended",
		ErrorAccountLocked:    "account locked",
		0x47:                  "Disconnected",
		0x55:                  "Disconnected",
		3:                     "Error: BN-045",
		ErrorNoProfile:        "Error: BN-052",
		ErrorSignInFull:       "Error: BN-053",
		0x60:                  "Error: BN-138",
		18021:                 "",
	} {
		if got := ShownLogonError(code); got != want {
			t.Errorf("code %d shows %q, want %q", code, got, want)
		}
	}
}
