// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
)

// CaptureSwitch is OW174_WORKSHOP_CAPTURE (bodyscript.EnvWorkshopCapture): `on` writes every custom game message a client
// sends (the room's edits 24000-24025, the settings uploads, presets and codes 40800-40812) to CaptureDir, its raw body
// and the server's decode, for reading the client's own rule tree and compact text (docs/WORKSHOP.md 3h).
const CaptureSwitch = "OW174_WORKSHOP_CAPTURE"

// customLaunch is the group of the settings uploads, presets and codes (handlers' customLaunchGroup).
const customLaunch uint32 = 0x1CA9B786

var captureSeq atomic.Uint64

// capture writes one message when the switch is on: NNNNNN-ACCOUNT-GROUP-ID.bin (the body as it came) and .json (decoded;
// undecodable bodies have none). A write that fails is warned once per message, never stops the dispatch.
func (s *Session) capture(crc, msgID uint32, body []byte, value jamcodec.Message) {
	srv := s.Server
	if srv.CaptureDir == "" || srv.Switches == nil || srv.Switches(CaptureSwitch) != "on" ||
		crc != jamgroups.GameRequest && crc != customLaunch {
		return
	}
	var account string
	if a := s.Account(); a != nil {
		account = a.Name
	}
	name := fmt.Sprintf("%s-%06d-%s-%08X-%d", time.Now().Format("20060102-150405"), captureSeq.Add(1), account, crc, msgID)
	if err := os.MkdirAll(srv.CaptureDir, 0o755); err != nil {
		s.Warnf("[capture] %v", err)
		return
	}
	if err := os.WriteFile(filepath.Join(srv.CaptureDir, name+".bin"), body, 0o644); err != nil {
		s.Warnf("[capture] %v", err)
		return
	}
	if value != nil {
		if raw, err := json.MarshalIndent(value, "", " "); err == nil {
			_ = os.WriteFile(filepath.Join(srv.CaptureDir, name+".json"), raw, 0o644)
		}
	}
	s.Logf("[capture] %08X/%d len=%d -> %s", crc, msgID, len(body), name)
}
