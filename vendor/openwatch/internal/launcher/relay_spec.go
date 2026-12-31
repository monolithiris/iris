// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package launcher

import "sync"

// RelayBuildSpec holds the build-specific PE fingerprint, vtable RVAs, and stream object
// field offsets derived locally from the user's client binary.
type RelayBuildSpec struct {
	TimeDateStamp uint32
	SizeOfImage   uint32
	CheckSum      uint32
	StreamTable   uint32
	StreamSlots   [10]uint32
	SSLTable      uint32
	SSLSlots      [15]uint32
	SSLPtr        uint32
	Host          uint32
	Port          uint32
	Flag          uint32
	SockSet       uint32
	Sock          uint32
	StateVFunc    uint32
}

// Valid reports whether the relay build specification has all required PE, vtable, slot,
// and socket-state offsets populated.
func (s RelayBuildSpec) Valid() bool {
	if s.TimeDateStamp == 0 || s.SizeOfImage == 0 || s.StreamTable == 0 || s.SSLTable == 0 {
		return false
	}
	if s.SSLPtr == 0 || s.SockSet == 0 || s.Sock == 0 || s.StateVFunc == 0 {
		return false
	}
	for _, slot := range s.StreamSlots {
		if slot == 0 {
			return false
		}
	}
	for _, slot := range s.SSLSlots {
		if slot == 0 {
			return false
		}
	}
	return true
}

var (
	defaultRelayBuildMu sync.RWMutex
	defaultRelayBuild   RelayBuildSpec
)

// SetDefaultRelayBuild configures the default runtime relay build specification.
func SetDefaultRelayBuild(s RelayBuildSpec) {
	defaultRelayBuildMu.Lock()
	defaultRelayBuild = s
	defaultRelayBuildMu.Unlock()
}

// DefaultRelayBuild returns the configured default runtime relay build specification.
func DefaultRelayBuild() RelayBuildSpec {
	defaultRelayBuildMu.RLock()
	s := defaultRelayBuild
	defaultRelayBuildMu.RUnlock()
	return s
}
