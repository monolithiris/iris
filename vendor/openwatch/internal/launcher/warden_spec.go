// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package launcher

import "sync"

const (
	// WardenListenerSlots is the expected slot count of the lobby listener method table.
	WardenListenerSlots = 5
	// WardenHandlerSlots is the expected slot count of the lobby message handler method table.
	WardenHandlerSlots = 4
	// WardenReceiveCodeLen is the verification byte length of the group receive function.
	WardenReceiveCodeLen = 81
	// WardenMsgIDCodeLen is the verification byte length of the message-ID accessor function.
	WardenMsgIDCodeLen = 19
	// WardenBlobCodeLen is the verification byte length of the blocked-message queue handler.
	WardenBlobCodeLen = 58
)

// WardenBuildSpec holds the optional runtime Warden guard descriptor supplied to openwatch.dll via OWSB
// request directives. Zero binary RVAs or machine-code bytes are committed to OpenWatch; when present in
// a user's local client_profile.json, the launcher passes it at runtime to arm the secondary in-process
// guard alongside the mandatory wire-level Lobby JAM Filtering Proxy.
type WardenBuildSpec struct {
	SystemTable    uint32
	ListenerTable  uint32
	ListenerSlots  [WardenListenerSlots]uint32
	HandlerTable   uint32
	HandlerSlots   [WardenHandlerSlots]uint32
	Receive        uint32
	MessageID      uint32
	WardenBlob     uint32
	ReceiveCode    [WardenReceiveCodeLen]byte
	MessageIDCode  [WardenMsgIDCodeLen]byte
	WardenBlobCode [WardenBlobCodeLen]byte
	Systems        uint32
	SystemsKey     uint32
	SystemsMask    uint64
	Group          uint32
	Blocked        uint32
}

// IsZero reports whether no fields of the specification are populated.
func (s WardenBuildSpec) IsZero() bool {
	return s == (WardenBuildSpec{})
}

// Valid reports whether all required table, slot, function, systems, and blocked-message fields are set.
func (s WardenBuildSpec) Valid() bool {
	if s.SystemTable == 0 || s.ListenerTable == 0 || s.HandlerTable == 0 {
		return false
	}
	if s.Receive == 0 || s.MessageID == 0 || s.WardenBlob == 0 {
		return false
	}
	if s.Systems == 0 || s.SystemsKey == 0 || s.Group == 0 || s.Blocked == 0 || s.Blocked > 65535 {
		return false
	}
	for _, slot := range s.ListenerSlots {
		if slot == 0 {
			return false
		}
	}
	for _, slot := range s.HandlerSlots {
		if slot == 0 {
			return false
		}
	}
	return true
}

var (
	defaultWardenBuildMu sync.RWMutex
	defaultWardenBuild   WardenBuildSpec
)

// SetDefaultWardenBuild configures the optional default runtime Warden guard specification.
func SetDefaultWardenBuild(s WardenBuildSpec) {
	defaultWardenBuildMu.Lock()
	defaultWardenBuild = s
	defaultWardenBuildMu.Unlock()
}

// DefaultWardenBuild returns the configured default runtime Warden guard specification.
func DefaultWardenBuild() WardenBuildSpec {
	defaultWardenBuildMu.RLock()
	s := defaultWardenBuild
	defaultWardenBuildMu.RUnlock()
	return s
}
