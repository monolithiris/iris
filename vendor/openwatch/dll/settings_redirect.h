// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Pure Win32 API settings-file redirection: isolates client settings files by redirecting
// standard kernel32 file APIs when paths end with \Settings\Settings_v0.ini or \Settings\GUI_Settings2.ini.
// No binary image offsets and no writes into the host executable image.
#pragma once

#include <cstddef>

#include "hooks.h"

namespace ow {
namespace settingsredirect {

// Rewrites path into out (NUL-terminated) when path ends (case-insensitively, accepting '\' or '/') with:
// \Settings\Settings_v0.ini -> \Settings\ow1Settings.ini
// \Settings\GUI_Settings2.ini -> \Settings\ow1UISettings.ini
// Returns true if path was rewritten into out; false if path did not match or out is too small.
bool RedirectSettingsPath(const wchar_t* path, wchar_t* out, size_t cap);

// Installs MinHook detours on standard kernel32.dll file APIs (CreateFileW, GetFileAttributesW,
// GetFileAttributesExW, MoveFileExW, DeleteFileW). Returns false on failure with details in result.
bool Install(HookResult* result);

}  // namespace settingsredirect
}  // namespace ow
